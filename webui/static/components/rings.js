// The phone's Now header: one ring per account (PhoneNow). A Claude account shows its 5-hour
// window; a Grok or agy account its most used window, as the Accounts page does; an account
// with no real limit window says its limit is not known. No reading: a dash and "no data".

import { h } from './dom.js';
import { svg } from './ui.js';
import { seatName, seatIndex } from './seat.js';
import { clock, pct } from '../format.js';
import { seatReading, LIMIT_UNKNOWN, LIMIT_UNKNOWN_SHORT } from './reading.js';
import { providerOf, providerShort } from './providers-fmt.js';

const R = 18, C = 2 * Math.PI * R;

function ring(seat, colour, now) {
  const r = seatReading(seat, now);
  const pctKind = r && r.kind === 'pct';
  const used = pctKind ? r.used : null;
  const phase = pctKind ? r.phase : null;
  const hot = used != null && used >= 90;
  const name = seatName(seat);
  const pid = providerOf(seat);
  const filled = used == null ? 0 : (Math.min(100, Math.max(0, used)) / 100) * C;
  const unknown = !!r && r.kind === 'unknown';
  const centre = used != null ? `${Math.round(used)}%` : '–';
  const small = used != null && used >= 100;
  const what = pctKind ? `${pct(used)} of the ${r.label} window` : unknown ? LIMIT_UNKNOWN : 'no data';
  const resetText = pctKind
    ? (phase === 'idle' ? 'not started' : r.resets_at ? `${phase === 'reset' ? 'reset' : 'resets'} ${clock(r.resets_at, now)}` : '')
    : unknown ? LIMIT_UNKNOWN_SHORT : 'no data';
  // Claude's ring is always the 5-hour window; another provider names the window it shows.
  const win = pid === 'claude' || !pctKind ? null : r.label;
  return h('a', { class: 'ring', href: `#/accounts?seat=${encodeURIComponent(seat.id)}`, 'aria-label': `${name}, ${what}`, title: `${name}, ${what}` },
    svg('svg', { width: 48, height: 48, viewBox: '0 0 48 48', 'aria-hidden': 'true' },
      svg('circle', { cx: 24, cy: 24, r: R, fill: 'none', class: 'ring-track', 'stroke-width': 6 }),
      svg('circle', { cx: 24, cy: 24, r: R, fill: 'none', stroke: colour, 'stroke-width': 6, 'stroke-linecap': 'round', 'stroke-dasharray': `${filled.toFixed(1)} ${C.toFixed(1)}`, transform: 'rotate(-90 24 24)' }),
      (() => { const t = svg('text', { x: 24, y: 28, 'text-anchor': 'middle', 'font-size': small ? 9.5 : 10.5, class: `ring-num${hot ? ' hot' : ''}` }); t.textContent = centre; return t; })()),
    h('span', { class: 'ring-text' },
      h('span', { class: 'ring-name', title: name }, name,
        pid === 'claude' ? null : h('span', { class: 'ring-prov', 'data-key': `ring-badge-${seat.id}` }, ` ${providerShort(pid)}`)),
      win ? h('span', { class: 'ring-win', 'data-key': `ring-win-${seat.id}` }, win) : null,
      h('span', { class: `ring-reset${hot ? ' hot' : ''}` }, resetText)));
}

export function ringRow(seats, now) {
  const idx = seatIndex(seats);
  const shown = seats.filter((s) => !s.hidden);
  if (!shown.length) return null;
  return h('div', { class: 'rings phone-only', role: 'group', 'aria-label': 'Usage per account' }, shown.map((s) => ring(s, idx.get(s.id).colour, now)));
}
