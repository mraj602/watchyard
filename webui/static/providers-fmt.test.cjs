// node --test webui/static/*.test.cjs
// Provider tabs, open links, window labels and fit rows.

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const src = fs.readFileSync(path.join(__dirname, 'components/providers-fmt.js'), 'utf8');
if (/^import /m.test(src)) throw new Error('providers-fmt.js must stay pure');
const names = [...src.matchAll(/^export (?:function|const) ([A-Za-z0-9_]+)/gm)].map((m) => m[1]);
const raw = vm.runInNewContext(`(function () {\n${src.replace(/^export /gm, '')}\nreturn { ${names.join(', ')} };\n})()`, { Date, Number, Math, Set });
const plain = (v) => (v == null ? v : JSON.parse(JSON.stringify(v)));
const {
  PROVIDERS, providerOf, providerName, providerTabs, seatsOf, tabFromHash, tabHash,
  openLink, sessionProviderOf, sessionOpenLink, providerWindowLabel, fitRows, fitKinds,
  PROVIDER_MODES, hasModes, providerShort, estimateLabel,
} = raw;

const seat = (id, provider, extra) => ({ id, provider, ...extra });

test('exports are the provider helpers', () => {
  assert.deepEqual(names, [
    'PROVIDERS', 'PROVIDER_MODES', 'hasModes', 'providerShort', 'providerOf', 'providerName', 'providerTabs', 'seatsOf',
    'tabFromHash', 'tabHash', 'openLink', 'sessionProviderOf', 'sessionOpenLink', 'providerWindowLabel', 'estimateLabel',
    'fitRows', 'fitKinds',
  ]);
});

test('providerOf uses a non-empty provider string, else claude', () => {
  assert.deepEqual(plain(PROVIDERS), [
    { id: 'claude', name: 'Claude' },
    { id: 'grok', name: 'Grok' },
    { id: 'agy', name: 'Antigravity' },
  ]);
  assert.equal(providerOf({ provider: 'grok' }), 'grok');
  assert.equal(providerOf({ provider: 'agy' }), 'agy');
  assert.equal(providerOf({ provider: '' }), 'claude');
  assert.equal(providerOf({}), 'claude');
  assert.equal(providerOf({ provider: null }), 'claude');
  assert.equal(providerOf(null), 'claude');
  assert.equal(providerName('claude'), 'Claude');
  assert.equal(providerName('grok'), 'Grok');
  assert.equal(providerName('agy'), 'Antigravity');
  assert.equal(providerName('zeta'), 'zeta');
});

test('tabs skip hidden seats, keep claude, and sort unknown ids after the known ones', () => {
  assert.deepEqual(plain(providerTabs([])), [{ id: 'claude', name: 'Claude', count: 0 }]);
  assert.deepEqual(plain(providerTabs(null)), [{ id: 'claude', name: 'Claude', count: 0 }]);
  const seats = [
    seat('c', 'claude'),
    seat('ch', 'claude', { hidden: true }),
    seat('g', 'grok', { hidden: false }),
    seat('gh', 'grok', { hidden: true }),
    seat('a', 'agy'),
    seat('z', 'zeta'),
    seat('m', 'mid'),
    seat('aa', 'aaa'),
    { id: 'blank' },
  ];
  assert.deepEqual(plain(providerTabs(seats)), [
    { id: 'claude', name: 'Claude', count: 2 },
    { id: 'grok', name: 'Grok', count: 1 },
    { id: 'agy', name: 'Antigravity', count: 1 },
    { id: 'aaa', name: 'aaa', count: 1 },
    { id: 'mid', name: 'mid', count: 1 },
    { id: 'zeta', name: 'zeta', count: 1 },
  ]);
  assert.deepEqual(plain(providerTabs([seat('gh', 'grok', { hidden: true }), { hidden: true }])), [
    { id: 'claude', name: 'Claude', count: 0 },
  ]);
});

test('seatsOf keeps provider matches in the original order, hidden included', () => {
  const seats = [
    seat('c', 'claude'),
    seat('g', 'grok'),
    seat('ch', 'claude', { hidden: true }),
    { id: 'blank' },
    seat('e', '', {}),
    seat('a', 'agy'),
  ];
  assert.deepEqual(seatsOf(seats, 'claude').map((s) => s.id), ['c', 'ch', 'blank', 'e']);
  assert.deepEqual(seatsOf(seats, 'grok').map((s) => s.id), ['g']);
  assert.deepEqual(seatsOf(seats, 'agy').map((s) => s.id), ['a']);
  assert.deepEqual(plain(seatsOf(seats, 'zeta')), []);
  assert.deepEqual(plain(seatsOf(null, 'claude')), []);
});

test('tabFromHash reads #accounts/<id> and ignores a query; tabHash writes it back', () => {
  const tabs = providerTabs([seat('g', 'grok'), seat('a', 'agy'), seat('z', 'zeta')]);
  assert.equal(tabFromHash('', tabs), 'claude');
  assert.equal(tabFromHash('#accounts', tabs), 'claude');
  assert.equal(tabFromHash('#accounts/', tabs), 'claude');
  assert.equal(tabFromHash('#accounts?x=1', tabs), 'claude');
  assert.equal(tabFromHash('#accounts/?x=1', tabs), 'claude');
  assert.equal(tabFromHash('#accounts/nope', tabs), 'claude');
  assert.equal(tabFromHash('#accounts/nope?x=1', tabs), 'claude');
  assert.equal(tabFromHash('#accounts/grok?x=1', tabs), 'grok');
  assert.equal(tabFromHash('#accounts/zeta?x=1&y=2', tabs), 'zeta');
  assert.equal(tabFromHash(null, tabs), 'claude');
  assert.equal(tabHash('claude'), '#accounts');
  assert.equal(tabHash('grok'), '#accounts/grok');
  assert.equal(tabHash('agy'), '#accounts/agy');
  for (const id of ['claude', 'grok', 'agy', 'zeta']) {
    assert.equal(tabFromHash(tabHash(id), tabs), id);
  }
});

test('openLink keeps an https open_url and drops http and javascript', () => {
  assert.equal(openLink({ provider: 'grok', open_url: 'https://example.com/a' }), 'https://example.com/a');
  assert.equal(openLink({ provider: 'claude', open_url: 'https://claude.ai' }), 'https://claude.ai');
  assert.equal(openLink({ provider: 'grok', open_url: 'http://grok.com/x' }), 'https://grok.com');
  assert.equal(openLink({ provider: 'grok', open_url: 'javascript:alert(1)' }), 'https://grok.com');
  assert.equal(openLink({ provider: 'agy', open_url: 'http://antigravity.google.com' }), 'https://antigravity.google.com');
  assert.equal(openLink({ provider: 'agy', open_url: 'javascript:alert(1)' }), 'https://antigravity.google.com');
  assert.equal(openLink({ provider: 'grok' }), 'https://grok.com');
  assert.equal(openLink({ provider: 'agy', open_url: '' }), 'https://antigravity.google.com');
  assert.equal(openLink({ provider: 'claude' }), 'https://claude.ai');
  assert.equal(openLink({ provider: 'claude', open_url: 'http://claude.ai' }), 'https://claude.ai');
  assert.equal(openLink({ provider: 'claude', open_url: 'javascript:alert(1)' }), 'https://claude.ai');
  assert.equal(openLink({ provider: 'zeta' }), null);
  assert.equal(openLink({ provider: 'zeta', open_url: 'http://example.com' }), null);
  assert.equal(openLink({}), 'https://claude.ai');
});

test('sessionOpenLink is https for claude and agy, and null for grok', () => {
  assert.equal(sessionOpenLink({ remote_url: 'https://claude.ai/s/1' }, 'claude'), 'https://claude.ai/s/1');
  assert.equal(sessionOpenLink({ remote_url: 'https://antigravity.google.com/r/i' }, 'agy'), 'https://antigravity.google.com/r/i');
  assert.equal(sessionOpenLink({ remote_url: 'https://grok.com/s/1' }, 'grok'), null);
  assert.equal(sessionOpenLink({ remote_url: 'http://claude.ai/s/1' }, 'claude'), null);
  assert.equal(sessionOpenLink({ remote_url: 'javascript:alert(1)' }, 'agy'), null);
  assert.equal(sessionOpenLink({ remote_url: 'https://example.com' }, 'zeta'), null);
  assert.equal(sessionOpenLink({}, 'claude'), null);
  assert.equal(sessionOpenLink(null, 'agy'), null);
  assert.equal(sessionOpenLink(null, 'grok'), null);
});

test('providerWindowLabel uses the listed keys, then group and span, then the key', () => {
  assert.equal(providerWindowLabel({ key: 'agy.gemini.5h' }), 'Gemini 5h');
  assert.equal(providerWindowLabel({ key: 'agy.gemini.weekly', group: 'Gemini Models', span: 'weekly' }), 'Gemini weekly');
  assert.equal(providerWindowLabel({ key: 'agy.3p.5h' }), 'Claude/GPT 5h');
  assert.equal(providerWindowLabel({ key: 'agy.3p.weekly' }), 'Claude/GPT weekly');
  assert.equal(providerWindowLabel({ key: 'grok.local.5h' }), 'Local spend 5h');
  assert.equal(providerWindowLabel({ key: 'grok.local.7d' }), 'Local spend 7d');
  assert.equal(providerWindowLabel({ key: 'grok.local.5h', estimate: true }), 'Local spend 5h (est.)');
  assert.equal(providerWindowLabel({ key: 'grok.local.5h', estimate: false }), 'Local spend 5h');
  assert.equal(providerWindowLabel({ key: 'custom.key', group: 'Quota', span: '5h' }), 'Quota 5h');
  assert.equal(providerWindowLabel({ key: 'custom.key', span: 'weekly' }), 'weekly');
  assert.equal(providerWindowLabel({ key: 'custom.key', group: 'Quota' }), 'custom.key');
  assert.equal(providerWindowLabel({ key: 'custom.key' }), 'custom.key');
  assert.equal(providerWindowLabel({ key: 'custom.key', group: 'Quota', span: '5h', estimate: true }), 'Quota 5h (est.)');
});

test('fitRows blanks a null pass_rate, formats cost and minutes, and greys that row', () => {
  const doc = {
    window: '30d',
    min_samples: 5,
    groups: [
      { provider: 'grok', model: 'g', task_kind: 'db', jobs: 4, n: 2, pass: 0, fail: 0, partial: 0, pass_rate: null, median_cost_usd: null, median_duration_s: null, lane_n: 2, bench_n: 0 },
      { provider: 'claude', model: 'c', task_kind: 'db', jobs: 8, n: 8, pass: 7, fail: 1, partial: 0, pass_rate: 0.875, median_cost_usd: 1.5, median_duration_s: 90, lane_n: 8, bench_n: 0 },
      { provider: 'agy', model: 'a', task_kind: 'db', jobs: 6, n: 6, pass: 0, fail: 6, partial: 0, pass_rate: 0, median_cost_usd: 0, median_duration_s: 0, lane_n: 0, bench_n: 6 },
    ],
  };
  assert.deepEqual(plain(fitRows(doc)), [
    { provider: 'claude', model: 'c', task_kind: 'db', n: 8, rate: '88%', cost: '$1.50', minutes: '2m', greyed: false },
    { provider: 'grok', model: 'g', task_kind: 'db', n: 2, rate: '', cost: '', minutes: '', greyed: true },
    { provider: 'agy', model: 'a', task_kind: 'db', n: 6, rate: '0%', cost: '$0.00', minutes: '0m', greyed: false },
  ]);
});

test('fitRows filters by kind, sorts, and returns [] for a missing document', () => {
  const doc = {
    window: '30d',
    min_samples: 5,
    groups: [
      { provider: 'zeta', model: 'z', task_kind: 'search', n: 6, pass_rate: 1, median_cost_usd: 2, median_duration_s: 60 },
      { provider: 'agy', model: 'm2', task_kind: 'db', n: 6, pass_rate: 1, median_cost_usd: 1, median_duration_s: 60 },
      { provider: 'alpha', model: 'a', task_kind: 'db', n: 6, pass_rate: 0.5, median_cost_usd: 1.25, median_duration_s: 120 },
      { provider: 'claude', model: 'sonnet', task_kind: 'db', n: 6, pass_rate: 0.5, median_cost_usd: 4, median_duration_s: 180 },
      { provider: 'agy', model: 'm1', task_kind: 'db', n: 6, pass_rate: 1, median_cost_usd: 1, median_duration_s: 60 },
      { provider: 'claude', model: 'opus', task_kind: 'admin', n: 6, pass_rate: 1, median_cost_usd: 1.5, median_duration_s: 90 },
      { provider: 'grok', model: 'g', task_kind: 'db', n: 6, pass_rate: 0.25, median_cost_usd: 0.5, median_duration_s: 30 },
      { provider: 'claude', model: 'opus', task_kind: 'db', n: 6, pass_rate: 0, median_cost_usd: 0, median_duration_s: 0 },
      { provider: 'claude', model: 'again', task_kind: 'search', n: 6, pass_rate: 1, median_cost_usd: 2, median_duration_s: 60 },
    ],
  };
  const sig = (rows) => rows.map((r) => [r.task_kind, r.provider, r.model]);
  assert.deepEqual(plain(sig(fitRows(doc))), [
    ['admin', 'claude', 'opus'],
    ['db', 'claude', 'opus'],
    ['db', 'claude', 'sonnet'],
    ['db', 'grok', 'g'],
    ['db', 'agy', 'm1'],
    ['db', 'agy', 'm2'],
    ['db', 'alpha', 'a'],
    ['search', 'claude', 'again'],
    ['search', 'zeta', 'z'],
  ]);
  assert.deepEqual(plain(sig(fitRows(doc, 'db'))), [
    ['db', 'claude', 'opus'],
    ['db', 'claude', 'sonnet'],
    ['db', 'grok', 'g'],
    ['db', 'agy', 'm1'],
    ['db', 'agy', 'm2'],
    ['db', 'alpha', 'a'],
  ]);
  assert.deepEqual(plain(fitRows(doc, 'nope')), []);
  assert.deepEqual(plain(sig(fitRows(doc, ''))), plain(sig(fitRows(doc))));
  assert.equal(fitRows(doc, 'db')[2].cost, '$0.50');
  assert.equal(fitRows(doc, 'admin')[0].rate, '100%');
  assert.deepEqual(plain(fitKinds(doc)), ['admin', 'db', 'search']);
  assert.deepEqual(plain(fitRows(null)), []);
  assert.deepEqual(plain(fitRows(undefined)), []);
  assert.deepEqual(plain(fitRows({})), []);
  assert.deepEqual(plain(fitRows({ groups: null })), []);
  assert.deepEqual(plain(fitRows({ groups: [] })), []);
  assert.deepEqual(plain(fitRows({ window: '30d', min_samples: 5 })), []);
  assert.deepEqual(plain(fitKinds(null)), []);
  assert.deepEqual(plain(fitKinds(undefined)), []);
  assert.deepEqual(plain(fitKinds({})), []);
  assert.deepEqual(plain(fitKinds({ groups: [] })), []);
});

test('sessionProviderOf: own provider, else the seat\'s, else claude', () => {
  const idx = new Map([['s1', { seat: { provider: 'grok' } }]]);
  assert.equal(sessionProviderOf({ provider: 'agy' }, idx), 'agy');
  assert.equal(sessionProviderOf({ seat: 's1' }, idx), 'grok');
  assert.equal(sessionProviderOf({ seat: 'zz' }, idx), 'claude');
  assert.equal(sessionProviderOf(null, idx), 'claude');
});

test('Claude seats get a plain claude.ai link; agy falls back to its site when open_url is missing or not https', () => {
  assert.equal(openLink(seat('claude-1', 'claude')), 'https://claude.ai');
  assert.equal(openLink(seat('agy-1', 'agy', { open_url: null })), 'https://antigravity.google.com');
  assert.equal(openLink(seat('agy-1', 'agy', { open_url: 'https://antigravity.google.com/r/inst' })), 'https://antigravity.google.com/r/inst');
});

test('hasModes is the one switch for the picker-mode section: claude only until PROVIDER_MODES is on', () => {
  assert.equal(PROVIDER_MODES, false);
  assert.equal(hasModes(seat('claude-1', 'claude')), true);
  assert.equal(hasModes({ id: 'old' }), true);
  assert.equal(hasModes(seat('grok-1', 'grok')), false);
  assert.equal(hasModes(seat('agy-1', 'agy')), false);
});

test('providerShort keeps the sidebar badge short; estimateLabel names the estimate', () => {
  assert.equal(providerShort('agy'), 'agy');
  assert.equal(providerShort('grok'), 'Grok');
  assert.equal(providerShort('zeta'), 'zeta');
  assert.equal(estimateLabel({ key: 'grok.local.5h', estimate: true }), 'Watchyard estimate · 5h');
  assert.equal(estimateLabel({ key: 'grok.local.7d', estimate: true }), 'Watchyard estimate · 7d');
  assert.equal(estimateLabel({ key: 'x', estimate: true, span: '30d' }), 'Watchyard estimate · 30d');
  assert.equal(estimateLabel({ key: 'x', estimate: true }), 'Watchyard estimate');
});
