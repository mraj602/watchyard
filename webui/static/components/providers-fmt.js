// Provider tabs, open links, window labels and fit rows (pure; no imports).

export const PROVIDERS = [
  { id: 'claude', name: 'Claude' },
  { id: 'grok', name: 'Grok' },
  { id: 'agy', name: 'Antigravity' },
];

// Listed window keys (providers.md). Any other key uses group and span when both are set.
const WINDOW_LABEL = {
  'agy.gemini.5h': 'Gemini 5h',
  'agy.gemini.weekly': 'Gemini weekly',
  'agy.3p.5h': 'Claude/GPT 5h',
  'agy.3p.weekly': 'Claude/GPT weekly',
  'grok.local.5h': 'Local spend 5h',
  'grok.local.7d': 'Local spend 7d',
};

// The one switch for the picker-mode section (Accounts page, "How the picker uses this account").
// Claude seats always have it; set this to true when the Go picker honours modes for grok and agy.
export const PROVIDER_MODES = false;

// True when the board shows the picker-mode section for this seat.
export function hasModes(seat) {
  return providerOf(seat) === 'claude' || PROVIDER_MODES;
}

function providerIndex(id) {
  const i = PROVIDERS.findIndex((p) => p.id === id);
  return i === -1 ? PROVIDERS.length : i;
}

function byText(a, b) {
  if (a < b) return -1;
  if (a > b) return 1;
  return 0;
}

// Short badge text for tight places (sidebar): 'agy' for Antigravity, else providerName.
export function providerShort(id) {
  return id === 'agy' ? 'agy' : providerName(id);
}

// Known providers keep PROVIDERS order. Anything else follows, A to Z.
function cmpId(a, b) {
  const pa = providerIndex(a);
  const pb = providerIndex(b);
  if (pa !== pb) return pa - pb;
  return byText(a, b);
}

// seat.provider when it is a non-empty string; otherwise claude.
export function providerOf(seat) {
  const p = seat && seat.provider;
  return typeof p === 'string' && p !== '' ? p : 'claude';
}

// PROVIDERS name, or the id when it is not listed.
export function providerName(id) {
  const hit = PROVIDERS.find((p) => p.id === id);
  return hit ? hit.name : id;
}

// One tab per provider with a visible seat (hidden !== true), plus claude even at 0.
// Order: claude, grok, agy, then any other id alphabetically.
export function providerTabs(seats) {
  const counts = Object.create(null);
  for (const s of seats || []) {
    if (!s || s.hidden === true) continue;
    const id = providerOf(s);
    counts[id] = (counts[id] || 0) + 1;
  }
  if (counts.claude == null) counts.claude = 0;
  return Object.keys(counts).sort(cmpId).map((id) => ({ id, name: providerName(id), count: counts[id] }));
}

// Seats whose provider is id, in the order given. Hidden seats stay in the list.
export function seatsOf(seats, id) {
  return (seats || []).filter((s) => providerOf(s) === id);
}

// '#accounts/<id>' when that id is a tab; otherwise claude. Text from '?' on is ignored.
export function tabFromHash(hash, tabs) {
  let h = typeof hash === 'string' ? hash : '';
  const q = h.indexOf('?');
  if (q !== -1) h = h.slice(0, q);
  const prefix = '#accounts/';
  if (h.slice(0, prefix.length) !== prefix) return 'claude';
  const id = h.slice(prefix.length);
  if (!id) return 'claude';
  return (tabs || []).some((t) => t && t.id === id) ? id : 'claude';
}

export function tabHash(id) {
  return id === 'claude' ? '#accounts' : `#accounts/${id}`;
}

// https open_url wins. Otherwise the provider site (Claude: a plain claude.ai link, no account
// switching), or null for a provider the board does not know.
export function openLink(seat) {
  const url = seat && seat.open_url;
  if (typeof url === 'string' && url.startsWith('https://')) return url;
  const id = providerOf(seat);
  if (id === 'claude') return 'https://claude.ai';
  if (id === 'grok') return 'https://grok.com';
  if (id === 'agy') return 'https://antigravity.google.com';
  return null;
}

// A session's provider: its own provider field when it has one, else its seat's (seatIdx is
// components/seat.js seatIndex: seat id -> { seat }), else claude.
export function sessionProviderOf(session, seatIdx) {
  if (session && typeof session.provider === 'string' && session.provider !== '') return session.provider;
  const known = session && session.seat && seatIdx && seatIdx.get ? seatIdx.get(session.seat) : null;
  return known ? providerOf(known.seat) : 'claude';
}

// Session link for claude and agy only, and only an https remote_url. Grok has none.
export function sessionOpenLink(session, providerId) {
  if (providerId !== 'claude' && providerId !== 'agy') return null;
  const url = session && session.remote_url;
  if (typeof url === 'string' && url.startsWith('https://')) return url;
  return null;
}

// Label for a provider window. estimate appends ' (est.)'.
export function providerWindowLabel(w) {
  let label = WINDOW_LABEL[w.key];
  if (!label) {
    if (w.group && w.span) label = `${w.group} ${w.span}`;
    else if (w.span) label = w.span;
    else label = w.key;
  }
  if (w.estimate === true) label += ' (est.)';
  return label;
}

// Label of an estimate window (Watchyard's own spend, no plan limit): 'Watchyard estimate · 5h'.
export function estimateLabel(w) {
  const m = /\.([0-9]+[hd])$/.exec(w.key || '');
  const span = m ? m[1] : w.span || '';
  return span ? `Watchyard estimate · ${span}` : 'Watchyard estimate';
}

// pass_rate stays null below min_samples: blank rate, row greyed.
function fitRow(g) {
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

function cmpRow(a, b) {
  const kind = byText(a.task_kind, b.task_kind);
  if (kind) return kind;
  const prov = cmpId(a.provider, b.provider);
  if (prov) return prov;
  return byText(a.model, b.model);
}

// Rows of a /v1/fit document. A non-empty taskKind keeps that kind.
// A missing or malformed document is [].
export function fitRows(doc, taskKind) {
  if (!doc || typeof doc !== 'object' || !Array.isArray(doc.groups)) return [];
  const only = typeof taskKind === 'string' && taskKind !== '' ? taskKind : null;
  const rows = [];
  for (const g of doc.groups) {
    if (!g || typeof g !== 'object' || Array.isArray(g)) continue;
    if (only != null && g.task_kind !== only) continue;
    rows.push(fitRow(g));
  }
  rows.sort(cmpRow);
  return rows;
}

// Sorted unique task_kind values, or [] when the document is missing.
export function fitKinds(doc) {
  if (!doc || typeof doc !== 'object' || !Array.isArray(doc.groups)) return [];
  const seen = [];
  for (const g of doc.groups) {
    if (!g || g.task_kind == null || seen.indexOf(g.task_kind) !== -1) continue;
    seen.push(g.task_kind);
  }
  seen.sort(byText);
  return seen;
}
