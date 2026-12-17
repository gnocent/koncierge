// The model of the first view of a rack or of a machine (the thread): its brokers, the sums of their series.
// Pure: types only from the api, no rune, no text (states and numbers; the component says them).
import type { Grid } from './api/flow';
import type { ClusterMap } from './api';
import type { Cells } from './fil.ts';
import { eachBroker } from './eachBroker.ts';
import { lastOf } from './brokerFil.ts';

export type Scope = 'rack' | 'machine';
export interface PlaceRef { scope: Scope; name: string }
export interface PlaceBroker { id: number; machine: string; rack: string; lost: boolean }

/** Every broker of the map, lost ones included, in the order of the map. */
export function placeBrokers(map: ClusterMap): PlaceBroker[] {
  const out: PlaceBroker[] = [];
  eachBroker(map, (b, machine, rack) => out.push({ id: b.id, machine, rack, lost: b.lost }));
  return out;
}

/** The brokers of a rack or of a machine. */
export const members = (brokers: PlaceBroker[], ref: PlaceRef): PlaceBroker[] =>
  brokers.filter((b) => (ref.scope === 'rack' ? b.rack : b.machine) === ref.name);

/** All the racks, or all the machines, of the cluster, in the order of the map. */
export function peers(brokers: PlaceBroker[], scope: Scope): { name: string; ids: number[] }[] {
  const out = new Map<string, number[]>();
  for (const b of brokers) {
    const name = scope === 'rack' ? b.rack : b.machine;
    out.set(name, [...(out.get(name) ?? []), b.id]);
  }
  return [...out].map(([name, ids]) => ({ name, ids }));
}

/** Column by column sum of the lines `keys` of a grid; `valued` = how many of them have a value in the column, a column with none stays null. */
export function sumCells(grid: Grid | null | undefined, keys: string[]): { cells: Cells; valued: number[] } {
  const cols = grid?.cols ?? 0;
  const lines = keys.map((k) => grid?.rows?.find((r) => r.key === k)?.cells ?? []);
  const cells: Cells = [], valued: number[] = [];
  for (let c = 0; c < cols; c++) {
    let s = 0, n = 0;
    for (const l of lines) { const v = l[c]; if (v !== null && v !== undefined) { s += v; n++; } }
    cells.push(n ? s : null);
    valued.push(n);
  }
  return { cells, valued };
}

export interface PlaceRow { id?: number; machine: string; cells: Cells; now: number | null; top?: { id: number; now: number | null } }
export interface PlaceFil {
  from: number; step: number; cols: number;
  written: Cells; read: Cells; replicated: Cells; outOfIsr: Cells;
  writtenNow: number | null; readNow: number | null; replicatedNow: number | null; outOfIsrNow: number | null;
  /** 'unmeasured' when no `bytes_out` has a value in the whole window. */
  readState: 'ok' | 'unmeasured';
  /** Per column, the mean over the peers (all the racks, or all the machines) that have a value there, the object included; `n` = peers. */
  mean: { written: Cells; read: Cells; n: number };
  /** "Its brokers": one line per broker (grouped by machine), or per machine; at most `maxRows` lines, the busiest of the moment, `rest` = lines not shown. */
  rows: { mode: 'broker' | 'machine'; groups: { machine: string; rows: PlaceRow[] }[]; rest: number; max: number };
  /** Every broker of the object, shown as a line or not: what it writes (the balance reads it, whatever the lines kept). */
  each: { id: number; cells: Cells; now: number | null }[];
  /** Rack scope only: 'undeclared' (a rack has no name) first, then 'alone' (one rack), both without rows. `share` = part of the cluster written, per column. */
  racks: { state: 'ok' | 'alone' | 'undeclared'; rows: { name: string; own: boolean; share: Cells; shareNow: number | null; leaders: number }[] } | null;
  /** Part of the object in the cluster written (at the moment) and in its brokers that are not lost. */
  share: { now: number | null; brokers: number };
  /** The object against its peers (a rack among the racks, a machine among the machines of its rack): `gap = share / expected - 1`. */
  standing: { share: number; expected: number; gap: number } | null;
}

export interface PlaceFilInput {
  ref: PlaceRef; brokers: PlaceBroker[];
  written: Grid | null; read: Grid | null; replicated: Grid | null; outOfIsr: Grid | null;
  /** Leaders per broker id (from the map). */
  leaders?: Record<number, number>;
  maxRows?: number;
}

const keys = (ids: number[], suffix: string) => ids.map((i) => (suffix ? `${i}|${suffix}` : `${i}`));
const ratio = (own: Cells, total: Cells): Cells => own.map((v, c) => (v === null || !total[c] ? null : v / (total[c] as number)));
const meanOf = (lines: Cells[], cols: number): Cells =>
  Array.from({ length: cols }, (_, c) => { const v = lines.map((l) => l[c]).filter((x): x is number => x !== null && x !== undefined); return v.length ? v.reduce((a, b) => a + b, 0) / v.length : null; });

export function placeFil(i: PlaceFilInput): PlaceFil {
  const { ref, brokers, maxRows = 8 } = i;
  const g = i.written ?? i.read;
  const cols = Math.max(i.written?.cols ?? 0, i.read?.cols ?? 0, i.replicated?.cols ?? 0, i.outOfIsr?.cols ?? 0);
  const pad = (c: Cells): Cells => Array.from({ length: cols }, (_, k) => c[k] ?? null);
  const mine = members(brokers, ref), ids = mine.map((b) => b.id);
  const sum = (grid: Grid | null, suffix: string, of: number[]) => pad(sumCells(grid, keys(of, suffix)).cells);
  const written = sum(i.written, 'bytes_in', ids), read = sum(i.read, 'bytes_out', ids);
  const replicated = sum(i.replicated, 'bytes_replicated', ids), outOfIsr = sum(i.outOfIsr, '', ids);
  const all = brokers.map((b) => b.id);
  const total = sum(i.written, 'bytes_in', all);
  const same = peers(brokers, ref.scope);
  const sums = same.map((p) => ({ name: p.name, w: sum(i.written, 'bytes_in', p.ids), r: sum(i.read, 'bytes_out', p.ids) }));
  const share = ratio(written, total);
  const alive = (bs: PlaceBroker[]) => bs.filter((b) => !b.lost).length;

  // Brokers: one line each (grouped by machine); a rack beyond `maxRows` brokers is shown machine by machine.
  const byMachine = peers(mine, 'machine');
  const perBroker = (id: number): PlaceRow => { const cells = sum(i.written, 'bytes_in', [id]); return { id, machine: mine.find((b) => b.id === id)!.machine, cells, now: lastOf(cells) }; };
  const mode = ref.scope === 'rack' && mine.length > maxRows ? 'machine' : 'broker';
  const lines: PlaceRow[] = mode === 'broker' ? ids.map(perBroker) : byMachine.map((m) => {
    const cells = sum(i.written, 'bytes_in', m.ids);
    const top = m.ids.map(perBroker).reduce((a, b) => ((b.now ?? -1) > (a.now ?? -1) ? b : a));
    return { machine: m.name, cells, now: lastOf(cells), top: { id: top.id!, now: top.now } };
  });
  // The busiest of the moment are kept (a null counts as the least), then put back in the order of the map.
  const kept = new Set([...lines].sort((a, b) => (b.now ?? -1) - (a.now ?? -1)).slice(0, maxRows));
  const shown = lines.filter((l) => kept.has(l));
  const groups = byMachine.map((m) => ({ machine: m.name, rows: shown.filter((l) => l.machine === m.name) })).filter((x) => x.rows.length);

  // Standing: a rack among the racks of the cluster, a machine among those of its rack.
  const rackOf = mine[0]?.rack ?? '';
  const pool = ref.scope === 'rack' ? same.length : peers(members(brokers, { scope: 'rack', name: rackOf }), 'machine').length;
  const denom = ref.scope === 'rack' ? total : sum(i.written, 'bytes_in', members(brokers, { scope: 'rack', name: rackOf }).map((b) => b.id));
  const sNow = lastOf(ratio(written, denom));
  const standing = pool > 1 && sNow !== null ? { share: sNow, expected: 1 / pool, gap: sNow * pool - 1 } : null;

  const racks: PlaceFil['racks'] = ref.scope !== 'rack' ? null
    : same.some((p) => p.name === '') ? { state: 'undeclared', rows: [] }
    : same.length === 1 ? { state: 'alone', rows: [] }
    : { state: 'ok', rows: same.map((p, k) => { const s = ratio(sums[k].w, total); return { name: p.name, own: p.name === ref.name, share: s, shareNow: lastOf(s), leaders: p.ids.reduce((n, id) => n + (i.leaders?.[id] ?? 0), 0) }; }) };

  return {
    from: g?.from ?? 0, step: g?.step ?? 0, cols,
    written, read, replicated, outOfIsr,
    writtenNow: lastOf(written), readNow: lastOf(read), replicatedNow: lastOf(replicated), outOfIsrNow: lastOf(outOfIsr),
    readState: read.some((v) => v !== null) ? 'ok' : 'unmeasured',
    mean: { written: meanOf(sums.map((s) => s.w), cols), read: meanOf(sums.map((s) => s.r), cols), n: same.length },
    rows: { mode, groups, rest: lines.length - shown.length, max: Math.max(0, ...shown.flatMap((l) => l.cells.map((v) => v ?? 0))) },
    each: ids.map(perBroker).map(({ id, cells, now }) => ({ id: id!, cells, now })),
    racks,
    share: { now: lastOf(share), brokers: alive(mine) / Math.max(1, alive(brokers)) },
    standing,
  };
}
