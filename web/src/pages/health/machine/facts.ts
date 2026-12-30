// The facts that the Health tab of a host draws and says: its disks, what each of its brokers writes and gives back, the processor, the
// memory, the disk and the network. Pure: no Svelte, no DOM, no clock. A measure that is not known is null, never 0. Times are in ms.
import { firstMeasure, hoursRead } from '../../../lib/groupSay.ts';
import type { Grid } from '../../../lib/api/flow.ts';
import type { DiskItem } from '../../../lib/api/health.ts';
import type { BrokerDetail, LogDir, MetricsAnswer } from '../../../lib/api/home.ts';
import { LOAD_THRESHOLDS } from '../../../lib/brokerHealth.svelte.ts';
import { level, mountDisk, type Level } from '../../../lib/limits.ts';
import { fullSoon } from '../../../lib/fullDay.ts';
import { isrPeak, type IsrPeak } from './isrPeak.ts';

export type Cells = (number | null)[];

export interface Disk {
  /** What names the disk on the screen and in the address: its path, with its broker when another writes on the same path and no agent tells the mounts. */
  item: string;
  /** The mount point of the host, or the log directory when no agent tells the mounts. */
  path: string;
  /** null: the system disk, said by the screen. */
  name: string | null;
  /** The brokers that write on it. */
  brokers: number[];
  used: number | null;
  /** The last share of the cells, for a disk whose share of now is not known. */
  last: number | null;
  size: number | null;
  free: number | null;
  cells: Cells;
  takenDay: number | null;
  /** The soonest date it is full (within 60 days), by the last day or by the last 7; null at a past date. */
  fullAt: number | null;
  fullByDay: number | null;
  fullByWeek: number | null;
  overSince: number | null;
  overBefore: boolean;
  /** With `overBefore`, the first measure (ms) when it is less than a week old. */
  overFrom: number | null;
  level: Level | null;
}

export interface Flow {
  id: number;
  in: Cells;
  out: Cells;
  nowIn: number | null;
  nowOut: number | null;
  estimated: boolean;
  /** The columns of `in` and of `out` that are floors, and whether `nowIn` and `nowOut` are. */
  partialIn: number[];
  partialOut: number[];
  nowInPartial: boolean;
  nowOutPartial: boolean;
}

export interface Hot {
  what: 'cpu' | 'mem';
  from: number;
  /** null: still over. */
  to: number | null;
  peak: number;
}

export interface Facts {
  host: string;
  /** No agent is declared on the cluster. */
  none: boolean;
  /** An agent is declared and the reading of its measures failed. */
  unread: boolean;
  partial: boolean;
  /** The agent is silent; `since` null when that date is not known. */
  mute: { since: number | null } | null;
  disks: Disk[];
  /** The brokers of the host, the one that writes most first. */
  brokers: Flow[];
  cpu: { cells: Cells; now: number | null };
  mem: { cells: Cells; now: number | null };
  written: Cells;
  read: Cells;
  received: Cells;
  sent: Cells;
  /** null as soon as one broker is not measured: a part is not the whole. */
  nowIn: number | null;
  nowOut: number | null;
  /** One broker at least reads a floor. */
  nowInPartial: boolean;
  nowOutPartial: boolean;
  devices: string[];
  nics: string[];
  /** The most replicas of the brokers of the host out of the ISR at once, over the period, and its length in hours. */
  isr: { max: number; hours: number } | null;
  /** The hour of that maximum, and of the return to 0; null when nothing was out of the ISR. */
  isrPeak: IsrPeak | null;
  /** The date of the view (ms): what a time of another day is told against. */
  now: number;
  /** The last stretch of the period over what the processor or the memory bears. */
  hot: Hot | null;
}

export interface Input {
  host: string;
  brokers: Pick<BrokerDetail, 'id' | 'log_dirs' | 'largest_topics'>[];
  /** The first capture kept of the cluster, ms. */
  began?: number;
  /** null: the cluster has no agent (`no_metrics`). */
  metrics: MetricsAnswer | null;
  /** The reading of the measures failed and none was kept. */
  unread?: boolean;
  /** Another reading of the first pass failed. */
  partial?: boolean;
  /** `host_metric`, keys `host|metric|item`. */
  hostGrid: Grid | null;
  /** Keys `id|bytes_in` and `id|bytes_out`; the ids of `estimated` come from `broker_est`. */
  flows: Grid | null;
  estimated: number[];
  /** `broker_disk_ratio`, keys `id`: the fullest directory of each broker. */
  ratio: Grid | null;
  /** `broker_out_of_isr`, keys `id`. */
  isr: Grid | null;
  disks: DiskItem[] | null;
  /** undefined: live. */
  at: number | undefined;
  now: number;
  /** The objective of filling of the disks of the cluster (0 to 1): it judges a file system that holds a log directory. Default 85 %. */
  objective?: number;
}


const row = (g: Grid | null, key: string) => g?.rows.find((r) => r.key === key);
const lastKnown = (l: Cells): number | null => l.filter((v) => v !== null).at(-1) ?? null;
/** The value of now of a row: what the server gives, else its last column. */
const nowOf = (g: Grid | null, key: string): number | null => {
  const r = row(g, key);
  return r?.now !== undefined ? r.now : (r?.cells.at(-1) ?? null);
};
/** Column by column; null where nothing is measured. */
const sum = (rows: Cells[], cols: number): Cells =>
  Array.from({ length: cols }, (_, i) => rows.reduce<number | null>((a, r) => (r[i] === null || r[i] === undefined ? a : (a ?? 0) + r[i]!), null));
const whole = (values: (number | null)[]): number | null =>
  values.length && values.every((v) => v !== null) ? values.reduce<number>((a, v) => a + v!, 0) : null;

const under = (dir: string, mount: string) => mount === '/' || dir === mount || dir.startsWith(`${mount}/`);
const ratioOf = (d: LogDir | undefined): number | null => (d && d.total > 0 && d.usable >= 0 ? 1 - d.usable / d.total : null);

function disksOf(i: Input, none: boolean, mute: boolean): Disk[] {
  const dirs = i.brokers.flatMap((b) => b.log_dirs ?? []);
  const metric = (name: string, item: string) => i.metrics?.items.find((x) => x.metric === name && x.item === item)?.value ?? null;
  let mounts = (i.metrics?.items ?? []).filter((x) => x.metric === 'fs_used_ratio' && x.item).map((x) => x.item!);
  const byAgent = mounts.length > 0;
  if (!byAgent) mounts = [...new Set(dirs.map((d) => d.dir))];
  // A directory is on the deepest mount that holds it.
  const mountOf = (dir: string) => (byAgent ? mounts.filter((m) => under(dir, m)).sort((a, b) => b.length - a.length)[0] : dir);
  const short = (m: string) => m.split('/').filter(Boolean).at(-1) ?? '';
  // Without an agent nothing says that one path is one disk: each broker that uses it keeps its own.
  const places = mounts.flatMap((path) => {
    const on = byAgent ? [] : [...new Set(dirs.filter((d) => d.dir === path).map((d) => d.broker))];
    return on.length > 1 ? on.map((broker) => ({ path, broker: broker as number | undefined })) : [{ path, broker: undefined }];
  });
  const out = places.map(({ path, broker }): Disk => {
    const item = broker === undefined ? path : `${path}#${broker}`;
    const held = dirs.filter((d) => mountOf(d.dir) === path && (broker === undefined || d.broker === broker));
    // Brokers may share a mount: the first one that reads it says the disk.
    const dir = held.find((d) => ratioOf(d) !== null);
    const brokers = [...new Set(held.map((d) => d.broker))];
    // A silent agent, or none: the brokers still know the disk they write on.
    const fromBroker = (mute || none || !byAgent) && !!dir;
    const used = fromBroker ? ratioOf(dir) : mute || none ? null : metric('fs_used_ratio', path);
    const fullest = brokers.find((id) => {
      const all = i.brokers.find((b) => b.id === id)?.log_dirs ?? [];
      const top = [...all].sort((a, b) => (ratioOf(b) ?? -1) - (ratioOf(a) ?? -1))[0];
      return !!top && mountOf(top.dir) === path;
    });
    const hostCells = row(i.hostGrid, `${i.host}|fs_used_ratio|${path}`)?.cells;
    const cells = hostCells ?? (fullest === undefined ? [] : (row(i.ratio, String(fullest))?.cells ?? []));
    const size = (fromBroker ? null : metric('fs_size_bytes', path)) ?? (dir && dir.total > 0 ? dir.total : null);
    const free = (fromBroker ? dir!.usable : metric('fs_avail_bytes', path)) ?? (size !== null && used !== null ? size * (1 - used) : null);
    // The trend is the live view's alone.
    const sat = i.at === undefined
      ? (i.disks?.find((s) => s.scope === 'host' && s.name === i.host && s.item === path) ??
        i.disks?.find((s) => s.scope === 'broker' && held.some((d) => String(d.broker) === s.name && d.dir === s.item)))
      : undefined;
    const soon = (t: number | undefined) => fullSoon(t, i.now) ?? null;
    const fullByDay = soon(sat?.full_at_day);
    const fullByWeek = soon(sat?.full_at);
    return {
      item,
      path,
      name: broker !== undefined ? `broker ${broker} · ${short(path) || '/'}` : path === '/' ? null : mounts.filter((m) => short(m) === short(path)).length > 1 ? path : short(path),
      brokers,
      used,
      last: lastKnown(cells),
      size,
      free,
      cells,
      takenDay: sat?.taken_day ?? null,
      fullAt: soon(sat?.full_on),
      fullByDay,
      fullByWeek,
      overSince: sat?.over_since ?? null,
      overBefore: !!sat?.over_before,
      overFrom: sat?.over_before ? firstMeasure(i.began, i.now) : null,
      level: used === null ? null : level(used, mountDisk(brokers.length > 0, i.objective)),
    };
  });
  // Those of the brokers first, then the others.
  return out.sort((a, b) => Number(!a.brokers.length) - Number(!b.brokers.length) || a.item.localeCompare(b.item, 'en', { numeric: true }));
}

/** The stretch the server found over 85 % on the minutes of the row (it is not read on the columns, that fold 15 minutes or more). */
function hotOf(what: 'cpu' | 'mem', key: string, grid: Grid | null): Hot | null {
  const hot = row(grid, key)?.hot;
  return hot ? { what, from: hot.from * 1000, to: hot.to === undefined ? null : hot.to * 1000, peak: hot.peak } : null;
}

export function facts(i: Input): Facts {
  const unread = !!i.unread;
  const none = !unread && i.metrics === null;
  const state = i.metrics?.state;
  const mute = state && state.tried && !state.ok ? { since: state.since ?? state.ok_at ?? null } : null;
  const cols = i.hostGrid?.cols ?? i.flows?.cols ?? 0;
  const of = (metric: string) => (i.hostGrid?.rows ?? []).filter((r) => r.key.startsWith(`${i.host}|${metric}|`));
  const summed = (metric: string) => sum(of(metric).map((r) => r.cells), cols);
  const items = (metric: string) => of(metric).map((r) => r.key.split('|')[2]).filter(Boolean);
  const load = (grid: string, metric = grid) => ({
    cells: row(i.hostGrid, `${i.host}|${grid}|`)?.cells ?? [],
    now: mute || none || unread ? null : (i.metrics!.items.find((x) => x.metric === metric)?.value ?? null),
  });
  const brokers = i.brokers
    .map(({ id }): Flow => ({
      id,
      in: row(i.flows, `${id}|bytes_in`)?.cells ?? [],
      out: row(i.flows, `${id}|bytes_out`)?.cells ?? [],
      nowIn: nowOf(i.flows, `${id}|bytes_in`),
      nowOut: nowOf(i.flows, `${id}|bytes_out`),
      estimated: i.estimated.includes(id),
      partialIn: row(i.flows, `${id}|bytes_in`)?.partial ?? [],
      partialOut: row(i.flows, `${id}|bytes_out`)?.partial ?? [],
      nowInPartial: !!row(i.flows, `${id}|bytes_in`)?.now_partial,
      nowOutPartial: !!row(i.flows, `${id}|bytes_out`)?.now_partial,
    }))
    .sort((a, b) => (b.nowIn ?? -1) - (a.nowIn ?? -1) || a.id - b.id);
  const isrRows = (i.isr?.rows ?? []).filter((r) => i.brokers.some((b) => String(b.id) === r.key));
  const isrSums = sum(isrRows.map((r) => r.cells), i.isr?.cols ?? 0);
  const out = isrSums.filter((v): v is number => v !== null);
  const cpu = load('cpu_busy');
  const mem = load('memory_used_ratio');
  const stretches = [hotOf('cpu', `${i.host}|cpu_busy|`, i.hostGrid), hotOf('mem', `${i.host}|memory_used_ratio|`, i.hostGrid)].filter((h): h is Hot => h !== null);
  return {
    host: i.host,
    none,
    unread,
    partial: !!i.partial,
    mute,
    disks: disksOf(i, none, !!mute),
    brokers,
    cpu,
    mem,
    written: summed('disk_written_bytes'),
    read: summed('disk_read_bytes'),
    received: summed('net_receive_bytes'),
    sent: summed('net_transmit_bytes'),
    nowIn: whole(brokers.map((b) => b.nowIn)),
    nowOut: whole(brokers.map((b) => b.nowOut)),
    nowInPartial: brokers.some((b) => b.nowInPartial),
    nowOutPartial: brokers.some((b) => b.nowOutPartial),
    devices: items('disk_written_bytes'),
    nics: items('net_receive_bytes'),
    isr: i.isr && out.length ? { max: Math.max(...out), hours: hoursRead(i.isr, i.began, i.now) } : null,
    now: i.now,
    isrPeak: i.isr && out.length ? isrPeak(isrSums, i.isr.from, i.isr.step) : null,
    hot: stretches.find((h) => h.to === null) ?? stretches.sort((a, b) => b.to! - a.to!)[0] ?? null,
  };
}
