import type { FitDoc, FitRow, ProviderSeat } from './providers';
import {
  PROVIDERS,
  providerOf,
  providerName,
  providerTabs,
  seatsOf,
  openLink,
  sessionOpenLink,
  providerWindowLabel,
  fitRows,
  fitKinds,
} from './providers';

type TestSeat = ProviderSeat & { id?: string };

const seat = (id: string, provider?: string, extra?: Partial<TestSeat>): TestSeat => ({
  id,
  provider,
  ...extra,
});

describe('providerOf and providerName', () => {
  it('uses a non-empty provider string, else claude', () => {
    expect(PROVIDERS).toEqual([
      { id: 'claude', name: 'Claude' },
      { id: 'grok', name: 'Grok' },
      { id: 'agy', name: 'Antigravity' },
      { id: 'codex', name: 'Codex' },
    ]);
    expect(providerOf({ provider: 'grok' })).toBe('grok');
    expect(providerOf({ provider: 'agy' })).toBe('agy');
    expect(providerOf({ provider: '' })).toBe('claude');
    expect(providerOf({})).toBe('claude');
    expect(providerOf({ provider: null })).toBe('claude');
    expect(providerOf(null)).toBe('claude');
    expect(providerName('claude')).toBe('Claude');
    expect(providerName('grok')).toBe('Grok');
    expect(providerName('agy')).toBe('Antigravity');
    expect(providerName('zeta')).toBe('zeta');
  });
});

describe('providerTabs', () => {
  it('skips hidden seats, keeps claude, and sorts unknown ids after the known ones', () => {
    expect(providerTabs([])).toEqual([{ id: 'claude', name: 'Claude', count: 0 }]);
    expect(providerTabs(null)).toEqual([{ id: 'claude', name: 'Claude', count: 0 }]);
    const seats: TestSeat[] = [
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
    expect(providerTabs(seats)).toEqual([
      { id: 'claude', name: 'Claude', count: 2 },
      { id: 'grok', name: 'Grok', count: 1 },
      { id: 'agy', name: 'Antigravity', count: 1 },
      { id: 'aaa', name: 'aaa', count: 1 },
      { id: 'mid', name: 'mid', count: 1 },
      { id: 'zeta', name: 'zeta', count: 1 },
    ]);
    expect(providerTabs([seat('gh', 'grok', { hidden: true }), { hidden: true }])).toEqual([
      { id: 'claude', name: 'Claude', count: 0 },
    ]);
  });
});

describe('seatsOf', () => {
  it('keeps provider matches in the original order, hidden included', () => {
    const seats: TestSeat[] = [
      seat('c', 'claude'),
      seat('g', 'grok'),
      seat('ch', 'claude', { hidden: true }),
      { id: 'blank' },
      seat('e', '', {}),
      seat('a', 'agy'),
    ];
    expect(seatsOf(seats, 'claude').map((s) => s.id)).toEqual(['c', 'ch', 'blank', 'e']);
    expect(seatsOf(seats, 'grok').map((s) => s.id)).toEqual(['g']);
    expect(seatsOf(seats, 'agy').map((s) => s.id)).toEqual(['a']);
    expect(seatsOf(seats, 'zeta')).toEqual([]);
    expect(seatsOf(null, 'claude')).toEqual([]);
  });
});

describe('openLink', () => {
  it('keeps an https open_url and drops http and javascript', () => {
    expect(openLink({ provider: 'grok', open_url: 'https://example.com/a' })).toBe('https://example.com/a');
    expect(openLink({ provider: 'claude', open_url: 'https://claude.ai' })).toBe('https://claude.ai');
    expect(openLink({ provider: 'grok', open_url: 'http://grok.com/x' })).toBe('https://grok.com');
    expect(openLink({ provider: 'grok', open_url: 'javascript:alert(1)' })).toBe('https://grok.com');
    expect(openLink({ provider: 'agy', open_url: 'http://antigravity.google.com' })).toBe('https://antigravity.google.com');
    expect(openLink({ provider: 'agy', open_url: 'javascript:alert(1)' })).toBe('https://antigravity.google.com');
    expect(openLink({ provider: 'grok' })).toBe('https://grok.com');
    expect(openLink({ provider: 'agy', open_url: '' })).toBe('https://antigravity.google.com');
    expect(openLink({ provider: 'claude' })).toBeNull();
    expect(openLink({ provider: 'claude', open_url: 'http://claude.ai' })).toBeNull();
    expect(openLink({ provider: 'claude', open_url: 'javascript:alert(1)' })).toBeNull();
    expect(openLink({ provider: 'zeta' })).toBeNull();
    expect(openLink({ provider: 'zeta', open_url: 'http://example.com' })).toBeNull();
    expect(openLink({})).toBeNull();
  });
});

describe('codex', () => {
  it('is a known provider with its own name, link and window labels, and no session link', () => {
    expect(providerName('codex')).toBe('Codex');
    expect(openLink({ provider: 'codex' })).toBe('https://chatgpt.com/codex');
    expect(sessionOpenLink({ remote_url: 'https://chatgpt.com/x' }, 'codex')).toBeNull();
    expect(providerWindowLabel({ key: 'codex.weekly' } as never)).toBe('Codex weekly');
  });
});

describe('sessionOpenLink', () => {
  it('is https for claude and agy, and null for grok', () => {
    expect(sessionOpenLink({ remote_url: 'https://claude.ai/s/1' }, 'claude')).toBe('https://claude.ai/s/1');
    expect(sessionOpenLink({ remote_url: 'https://antigravity.google.com/r/i' }, 'agy')).toBe('https://antigravity.google.com/r/i');
    expect(sessionOpenLink({ remote_url: 'https://grok.com/s/1' }, 'grok')).toBeNull();
    expect(sessionOpenLink({ remote_url: 'http://claude.ai/s/1' }, 'claude')).toBeNull();
    expect(sessionOpenLink({ remote_url: 'javascript:alert(1)' }, 'agy')).toBeNull();
    expect(sessionOpenLink({ remote_url: 'https://example.com' }, 'zeta')).toBeNull();
    expect(sessionOpenLink({}, 'claude')).toBeNull();
    expect(sessionOpenLink(null, 'agy')).toBeNull();
    expect(sessionOpenLink(null, 'grok')).toBeNull();
  });
});

describe('providerWindowLabel', () => {
  it('uses the listed keys, then group and span, then the key', () => {
    expect(providerWindowLabel({ key: 'agy.gemini.5h' })).toBe('Gemini 5h');
    expect(providerWindowLabel({ key: 'agy.gemini.weekly', group: 'Gemini Models', span: 'weekly' })).toBe('Gemini weekly');
    expect(providerWindowLabel({ key: 'agy.3p.5h' })).toBe('Claude/GPT 5h');
    expect(providerWindowLabel({ key: 'agy.3p.weekly' })).toBe('Claude/GPT weekly');
    expect(providerWindowLabel({ key: 'grok.local.5h' })).toBe('Local spend 5h');
    expect(providerWindowLabel({ key: 'grok.local.7d' })).toBe('Local spend 7d');
    expect(providerWindowLabel({ key: 'grok.local.5h', estimate: true })).toBe('Local spend 5h (est.)');
    expect(providerWindowLabel({ key: 'grok.local.5h', estimate: false })).toBe('Local spend 5h');
    expect(providerWindowLabel({ key: 'custom.key', group: 'Quota', span: '5h' })).toBe('Quota 5h');
    expect(providerWindowLabel({ key: 'custom.key', span: 'weekly' })).toBe('weekly');
    expect(providerWindowLabel({ key: 'custom.key', group: 'Quota' })).toBe('custom.key');
    expect(providerWindowLabel({ key: 'custom.key' })).toBe('custom.key');
    expect(providerWindowLabel({ key: 'custom.key', group: 'Quota', span: '5h', estimate: true })).toBe('Quota 5h (est.)');
  });
});

describe('fitRows and fitKinds', () => {
  it('blanks a null pass_rate, formats cost and minutes, and greys that row', () => {
    const doc: FitDoc = {
      window: '30d',
      min_samples: 5,
      groups: [
        { provider: 'grok', model: 'g', task_kind: 'db', jobs: 4, n: 2, pass: 0, fail: 0, partial: 0, pass_rate: null, median_cost_usd: null, median_duration_s: null, lane_n: 2, bench_n: 0 },
        { provider: 'claude', model: 'c', task_kind: 'db', jobs: 8, n: 8, pass: 7, fail: 1, partial: 0, pass_rate: 0.875, median_cost_usd: 1.5, median_duration_s: 90, lane_n: 8, bench_n: 0 },
        { provider: 'agy', model: 'a', task_kind: 'db', jobs: 6, n: 6, pass: 0, fail: 6, partial: 0, pass_rate: 0, median_cost_usd: 0, median_duration_s: 0, lane_n: 0, bench_n: 6 },
      ],
    };
    expect(fitRows(doc)).toEqual([
      { provider: 'claude', model: 'c', task_kind: 'db', n: 8, rate: '88%', cost: '$1.50', minutes: '2m', greyed: false },
      { provider: 'grok', model: 'g', task_kind: 'db', n: 2, rate: '', cost: '', minutes: '', greyed: true },
      { provider: 'agy', model: 'a', task_kind: 'db', n: 6, rate: '0%', cost: '$0.00', minutes: '0m', greyed: false },
    ]);
  });

  it('filters by kind, sorts, and returns [] for a missing document', () => {
    const doc: FitDoc = {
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
    const sig = (rows: FitRow[]) => rows.map((r) => [r.task_kind, r.provider, r.model]);
    expect(sig(fitRows(doc))).toEqual([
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
    expect(sig(fitRows(doc, 'db'))).toEqual([
      ['db', 'claude', 'opus'],
      ['db', 'claude', 'sonnet'],
      ['db', 'grok', 'g'],
      ['db', 'agy', 'm1'],
      ['db', 'agy', 'm2'],
      ['db', 'alpha', 'a'],
    ]);
    expect(fitRows(doc, 'nope')).toEqual([]);
    expect(sig(fitRows(doc, ''))).toEqual(sig(fitRows(doc)));
    expect(fitRows(doc, 'db')[2]?.cost).toBe('$0.50');
    expect(fitRows(doc, 'admin')[0]?.rate).toBe('100%');
    expect(fitKinds(doc)).toEqual(['admin', 'db', 'search']);
    expect(fitRows(null)).toEqual([]);
    expect(fitRows(undefined)).toEqual([]);
    expect(fitRows({})).toEqual([]);
    expect(fitRows({ groups: null })).toEqual([]);
    expect(fitRows({ window: '30d', min_samples: 5 })).toEqual([]);
    expect(fitKinds(null)).toEqual([]);
    expect(fitKinds(undefined)).toEqual([]);
    expect(fitKinds({})).toEqual([]);
  });
});
