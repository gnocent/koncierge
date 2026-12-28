// The facts that the Health tab of a broker draws and says: its disks, what it writes and gives back against the others, its replicas out
// of the ISR, whether it is heard. Pure: no Svelte, no DOM, no clock. A measure that is not known is null, never 0. Times are in ms.
import { firstMeasure, hoursRead } from '../../../lib/groupSay.ts';
import type { Grid } from '../../../lib/api/flow.ts';
import type { BrokerChange, DiskItem } from '../../../lib/api/health.ts';
import type { BrokerDetail, BrokerLot, LogDir, LotCell, LotMeasureId, ObjectLevel } from '../../../lib/api/home.ts';
import { fullFirst } from '../../../lib/diskFull.ts';
import { brokerDisk, level, type Level } from '../../../lib/limits.ts';
import { fullSoon } from '../../../lib/fullDay.ts';

export interface Disk {
  /** The log directory; empty when only the series of the fullest one is known. */
  dir: string;
  /** null: the only disk of the broker. */
  name: string | null;
  used: number | null;
  size: number | null;
  free: number | null;
  replicas: number | null;
  led: number | null;
  offline: boolean;
  takenDay: number | null;
  /** The soonest date it is full (within 60 days), by the last day or by the last 7; null at a past date. */
  fullAt: number | null;
  overSince: number | null;
  overBefore: boolean;
  /** With `overBefore`, the first measure (ms) when it is less than a week old. */
  overFrom: number | null;
  level: Level | null;
}

export interface Isr {
  /** Replicas out of the ISR now. */
  now: number;
  /** The most at once over the period, and its length in hours; null when the series is not read. */
  max: number | null;
  hours: number | null;
  /** Since when they are out, when they still are. */
  since: number | null;
  /** Hours they have been out at least, when the start of the episode was not seen. */
  longer?: number;
  /** The last stretch of the period that ended. */
  back: { from: number; to: number; max: number } | null;
  /** The most the journal tells, and when that stretch began. */
  peak?: { max: number; at: number };
}

export interface Facts {
  id: number;
  /** null: it answers. `since` null when that date is not known. */
  lost: { since: number | null; /** Still running, set aside by the controller. */ fenced?: boolean } | null;
  /** It answers and carries no replica. */
  empty: boolean;
  /** The collection set it aside: what is told are its last values. */
  stale: { since: number; values: number | null } | null;
  /** No agent is declared on the cluster. */
  none: boolean;
  mute: { since: number | null } | null;
  disks: Disk[];
  written: LotCell | null;
  read: LotCell | null;
  /** Its part of what the brokers write, 0 to 1. */
  share: number | null;
  /** Enough brokers are counted for one to stand out. */
  compared: boolean;
  /** The measure on which it stands out the most. */
  uneven: { measure: LotMeasureId; times: number } | null;
  isr: Isr;
  /** The present of the view (ms). */
  now: number;
  /** Live only. */
  ledLag: number | null;
  deleted: number | null;
}

export interface Input {
  id: number;
  broker: Pick<BrokerDetail, 'lost' | 'fenced' | 'stale_since' | 'values_at' | 'out_of_isr' | 'log_dirs' | 'led_lag' | 'leaders' | 'followers' | 'deleted_rate'> & { level?: ObjectLevel };
  /** `/brokers/lot?by=broker`; null while not read. */
  lot: BrokerLot | null;
  agents: boolean;
  /** `broker_disk_ratio` and `broker_out_of_isr`, keys `id`. */
  ratio: Grid | null;
  isr: Grid | null;
  /** What its journal tells of the period, to the second; null when not read. */
  changes?: BrokerChange[] | null;
  /** The first capture kept of the cluster, ms. */
  began?: number;
  disks: DiskItem[] | null;
  /** The limit from which a disk of the cluster is over, 0 to 1. */
  objective: number;
  /** undefined: live. */
  at: number | undefined;
  now: number;
}


const cellsOf = (g: Grid | null, key: string) => g?.rows.find((r) => r.key === key)?.cells ?? [];
const ratioOf = (d: LogDir): number | null => (d.total > 0 && d.usable >= 0 && !d.offline ? 1 - d.usable / d.total : null);

function disksOf(i: Input): Disk[] {
  const limits = brokerDisk(i.objective);
  const dirs = i.broker.log_dirs ?? [];
  const last = cellsOf(i.ratio, String(i.id)).filter((v) => v !== null).at(-1) ?? null;
  const short = (p: string) => p.split('/').filter(Boolean).at(-1) ?? p;
  const one = (d: LogDir | null): Disk => {
    // Without the directories of the date, the series says the fullest one.
    const used = d ? ratioOf(d) : last;
    const sat = i.at === undefined && d ? i.disks?.find((s) => s.scope === 'broker' && s.name === String(i.id) && s.item === d.dir) : undefined;
    const full = fullSoon(fullFirst(sat), i.now);
    return {
      dir: d?.dir ?? '',
      name: !d || dirs.length < 2 ? null : dirs.filter((x) => short(x.dir) === short(d.dir)).length > 1 ? d.dir : short(d.dir),
      used,
      size: d && d.total > 0 ? d.total : null,
      free: d && used !== null ? d.usable : null,
      replicas: d?.replicas ?? null,
      led: d?.led ?? null,
      offline: !!d?.offline,
      takenDay: sat?.taken_day ?? null,
      fullAt: full ?? null,
      overSince: sat?.over_since ?? null,
      overBefore: !!sat?.over_before,
      overFrom: sat?.over_before ? firstMeasure(i.began, i.now) : null,
      level: used === null ? null : level(used, limits),
    };
  };
  if (dirs.length) return [...dirs].sort((a, b) => a.dir.localeCompare(b.dir, 'en', { numeric: true })).map(one);
  return last === null ? [] : [one(null)];
}

/** The journal first: the series keeps one count in five minutes, and a restart of a minute falls between two of them. */
function isrOf(i: Input): Isr {
  const told = (i.changes ?? []).filter((c) => c.kind === 'isr' && c.partitions_max);
  const top = [...told].sort((a, b) => b.partitions_max! - a.partitions_max!)[0];
  const seen = { ...isrSeen(i), ...(top ? { peak: { max: top.partitions_max!, at: top.from } } : {}) };
  const max = told.length ? Math.max(seen.max ?? 0, seen.now, ...told.map((c) => c.partitions_max!)) : seen.max;
  if (seen.now > 0) {
    const going = told.find((c) => c.to === undefined && !c.before);
    return going ? { ...seen, max, since: going.from, longer: undefined } : { ...seen, max };
  }
  const ended = told.filter((c) => c.to !== undefined).sort((a, b) => b.to! - a.to!)[0];
  return { ...seen, max, back: ended ? { from: ended.from, to: ended.to!, max: ended.partitions_max! } : seen.back };
}

function isrSeen(i: Input): Isr {
  const g = i.isr;
  const cells = cellsOf(g, String(i.id));
  const now = i.broker.out_of_isr;
  const known = cells.filter((v): v is number => v !== null);
  const max = known.length ? Math.max(now, ...known) : null;
  const out: Isr = { now, max, hours: g && known.length ? hoursRead(g, i.began, i.now) : null, since: null, back: null };
  if (!g) return out;
  let end = cells.length - 1;
  while (end >= 0 && !cells[end]) end--;
  if (end < 0) return out;
  let first = end;
  while (first > 0 && cells[first - 1]) first--;
  const when = (col: number) => (g.from + col * g.step) * 1000;
  if (now > 0) {
    // Copies that left after the last measure are not dated by an earlier episode.
    if (cells.slice(end + 1).some((v) => v !== null)) return out;
    if (first > 0 && cells[first - 1] !== null) out.since = when(first);
    else out.longer = Math.floor((i.now - when(first)) / 3_600_000) || undefined;
  }
  // A column without a measure says nothing of a return.
  else if (cells.slice(end + 1).some((v) => v === 0)) out.back = { from: when(first), to: when(end + 1), max: Math.max(...(cells.slice(first, end + 1) as number[])) };
  return out;
}

export function facts(i: Input): Facts {
  const own = i.lot?.brokers?.find((b) => b.id === i.id);
  const written = own?.cells.bytes_in ?? null;
  const all = i.lot?.brokers?.map((b) => b.cells.bytes_in?.value).filter((v): v is number => v !== undefined) ?? [];
  const total = all.reduce((a, v) => a + v, 0);
  const uneven = (Object.entries(own?.cells ?? {}) as [LotMeasureId, LotCell][])
    .filter(([, c]) => c.uneven && c.times !== undefined)
    .sort((a, b) => b[1].times! - a[1].times!)[0];
  const lost = i.broker.lost ? { since: own?.lost_since ?? null, ...(i.broker.fenced ? { fenced: true } : {}) } : null;
  return {
    id: i.id,
    lost,
    empty: !lost && i.broker.leaders + i.broker.followers === 0,
    stale: !lost && i.broker.stale_since ? { since: i.broker.stale_since, values: i.broker.values_at ?? null } : null,
    none: !i.agents,
    mute: i.agents && own?.agent?.state === 'down' ? { since: own.agent.since ?? null } : null,
    disks: disksOf(i),
    written,
    read: own?.cells.bytes_out ?? null,
    share: written && total > 0 ? written.value / total : null,
    compared: i.lot?.measures.find((m) => m.id === 'bytes_in')?.median !== undefined,
    uneven: uneven ? { measure: uneven[0], times: uneven[1].times! } : null,
    isr: isrOf(i),
    now: i.now,
    ledLag: i.at === undefined ? (i.broker.led_lag ?? null) : null,
    deleted: i.at === undefined ? (i.broker.deleted_rate ?? null) : null,
  };
}
