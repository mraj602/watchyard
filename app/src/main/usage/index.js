// Web usage reading (C5): reader, scheduler, backoff and stop, warning acceptance,
// records (shared/record.js) published through wy.append / wy.flushSoon, local strip windows
// (shared/usage.js), the usage:* handlers and the usage bus event.
//
// Contract: docs/spec/desktop.md C5.
// It reads tab facts from store.get().tabs and the live view from tabs.view(id); it learns of
// added and removed tabs from the bus `tabs` event, and hooks each tab's webContents events
// (did-finish-load, did-navigate-in-page) itself, so tabs/ and usage/ meet only through
// create() interfaces and the bus.

import { CLAUDE_ORIGIN, READING_OFF, READING_ON, WARNING_VERSION } from '../../shared/constants.js';
import { cadenceFor } from '../../shared/backoff.js';
import { buildErrorRecords, buildRecords, clientOf, seatsOf } from '../../shared/record.js';
import { isReadableUrl, chooseOrgs } from '../../shared/usage.js';
import { isGrokReadable } from '../../shared/urls.js';
import { checkGrokResult, checkResult, readGrokTab, readTab } from './reader.js';
import { createScheduler, KIND } from './scheduler.js';

const realClock = {
  now: () => Date.now(),
  setTimeout: (fn, ms) => {
    const h = setTimeout(fn, ms);
    return h;
  },
  clearTimeout: (h) => clearTimeout(h),
};

/**
 * @param {{tabs: object, wy: object, store: object, bus: object, ipc: object, log: object,
 *          clientVersion: string, cadenceMs?: number, clock?: object, random?: () => number,
 *          claudeOrigin?: string, readerTimeoutMs?: number}} deps
 *   wy: only append(records), flushSoon() and machineId() are used (main/wy/index.js)
 * @returns {{
 *   start(): void,
 *   refresh(id?: string): Promise<void>,   // manual read (usage:refresh, tray Refresh usage)
 *   pauseAll(): Promise<void>,             // every tab off (tray Pause all reading)
 *   stop(): Promise<void>,                 // cancel timers; wait ≤ 5 s for the last wy.append
 * }}
 */
export function create(deps) {
  const { tabs, wy, store, bus, ipc, log } = deps;
  const clock = deps.clock ?? realClock;
  const claudeOrigin = deps.claudeOrigin ?? CLAUDE_ORIGIN;
  const client = clientOf(deps.clientVersion);
  const { cadence, backoff } = cadenceFor(deps.cadenceMs);

  /** In-memory facts per tab. */
  /** @type {Map<string, {lastRead: string|null, windows: object[], windowsSource: 'local'|null, seats: object[], note?: string|null}>} */
  const facts = new Map();
  const attached = new WeakSet();
  const pending = new Set();
  let machine = null;
  let started = false;

  const iso = (ms) => new Date(ms).toISOString();
  const tabRec = (id) => store.get().tabs?.find((t) => t.id === id) ?? null;
  const factsOf = (id) => {
    if (!facts.has(id)) facts.set(id, { lastRead: null, windows: [], windowsSource: null, seats: [] });
    return facts.get(id);
  };
  const liveUrl = (id) => {
    try {
      return tabs.view(id)?.webContents?.getURL?.() ?? '';
    } catch {
      return '';
    }
  };

  /** C5 "readable": reading on, warning accepted, not stopped, a claude.ai URL that is not login or logout. */
  const kindOf = (t) => (t?.kind === 'grok' || t?.kind === 'agy' ? t.kind : 'claude');
  const readable = (tab) => {
    if (!tab || tab.reading !== READING_ON || (tab.warning_accepted ?? 0) < WARNING_VERSION || tab.stopped) return false;
    const kind = kindOf(tab);
    if (kind === 'agy') return true; // no page: wy's own reading of the CLI, nothing of the web
    if (kind === 'grok') return isGrokReadable(liveUrl(tab.id));
    return isReadableUrl(liveUrl(tab.id), claudeOrigin);
  };
  /** Does this URL, loaded in this tab, mean the tab can be read now? */
  const readableUrl = (tab, url) => (kindOf(tab) === 'grok' ? isGrokReadable(url) : kindOf(tab) === 'claude' && isReadableUrl(url, claudeOrigin));

  const emitTabs = () => bus.emit('tabs', { tabs: tabs.list() });

  async function patchTab(id, fn) {
    if (!tabRec(id)) return false;
    await store.update((draft) => {
      const t = draft.tabs?.find((x) => x.id === id);
      if (t) fn(t);
    });
    return true;
  }

  // ---- state

  function emitUsage(id) {
    const tab = tabRec(id);
    if (!tab) return;
    const f = factsOf(id);
    const info = scheduler.info(id);
    let read_state = 'idle';
    if (tab.reading !== READING_ON) read_state = 'off';
    else if (tab.stopped) read_state = 'stopped';
    else if (info?.inflight) read_state = 'reading';
    else if (info?.retryAt) read_state = 'retrying';
    bus.emit('usage', {
      id,
      read_state,
      stopped: tab.stopped ?? null,
      retry_at: read_state === 'retrying' ? iso(info.retryAt) : null,
      last_read: f.lastRead,
      windows: f.windows,
      windows_source: f.windowsSource,
      note: f.note ?? null,
    });
  }

  // ---- one read

  async function getMachine() {
    if (machine) return machine;
    try {
      machine = (await wy.machineId()) || null;
    } catch (err) {
      log.warn?.('usage: wy machine id failed:', err?.message ?? err);
    }
    return machine;
  }

  /** Append records through wy; the ids must match in count, else a failure that is not retried. */
  async function publish(records, id) {
    if (!records.length) return;
    let res;
    try {
      res = await wy.append(records);
    } catch (err) {
      log.warn?.(`usage: ${id}: wy outbox append failed:`, err?.message ?? err);
      return;
    }
    if (!res?.ok || !Array.isArray(res.ids) || res.ids.length !== records.length) {
      log.warn?.(`usage: ${id}: wy outbox append failed (${res?.error ?? `got ${res?.ids?.length ?? 0} ids for ${records.length} records`}); not retried`);
      return;
    }
    wy.flushSoon();
  }

  async function readOnce(id, ctx) {
    const tab = tabRec(id);
    if (!readable(tab)) return { type: 'skip', rearm: tab?.reading === READING_ON && !tab?.stopped };
    if (kindOf(tab) === 'agy') return readAgy(id, tab, ctx);
    const wc = tabs.view(id)?.webContents;
    if (!wc) return { type: 'skip' };
    if (kindOf(tab) === 'grok') return readGrok(id, tab, wc, ctx);
    const ts = iso(ctx.start);
    const m = await getMachine(); // before the read: nothing is awaited between the cancel check and the append
    let raw;
    try {
      raw = await readTab(wc, { claudeOrigin, log, timeoutMs: deps.readerTimeoutMs, expectAccount: tab.expect && tab.seat?.account !== tab.expect.account ? null : (tab.seat?.account ?? null) });
    } catch (err) {
      if (ctx.cancelled()) return { type: 'dropped' };
      log.warn?.(`usage: ${id}: read failed:`, err?.message ?? err);
      return { type: 'retry', message: String(err?.message ?? err) };
    }
    if (ctx.cancelled()) return { type: 'dropped' }; // reading turned off, or the tab removed, while in flight
    const res = checkResult(raw);
    const f = factsOf(id);
    const fresh = tabRec(id);
    const send = fresh?.send_to_hub !== false;

    if (res.kind === 'stop') {
      const records = send && m ? buildErrorRecords({ seats: knownSeats(id, fresh), status: res.status, message: res.message, tabId: id, machine: m, client, ts }) : [];
      const done = publish(records, id);
      track(done);
      await patchTab(id, (t) => {
        t.stopped = { status: res.status, at: iso(clock.now()) };
      });
      await done;
      emitTabs();
      return { type: 'stop', message: res.message };
    }
    if (res.kind === 'retry') {
      log.warn?.(`usage: ${id}: bad read (${res.message}); backing off`);
      return { type: 'retry', message: res.message };
    }

    // Only the orgs that make a seat: never a free personal org beside a paid one (chooseOrgs).
    const { report, pick } = chooseOrgs(res.orgs, res.activeOrg, fresh?.seat ?? null, res.account.uuid);
    const records = send && m ? buildRecords({ orgs: report, account: res.account, activeOrg: res.activeOrg, fetchMs: res.fetchMs, tabId: id, machine: m, client, ts }) : [];
    const done = publish(records, id); // synchronous up to wy.append
    track(done);
    f.lastRead = ts;
    f.seats = seatsOf(report, res.account, res.activeOrg);
    f.windows = pick ? pick.windows : [];
    f.windowsSource = pick ? 'local' : null;
    const seat = pick ? { account: res.account.uuid, org: pick.org.uuid } : null;
    const accountName = [res.account.display_name, res.account.full_name].find((n) => typeof n === 'string' && n.trim())?.trim().slice(0, 24) ?? null;
    if (seat && (fresh?.seat?.account !== seat.account || fresh?.seat?.org !== seat.org || (accountName && fresh?.account_name !== accountName))) {
      await patchTab(id, (t) => {
        t.seat = seat;
        if (accountName) t.account_name = accountName;
      });
      emitTabs();
    }
    await done;
    return { type: 'ok' };
  }

  /** The windows a strip shows: key, label, used_pct, resets_at (never more). */
  const stripWindows = (ws) =>
    (Array.isArray(ws) ? ws : []).slice(0, 8).filter((w) => w && typeof w.key === 'string').map((w) => ({
      key: w.key,
      label: String(w.label || [w.group, w.span].filter(Boolean).join(' ') || w.key).slice(0, 60),
      used_pct: Number.isFinite(w.used_pct) ? w.used_pct : null,
      resets_at: typeof w.resets_at === 'string' && w.resets_at ? w.resets_at : null,
    }));

  /** Grok tab: grok.com's own limits, read in the tab, handed to wy (which shows them as "grok.com limits"). */
  async function readGrok(id, tab, wc, ctx) {
    const ts = iso(ctx.start);
    let raw;
    try {
      raw = await readGrokTab(wc, { timeoutMs: deps.readerTimeoutMs });
    } catch (err) {
      if (ctx.cancelled()) return { type: 'dropped' };
      log.warn?.(`usage: ${id}: grok read failed:`, err?.message ?? err);
      return { type: 'retry', message: String(err?.message ?? err) };
    }
    if (ctx.cancelled()) return { type: 'dropped' };
    const res = checkGrokResult(raw, ctx.start);
    if (res.kind === 'stop') {
      await patchTab(id, (t) => {
        t.stopped = { status: res.status, at: iso(clock.now()) };
      });
      emitTabs();
      return { type: 'stop', message: res.message };
    }
    if (res.kind === 'retry') {
      log.warn?.(`usage: ${id}: bad grok read (${res.message}); backing off`);
      return { type: 'retry', message: res.message };
    }
    const f = factsOf(id);
    f.lastRead = ts;
    f.windows = stripWindows(res.reading.windows);
    f.windowsSource = 'local';
    f.note = res.reading.note;
    if (tabRec(id)?.send_to_hub !== false && wy.webReading) {
      try {
        const r = await wy.webReading(tab.account_key || 'default', res.reading);
        if (!r?.ok) log.warn?.(`usage: ${id}: wy providers web-reading failed (${r?.error ?? 'no reply'})`);
      } catch (err) {
        log.warn?.(`usage: ${id}: wy providers web-reading failed:`, err?.message ?? err);
      }
    }
    return { type: 'ok' };
  }

  /** Antigravity panel: the quota wy reads for the account (wy providers --json), no web page involved. */
  async function readAgy(id, tab, ctx) {
    let res;
    try {
      res = await wy.providers?.();
    } catch (err) {
      if (ctx.cancelled()) return { type: 'dropped' };
      return { type: 'retry', message: String(err?.message ?? err) };
    }
    if (ctx.cancelled()) return { type: 'dropped' };
    if (!res?.ok) return { type: 'retry', message: String(res?.error ?? 'wy providers failed') };
    const accounts = (res.accounts ?? []).filter((p) => p?.id === 'agy').flatMap((p) => p.accounts ?? []);
    const acct = accounts.find((a) => a.key === tab.account_key) ?? accounts[0] ?? null;
    const f = factsOf(id);
    f.lastRead = iso(ctx.start);
    f.windows = stripWindows(acct?.reading?.windows);
    f.windowsSource = 'local';
    f.note = acct ? (acct.reading?.known ? (acct.reading?.note ?? null) : (acct.reading?.note ?? 'Antigravity quota is not known yet')) : 'no Antigravity account found by wy';
    return { type: 'ok' };
  }

  const track = (p) => {
    pending.add(p);
    p.finally(() => pending.delete(p));
  };

  /** The seats of a tab to write error records for: the last read's, else the stored one. */
  function knownSeats(id, tab) {
    const f = factsOf(id);
    if (f.seats.length) return f.seats;
    return tab?.seat?.account && tab?.seat?.org ? [{ account: tab.seat.account, org: tab.seat.org }] : [];
  }

  const scheduler = createScheduler({
    clock,
    cadence,
    backoff,
    random: deps.random,
    read: readOnce,
    onChange: emitUsage,
    log,
  });

  // ---- tab facts and triggers

  /** Keep the scheduler in line with the stored tab: armed when reading is on and not stopped. */
  function sync(id) {
    const tab = tabRec(id);
    if (!tab) return;
    if (tab.reading === READING_ON && !tab.stopped) scheduler.ensureArmed(id);
    else scheduler.cancel(id);
  }

  function attach(id) {
    const wc = tabs.view(id)?.webContents;
    if (!wc || attached.has(wc)) return;
    attached.add(wc);
    wc.on('did-finish-load', () => {
      if (readableUrl(tabRec(id), wc.getURL())) void scheduler.trigger(id, KIND.OPEN);
    });
    wc.on('did-navigate-in-page', (_e, url) => {
      if (readableUrl(tabRec(id), url ?? wc.getURL())) void scheduler.trigger(id, KIND.NAV);
    });
  }

  function syncTabs() {
    const list = store.get().tabs ?? [];
    const ids = new Set(list.map((t) => t.id));
    for (const id of scheduler.ids()) {
      if (!ids.has(id)) {
        scheduler.untrack(id);
        facts.delete(id);
      }
    }
    list.forEach((t, i) => {
      scheduler.track(t.id, i);
      attach(t.id);
      sync(t.id);
    });
    for (const t of list) emitUsage(t.id);
  }

  // ---- handlers

  async function setReading(id, on) {
    if (!tabRec(id)) return;
    await patchTab(id, (t) => {
      t.reading = on ? READING_ON : READING_OFF;
    });
    if (on) {
      sync(id);
      void scheduler.trigger(id, KIND.MANUAL);
    } else {
      scheduler.cancel(id); // timers cleared; a read in flight is dropped before the outbox
    }
    emitTabs();
    emitUsage(id);
  }

  async function acceptWarning(id, version) {
    if (!tabRec(id)) return;
    await patchTab(id, (t) => {
      t.warning_accepted = version;
      t.reading = READING_ON;
    });
    sync(id);
    emitTabs();
    emitUsage(id);
    void scheduler.trigger(id, KIND.NOW);
  }

  async function resume(id) {
    if (!tabRec(id)) return;
    await patchTab(id, (t) => {
      t.stopped = null;
    });
    sync(id);
    emitTabs();
    emitUsage(id);
    void scheduler.trigger(id, KIND.NOW);
  }

  async function refresh(id) {
    const ids = id ? [id] : (store.get().tabs ?? []).map((t) => t.id);
    await Promise.all(ids.map((i) => scheduler.trigger(i, KIND.MANUAL)));
  }

  async function pauseAll() {
    const ids = (store.get().tabs ?? []).map((t) => t.id);
    await store.update((draft) => {
      for (const t of draft.tabs ?? []) t.reading = READING_OFF;
    });
    for (const id of ids) scheduler.cancel(id);
    emitTabs();
    for (const id of ids) emitUsage(id);
  }

  let offTabs = null;

  return {
    start() {
      if (started) return;
      started = true;
      ipc.register('usage:accept-warning', ({ id, version }) => acceptWarning(id, version));
      ipc.register('usage:set-reading', ({ id, on }) => setReading(id, on));
      ipc.register('usage:set-send', async ({ id, on }) => {
        await patchTab(id, (t) => {
          t.send_to_hub = on;
        });
        emitTabs();
      });
      ipc.register('usage:resume', ({ id }) => resume(id));
      ipc.register('usage:refresh', (args) => refresh(args?.id));
      offTabs = bus.on('tabs', syncTabs);
      void getMachine();
      syncTabs();
      // A tab that loaded before we started.
      for (const t of store.get().tabs ?? []) if (kindOf(t) === 'agy' || readableUrl(t, liveUrl(t.id))) void scheduler.trigger(t.id, KIND.OPEN);
    },
    refresh,
    pauseAll,
    async stop() {
      scheduler.stopAll(); // final: tab events and handlers can no longer start a read
      offTabs?.();
      offTabs = null;
      if (pending.size) {
        let h;
        const limit = new Promise((r) => {
          h = setTimeout(r, 5000);
          h.unref?.();
        });
        await Promise.race([Promise.allSettled([...pending]), limit]);
        clearTimeout(h);
      }
    },
    /** Test seam. */
    _scheduler: scheduler,
  };
}
