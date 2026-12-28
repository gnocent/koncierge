// Layout of the miniature of a cluster (racks → hosts → brokers), pure: the same topology and width
// give the same boxes, so that nothing overlaps and the tests can say so.
import type { FleetTopology } from './api/home.ts';
import { DISK_WARN, brokerDisk, level } from './limits.ts';

export const MAX_BROKERS = 60;
export const MAX_RACKS = 6;
export const MIN_CELL = 7;
const MAX_CELL = 30;
const MAX_CONTENT = 76;
const PAD = 6;
const GAP = 8;
const G = 4;
const LABEL = 15;
const TOP = 3;

export type BrokerState = 'ok' | 'hot' | 'full' | 'off';

/** A broker cell, or a « +n » cell (`more`) standing for the brokers that are not drawn. */
export interface MiniCell {
  x: number;
  y: number;
  size: number;
  id?: number;
  state?: BrokerState;
  disk?: number;
  more?: number;
}
export interface MiniHost { name: string; x: number; y: number; w: number; h: number; cells: MiniCell[] }
export interface MiniRack { name: string; x: number; y: number; w: number; h: number; hosts: MiniHost[] }
export interface MiniLayout {
  width: number;
  height: number;
  racks: MiniRack[];
  /** Bottom edge of the racks (the flow crosses them, it has no band of its own). */
  ribbon: { y: number; h: number };
  /** Vertical middle of the racks, where the flow « produced → read » crosses them. */
  flowY: number;
  brokers: number;
  offline: number;
  /** Brokers that are not plainly healthy: offline, hot disk or nearly full disk. */
  watch: number;
}

/** The disk of a broker is judged as its problem is: from the objective of its cluster (a share, 0 to 1), severe from the common level. */
export function brokerState(b: { online: boolean; disk?: number }, objective: number = DISK_WARN): BrokerState {
  if (!b.online) return 'off';
  if (b.disk === undefined) return 'ok';
  const l = level(b.disk / 100, brokerDisk(objective));
  return l === 'bad' ? 'full' : l === 'warn' ? 'hot' : 'ok';
}

type Item = { id: number; online: boolean; disk?: number } | { more: number };
type HostIn = { name: string; items: Item[] };

/** Reduces the topology to at most MAX_RACKS racks and MAX_BROKERS cells: the rest becomes « +n » cells. */
function reduce(topology: FleetTopology): { name: string; hosts: HostIn[] }[] {
  let racks = topology.racks.map((r) => ({ name: r.name, hosts: r.hosts.map((h) => ({ name: h.name, items: h.brokers as Item[] })) }));
  const count = (r: { hosts: HostIn[] }) => r.hosts.reduce((n, h) => n + h.items.length, 0);
  if (racks.length > MAX_RACKS) {
    const rest = racks.slice(MAX_RACKS - 1).reduce((n, r) => n + count(r), 0);
    racks = [...racks.slice(0, MAX_RACKS - 1), { name: '', hosts: [{ name: '', items: [{ more: rest }] }] }];
  }
  const total = racks.reduce((n, r) => n + count(r), 0);
  if (total <= MAX_BROKERS) return racks;
  return racks.map((r) => {
    const n = count(r);
    const keep = Math.max(1, Math.floor((MAX_BROKERS * n) / total));
    if (n <= keep) return r;
    let left = keep - 1;
    const hosts: HostIn[] = [];
    for (const h of r.hosts) {
      if (left <= 0) break;
      const items = h.items.slice(0, left);
      left -= items.length;
      hosts.push({ name: h.name, items });
    }
    hosts[hosts.length - 1].items.push({ more: n - (keep - 1) });
    return { name: r.name, hosts };
  });
}

export function layoutMiniature(topology: FleetTopology, width = 300, objective: number = DISK_WARN, maxCell = MAX_CELL, maxContent = MAX_CONTENT): MiniLayout {
  const racks = reduce(topology);
  const R = Math.max(1, racks.length);
  const named = racks.some((r) => r.name !== '');
  const rw = (width - 2 * PAD - (R - 1) * GAP) / R;
  const head = named ? LABEL : 6;
  const bw = rw - 14;
  const colsOf = (s: number, n: number) => {
    const max = Math.max(1, Math.floor((bw + G) / (s + G)));
    const rows = Math.ceil(n / max);
    return { rows, cols: Math.ceil(n / rows) };
  };
  const contentH = (s: number, hosts: HostIn[]) => hosts.reduce((sum, ho) => sum + colsOf(s, ho.items.length).rows * (s + G) - G + 6, 0) + (hosts.length - 1) * G;
  let s = maxCell;
  while (s > MIN_CELL && racks.some((r) => contentH(s, r.hosts) > maxContent)) s--;
  const content = Math.max(...racks.map((r) => contentH(s, r.hosts)));
  const rackH = head + content + 8;
  let offline = 0;
  let brokers = 0;
  let watch = 0;
  for (const r of topology.racks) for (const h of r.hosts) for (const b of h.brokers) { brokers++; if (!b.online) offline++; if (brokerState(b, objective) !== 'ok') watch++; }
  const out: MiniRack[] = racks.map((r, ri) => {
    const x = PAD + ri * (rw + GAP);
    let y = TOP + head + (content - contentH(s, r.hosts)) / 2;
    const hosts = r.hosts.map((h) => {
      const { rows, cols } = colsOf(s, h.items.length);
      const hh = rows * (s + G) - G + 6;
      const box: MiniHost = {
        name: h.name, x: x + 4, y, w: rw - 8, h: hh,
        cells: h.items.map((it, i) => {
          const row = Math.floor(i / cols);
          const inRow = Math.min(cols, h.items.length - row * cols);
          const rowW = inRow * (s + G) - G;
          const c = { x: x + (rw - rowW) / 2 + (i % cols) * (s + G), y: y + 3 + row * (s + G), size: s };
          return 'more' in it ? { ...c, more: it.more } : { ...c, id: it.id, state: brokerState(it, objective), disk: it.disk };
        }),
      };
      y += hh + G;
      return box;
    });
    return { name: r.name, x, y: TOP, w: rw, h: rackH, hosts };
  });
  const bottom = TOP + rackH;
  return { width, height: bottom + TOP, racks: out, ribbon: { y: bottom, h: 0 }, flowY: TOP + head + content / 2, brokers, offline, watch };
}

/** Last measured value of a series (null = hole), or undefined when it has none. */
export function lastRate(series: (number | null)[] | undefined): number | undefined {
  if (!series) return undefined;
  for (let i = series.length - 1; i >= 0; i--) if (series[i] !== null) return series[i] as number;
  return undefined;
}

/** Thickness of a ribbon end for a rate in msg/s: logarithmic, from 1.5 to about 14. */
export function ribbonWidth(rate: number | undefined): number {
  return rate === undefined ? 1.5 : 1.5 + 3.1 * Math.log10(1 + Math.max(0, rate));
}
