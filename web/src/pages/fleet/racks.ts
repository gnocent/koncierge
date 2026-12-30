// A cluster as boxes in boxes: its racks side by side, the machines in them, the brokers in the machines. Pure: numbers and keys, no SVG;
// the cut of a name to a width is given. Tight (small and middle cards) or whole (big card: whole names, numbers and a gauge on each broker).
import { diskTone } from '../../lib/limits.ts';
import type { FleetTopology } from '../../lib/api/home';
import { shorten } from './cards.ts';
import type { Size } from './cards.ts';

/** `down`: stopped. Else the tone of its disk by the objective of the cluster; `ok` is the colour of its rack. */
export type BrokerTone = 'ok' | 'warn' | 'bad' | 'down';

export interface BrokerBox {
  id: number;
  online: boolean;
  disk?: number;
  tone: BrokerTone;
  x: number;
  y: number;
  /** The side of its square. */
  z: number;
  rx: number;
  /** Its number, written when the box is wide enough (whole mode, cluster read, broker up), and where. */
  label: { y: number } | null;
  /** The gauge of its disk, when the box is wider still. */
  gauge: { x: number; y: number; w: number; h: number; fill: number } | null;
}

export interface MachineBox {
  name: string;
  x: number;
  y: number;
  w: number;
  h: number;
  rx: number;
}

export interface RackBox {
  /** Its name, whole; empty when the cluster declares none. */
  name: string;
  /** What is written on it: the name without what all share, cut to the width; null when it has no name. */
  label: string | null;
  x: number;
  y: number;
  w: number;
  h: number;
  /** Empty when the machines are folded (a broker would be under 3.3 px): the brokers are then in the rack. */
  machines: MachineBox[];
  brokers: BrokerBox[];
}

export interface Racks {
  width: number;
  height: number;
  /** No topology: the box is hatched. */
  empty: boolean;
  racks: RackBox[];
  /** « + n »: the racks that do not fit, in a box of the same height. */
  more: { n: number; x: number; y: number; w: number; h: number } | null;
}

export interface RacksOptions {
  /** The widest side of a broker, and the widest rack. */
  max?: number;
  rackMax?: number;
  whole?: boolean;
  /** The cluster is not read: no tone, no cross. */
  lost?: boolean;
  /** The share of the disk from which it turns amber, 0 to 1. */
  objective?: number;
  /** A name cut in the middle to a width. */
  fit?: (text: string, avail: number) => string;
}

/** The widest broker and rack of a card of this size and width. */
export function params(size: Size, cardWidth: number): { max: number; rackMax: number; whole: boolean } {
  if (size === 's') return { max: 11, rackMax: 48, whole: false };
  if (size === 'm') return { max: 15, rackMax: 62, whole: false };
  return { max: cardWidth > 600 ? 34 : 25, rackMax: cardWidth > 600 ? 156 : 120, whole: true };
}

interface Plan {
  s: number;
  z: number;
  mc: number;
  mr: number;
  bc: number;
  br: number;
}
const FOLD = 3.3;

/** The racks of `t` in a box of `W` by `H`. */
export function racks(t: FleetTopology | undefined, W: number, H: number, { max = 11, rackMax = 48, whole = false, lost = false, objective, fit = (s) => s }: RacksOptions = {}): Racks {
  // A rack or a machine with no broker has nothing to draw.
  const list = (t?.racks ?? []).map((r) => ({ ...r, hosts: r.hosts.filter((h) => h.brokers.length) })).filter((r) => r.hosts.length);
  const none: Racks = { width: W, height: H, empty: true, racks: [], more: null };
  if (!list.length) return none;
  const named = list.some((r) => r.name);
  const G = list.length > 4 ? 3 : whole ? 8 : 4;
  const fits = Math.max(2, Math.floor((W - 1 + G) / ((whole ? 44 : 17) + G)));
  const names = whole ? list.map((r) => r.name) : shorten(list.map((r) => r.name));
  let R = list, more = 0;
  if (named && R.length > fits) {
    more = R.length - fits + 1;
    R = R.slice(0, fits - 1);
  }
  const C = R.length + (more ? 1 : 0), B = whole ? 2.5 : 1.5, P = whole ? 4 : 2.5;
  let rw = Math.min(rackMax, (W - 1 - G * (C - 1)) / C);
  const T = named && rw >= 15 ? 14 : 3, iw = rw - 6, ih = H - T - 4;
  // The grid of machines and the grid of brokers in each machine that give the widest brokers, a last row not full counting against it.
  const pose = (r: (typeof R)[number]): Plan => {
    const M = r.hosts.length, N = Math.max(...r.hosts.map((h) => h.brokers.length));
    let best: Plan | null = null;
    for (let mc = 1; mc <= M; mc++) {
      const mr = Math.ceil(M / mc), cw = (iw - 3 * (mc - 1)) / mc, ch = (ih - 3 * (mr - 1)) / mr;
      for (let bc = 1; bc <= N; bc++) {
        const br = Math.ceil(N / bc);
        const z = Math.min(max, (cw - 2 * P - B * (bc - 1)) / bc, (ch - 2 * P - B * (br - 1)) / br);
        const s = z * (N % bc ? 0.7 : 1) * (M % mc ? 0.85 : 1) - Math.abs(bc - br) * 0.02;
        if (!best || s > best.s) best = { s, z, mc, mr, bc, br };
      }
    }
    return best!;
  };
  let L = R.map(pose);
  let z = Math.min(...L.map((l) => l.z));
  const folded = z < FOLD;
  if (folded) {
    L = R.map((r) => {
      const N = r.hosts.reduce((a, h) => a + h.brokers.length, 0);
      let best: Plan | null = null;
      for (let bc = 1; bc <= N; bc++) {
        const br = Math.ceil(N / bc), v = Math.min(max, (iw - B * (bc - 1)) / bc, (ih - B * (br - 1)) / br);
        if (!best || v > best.z) best = { s: v, z: v, bc, br, mc: 1, mr: 1 };
      }
      return best!;
    });
    z = Math.min(...L.map((l) => l.z));
  }
  z = Math.floor(z * 2) / 2 || z;
  const pad = folded ? 0 : P;
  const dim = L.map((l) => {
    const mw = l.bc * z + B * (l.bc - 1) + 2 * pad, mh = l.br * z + B * (l.br - 1) + 2 * pad;
    return { mw, mh, w: l.mc * mw + 3 * (l.mc - 1), h: l.mr * mh + 3 * (l.mr - 1) };
  });
  if (whole) rw = Math.min(rw, Math.max(...dim.map((d) => d.w)) + 26);
  const hh = Math.min(H - 1, T + Math.max(...dim.map((d) => d.h)) + 4), tw = C * rw + G * (C - 1);
  const x0 = W - tw - 0.5 > 0 ? (whole ? (W - tw) / 2 : W - tw - 0.5) : 0.5, y0 = whole ? 0 : (H - hh) / 2;
  const rx = Math.min(4, z * 0.22);
  const box = (b: { id: number; online: boolean; disk?: number }, x: number, y: number): BrokerBox => {
    const tone: BrokerTone = !b.online ? 'down' : b.disk === undefined ? 'ok' : diskTone(b.disk / 100, objective) || 'ok';
    const up = b.online && !lost;
    const gauge = whole && up && z >= 20 && b.disk !== undefined;
    const bar = Math.max(5, z * 0.2);
    return {
      id: b.id, online: b.online, disk: b.disk, tone, x, y, z, rx,
      label: whole && up && z >= 17 ? { y: y + z / 2 + (gauge ? 2 : 4.2) } : null,
      gauge: gauge ? { x: x + z * 0.16, y: y + z - bar, w: z * 0.68, h: Math.max(2.5, z * 0.09), fill: Math.max(1.5, (z * 0.68 * (b.disk ?? 0)) / 100) } : null,
    };
  };
  const out = R.map((r, j): RackBox => {
    const l = L[j], d = dim[j], x = x0 + j * (rw + G);
    const cx = x + (rw - d.w) / 2, cy = y0 + T + (hh - T - 4 - d.h) / 2 + 1;
    const label = T > 3 && r.name ? fit(names[j], rw - 3) : null;
    const machines: MachineBox[] = [], brokers: BrokerBox[] = [];
    if (folded) {
      r.hosts.flatMap((h) => h.brokers).forEach((b, i) => brokers.push(box(b, cx + (i % l.bc) * (z + B), cy + Math.floor(i / l.bc) * (z + B))));
    } else {
      r.hosts.forEach((h, m) => {
        const mx = cx + (m % l.mc) * (d.mw + 3), my = cy + Math.floor(m / l.mc) * (d.mh + 3);
        machines.push({ name: h.name, x: mx, y: my, w: d.mw, h: d.mh, rx: Math.min(5, z * 0.3 + 1) });
        h.brokers.forEach((b, i) => brokers.push(box(b, mx + P + (i % l.bc) * (z + B), my + P + Math.floor(i / l.bc) * (z + B))));
      });
    }
    return { name: r.name, label, x, y: y0, w: rw, h: hh, machines, brokers };
  });
  return { width: W, height: whole ? hh + 1 : H, empty: false, racks: out, more: more ? { n: more, x: x0 + R.length * (rw + G), y: y0, w: rw, h: hh } : null };
}
