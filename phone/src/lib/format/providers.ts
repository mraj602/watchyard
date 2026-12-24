// Provider tabs, open links, window labels and fit rows (pure; no imports).

export type ProviderSeat = {
  provider?: string | null;
  hidden?: boolean;
  open_url?: string | null;
};

export type ProviderWindow = {
  key: string;
  group?: string | null;
  span?: string | null;
  estimate?: boolean;
};

export type FitGroup = {
  provider: string;
  model: string;
  task_kind: string;
  jobs?: number;
  n: number;
  pass?: number;
  fail?: number;
  partial?: number;
  pass_rate: number | null;
  median_cost_usd?: number | null;
  median_duration_s?: number | null;
  lane_n?: number;
  bench_n?: number;
};

export type FitDoc = {
  window: string;
  min_samples: number;
  groups: FitGroup[];
};

export type FitRow = {
  provider: string;
  model: string;
  task_kind: string;
  n: number;
  rate: string;
  cost: string;
  minutes: string;
  greyed: boolean;
};

export type ProviderTab = {
  id: string;
  name: string;
  count: number;
};

export const PROVIDERS: readonly { readonly id: string; readonly name: string }[] = [
  { id: 'claude', name: 'Claude' },
  { id: 'grok', name: 'Grok' },
  { id: 'agy', name: 'Antigravity' },
];

// Listed window keys (providers.md). Any other key uses group and span when both are set.
const WINDOW_LABEL: Record<string, string> = {
  'agy.gemini.5h': 'Gemini 5h',
  'agy.gemini.weekly': 'Gemini weekly',
  'agy.3p.5h': 'Claude/GPT 5h',
  'agy.3p.weekly': 'Claude/GPT weekly',
  'grok.local.5h': 'Local spend 5h',
  'grok.local.7d': 'Local spend 7d',
};

function providerIndex(id: string): number {
  const i = PROVIDERS.findIndex((p) => p.id === id);
  return i === -1 ? PROVIDERS.length : i;
}

function byText(a: string, b: string): number {
  if (a < b) return -1;
  if (a > b) return 1;
  return 0;
}

// Known providers keep PROVIDERS order. Anything else follows, A to Z.
function cmpId(a: string, b: string): number {
  const pa = providerIndex(a);
  const pb = providerIndex(b);
  if (pa !== pb) return pa - pb;
  return byText(a, b);
}

// seat.provider when it is a non-empty string; otherwise claude.
export function providerOf<T extends ProviderSeat>(seat: T | null | undefined): string {
  const p = seat && seat.provider;
  return typeof p === 'string' && p !== '' ? p : 'claude';
}

// Said where a Grok or agy seat has no real limit window (providers.md, Board).
export const LIMIT_UNKNOWN = 'limit information not available; try running it to see';
export const LIMIT_UNKNOWN_SHORT = 'limit info not available';

// Short badge text for tight places: 'agy' for Antigravity, else providerName.
export function providerShort(id: string): string {
  return id === 'agy' ? 'agy' : providerName(id);
}

// PROVIDERS name, or the id when it is not listed.
export function providerName(id: string): string {
  const hit = PROVIDERS.find((p) => p.id === id);
  return hit ? hit.name : id;
}

// One tab per provider with a visible seat (hidden !== true), plus claude even at 0.
// Order: claude, grok, agy, then any other id alphabetically.
export function providerTabs<T extends ProviderSeat>(
  seats: readonly (T | null | undefined)[] | null | undefined,
): ProviderTab[] {
  const counts: Record<string, number> = Object.create(null);
  for (const s of seats || []) {
    if (!s || s.hidden === true) continue;
    const id = providerOf(s);
    counts[id] = (counts[id] ?? 0) + 1;
  }
  if (counts.claude == null) counts.claude = 0;
  return Object.keys(counts)
    .sort(cmpId)
    .map((id) => ({ id, name: providerName(id), count: counts[id] ?? 0 }));
}

// Seats whose provider is id, in the order given. Hidden seats stay in the list.
export function seatsOf<T extends ProviderSeat>(
  seats: readonly T[] | null | undefined,
  id: string,
): T[] {
  return (seats || []).filter((s) => providerOf(s) === id);
}

// https open_url wins. Otherwise the provider site, or null when it has none.
export function openLink<T extends ProviderSeat>(seat: T | null | undefined): string | null {
  const url = seat && seat.open_url;
  if (typeof url === 'string' && url.startsWith('https://')) return url;
  const id = providerOf(seat);
  if (id === 'grok') return 'https://grok.com';
  if (id === 'agy') return 'https://antigravity.google.com';
  return null;
}

// Session link for claude and agy only, and only an https remote_url. Grok has none.
export function sessionOpenLink(
  session: { remote_url?: string | null } | null | undefined,
  providerId: string,
): string | null {
  if (providerId !== 'claude' && providerId !== 'agy') return null;
  const url = session && session.remote_url;
  if (typeof url === 'string' && url.startsWith('https://')) return url;
  return null;
}

// Label for a provider window. estimate appends ' (est.)'.
export function providerWindowLabel(w: ProviderWindow): string {
  let label = WINDOW_LABEL[w.key];
  if (!label) {
    if (w.group && w.span) label = `${w.group} ${w.span}`;
    else if (w.span) label = w.span;
    else label = w.key;
  }
  if (w.estimate === true) label += ' (est.)';
  return label;
}

// pass_rate stays null below min_samples: blank rate, row greyed.
function fitRow(g: FitGroup): FitRow {
  return {
    provider: g.provider,
    model: g.model,
    task_kind: g.task_kind,
    n: g.n,
    rate: g.pass_rate == null ? '' : `${Math.round(g.pass_rate * 100)}%`,
    cost: g.median_cost_usd == null ? '' : `$${g.median_cost_usd.toFixed(2)}`,
    minutes: g.median_duration_s == null ? '' : `${Math.round(g.median_duration_s / 60)}m`,
    greyed: g.pass_rate == null,
  };
}

function cmpRow(a: FitRow, b: FitRow): number {
  const kind = byText(a.task_kind, b.task_kind);
  if (kind) return kind;
  const prov = cmpId(a.provider, b.provider);
  if (prov) return prov;
  return byText(a.model, b.model);
}

type FitDocInput =
  | FitDoc
  | { window?: string; min_samples?: number; groups?: readonly FitGroup[] | null }
  | null
  | undefined;

// Rows of a /v1/fit document. A non-empty taskKind keeps that kind.
// A missing or malformed document is [].
export function fitRows(doc: FitDocInput, taskKind?: string | null): FitRow[] {
  if (!doc || typeof doc !== 'object' || !Array.isArray(doc.groups)) return [];
  const only = typeof taskKind === 'string' && taskKind !== '' ? taskKind : null;
  const rows: FitRow[] = [];
  for (const g of doc.groups) {
    if (!g || typeof g !== 'object' || Array.isArray(g)) continue;
    if (only != null && g.task_kind !== only) continue;
    rows.push(fitRow(g));
  }
  rows.sort(cmpRow);
  return rows;
}

// Sorted unique task_kind values, or [] when the document is missing.
export function fitKinds(doc: FitDocInput): string[] {
  if (!doc || typeof doc !== 'object' || !Array.isArray(doc.groups)) return [];
  const seen: string[] = [];
  for (const g of doc.groups) {
    if (!g || g.task_kind == null || seen.indexOf(g.task_kind) !== -1) continue;
    seen.push(g.task_kind);
  }
  seen.sort(byText);
  return seen;
}
