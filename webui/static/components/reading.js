// What one account reads right now, for any provider: one percentage window, or
// nothing known. Shared by the Accounts page, the Now rings and the sidebar.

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

// Said where a Grok or agy seat has no real limit window. Watchyard's own spend estimate is
// never shown.
export const LIMIT_UNKNOWN = 'limit information not available; try running it to see';
export const LIMIT_UNKNOWN_SHORT = 'limit info not available';

// { kind: 'pct', used, phase, resets_at, label } | { kind: 'unknown', label } | null.
// Claude reads its 5-hour window (the rings' and sidebar's figure); every other provider its
// most used real window, as the Accounts page does, else 'unknown'. Claude with no 5-hour
// window is null (no data). Nothing is made up.
export function seatReading(seat, now = Date.now()) {
  if (providerOf(seat) === 'claude') {
    const w = (seat.windows || []).find((x) => x.key === 'five_hour');
    if (!w || w.used_pct == null || Number.isNaN(Number(w.used_pct))) return null;
    const phase = windowPhase(w, now);
    return { kind: 'pct', used: phase === 'current' ? Number(w.used_pct) : 0, phase, resets_at: phase === 'idle' ? null : w.resets_at || null, label: '5-hour' };
  }
  const b = anyBar(seat, now);
  if (b) return { kind: 'pct', ...b };
  return { kind: 'unknown', label: LIMIT_UNKNOWN };
}
