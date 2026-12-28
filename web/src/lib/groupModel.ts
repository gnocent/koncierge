// The facts of a consumer group, calculated once for its six tabs: its partitions, and their sums by member, machine, topic and broker.
// Pure: no Svelte, no DOM, no clock. No sentence is written here. A figure that is not measured is null, never 0; no age is calculated again.
// Times are in seconds.
import { stopKind, type StopKind } from './groupStops.ts';
import type { CurvePoint } from './api/flow.ts';
import type { GroupDetail, GroupMember, LagGrid, LagByRow, LagGridAll, LagSums, Position } from './api/groups.ts';
import { resample, type Cells, type Win } from './fil.ts';
import { isLate, isRestless, isUndated, lagSpell, type LagSpell } from './groupFacts.ts';
import { memberLabels } from './groupFil.ts';

export interface Row {
  key: string; // `${topic}|${partition}`
  topic: string;
  partition: number;
  member: string | null;
  client: string | null;
  host: string | null;
  hostRack: string | null;
  leader: number | null;
  rack: string | null;
  commit: number | null;
  end: number | null;
  lag: number | null;
  read: number | null;
  produced: number | null;
  /** The mean size of a message of its topic, bytes; undefined when not known (a compacted topic, a past date). */
  mean?: number;
  /** Seconds; with `open`, at least that. */
  behind: number | null;
  open: boolean;
  late: boolean;
  /** Messages wait, of an age not known: neither late nor up to date. */
  undated: boolean;
  /** Offsets after the end of the log. */
  past: number;
  lost: number | null;
  lastAdvance: number | null;
  lagCells: Cells;
  producedCells: Cells;
  readCells: Cells;
  behindCells: Cells;
  lostCells: Cells;
}

/** The mean size of messages, bytes. `short`: some of them are of a topic whose size is not known, the bytes it makes are a floor. */
export interface Size { mean: number; short: boolean }

export interface Sums {
  rows: Row[];
  partitions: number;
  /** That of the messages of each side over the window, for what the rows do not say (see `sizeOf`). `one`: they all have this size, whatever the column. */
  sizes?: { read?: Size; produced?: Size; one?: boolean };
  late: number;
  /** The partitions with messages of an age not known: with one, « up to date » is not said of the whole. */
  undated: number;
  lag: number | null;
  read: number | null;
  produced: number | null;
  lost: number | null;
  /** The worst age. */
  behind: number | null;
  open: boolean;
  lagCells: Cells;
  producedCells: Cells;
  readCells: Cells;
  behindCells: Cells;
}

export interface Member extends Sums {
  id: string;
  label: string;
  client: string;
  host: string;
  rack: string | null;
  instance: string | null;
  leads: boolean;
  epoch: number | null;
}
export interface Machine extends Sums { host: string; rack: string | null; members: Member[] }
/** `family`: null when the sheet does not say it. */
export interface Topic extends Sums { name: string; family: string | null }
export interface Broker extends Sums { id: number; rack: string | null }

export interface GroupModel {
  name: string;
  now: number;
  win: Win;
  /** More than 2 h at the head were not collected: they are left out, and `since` is the first instant known: that of the first column, or of the collection inside it. */
  cut: boolean;
  since: number;
  racks: string[];
  /** The consumer group chooses its partitions itself: Kafka knows no member of it. */
  manual: boolean;
  rows: Row[];
  members: Member[];
  machines: Machine[];
  topics: Topic[];
  brokers: Broker[];
  total: Sums;
  crowd: boolean;
  /** A large group at a past date: the rows say neither their age nor their rates, the sums are those of the server. */
  past?: boolean;
  restless: boolean;
  /** Whether a rebalance stops every member: `unknown` says nothing of it. */
  stop: StopKind;
  spell: LagSpell | null;
  /** The grids are still read, or were not: absent, the columns say what there is. */
  curves?: 'reading' | 'failed';
  /** The last rebalance (s), when it is within the window of the rates: what a member reads was read in part by the one that held its partitions before. */
  turned?: number;
}

/** The window of a rate read now: the 24 last readings of the offsets, one every 15 s. */
const RATED = 360;

const DAY = 86_400;
const STEP = 900;
/** Head columns not collected are left out past this. */
const CUT = 7200;
// One collator for all: thousands of names are sorted.
const byName = new Intl.Collator(undefined, { numeric: true }).compare;

const add = (a: number, b: number) => a + b;
/** null when no term is known. */
function reduce<T>(list: T[], of: (v: T) => number | null, f: (a: number, b: number) => number): number | null {
  let out: number | null = null;
  for (const item of list) {
    const v = of(item);
    if (v !== null) out = out === null ? v : f(out, v);
  }
  return out;
}

function columns(rows: Row[], of: (r: Row) => Cells, none: Cells, f: (a: number, b: number) => number): Cells {
  const series = rows.map(of).filter((c) => c !== none);
  return series.length ? none.map((_, i) => reduce(series, (c) => c[i] ?? null, f)) : none;
}

/** `whole`: the partitions the server counts here. With more than the rows at hand (a page of the positions), no sum of them is the total. */
function sums(rows: Row[], none: Cells, whole = rows.length): Sums {
  const part = whole > rows.length;
  const of = (get: (r: Row) => number | null) => (part ? null : reduce(rows, get, add));
  return {
    rows,
    partitions: Math.max(whole, rows.length),
    late: rows.filter((r) => r.late).length,
    undated: rows.filter((r) => r.undated).length,
    lag: of((r) => r.lag),
    read: of((r) => r.read),
    produced: of((r) => r.produced),
    lost: of((r) => r.lost),
    behind: reduce(rows, (r) => r.behind, Math.max),
    open: rows.some((r) => r.open),
    lagCells: columns(rows, (r) => r.lagCells, none, add),
    producedCells: columns(rows, (r) => r.producedCells, none, add),
    readCells: columns(rows, (r) => r.readCells, none, add),
    behindCells: columns(rows, (r) => r.behindCells, none, Math.max),
  };
}

/** The mean size of the messages that partitions read, or that are produced on them, each partition by the mean size of its topic: in the
 *  column `i` of the curves, else now. Without the rates of all of them (a large consumer group), that of the whole window, as the server
 *  says it. null when it is not known. */
export function sizeOf(of: Pick<Sums, 'rows' | 'partitions' | 'sizes'>, side: 'read' | 'produced', i?: number): Size | null {
  const { rows } = of;
  if (rows.length && rows.length >= of.partitions) {
    if (rows.every((r) => r.mean === rows[0].mean)) return rows[0].mean === undefined ? null : { mean: rows[0].mean, short: false };
    let messages = 0, sum = 0, short = false;
    for (const r of rows) {
      const v = (i === undefined ? r[side] : (side === 'read' ? r.readCells : r.producedCells)[i]) ?? 0;
      messages += v;
      if (r.mean !== undefined) sum += v * r.mean;
      else short ||= v > 0;
    }
    if (messages) return sum ? { mean: sum / messages, short } : null;
  }
  return of.sizes?.[side] ?? null;
}

/** Nothing unread only because a position is past the end of the log: nothing is read there, and « 0 » would say it is up to date. */
export const pastOnly = (of: { lag: number | null; rows: { past: number }[] }): boolean => of.lag === 0 && of.rows.some((r) => r.past > 0);

/** Partitions whose lag is waited for and missing (no leader, not read): no verdict over them is good. */
export const unmeasured = (rows: Row[]): number => rows.filter((r) => r.lag === null && !r.past).length;

/**
 * The share of the lag that an object carries, from 0 to 1: of what waits on the late partitions, since the messages under way elsewhere
 * are no lag. On the totals when the server did not send every position.
 */
export function shareOfLag(of: Pick<Sums, 'rows' | 'lag'>, total: Sums): number | null {
  const waits = (rows: Row[]) => reduce(rows.filter((r) => r.late), (r) => r.lag, add);
  const all = total.rows.length === total.partitions ? waits(total.rows) : null;
  if (all) return (waits(of.rows) ?? 0) / all;
  return total.lag && of.lag !== null ? of.lag / total.lag : null;
}

function groupBy<K, T = Row>(rows: T[], key: (r: T) => K | null): Map<K, T[]> {
  const out = new Map<K, T[]>();
  for (const r of rows) {
    const k = key(r);
    if (k === null) continue;
    const l = out.get(k);
    if (l) l.push(r);
    else out.set(k, [r]);
  }
  return out;
}

type GridRow = NonNullable<LagGrid['rows']>[number];

/** The period read, ms. */
export interface Period { from: number; to: number; cols: number }

/** The columns of the reading `by=all` that stand for those of a sum. */
const servedCells = (s: LagSums, skip: number, one: boolean) => ({ lagCells: s.lag.slice(skip), producedCells: s.produced.slice(skip), readCells: s.read.slice(skip), behindCells: s.behind.slice(skip), sizes: servedSizes(s, one) });
const servedSizes = (s: LagSums, one: boolean): Sums['sizes'] => ({
  ...(s.read_size !== undefined && { read: { mean: s.read_size, short: !!s.read_size_partial } }),
  ...(s.produced_size !== undefined && { produced: { mean: s.produced_size, short: !!s.produced_size_partial } }),
  ...(one && { one }),
});

/** A window of `all` without its head, when more than 2 h of it (`first` columns) have nothing. */
function trimmed(all: Win, first: number): { win: Win; cut: boolean } {
  const cut = first !== Infinity && first > 0 && first * all.step > CUT;
  return { win: cut ? { from: all.from + first * all.step, step: all.step, cols: all.cols - first } : all, cut };
}

/** The last column of a series that is known, no more than two columns back. */
const tail = (c: Cells | undefined) => c?.at(-1) ?? c?.at(-2) ?? undefined;

/** At a past date the positions say neither their age nor their rates, and a large group has no grid: the figures of a sum are those
 * of the server, at the end of its columns. */
const servedPast = (s: LagSums) => ({ late: s.late, undated: 0, lag: s.now, read: tail(s.read) ?? null, produced: tail(s.produced) ?? null, behind: tail(s.behind) ?? null, open: !!s.open, lost: tail(s.lost) ?? null });

/** The window of the reading `by=all`: its total says where something was collected. */
function servedWindow(s: LagGridAll): { win: Win; cut: boolean } {
  let first = Infinity;
  for (const series of [s.total.lag, s.total.produced, s.total.read]) {
    const i = series.findIndex((v) => v !== null);
    if (i >= 0) first = Math.min(first, i);
  }
  return trimmed({ from: s.from, step: s.step, cols: s.hours }, first);
}

/** The columns of the grids (without one, those of the period read, or else the 24 hours before `now`), without a head of more than 2 h where nothing was collected. */
function windowOf(grids: LagGrid[], now: number, period?: Period): { win: Win; cut: boolean } {
  const g = grids[0];
  const all: Win = g ? { from: g.from, step: g.step, cols: g.hours } : period
      ? { from: period.from / 1000, step: (period.to - period.from) / 1000 / period.cols, cols: period.cols }
      : { from: now - DAY, step: STEP, cols: DAY / STEP };
  let first = Infinity;
  for (const grid of grids)
    for (const row of grid.rows ?? [])
      for (const series of [row.cells, row.produced, row.read]) {
        const i = series?.findIndex((v) => v !== null) ?? -1;
        if (i >= 0) first = Math.min(first, i + Math.round((grid.from - all.from) / all.step));
      }
  return trimmed(all, first);
}

/** A series of points (`t` in seconds) on the columns of the window: the highest point of each, null without one. */
function onColumns(points: CurvePoint[], win: Win): Cells {
  const out: Cells = Array.from({ length: win.cols }, () => null);
  for (const p of points) {
    const i = Math.ceil((p.t - win.from) / win.step) - 1;
    if (i >= 0 && i < win.cols) out[i] = Math.max(out[i] ?? p.v, p.v);
  }
  return out;
}

/** The positions of a past date say neither their age nor their rates: the end of their rows in the grids does, no more than two columns back.
 * The balance of the server says no rate either: a member is then the sum of its positions, or at a past date that of `served`. */
export function completed(detail: GroupDetail, grids: Record<string, LagGrid>, served?: LagGridAll): GroupDetail {
  const sumOf = new Map(served && !served.live ? served.members.rows.map((r) => [r.key, servedPast(r)]) : []);
  const rows = new Map(Object.entries(grids).flatMap(([topic, g]) => (g.rows ?? []).map((r) => [`${topic}|${r.partition}`, r] as const)));
  const positions = detail.positions && detail.positions.map((p) => {
    const row = rows.get(`${p.topic}|${p.partition}`);
    if (!row) return p;
    const age = tail(row.behind);
    return { ...p, behind: p.behind ?? (age === undefined ? null : age * 1000), rate: p.rate ?? tail(row.read), produced: p.produced ?? tail(row.produced), lost: p.lost ?? tail(row.lost) };
  });
  const own = groupBy(positions ?? [], (p) => p.member ?? null);
  const all = (l: Position[], of: (p: Position) => number | null | undefined, f: (a: number, b: number) => number) => {
    const v = l.map(of);
    return l.length && v.every((x) => x !== null && x !== undefined) ? (v as number[]).reduce((a, b) => f(a, b)) : undefined;
  };
  const members = detail.balance?.members?.map((b) => {
    const l = own.get(b.id) ?? [];
    const s = sumOf.get(b.id);
    const ms = s?.behind === null || s?.behind === undefined ? undefined : s.behind * 1000;
    return { ...b, rate: b.rate ?? s?.produced ?? all(l, (p) => p.produced, add), read: b.read ?? s?.read ?? all(l, (p) => p.rate, add), lag: b.lag ?? s?.lag ?? all(l, (p) => p.lag, add), behind_ms: b.behind_ms ?? ms ?? all(l, (p) => p.behind, Math.max) };
  });
  return { ...detail, positions, ...(detail.balance && members ? { balance: { ...detail.balance, members } } : {}) };
}

/** A stretch of lag without end, while nothing is late nor unknown now, ended in the last column: no tab says « à jour » beside its start. */
export const endedNow = <T extends LagSpell>(spell: T | null, total: Pick<Sums, 'late' | 'undated'>, now: number): T | null =>
  spell && spell.until === undefined && !total.late && !total.undated ? { ...spell, until: now } : spell;

/**
 * `grids`: a lag grid by topic, read with `rates` and `lost`; a topic without one has no column. `total`: the points of the series
 * `group_total`, when served. `at`: the moment of the reading, ms. `only`: the partitions kept by a filter; then everything is summed on
 * them (the counts and the total of the server are of the whole group), and what has none of them is left out, the names and the racks aside.
 * `served`: the reading `by=all` of a large group, filtered as `only` is. The window and the columns of the total, the machines and the
 * members are then its own, and those of the partitions stay empty; at a past date, their figures are its own too.
 */
export function groupModel({ detail, grids, total, at, period, only, served, began }: { detail: GroupDetail; grids: Record<string, LagGrid>; total?: CurvePoint[]; at: number; period?: Period; only?: (r: Row) => boolean; served?: LagGridAll; /** The first capture kept of the cluster, ms. */ began?: number }): GroupModel {
  const now = at / 1000;
  const { win, cut } = served ? servedWindow(served) : windowOf(Object.values(grids), now, period);
  // The columns of the head left out.
  const skip = served ? served.hours - win.cols : 0;
  const past = !!served && !served.live;
  const means = new Map((detail.topics ?? []).map((t) => [t.topic, t.mean_size]));
  /** All the topics it reads have one mean size: so has each of its machines and members, in every column. */
  const one = means.size > 0 && [...means.values()].every((v, _, all) => v !== undefined && v === all[0]);
  const servedSum = (s: LagSums) => ({ ...servedCells(s, skip, one), ...(past ? servedPast(s) : {}) });
  const ownOf = (rows: LagByRow[] | undefined) => new Map((rows ?? []).filter((r) => r.key).map((r) => [r.key, servedSum(r)]));
  const hostCells = ownOf(served?.hosts.rows);
  const memberCells = ownOf(served?.members.rows);
  const none: Cells = Array.from({ length: win.cols }, () => null);

  const manual = detail.summary.coordination === 'manual';
  // Unless judged stopped, somebody reads a manual group: one reader, without a name, holds it all.
  const unnamed = manual && detail.summary.active !== 'inactive';
  const list = manual ? [] : (detail.group.members ?? []);
  const byId = new Map(list.map((m) => [m.id, m]));
  const racksOfBrokers = new Map((detail.brokers ?? []).map((b) => [b.id, b.rack ?? null]));
  const gridRows = new Map<string, { grid: LagGrid; row: GridRow }>();
  for (const [topic, grid] of Object.entries(served ? {} : grids)) for (const row of grid.rows ?? []) gridRows.set(`${topic}|${row.partition}`, { grid, row });

  const built: Row[] = (detail.positions ?? []).map((p: Position) => {
    const key = `${p.topic}|${p.partition}`;
    const found = gridRows.get(key);
    const cells = (series: Cells | undefined): Cells => (found && series ? resample(series, found.grid.from, found.grid.step, win) : none);
    const m: GroupMember | undefined = p.member ? byId.get(p.member) : undefined;
    const behind = p.behind === null || p.behind === undefined ? null : p.behind / 1000;
    return {
      key,
      topic: p.topic,
      partition: p.partition,
      member: unnamed ? '?' : (m?.id ?? null),
      client: unnamed ? '' : (m?.client_id ?? null),
      host: unnamed ? '' : (m?.client_host ?? null),
      hostRack: m?.rack ?? null,
      leader: p.leader ?? null,
      rack: p.leader === undefined ? null : (racksOfBrokers.get(p.leader) ?? null),
      commit: p.commit ?? null,
      end: p.end ?? null,
      lag: p.lag ?? null,
      read: p.rate ?? null,
      produced: p.produced ?? null,
      mean: means.get(p.topic),
      behind,
      // The position does not say it: its retention does, or else its row of the grid.
      open: !!behind && !!(p.behind_open || p.retention_left_open || found?.row.open),
      late: isLate(p),
      // At the past date of a large group no row says its age: the sums are those of the server.
      undated: !past && isUndated(p),
      past: p.beyond_end ?? 0,
      lost: p.lost ?? null,
      lastAdvance: p.last_advance === undefined ? null : p.last_advance / 1000,
      lagCells: cells(found?.row.cells),
      producedCells: cells(found?.row.produced),
      readCells: cells(found?.row.read),
      behindCells: cells(found?.row.behind),
      lostCells: cells(found?.row.lost),
    };
  });

  const rows = only ? built.filter(only) : built;

  const sorted = [...list].sort((a, b) => byName(a.client_id, b.client_id) || byName(a.id, b.id));
  // The names as the redrawn tabs write them: without the mark of what was cut, the bubble gives the whole identifier.
  const labels = memberLabels(sorted.map((m) => ({ id: m.id, label: m.client_id }))).map((l) => l.replace(/^…/, ''));
  const byMember = groupBy(rows, (r) => r.member);
  const assigned = (m: GroupMember) => Object.values(m.assigned ?? {}).reduce((a, l) => a + l.length, 0);
  // With the whole of the positions, what is assigned and has no position yet does not make a sum partial.
  const partial = !only && detail.positions_total > rows.length;
  const named: Member[] = sorted.map((m, i) => ({
    ...sums(byMember.get(m.id) ?? [], none, partial ? assigned(m) : undefined),
    id: m.id,
    label: labels[i],
    client: m.client_id,
    host: m.client_host,
    rack: m.rack ?? null,
    instance: m.instance_id ?? null,
    leads: detail.roles?.leader?.member === m.id,
    epoch: m.member_epoch ?? null,
    ...memberCells.get(m.id),
  }));

  const members = only ? named.filter((m) => m.rows.length) : named;

  const onHost = new Map<string, Member[]>();
  for (const m of members) onHost.set(m.host, [...(onHost.get(m.host) ?? []), m]);
  const byHost = groupBy(rows, (r) => r.host);
  const machines: Machine[] = [...onHost.entries()]
    .map(([host, ms]) => ({ ...sums(byHost.get(host) ?? [], none, ms.reduce((a, m) => a + m.partitions, 0)), ...hostCells.get(host), host, rack: ms[0].rack, members: ms }))
    .sort((a, b) => (b.lag ?? -1) - (a.lag ?? -1) || byName(a.host, b.host));

  const byTopic = groupBy(rows, (r) => r.topic);
  const counted = new Map((only ? [] : (detail.topics ?? [])).map((t) => [t.topic, t]));
  // The family of a topic does not depend on what is kept.
  const families = new Map((detail.topics ?? []).map((t) => [t.topic, t.family ?? null]));
  const topics: Topic[] = [...new Set([...counted.keys(), ...byTopic.keys()])].sort(byName).map((name) => {
    const own = byTopic.get(name) ?? [];
    const t = counted.get(name);
    const s = sums(own, none, t?.partitions);
    if (t && s.partitions > own.length) Object.assign(s, { lag: t.lag, read: t.rate ?? null });
    const mean = means.get(name);
    if (mean !== undefined) s.sizes = { read: { mean, short: false }, produced: { mean, short: false }, one: true };
    return { ...s, name, family: families.get(name) ?? null };
  });

  const byLeader = groupBy(rows, (r) => r.leader);
  const led = new Map((detail.brokers ?? []).map((b) => [b.id, b]));
  const brokers: Broker[] = [...new Set([...(only ? [] : led.keys()), ...byLeader.keys()])]
    .sort((a, b) => a - b)
    .map((id) => {
      const own = byLeader.get(id) ?? [];
      const b = led.get(id);
      const s = sums(own, none, only ? undefined : b?.partitions);
      if (b && s.partitions > own.length) s.lag = b.lag ?? null;
      return { ...s, id, rack: b?.rack ?? null };
    });

  const whole = sums(rows, none, only ? undefined : detail.positions_total);
  if (whole.partitions > rows.length) Object.assign(whole, { lag: detail.summary.lag ?? null, lost: detail.summary.lost ?? null });
  // At a past date the positions by partition are no longer kept after some days: what the readings by topic say is all there is.
  const readings = only ? [] : (detail.readings ?? []);
  if (!rows.length && !detail.positions_total && readings.length) {
    const ages = readings.map((r) => r.behind?.age ?? r.behind?.hi ?? r.behind?.lo ?? null);
    Object.assign(whole, {
      lag: reduce(readings, (r) => r.lag, add),
      read: reduce(readings, (r) => r.rate, add),
      behind: reduce(ages, (ms) => (ms === null ? null : ms / 1000), Math.max),
      open: readings.some((r) => r.behind?.open),
    });
  }
  if (served) Object.assign(whole, servedSum(served.total));
  else if (!only && total?.length) whole.lagCells = onColumns(total, win);

  if (unnamed && (!only || rows.length)) members.push({ ...whole, id: '?', label: '', client: '', host: '', rack: null, instance: null, leads: false, epoch: null });

  let spell = lagSpell(whole.behindCells, win.from, win.step, now);
  // Nobody reads any more, and it stopped inside the window: what waits dates from the last advance.
  const advanced = reduce(rows, (r) => r.lastAdvance, Math.max);
  if (spell && spell.until === undefined && !list.length && !unnamed && advanced !== null && advanced > win.from) spell = { since: advanced, open: false };

  const last = detail.summary?.rebalances?.last;
  const turned = last ? last / 1000 : undefined;
  return {
    name: detail.group.name,
    now,
    win,
    cut,
    since: cut && began !== undefined && began / 1000 < now ? Math.max(win.from, began / 1000) : win.from,
    racks: [...new Set([...racksOfBrokers.values(), ...list.map((m) => m.rack)].filter((r): r is string => !!r))].sort(byName),
    manual,
    rows,
    members,
    machines,
    topics,
    brokers,
    total: whole,
    crowd: whole.partitions > 48 || topics.length > 4,
    ...(past ? { past } : {}),
    ...(turned !== undefined && turned <= now && turned > now - RATED ? { turned } : {}),
    restless: isRestless(detail),
    stop: stopKind(detail.summary),
    spell: endedNow(spell, whole, now),
  };
}
