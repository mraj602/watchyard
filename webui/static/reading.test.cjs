// node --test webui/static/*.test.cjs
// seatReading: one figure per account, any provider (Now rings, sidebar, Accounts row).

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

// reading.js imports accounts-fmt (pure), providers-fmt (pure) and windows.js (needs the DOM).
// Run the three pure sources in one scope; windowLabel is windows.js's provider branch.
const read = (f) => fs.readFileSync(path.join(__dirname, f), 'utf8').replace(/^export /gm, '');
const reading = fs.readFileSync(path.join(__dirname, 'components/reading.js'), 'utf8').replace(/^import .*$/gm, '').replace(/^export /gm, '');
const raw = vm.runInNewContext(`(function () {
${read('components/accounts-fmt.js')}
${read('components/providers-fmt.js')}
const windowLabel = providerWindowLabel;
${reading}
return { seatReading, anyBar, LIMIT_UNKNOWN, LIMIT_UNKNOWN_SHORT };
})()`, { Date, Number, Math, Set, Object });
const plain = (v) => (v == null ? v : JSON.parse(JSON.stringify(v)));
const { seatReading, LIMIT_UNKNOWN, LIMIT_UNKNOWN_SHORT } = raw;
const SENTENCE = 'limit information not available; try running it to see';

const NOW = Date.parse('2026-10-17T12:00:00Z');
const at = (h) => new Date(NOW + h * 36e5).toISOString();
const win = (key, used, resetsInH, extra) => ({ key, used_pct: used, resets_at: resetsInH == null ? null : at(resetsInH), ...extra });

test('a Claude seat reads its 5-hour window', () => {
  const s = { id: 'claude-1', windows: [win('five_hour', 31, 2), win('seven_day', 80, 70)] };
  assert.deepEqual(plain(seatReading(s, NOW)), { kind: 'pct', used: 31, phase: 'current', resets_at: at(2), label: '5-hour' });
});

test('a Claude seat without a 5-hour reading has none; a passed reset reads 0', () => {
  assert.equal(seatReading({ id: 'c', windows: [win('seven_day', 80, 70)] }, NOW), null);
  assert.equal(seatReading({ id: 'c', windows: [] }, NOW), null);
  const r = seatReading({ id: 'c', windows: [win('five_hour', 50, -1)] }, NOW);
  assert.equal(r.used, 0);
  assert.equal(r.phase, 'reset');
});

test('an agy seat shows its most used window like the Accounts page', () => {
  const s = { id: 'agy-1', provider: 'agy', windows: [win('agy.gemini.5h', 4, 3), win('agy.gemini.weekly', 26, 90), win('agy.3p.weekly', 10, 90)] };
  const r = plain(seatReading(s, NOW));
  assert.equal(r.kind, 'pct');
  assert.equal(r.used, 26);
  assert.equal(r.label, 'Gemini weekly');
  assert.equal(r.resets_at, at(90));
});

test('a grok seat with only estimate windows reads unknown, never a spend or a percentage', () => {
  const s = { id: 'grok-1', provider: 'grok', windows: [{ key: 'grok.local.5h', estimate: true, spend_usd: 2.456 }, { key: 'grok.local.7d', estimate: true, spend_usd: 9 }] };
  const r = plain(seatReading(s, NOW));
  assert.deepEqual(r, { kind: 'unknown', label: SENTENCE });
  assert.equal(LIMIT_UNKNOWN, SENTENCE);
  assert.equal(LIMIT_UNKNOWN_SHORT, 'limit info not available');
  assert.ok(!JSON.stringify(r).includes('$'));
});

test('an estimate window never counts as a reading, even with a percentage', () => {
  const s = { id: 'grok-1', provider: 'grok', windows: [{ key: 'grok.local.5h', estimate: true, used_pct: 40, spend_usd: 1 }] };
  assert.equal(seatReading(s, NOW).kind, 'unknown');
});

test('a grok.com window with used_pct reads as a percentage beside estimates', () => {
  const s = { id: 'grok-1', provider: 'grok', windows: [{ key: 'grok.local.5h', estimate: true, spend_usd: 2.4 }, win('grok.web.weekly', 12, 50)] };
  const r = plain(seatReading(s, NOW));
  assert.equal(r.kind, 'pct');
  assert.equal(r.used, 12);
});

test('a provider seat with no window or no reading is unknown; Claude with none is null', () => {
  for (const s of [{ id: 'agy-1', provider: 'agy', windows: [] }, { id: 'g', provider: 'grok', windows: [{ key: 'grok.local.5h', estimate: true }] }, { id: 'a', provider: 'agy', reading_note: 'signed out' }]) {
    assert.deepEqual(plain(seatReading(s, NOW)), { kind: 'unknown', label: SENTENCE });
  }
  assert.equal(seatReading({ id: 'c', windows: [] }, NOW), null);
});

test('an idle provider window reads 0 and not started', () => {
  const s = { id: 'agy-1', provider: 'agy', windows: [{ key: 'agy.gemini.5h', used_pct: 0, state: 'idle' }] };
  const r = plain(seatReading(s, NOW));
  assert.equal(r.used, 0);
  assert.equal(r.phase, 'idle');
  assert.equal(r.resets_at, null);
});
