// The table of the map: one row per broker, from the facts and the grids. A figure that is not read is null, never 0. Pure.
import { canStop, type CanStop } from '../board/loss.ts';
import type { Exposures } from '../../../lib/api/home.ts';
import type { WriteStep, Writes } from '../../../lib/api/writes.ts';
import type { BrokerFact, Facts, Tone } from '../board/facts.ts';
import type { BoardGrids } from '../board/read.svelte.ts';
import { latest, tileData, type Cells } from '../board/tiles.ts';
import { machineWhy, readWhy } from './why.ts';

export type TableState = 'lost' | 'fenced' | 'stale' | 'empty' | 'late' | 'ok';

export const TABLE_SORTS = ['id', 'rack', 'machine', 'state', 'in', 'out', 'disk', 'leaders', 'replicas', 'cpu', 'loss'] as const;
export type TableSort = (typeof TABLE_SORTS)[number];

export interface TableRow {
  id: number;
  rack: string;
  machine: string;
  state: TableState;
  lostSince?: number;
  in: number | null;
  out: number | null;
  inEstimated: boolean;
  outEstimated: boolean;
  /** The rate is read in part: « at least ». */
  inFloor: boolean;
  outFloor: boolean;
  /** The key of the bubble that says why the value is missing or estimated. */
  outWhy?: ReturnType<typeof readWhy>;
  cpuWhy?: ReturnType<typeof machineWhy>;
  inHot: boolean;
  outHot: boolean;
  disk: number | null;
  diskTone: Tone;
  leaders: number | null;
  replicas: number | null;
  cpu: number | null;
  up: Cells;
  down: Cells;
  /** The partitions its stop would add to those lost already; null when not read. */
  loss: { offline: number; readOnly: number } | null;
  stop: CanStop;
  /** Offline before the stop. */
  before: number;
}

export function stateOf(b: BrokerFact): TableState {
  if (b.map.fenced) return 'fenced';
  if (b.lost) return 'lost';
  if (b.stale) return 'stale';
  if (b.empty) return 'empty';
  return b.map.out_of_isr ? 'late' : 'ok';
}

export function tableRows(facts: Facts, grids: BoardGrids | null, exposure: Exposures | null, unit: 'bytes' | 'msgs'): TableRow[] {
  return facts.brokers.map((b) => {
    const state = stateOf(b);
    // A broker that is gone says nothing of itself; an isolated one still runs and is measured.
    const gone = state === 'lost';
    const d = tileData(b, grids);
    const rate = (way: 'in' | 'out') => (gone ? null : unit === 'msgs' ? latest(grids?.rates, `${b.id}|messages_${way}`) : (b.cells[`bytes_${way}`]?.value ?? null));
    const e = gone ? undefined : exposure?.brokers.find((x) => x.name === String(b.id));
    return {
      id: b.id,
      rack: b.rack,
      machine: b.machine,
      state,
      lostSince: b.lot?.lost_since,
      in: rate('in'),
      out: rate('out'),
      inEstimated: unit === 'bytes' && !!b.cells.bytes_in?.estimated,
      outEstimated: unit === 'bytes' && !!b.cells.bytes_out?.estimated,
      outWhy: gone || unit === 'msgs' ? undefined : readWhy(facts.why?.bytes_out, b.cells.bytes_out?.value, !!b.cells.bytes_out?.estimated),
      cpuWhy: gone ? undefined : machineWhy(facts.why?.cpu, d.cpu),
      inFloor: !gone && unit === 'bytes' && !!b.cells.bytes_in?.partial,
      outFloor: !gone && unit === 'bytes' && !!b.cells.bytes_out?.partial,
      inHot: !!b.cells.bytes_in?.uneven,
      outHot: !!b.cells.bytes_out?.uneven,
      disk: gone ? null : (b.cells.disk?.value ?? d.disk),
      diskTone: b.disk,
      leaders: gone ? null : b.map.leaders,
      replicas: b.map.replicas,
      cpu: gone ? null : d.cpu,
      up: gone ? [] : d.up,
      down: gone ? [] : d.down,
      loss: e?.offline_added === undefined || e.under_min_isr_added === undefined ? null : { offline: e.offline_added, readOnly: e.under_min_isr_added },
      stop: canStop(e, b.stale && !b.lost ? 1 : 0),
      before: e?.offline_before ?? 0,
    };
  });
}

const STATES: TableState[] = ['lost', 'fenced', 'late', 'stale', 'empty', 'ok'];
const key = (r: TableRow, by: TableSort): string | number | null =>
  by === 'state' ? STATES.indexOf(r.state) : by === 'loss' ? (r.loss ? r.loss.offline * 1e9 + r.loss.readOnly : null) : r[by];

/** By a head when the address asks for one, what is not there last; else the absent first, then the most produced. */
export function sorted(rows: TableRow[], sort: string | null, dir: string | null): TableRow[] {
  const by = TABLE_SORTS.find((s) => s === sort);
  const way = dir === 'asc' ? 1 : -1;
  return [...rows].sort((x, y) => {
    if (!by) {
      const gone = Number(y.state === 'lost') - Number(x.state === 'lost');
      if (gone) return gone;
    }
    const [a, b] = [key(x, by ?? 'in'), key(y, by ?? 'in')];
    if (a === null || b === null) return a === b ? x.id - y.id : a === null ? 1 : -1;
    const c = typeof a === 'string' ? a.localeCompare(b as string) : a - (b as number);
    return c * way || x.id - y.id;
  });
}

/** The table of the axis Write: what each broker says of the time a write takes. A figure that is not read is null, never 0. */
export const WRITE_SORTS = ['id', 'rack', 'machine', 'state', 'write', 'usual', 'step', 'waits', 'lots', 'partitions'] as const;
export type WriteSort = (typeof WRITE_SORTS)[number];

export interface WriteRow {
  id: number;
  rack: string;
  machine: string;
  state: TableState;
  write: number | null;
  usual: number | null;
  step: WriteStep | null;
  waits: number | null;
  /** Batches written and partitions read, a second. */
  lots: number | null;
  partitions: number | null;
}

export function writeRows(facts: Facts, writes: Writes | null): WriteRow[] {
  const by = new Map((writes?.brokers ?? []).map((b) => [b.id, b]));
  return facts.brokers.map((b) => {
    const state = stateOf(b);
    const w = state === 'lost' ? undefined : by.get(b.id);
    const measured = !!w && w.state !== 'unknown' && w.state !== 'silent' && w.state !== 'empty';
    return {
      id: b.id,
      rack: b.rack,
      machine: b.machine,
      state,
      write: measured ? (w.mean_ms ?? null) : null,
      usual: measured ? (w.usual_ms ?? null) : null,
      step: measured && w.state === 'slow' ? (w.step ?? null) : null,
      waits: w?.waits_for ?? null,
      lots: measured ? (w.lots ?? null) : null,
      partitions: measured ? (w.partitions_read ?? null) : null,
    };
  });
}

const STEP_ORDER: WriteStep[] = ['queue', 'leader', 'copies', 'response'];
const writeKey = (r: WriteRow, by: WriteSort): string | number | null =>
  by === 'state' ? STATES.indexOf(r.state) : by === 'step' ? (r.step ? STEP_ORDER.indexOf(r.step) : null) : r[by];

/** By a head when the address asks for one, what is not there last; else the slowest first. */
export function sortedWrites(rows: WriteRow[], sort: string | null, dir: string | null): WriteRow[] {
  const by = WRITE_SORTS.find((x) => x === sort) ?? 'write';
  const way = dir === 'asc' ? 1 : -1;
  return [...rows].sort((x, y) => {
    const [a, b] = [writeKey(x, by), writeKey(y, by)];
    if (a === null || b === null) return a === b ? x.id - y.id : a === null ? 1 : -1;
    const c = typeof a === 'string' ? a.localeCompare(b as string) : a - (b as number);
    return c * way || x.id - y.id;
  });
}
