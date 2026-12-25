// Analytics (docs/spec/analytics.md): tokens and API-equivalent cost over 7, 30 or 90 days,
// the daily cost bars, by model, by project, a weekday by hour heatmap and limit hits. One
// seat or all. Read-only, so it works for any sign-in. The dollar figure is what the same
// tokens cost at API list prices: a yardstick, not a bill.

import { h } from '../components/dom.js';
import { section, moreTabs } from '../components/ui.js';
import { isOwner } from '../store.js';
import { getAnalytics } from '../api.js';
import { seatIndex, seatName } from '../components/seat.js';
import { dateTime, plural, num, tzLabel, localTz, sameTz } from '../format.js';
import {
  usd, tokens, tokenSum, cacheSum, cacheHit, barHeights, heatLevel, WEEKDAYS, shortDay, params, hitText, groupProjects,
  change, compareText, rowText, limitLines, hourRange,
} from '../components/analytics-fmt.js';

const RANGES = [7, 30, 90];
const HITS_SHOWN = 5;
// A long range on a busy hub can take minutes (the hub waits up to 120 s for its turn and
// works up to 45 s, analytics.md 2): say so after a few seconds, and give up after the sum.
const SLOW_MS = 5000;
const LIMIT_MS = 180000;
const st = { days: 30, seat: '', data: null, shown: null, error: null, loading: false, slow: false, bar: null, allProjects: false, allHits: false };
const again = () => window.dispatchEvent(new Event('wy-rerender'));
let run = null; // the AbortController of the load in progress
// "This week" loads by itself: it does not follow the range or the account, and a failure
// does not take the rest of the screen with it.
const week = { data: null, error: null, run: null, open: false };

async function loadWeek() {
  if (week.run) return;
  const my = week.run = new AbortController();
  const timer = setTimeout(() => my.abort(new DOMException('no answer', 'TimeoutError')), LIMIT_MS);
  week.error = null;
  try {
    // No ?tz: days in the hub's zone, the same numbers as `wy report`.
    week.data = await getAnalytics('summary', { period: 'week' }, my.signal);
  } catch (e) {
    if (week.run !== my) return; // the page was left
    // A hub that does not know the report shows no card.
    if (e.status === 404) week.data = null;
    else if (e.name !== 'AuthError') week.error = e.name === 'TimeoutError' ? 'The hub did not answer in 3 minutes.' : e.message;
  } finally {
    clearTimeout(timer);
  }
  if (week.run !== my) return;
  week.run = null;
  again();
}

export async function load() {
  loadWeek();
  return loadReports();
}

async function loadReports() {
  if (run) run.abort();
  const my = run = new AbortController();
  const want = { days: st.days, seat: st.seat };
  st.loading = true;
  st.slow = false;
  st.error = null;
  again();
  const slow = setTimeout(() => { if (my === run) { st.slow = true; again(); } }, SLOW_MS);
  const limit = setTimeout(() => my.abort('limit'), LIMIT_MS);
  const fetchAll = (q) => Promise.all(['daily', 'models', 'projects', 'heatmap', 'hits'].map((r) => getAnalytics(r, q, my.signal)));
  try {
    // The viewer's own zone, so the days and the heatmap read in local time (R8). An
    // unknown zone is a 400: ask again without it and the hub uses its own.
    const here = localTz();
    let all;
    try { all = await fetchAll(params(want.days, want.seat, here)); } catch (e) {
      if (here && e.status === 400) all = await fetchAll(params(want.days, want.seat)); else throw e;
    }
    const [daily, models, projects, heatmap, hits] = all;
    if (my !== run) return; // a newer choice is on its way, or this one was cancelled
    st.data = { daily, models, projects, heatmap, hits };
    st.shown = want;
    st.bar = null;
  } catch (e) {
    const late = my.signal.reason === 'limit';
    my.abort(); // one report failed: stop asking for the others
    if (my !== run || e.name === 'AuthError') return;
    st.error = late ? 'The hub did not answer in 3 minutes.' : e.message;
  } finally {
    clearTimeout(slow);
    clearTimeout(limit);
  }
  run = null;
  st.loading = false;
  again();
}

function cancel() {
  if (!run) return;
  run.abort();
  run = null;
  st.loading = false;
  st.error = 'Cancelled.';
  again();
}

// Leaving the page stops its requests: a long range is real work for the hub. No redraw and
// no "Cancelled." line, and the figures stay: coming back loads again.
export function leave() {
  if (week.run) week.run.abort();
  week.run = null;
  if (run) run.abort();
  run = null;
  st.loading = false;
  st.slow = false;
}

const pick = (days, seat) => {
  st.days = days;
  st.seat = seat;
  loadReports();
};

// What is going on: working (with Cancel), or why the report is not here (with Retry).
function status() {
  if (st.loading) {
    return h('div', { class: 'ana-status', role: 'status', 'data-key': 'ana-loading' },
      h('span', { class: 'calm' }, st.slow ? 'The hub is still working on this report. Long ranges can take a minute or two.' : 'Loading…'),
      h('button', { type: 'button', class: 'btn btn-sm', 'data-key': 'ana-cancel', onclick: cancel }, 'Cancel'));
  }
  if (!st.error) return null;
  const old = st.data && st.shown && (st.shown.days !== st.days || st.shown.seat !== st.seat);
  return h('div', { class: 'ana-status', role: 'status', 'data-key': 'ana-error' },
    h('span', { class: 'status-warn' }, st.error, old ? ` The figures below are still the ${st.shown.days}-day report${st.shown.seat === st.seat ? '' : ' for the earlier account choice'}.` : ''),
    h('button', { type: 'button', class: 'btn btn-sm', 'data-key': 'ana-retry', onclick: () => loadReports() }, 'Retry'));
}

function weekList(items) {
  return h('ul', { class: 'panel ana-week-list' }, items.map(([name, ...lines]) => h('li', { class: 'ana-row' },
    h('span', { class: 'ana-name' }, h('span', { class: 'strong' }, name), lines.map((l) => h('span', { class: 'muted small' }, l))))));
}

function thisWeek() {
  const r = week.data;
  if (!r) {
    return week.error ? section('This week', h('div', { class: 'ana-status', role: 'status', 'data-key': 'ana-week-error' },
      h('span', { class: 'status-warn' }, week.error),
      h('button', { type: 'button', class: 'btn btn-sm', onclick: () => loadWeek() }, 'Retry'))) : null;
  }
  const full = r.compare === 'full';
  const t = r.totals;
  const part = (title, items, none) => [h('h3', { class: 'small' }, title), items.length ? weekList(items) : h('p', { class: 'muted small' }, none)];
  const rows = (list) => list.map((x) => [x.name, rowText(x, full)]);
  const hitKind = (x) => `${x.seat_name}${x.type ? ` · ${String(x.type).replace(/_/g, ' ')} limit` : ''}`;
  return section('This week', h('div', { class: 'ana-week', 'data-key': 'ana-week' },
    h('p', { class: 'muted small' }, `${shortDay(r.from)} to ${shortDay(r.to)} so far, all accounts${r.tz ? ` · days in ${tzLabel(r.tz)}` : ''}. ${compareText(r)}`),
    week.error ? h('p', { class: 'status-warn small' }, `${week.error} These are the earlier figures.`) : null,
    h('div', { class: 'ana-tiles' },
      tile('Estimated cost', usd(t.api_usd), full ? `${change(t.api_usd, t.prev_api_usd)} on ${usd(t.prev_api_usd)}` : null),
      tile('Tokens', tokens(t.tokens), full ? `${change(t.tokens, t.prev_tokens)} on ${tokens(t.prev_tokens)}` : null),
      tile('Replies', num(t.replies), t.unpriced_replies ? `${num(t.unpriced_replies)} not priced` : null),
      tile('Limit hits', num(r.hits.count), full ? `${num(r.hits.previous_count)} the week before` : null)),
    r.changes.length ? part('Biggest changes (estimated cost)', r.changes.map((c) => [c.text]), '') : null,
    h('button', { type: 'button', class: 'linkish', 'data-key': 'ana-week-more', 'aria-expanded': String(week.open),
      onclick: () => { week.open = !week.open; again(); } }, week.open ? 'Hide the details' : 'Show the details'),
    week.open ? h('div', { class: 'ana-week', 'data-key': 'ana-week-details' }, part('By account', rows(r.accounts), 'No token data this week.'),
    part('By project', rows(r.projects), 'No token data this week.'),
    part('By model', rows(r.models), 'No token data this week.'),
    part('Weekly limits', r.limits.map((l) => [`${l.seat_name}, ${l.label}`, ...limitLines(l, dateTime)]), 'No weekly limit readings.'),
    r.hits.latest.length ? part('Latest limit hits', r.hits.latest.map((x) => [hitKind(x), dateTime(x.ts)]), '') : null,
    part('Busiest hours of the day', r.busiest_hours.map((x) => [hourRange(x.hour), `${plural(x.replies, 'reply', 'replies')} · ${usd(x.api_usd)} est.`]), 'No replies this week.')) : null,
    h('p', { class: 'muted small' }, 'Tokens and replies are exact counts from Claude Code transcripts. Costs are estimates at API list prices, not a bill.')));
}


function tile(label, value, sub) {
  return h('div', { class: 'ana-tile' },
    h('span', { class: 'muted small' }, label),
    h('span', { class: 'ana-tile-v' }, value),
    sub ? h('span', { class: 'muted small' }, sub) : null);
}

function totals(d) {
  const t = d.totals;
  const hit = cacheHit(t);
  return h('div', { class: 'ana-tiles' },
    tile('API-equivalent cost', usd(t.api_usd), t.unpriced_replies ? `${plural(t.unpriced_replies, 'reply', 'replies')} not priced` : null),
    // The total is mostly cache; the sub-line says so, so the parts add up (AN2).
    tile('Tokens', tokens(tokenSum(t)), `${tokens(t.input)} in · ${tokens(t.output)} out · ${tokens(cacheSum(t))} cache`),
    tile('Replies', num(t.replies)),
    tile('Cache reads', hit == null ? '–' : `${Math.round(hit * 100)}%`, 'of input'));
}

const barText = (x) => `${shortDay(x.day)}: ${x.source === 'history' ? `${tokens(x.total_tokens)} tokens (from Claude Code history, no cost)` : `${usd(x.api_usd)}, ${tokens(x.total_tokens)} tokens`}`;

function bars(d) {
  const days = d.days;
  const heights = barHeights(days.map((x) => x.api_usd));
  const max = Math.max(0, ...days.map((x) => x.api_usd || 0));
  const chosen = st.bar != null && days[st.bar] ? days[st.bar] : null;
  // Each bar is a button: a touch screen never shows a title, so a tap shows the value (AN7).
  return h('div', {},
    h('div', { class: 'ana-bars-wrap' },
      h('span', { class: 'ana-ymax muted small', 'aria-hidden': 'true' }, usd(max)),
      h('div', { class: 'ana-bars', role: 'group', 'data-key': 'ana-bars',
        'aria-label': `Daily API-equivalent cost, ${shortDay(d.from)} to ${shortDay(d.to)}, ${usd(d.totals.api_usd)} in all` },
      days.map((x, i) => h('button', {
        type: 'button', class: `ana-bar${x.source === 'history' ? ' is-history' : ''}${st.bar === i ? ' is-picked' : ''}`, style: { height: `${heights[i]}%` },
        title: barText(x), 'aria-label': barText(x), 'aria-pressed': String(st.bar === i),
        onclick: () => { st.bar = st.bar === i ? null : i; again(); },
      })))),
    h('div', { class: 'ana-axis muted small' }, h('span', {}, shortDay(d.from)), h('span', {}, shortDay(d.to))),
    h('p', { class: 'small ana-picked', role: 'status', 'data-key': 'ana-bar-value' }, chosen ? barText(chosen) : h('span', { class: 'muted' }, 'Tap a bar to see its day.')));
}

// A list of rows with a bar behind the cost, widest = the dearest row. `value` defaults to
// the cost; a model without a price shows "–" (AN6).
function rows(items, label, sub, value = (x) => usd(x.api_usd)) {
  const max = Math.max(0, ...items.map((x) => x.api_usd || 0));
  return h('ul', { class: 'panel ana-list' }, items.map((x) => h('li', { class: 'ana-row' },
    h('span', { class: 'ana-fill', style: { width: `${max > 0 ? Math.round(((x.api_usd || 0) / max) * 100) : 0}%` }, 'aria-hidden': 'true' }),
    h('span', { class: 'ana-name' }, h('span', { class: 'strong' }, label(x)), h('span', { class: 'muted small' }, sub(x))),
    h('span', { class: 'ana-val' }, value(x)))));
}

function projects(d) {
  const list = d.projects.projects;
  if (!list.length) return h('p', { class: 'muted small' }, 'No token data in this range.');
  const { shown, rest } = groupProjects(list, 10);
  const items = st.allProjects ? [...shown, ...rest] : shown;
  return h('div', {},
    rows(items, (p) => p.name, (p) => [p.group ? plural(p.folders, 'folder') : '', plural(p.sessions, 'session'), `${tokens(tokenSum(p))} tokens`].filter(Boolean).join(' · ')),
    rest.length ? h('button', { type: 'button', class: 'linkish', 'data-key': 'ana-all-projects', 'aria-expanded': String(st.allProjects),
      onclick: () => { st.allProjects = !st.allProjects; again(); } }, st.allProjects ? 'Show the top 10' : `Show all ${num(shown.length + rest.length)}`) : null);
}

function heatmap(d) {
  const flat = d.api_usd.flat();
  const max = Math.max(0, ...flat);
  const cells = [h('span', {})];
  for (let hr = 0; hr < 24; hr++) cells.push(h('span', { class: 'ana-hr' }, hr % 6 === 0 ? String(hr) : ''));
  d.api_usd.forEach((row, wd) => {
    cells.push(h('span', { class: 'ana-wd' }, WEEKDAYS[wd]));
    row.forEach((v, hr) => cells.push(h('span', {
      class: `ana-cell lvl-${heatLevel(v, max)}`, title: `${WEEKDAYS[wd]} ${hr}:00 · ${usd(v)} · ${plural(d.replies[wd][hr], 'reply', 'replies')}`,
    })));
  });
  // Say which zone the hours are in (AN3, G9): this device's when the hub honoured ?tz.
  const tz = d.tz || '';
  const here = localTz();
  const mine = !tz || !here || sameTz(tz, here);
  return h('div', {},
    h('div', { class: 'ana-heat', role: 'img', 'data-key': 'ana-heat', 'aria-label': 'API-equivalent cost by weekday and hour' }, cells),
    h('div', { class: 'ana-legend muted small', 'aria-hidden': 'true' }, 'Less',
      [0, 1, 2, 3, 4].map((l) => h('span', { class: `ana-cell lvl-${l}` })), 'More'),
    h('p', { class: 'muted small', 'data-key': 'ana-tz' }, tz
      ? `Hours in ${tzLabel(tz)}${mine ? ', this device’s time zone' : ', the hub’s time zone'}.${mine ? '' : ` This device is in ${tzLabel(here)}.`}`
      : 'Hours in the hub’s time zone.'));
}

function hits(d, idx) {
  if (!d.hits.length) return h('p', { class: 'muted small' }, 'No limit hits in this range.');
  const who = (x) => (idx.get(x.seat) ? seatName(idx.get(x.seat).seat) : x.seat_name || 'Unknown account');
  // The newest first; the rest behind "Show all" (R7).
  const all = d.hits.slice().reverse();
  const items = st.allHits ? all : all.slice(0, HITS_SHOWN);
  return h('div', {},
    h('ul', { class: 'panel ana-list' }, items.map((x) => h('li', { class: 'ana-row' },
      h('span', { class: 'ana-name' }, h('span', { class: 'strong' }, hitText(x)), h('span', { class: 'muted small' }, `${who(x)} · ${dateTime(x.ts)}`))))),
    all.length > HITS_SHOWN ? h('button', { type: 'button', class: 'linkish', 'data-key': 'ana-all-hits', 'aria-expanded': String(st.allHits),
      onclick: () => { st.allHits = !st.allHits; again(); } }, st.allHits ? `Show the latest ${HITS_SHOWN}` : `Show all ${num(all.length)}`) : null);
}

export function render({ store }) {
  const owner = isOwner();
  const d = st.data;
  const seats = (store.overview && store.overview.seats) || [];
  const idx = seatIndex(seats);
  const seatSel = h('select', { class: 'select', 'aria-label': 'Account', 'data-key': 'ana-seat', onchange: (e) => pick(st.days, e.target.value) },
    h('option', { value: '' }, 'All accounts'),
    seats.map((s) => h('option', { value: s.id, selected: s.id === st.seat }, seatName(s))),
    h('option', { value: 'unattributed', selected: st.seat === 'unattributed' }, 'Unattributed'));
  const node = h('div', { class: 'page', 'data-key': 'analytics' },
    h('header', { class: 'page-head col' }, h('h1', {}, 'Analytics'), moreTabs('analytics', { owner }),
      d ? h('p', { class: 'muted small' }, `${shortDay(d.daily.from)} to ${shortDay(d.daily.to)}${d.daily.tz ? ` · days in ${tzLabel(d.daily.tz)}` : ''}`) : null),
    h('div', { class: 'chips ana-controls' },
      RANGES.map((n) => h('button', { type: 'button', class: 'chip-btn', 'aria-pressed': String(st.days === n), 'data-key': `ana-days-${n}`, onclick: () => pick(n, st.seat) }, `${n} days`)),
      seatSel),
    // Right under the chips and the account picker: their loading, failure and Retry line.
    status(),
    thisWeek(),
    !d ? null : h('div', { class: st.loading ? 'ana-body is-loading' : 'ana-body' },
      totals(d.daily),
      section('Cost per day', bars(d.daily)),
      section('By model', d.models.models.length
        ? rows(d.models.models, (m) => m.label, (m) => `${tokens(tokenSum(m))} tokens · ${plural(m.replies, 'reply', 'replies')}${m.priced ? '' : ' · no price known'}`, (m) => (m.priced ? usd(m.api_usd) : '–'))
        : h('p', { class: 'muted small' }, 'No token data in this range.')),
      section('By project', projects(d)),
      section('When you work', heatmap(d.heatmap)),
      section('Limit hits', hits(d.hits, idx)),
      h('p', { class: 'muted small' }, 'Cost is the API list price of the same tokens: a yardstick, not a bill.')));
  return { title: 'Analytics · Watchyard', node };
}
