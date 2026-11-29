// What one account reads right now, for any provider: one percentage window, a Watchyard
// estimate, or nothing. Shared by the Accounts page, the Now rings and the sidebar.

import { tighterAny, windowPhase } from './accounts-fmt.js';
import { providerOf } from './providers-fmt.js';
import { windowLabel } from './windows.js';

// The bar of a Grok or agy seat: its most used window, labelled by provider.
export function anyBar(seat, now) {
  const b = tighterAny(seat, now);
  if (!b) return null;
  const resets = b.phase === 'idle' ? null : b.w.resets_at || null;
  return { key: b.w.key, label: windowLabel(b.w), used: b.used, phase: b.phase, resets_at: resets };
}

// A seat with only estimate windows has no bar: what Watchyard's own runs cost.
export function estimateOf(seat) {
  const w = (seat.windows || []).find((x) => x.estimate === true && x.spend_usd != null);
  return w ? { key: w.key, label: windowLabel(w), amount: `$${Number(w.spend_usd).toFixed(2)}` } : null;
}

// "Local spend 5h (est.): $2.46" or ''.
export function estimateWords(seat) {
  const e = estimateOf(seat);
  return e ? `${e.label}: ${e.amount}` : '';
}

// { kind: 'pct', used, phase, resets_at, label } | { kind: 'estimate', label, amount } | null.
// Claude reads its 5-hour window (the rings' and sidebar's figure); every other provider its
// most used window, as the Accounts page does. Nothing is made up: null means no reading.
export function seatReading(seat, now = Date.now()) {
  if (providerOf(seat) === 'claude') {
    const w = (seat.windows || []).find((x) => x.key === 'five_hour');
    if (!w || w.used_pct == null || Number.isNaN(Number(w.used_pct))) return null;
    const phase = windowPhase(w, now);
    return { kind: 'pct', used: phase === 'current' ? Number(w.used_pct) : 0, phase, resets_at: phase === 'idle' ? null : w.resets_at || null, label: '5-hour' };
  }
  const b = anyBar(seat, now);
  if (b) return { kind: 'pct', ...b };
  const e = estimateOf(seat);
  return e ? { kind: 'estimate', ...e } : null;
}
