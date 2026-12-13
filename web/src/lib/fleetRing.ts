// The arcs of the ring of a cluster tile: one per level that has a count (high, medium, low), proportional to their counts, so that
// the ring says "how many of each" and not "how bad". A level that has problems is never thinner than `min` of the ring, or it
// would vanish beside a large one. The risks to come are not in the ring. No problem at all: no arc.
import type { FleetCounts } from './api/home';

export type RingLevel = 'severe' | 'warn' | 'info';
export interface RingArc {
  level: RingLevel;
  n: number;
  /** Start and length, as shares of the ring (0 to 1). */
  start: number;
  len: number;
}

const LEVELS: RingLevel[] = ['severe', 'warn', 'info'];

export function ringArcs(counts: FleetCounts, min = 0.08): RingArc[] {
  const used = LEVELS.filter((l) => counts[l] > 0);
  const total = used.reduce((a, l) => a + counts[l], 0);
  if (total === 0) return [];
  // The floor is taken from the shares that are above it, so that the arcs still add up to the whole ring.
  const raw = used.map((l) => counts[l] / total);
  const low = raw.filter((r) => r < min).length;
  const rest = raw.filter((r) => r >= min).reduce((a, r) => a + r, 0);
  const room = 1 - low * min;
  const arcs: RingArc[] = [];
  let at = 0;
  used.forEach((level, i) => {
    const len = raw[i] < min ? min : (raw[i] / rest) * room;
    arcs.push({ level, n: counts[level], start: at, len });
    at += len;
  });
  return arcs;
}

/** The arcs with the risks to come as a fourth, hatched one: the ring of the tile says every count, the centre only what is to handle. */
export function ringArcsWithUpcoming(counts: FleetCounts, min = 0.08): (Omit<RingArc, 'level'> & { level: RingLevel | 'upcoming' })[] {
  const levels = [...LEVELS, 'upcoming'] as const;
  const used = levels.filter((l) => counts[l] > 0);
  const total = used.reduce((a, l) => a + counts[l], 0);
  if (total === 0) return [];
  const raw = used.map((l) => counts[l] / total);
  const low = raw.filter((r) => r < min).length;
  const rest = raw.filter((r) => r >= min).reduce((a, r) => a + r, 0);
  const room = 1 - low * min;
  let at = 0;
  return used.map((level, i) => {
    const len = raw[i] < min ? min : (raw[i] / rest) * room;
    const arc = { level, n: counts[level], start: at, len };
    at += len;
    return arc;
  });
}

/** The brokers drawn as racks (one case per broker): `racks` columns of at most `maxPer` cases, laid out in a 48 x 48 box. */
export interface BrokerCell {
  x: number;
  y: number;
  w: number;
  h: number;
}
export interface BrokerGrid {
  racks: { x: number; w: number; cells: BrokerCell[] }[];
}
export function brokerGrid(brokers: number, racks: number, maxPer = 12): BrokerGrid {
  const n = Math.max(0, Math.min(brokers, 120));
  const r = Math.max(1, Math.min(racks || 1, n || 1, 6));
  const per = Math.max(1, Math.min(maxPer, Math.ceil(n / r)));
  const fw = Math.min(16, (44 - (r - 1) * 3) / r);
  const x0 = (48 - (r * fw + (r - 1) * 3)) / 2;
  const uh = Math.max(1.6, Math.min(7, (38 - (per - 1) * 1.6) / per));
  const out: BrokerGrid = { racks: [] };
  let left = n;
  for (let i = 0; i < r; i++) {
    const x = x0 + i * (fw + 3);
    const k = Math.min(per, i === r - 1 ? left : Math.ceil(left / (r - i)));
    left -= k;
    out.racks.push({ x, w: fw, cells: Array.from({ length: k }, (_, u) => ({ x: x + 2, y: 7 + u * (uh + 1.6), w: fw - 4, h: uh })) });
  }
  return out;
}
