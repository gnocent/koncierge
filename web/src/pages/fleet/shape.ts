// The geometry of a cluster on the fleet: its racks side by side and its brokers in them, the thickness of its ribbons, the runs of its
// health band and the tone of its disks. Pure: numbers only.
import type { FleetLevelSlot, FleetTopology, FleetTopologyBroker } from '../../lib/api/home';

export interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}

export type DiskTone = 'ok' | 'warn' | 'bad' | 'unknown';
export const diskTone = (share: number | undefined): DiskTone => (share === undefined ? 'unknown' : share >= 95 ? 'bad' : share >= 85 ? 'warn' : 'ok');

export interface RackShape extends Box {
  name: string;
  brokers: (Box & { broker: FleetTopologyBroker; tone: DiskTone })[];
}

const GAP = 5, SPACE = 3, BROKER_W = 34, BROKER_H = 30;

/** The racks in a box; `top` is what their names take. In each, the grid that gives the widest brokers, a last row not full counting against it. */
export function shape(t: FleetTopology, { x, y, w, h }: Box, top = SPACE): RackShape[] {
  const rw = (w - GAP * (t.racks.length - 1)) / t.racks.length;
  return t.racks.map((r, i) => {
    const X = x + i * (rw + GAP);
    const list = r.hosts.flatMap((q) => q.brokers);
    const iw = rw - 2 * SPACE, ih = h - top - SPACE;
    let cols = 1, best = 0;
    for (let q = 1; q <= list.length; q++) {
      const size = Math.min(iw / q - SPACE, (ih / Math.ceil(list.length / q) - SPACE) * 1.25);
      if (size > best * (list.length % q ? 1.8 : 1) + 0.2) (best = size), (cols = q);
    }
    const rows = Math.ceil(list.length / cols);
    const bw = Math.max(1, Math.min(iw / cols - SPACE, BROKER_W)), bh = Math.max(1, Math.min(ih / rows - SPACE, BROKER_H));
    const x0 = X + (rw - cols * (bw + SPACE) + SPACE) / 2, y0 = y + top + (ih - rows * (bh + SPACE) + SPACE) / 2;
    return {
      name: r.name, x: X, y, w: rw, h,
      brokers: list.map((broker, j) => ({ broker, tone: diskTone(broker.disk), x: x0 + (j % cols) * (bw + SPACE), y: y0 + Math.floor(j / cols) * (bh + SPACE), w: bw, h: bh })),
    };
  });
}

/** The thickness of a ribbon, on one scale for the fleet (`most`), as the root of the rate; null when the rate is not measured. */
export function ribbon(rate: number | undefined, most: number, h: number): number | null {
  if (rate === undefined) return null;
  return rate > 0 && most > 0 ? Math.max(2, h * Math.sqrt(rate / most)) : 0;
}

export type BandTone = 'bad' | 'warn' | 'ok' | 'none';
const tone = (s: FleetLevelSlot): BandTone => (s.no_history ? 'none' : s.level === 'high' || s.level === 'unreachable' ? 'bad' : s.level === 'medium' ? 'warn' : 'ok');

/** The health band: the slots of one tone in a row are one run; `none` (no history) is hatched. */
export function runs(slots: FleetLevelSlot[], x: number, w: number): { x: number; w: number; tone: BandTone }[] {
  const cell = w / slots.length;
  const out: { x: number; w: number; tone: BandTone }[] = [];
  slots.forEach((s, i) => {
    const t = tone(s), last = out[out.length - 1];
    if (last?.tone === t) last.w = x + (i + 1) * cell - last.x;
    else out.push({ x: x + i * cell, w: cell, tone: t });
  });
  return out;
}
