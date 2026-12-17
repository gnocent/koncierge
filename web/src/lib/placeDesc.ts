// The Description of a rack and of a machine: what its loss would cost, its machines, its disks. Pure: no rune, no text, no clock, no network.
// A value that is not known is `null`, never 0.
import type { ExposedTopic, Exposure, MapBroker, MapMachine } from './api/home';
import type { Tone } from './brokerFilBand.ts';
import type { PlaceFs } from './placeFilBand.ts';

// ---- What the loss would cost

export interface LossTile { key: 'leaders' | 'minIsr' | 'offline' | 'groups'; value: number | null; tone: Tone }
export interface LossBlock {
  name: string;
  /** Partitions touched: the largest of the counts of the topic. */
  touched: number;
  /** Share of the touched partitions that fall under the min ISR, 0 to 1. */
  minIsrShare: number;
}
export interface LossModel {
  tiles: LossTile[];
  blocks: LossBlock[];
  /** Topics touched that the list does not draw (`topics_total` minus the blocks); 0 when unknown. */
  rest: number;
}

const tone = (n: number | null, t: Tone): Tone => (n !== null && n > 0 ? t : '');

export function lossModel(exposure: Exposure | null, groups: number | null): LossModel {
  const e = exposure;
  const tiles: LossTile[] = [
    { key: 'leaders', value: e ? e.leaders_moved : null, tone: tone(e ? e.leaders_moved : null, 'warn') },
    { key: 'minIsr', value: e ? e.under_min_isr : null, tone: tone(e ? e.under_min_isr : null, 'bad') },
    { key: 'offline', value: e ? e.offline : null, tone: tone(e ? e.offline : null, 'bad') },
    { key: 'groups', value: groups, tone: tone(groups, 'warn') },
  ];
  const block = (x: ExposedTopic): LossBlock => {
    const touched = Math.max(x.offline, x.under_min_isr, x.under_replicated);
    return { name: x.name, touched, minIsrShare: touched > 0 ? Math.min(1, x.under_min_isr / touched) : 0 };
  };
  const blocks = (e?.topics ?? []).map(block);
  return { tiles, blocks, rest: e ? Math.max(0, e.topics_total - blocks.length) : 0 };
}

// ---- Its machines (rack)

export interface MachineRow {
  name: string;
  lost: boolean;
  /** Share of the limit, null without an agent. */
  cpu: number | null;
  ram: number | null;
  /** Occupied share of the disks of its live brokers; null when a capacity is unknown or every broker is lost. */
  disk: number | null;
}
export interface MachineRows { rows: MachineRow[]; rest: number }

export function machineRows(i: { machines: MapMachine[]; perMachine: Record<string, { cpu: number | null; ram: number | null }>; maxRows?: number }): MachineRows {
  const max = i.maxRows ?? 8;
  const rows = i.machines.slice(0, max).map((m): MachineRow => {
    const a = i.perMachine[m.name];
    const live = m.brokers.filter((b) => !b.lost);
    const known = live.length > 0 && live.every((b) => b.disk_total > 0);
    const total = known ? live.reduce((n, b) => n + b.disk_total, 0) : 0;
    const free = known ? live.reduce((n, b) => n + b.disk_usable, 0) : 0;
    return { name: m.name, lost: m.lost, cpu: a?.cpu ?? null, ram: a?.ram ?? null, disk: known ? 1 - free / total : null };
  });
  return { rows, rest: Math.max(0, i.machines.length - rows.length) };
}

// ---- Its disks (machine)

export interface DiskRow {
  /** A mount (agent) or the id of a broker (no agent). */
  mount: string | null;
  brokerId: number | null;
  /** Occupied share, null when unknown. */
  used: number | null;
  /** Capacity in bytes, null when unknown. */
  capacity: number | null;
  fullest: boolean;
  /** At or above the threshold. */
  over: boolean;
  /** Projection of the fullest one only. */
  daysLeft: number | null;
  fullAt: number | null;
}
export interface DiskRows { source: 'agent' | 'brokers'; rows: DiskRow[] }

type FsIn = PlaceFs & { capacity?: number | null };
type FsOtherIn = { mount: string; usedRatio: number | null; capacity?: number | null };

const atOrOver = (used: number | null, threshold: number) => used !== null && used >= threshold;

export function diskRows(i: { fs: FsIn | null; fsOthers: FsOtherIn[]; brokers: MapBroker[]; threshold: number }): DiskRows {
  if (i.fs || i.fsOthers.length) {
    const rows: DiskRow[] = [];
    if (i.fs) rows.push({ mount: i.fs.mount, brokerId: null, used: i.fs.usedRatio, capacity: i.fs.capacity ?? null, fullest: true, over: atOrOver(i.fs.usedRatio, i.threshold), daysLeft: i.fs.daysLeft, fullAt: i.fs.fullAt });
    // The others, fullest first (unknown last), then by mount: a stable order whatever the arrival.
    const others = [...i.fsOthers].sort((a, b) => (b.usedRatio ?? -1) - (a.usedRatio ?? -1) || a.mount.localeCompare(b.mount));
    for (const o of others) rows.push({ mount: o.mount, brokerId: null, used: o.usedRatio, capacity: o.capacity ?? null, fullest: false, over: atOrOver(o.usedRatio, i.threshold), daysLeft: null, fullAt: null });
    return { source: 'agent', rows };
  }
  const rows = i.brokers.map((b): DiskRow => {
    const known = b.disk_total > 0;
    const used = known ? 1 - b.disk_usable / b.disk_total : null;
    return { mount: null, brokerId: b.id, used, capacity: known ? b.disk_total : null, fullest: false, over: atOrOver(used, i.threshold), daysLeft: null, fullAt: null };
  });
  return { source: 'brokers', rows };
}
