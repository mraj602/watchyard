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
return { seatReading, anyBar, estimateOf, estimateWords };
})()`, { Date, Number, Math, Set, Object });
const plain = (v) => (v == null ? v : JSON.parse(JSON.stringify(v)));
const { seatReading, estimateWords } = raw;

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

test('a grok seat with only estimate windows shows the spend, never a percentage', () => {
  const s = { id: 'grok-1', provider: 'grok', windows: [{ key: 'grok.local.5h', estimate: true, spend_usd: 2.456 }, { key: 'grok.local.7d', estimate: true, spend_usd: 9 }] };
  const r = plain(seatReading(s, NOW));
  assert.deepEqual(r, { kind: 'estimate', key: 'grok.local.5h', label: 'Local spend 5h (est.)', amount: '$2.46' });
  assert.equal(estimateWords(s), 'Local spend 5h (est.): $2.46');
});

test('a provider seat with no reading, or an estimate with no spend, is null', () => {
  assert.equal(seatReading({ id: 'agy-1', provider: 'agy', windows: [] }, NOW), null);
  assert.equal(seatReading({ id: 'g', provider: 'grok', windows: [{ key: 'grok.local.5h', estimate: true }] }, NOW), null);
  assert.equal(seatReading({ id: 'a', provider: 'agy', reading_note: 'signed out' }, NOW), null);
});

test('an idle provider window reads 0 and not started', () => {
  const s = { id: 'agy-1', provider: 'agy', windows: [{ key: 'agy.gemini.5h', used_pct: 0, state: 'idle' }] };
  const r = plain(seatReading(s, NOW));
  assert.equal(r.used, 0);
  assert.equal(r.phase, 'idle');
  assert.equal(r.resets_at, null);
});
