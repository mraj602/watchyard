import { test } from 'node:test';
import assert from 'node:assert/strict';

import { create } from './index.js';
import { fakeElectron } from '../../../test/fakes/electron.js';
import { fakeClock } from '../../../test/fakes/claude/clock.js';
import { fakeIpc, fakeWy, memStore, newBus, silentLog, tabRecord, waitFor } from '../../../test/fakes/claude/harness.js';
import { READING_ON, WARNING_VERSION } from '../../shared/constants.js';

const GROK = 't_00000000000000a1';
const AGY = 't_00000000000000a2';

function rig({ tabs, grokReply, providers }) {
  const f = fakeElectron({ executeJavaScript: () => grokReply });
  const views = new Map();
  for (const t of tabs.filter((x) => x.kind === 'grok')) {
    const view = new f.electron.WebContentsView({ webPreferences: { partition: `persist:tab-${t.id}` } });
    view.webContents._setURL('https://grok.com/chat');
    views.set(t.id, view);
  }
  const store = memStore(tabs);
  const bus = newBus();
  const wy = fakeWy();
  wy.webReadings = [];
  wy.webReading = async (account, reading) => (wy.webReadings.push([account, reading]), { ok: true });
  wy.providers = async () => providers;
  const tabsApi = { list: () => tabs.map((t) => ({ ...t, signed_in: t.kind === 'grok', loaded: true })), view: (id) => views.get(id) };
  const ipc = fakeIpc();
  const usage = create({ tabs: tabsApi, wy, store, bus, ipc, log: silentLog, clientVersion: '0.6.0', clock: fakeClock(), random: () => 0.5, claudeOrigin: 'https://claude.ai' });
  const events = [];
  bus.on('usage', (p) => events.push(p));
  usage.start();
  return { ipc, wy, store, events, last: (id) => events.filter((e) => e.id === id).at(-1) };
}

const on = { reading: READING_ON, warning_accepted: WARNING_VERSION };

test('a grok tab: limits are read in the tab, shown as local, and handed to wy for its account', async () => {
  const r = rig({
    tabs: [tabRecord(GROK, { ...on, kind: 'grok', account_key: 'grok-1', last_url: 'https://grok.com/' })],
    grokReply: { limits: [{ model: 'grok-4', windowSizeSeconds: 7200, remainingQueries: 10, totalQueries: 20, waitTimeSeconds: 600 }] },
  });
  await r.ipc.call('usage:refresh', { id: GROK });
  await waitFor(() => r.wy.webReadings.length === 1, 3000, 'web-reading call');
  const [account, reading] = r.wy.webReadings[0];
  assert.equal(account, 'grok-1');
  assert.equal(reading.windows[0].used_pct, 50);
  assert.match(reading.note, /grok\.com limits/);
  const e = r.last(GROK);
  assert.equal(e.windows[0].used_pct, 50);
  assert.match(e.note, /not Grok Build/);
});

test('a grok tab signed out (401) waits for the sign-in: never stopped, nothing sent to wy', async () => {
  const r = rig({ tabs: [tabRecord(GROK, { ...on, kind: 'grok', account_key: 'grok-1', last_url: 'https://grok.com/' })], grokReply: { __status: 401 } });
  await r.ipc.call('usage:refresh', { id: GROK });
  await new Promise((res) => setTimeout(res, 300));
  assert.equal(r.store.get().tabs[0].stopped ?? null, null, 'signed out is not a stop');
  assert.equal(r.store.get().tabs[0].reading, 'on');
  assert.equal(r.wy.webReadings.length, 0);
});

test('an agy tab shows the quota wy reads for its account, with no web page', async () => {
  const r = rig({
    tabs: [tabRecord(AGY, { ...on, kind: 'agy', account_key: 'agy-2', last_url: '' })],
    providers: { ok: true, accounts: [
      { id: 'grok', accounts: [{ key: 'grok-1', reading: { known: false, windows: [] } }] },
      { id: 'agy', accounts: [
        { key: 'agy-1', reading: { known: true, windows: [{ key: 'a', used_pct: 1 }] } },
        { key: 'agy-2', reading: { known: true, windows: [{ key: 'b', group: 'g', span: '5h', used_pct: 42, resets_at: 'x' }] } },
      ] },
    ] },
  });
  await r.ipc.call('usage:refresh', { id: AGY });
  await waitFor(() => r.last(AGY)?.windows?.length, 3000, 'agy windows');
  assert.equal(r.last(AGY).windows[0].used_pct, 42);
  assert.equal(r.wy.webReadings.length, 0);
});
