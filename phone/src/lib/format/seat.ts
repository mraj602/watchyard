// Account (seat) colours and lookups (webui components/seat.js).
import type { Seat, Session } from '../../contract/api';
import { humanKey } from './core';

const FALLBACK = ['#0E7C76', '#6A4FD6', '#9A7400', '#2F6FDE'];
const NAMED: Record<string, string> = { teal: FALLBACK[0]!, violet: FALLBACK[1]!, gold: FALLBACK[2]!, blue: FALLBACK[3]! };
export const NEUTRAL = '#8A9098';

/** Only hex or a known name gets through. */
export function validColour(c: unknown): string | null {
  if (typeof c !== 'string') return null;
  if (/^#[0-9a-fA-F]{3,8}$/.test(c)) return c;
  return NAMED[c.toLowerCase()] ?? null;
}

/**
 * Seats in the hub's display order: by `order` (the owner's drag-and-drop order,
 * PUT /v1/seats/order), ties and seats without one in the order given. Returns the same array
 * when it is already in order, so a redraw does not see a change.
 */
export function orderSeats<T extends Pick<Seat, 'order'>>(seats: T[]): T[] {
  const key = (s: T) => (typeof s.order === 'number' && Number.isFinite(s.order) ? s.order : Number.MAX_SAFE_INTEGER);
  const sorted = seats.map((s, i) => ({ s, i })).sort((a, b) => key(a.s) - key(b.s) || a.i - b.i).map((x) => x.s);
  return sorted.every((s, i) => s === seats[i]) ? seats : sorted;
}

export type SeatIndex = Map<string, { seat: Seat; colour: string }>;

// As the board (webui/static/components/seat.js): when two accounts would read alike ("alex.kim"
// and "alexkim"), each gets its email domain too. seatIndex() remembers them, so seatName() gives
// every screen the same name; an entry whose base name no longer matches is ignored.
let alike = new Map<string, { base: string; name: string }>();

type Named = Pick<Seat, 'label' | 'email' | 'id'>;
const baseName = (seat: Named): string => seat.label || (seat.email ? seat.email.split('@')[0]! : '') || seat.id;

function tellApart(seats: Seat[]): typeof alike {
  const groups = new Map<string, Seat[]>();
  for (const s of seats) {
    const k = baseName(s).toLowerCase().replace(/[^a-z0-9]/g, '');
    groups.set(k, [...(groups.get(k) ?? []), s]);
  }
  const out: typeof alike = new Map();
  for (const list of groups.values()) {
    if (list.length < 2) continue;
    for (const s of list) {
      const domain = s.email?.split('@')[1]?.split('.')[0];
      if (domain) out.set(s.id, { base: baseName(s), name: `${baseName(s)} · ${domain}` });
    }
  }
  return out;
}

export function seatIndex(seats: Seat[]): SeatIndex {
  alike = tellApart(seats);
  const map: SeatIndex = new Map();
  orderSeats(seats).forEach((s, i) => map.set(s.id, { seat: s, colour: validColour(s.colour) ?? FALLBACK[i % FALLBACK.length]! }));
  return map;
}

const PLANS: Record<string, string> = {
  max_20x: 'Max 20x', max_5x: 'Max 5x', max: 'Max', pro: 'Pro', team: 'Team', enterprise: 'Enterprise', free: 'Free',
};

/** The plan as people say it ("Max 20x"), never the raw key ("max_20x"); an unknown key is humanised. */
export function planLabel(plan: string | null | undefined): string {
  if (!plan) return '';
  return PLANS[plan.toLowerCase()] ?? humanKey(plan);
}

export function seatName(seat: Named): string {
  const base = baseName(seat);
  const known = alike.get(seat.id);
  return known?.base === base ? known.name : base;
}

export function sessionSeat(s: Session, index: SeatIndex): { colour: string; label: string } {
  if (!s.seat) return { colour: NEUTRAL, label: 'Unattributed' };
  const known = index.get(s.seat);
  return {
    colour: validColour(s.seat_colour) ?? known?.colour ?? NEUTRAL,
    label: (known && seatName(known.seat)) || s.seat_label || 'Account',
  };
}
