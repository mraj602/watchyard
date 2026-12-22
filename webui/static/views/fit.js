// Fit: what the hub measured per provider and model for each kind of job (GET /v1/fit). Counts
// only: pass rate (blank under the hub's minimum number of samples), n, median cost and time.

import { h } from '../components/dom.js';
import { moreTabs } from '../components/ui.js';
import { providerName } from '../components/providers-fmt.js';
import { fitRows, fitKinds } from '../components/providers-fmt.js';
import { getFit } from '../api.js';

const WINDOWS = [['7d', '7 days'], ['30d', '30 days'], ['90d', '90 days']];
const state = { win: '30d', doc: null, error: '', loading: false, at: undefined, key: '' };
const again = () => window.dispatchEvent(new Event('wy-rerender'));

export function load() { state.key = ''; }

async function fetchFit(win, at) {
  state.loading = true;
  try {
    const d = await getFit({ window: win });
    if (state.win !== win) return;
    state.doc = d; state.error = ''; state.at = at;
  } catch (e) {
    if (state.win === win && !(e && e.name === 'AuthError')) state.error = e.status === 404 ? 'This hub does not measure fit yet.' : (e.message || 'Could not load.');
  } finally {
    state.loading = false;
    again();
  }
}

export function render({ store, route }) {
  // A fit event from the hub (store.fitAt) or a new window loads again.
  const key = `${state.win}|${store.fitAt || ''}`;
  if (state.key !== key && !state.loading) { state.key = key; fetchFit(state.win, store.fitAt); }
  const doc = state.doc;
  const kinds = fitKinds(doc);
  const asked = route.query.get('kind');
  const kind = kinds.includes(asked) ? asked : kinds[0] || '';
  const rows = fitRows(doc, kind);
  const go = (patch) => {
    const q = new URLSearchParams();
    const k = patch.kind !== undefined ? patch.kind : kind;
    if (k) q.set('kind', k);
    const qs = q.toString();
    location.hash = `#/fit${qs ? `?${qs}` : ''}`;
  };
  const min = doc && doc.min_samples != null ? doc.min_samples : null;
  const node = h('div', { class: 'page' },
    h('header', { class: 'page-head' }, h('h1', {}, 'Fit')),
    moreTabs('fit'),
    h('div', { class: 'filters fit-filters', 'data-key': 'fit-filters' },
      kinds.length ? h('label', { class: 'sw-field' }, h('span', { class: 'muted small' }, 'Kind of job'),
        h('select', { 'data-key': 'fit-kind', 'aria-label': 'Kind of job', onchange: (e) => go({ kind: e.target.value }) },
          kinds.map((k) => h('option', { value: k, selected: k === kind }, k)))) : null,
      h('label', { class: 'sw-field' }, h('span', { class: 'muted small' }, 'Window'),
        h('select', { 'data-key': 'fit-window', 'aria-label': 'Window', onchange: (e) => { state.win = e.target.value; state.key = ''; state.doc = null; again(); } },
          WINDOWS.map(([v, t]) => h('option', { value: v, selected: v === state.win }, t))))),
    state.error ? h('p', { class: 'form-error', role: 'alert', 'data-key': 'fit-error' }, state.error) : null,
    !doc && !state.error ? h('p', { class: 'muted' }, 'Loading…') : null,
    doc && !rows.length ? h('p', { class: 'calm', 'data-key': 'fit-empty' }, 'No jobs measured yet.') : null,
    rows.length ? h('div', { class: 'fit-wrap' }, h('table', { class: 'fit-table', 'data-key': 'fit-table' },
      h('thead', {}, h('tr', {}, ['Provider', 'Model', 'Pass rate', 'n', 'Median cost', 'Median minutes'].map((t) => h('th', { scope: 'col' }, t)))),
      h('tbody', {}, rows.map((r) => h('tr', { class: r.greyed ? 'is-grey' : '', 'data-key': `fit-${r.provider}-${r.model}` },
        h('td', {}, providerName(r.provider)), h('td', { class: 'mono' }, r.model),
        h('td', { class: 'mono' }, r.rate), h('td', { class: 'mono' }, `n=${r.n}`),
        h('td', { class: 'mono' }, r.cost), h('td', { class: 'mono' }, r.minutes)))))) : null,
    h('p', { class: 'muted small', 'data-key': 'fit-note' },
      `Measured jobs over the last ${state.win.replace('d', ' days')}. n is the number of jobs. `,
      min != null ? `A blank pass rate means fewer than ${min} jobs.` : 'A blank pass rate means too few jobs.'));
  return { title: 'Fit · Watchyard', node };
}
