// What the plan of the board writes on a broker and on a rack, from the facts and the grids. Pure.
import type { Grid } from '../../../lib/api.ts';
import type { BoardGrids } from './read.svelte.ts';
import type { BrokerFact } from './facts.ts';
import type { BoardAxis } from './address.ts';

export type Cells = (number | null)[];

const row = (grid: Grid | null | undefined, key: string) => grid?.rows.find((r) => r.key === key);
/** The point of the last quarter hour, null when the server has none; the last measured column of a grid that does not say. */
export const latest = (grid: Grid | null | undefined, key: string): number | null => {
  const r = row(grid, key);
  return r?.now !== undefined ? r.now : (r?.cells.filter((v) => v !== null).at(-1) ?? null);
};

export const loadTone = (v: number): 'bad' | 'warn' | '' => (v >= 0.85 ? 'bad' : v >= 0.7 ? 'warn' : '');

/** The bytes a disk of `total` bytes takes a day, 0 under 1 GiB (stable); null when not known. */
export function diskGrowth(takenDay: number | undefined, total: number): number | null {
  if (takenDay === undefined || total <= 0) return null;
  const v = takenDay * total;
  return Math.abs(v) < 2 ** 30 ? 0 : v;
}

/** The highest point of the period; null when nothing was measured. */
export const peak = (grid: Grid | null | undefined, key: string): number | null => {
  const all = (row(grid, key)?.cells ?? []).filter((v): v is number => v !== null);
  return all.length ? Math.max(...all) : null;
};

/** The processor of a broker now, the reading of the server first: its grid may not be there yet. */
export const cpuNow = (b: BrokerFact, grids: BoardGrids | null | undefined): number | null => b.cells.cpu?.value ?? latest(...cpuAt(b, grids));
export const cpuPeak = (b: BrokerFact, grids: BoardGrids | null | undefined): number | null => {
  const all = cpuCells(b, grids).filter((v): v is number => v !== null);
  return all.length ? Math.max(...all) : null;
};
/** The curve of the processor of a broker: its own process where one column is measured, its machine's otherwise, as the value says. */
export const cpuCells = (b: BrokerFact, grids: BoardGrids | null | undefined): Cells => {
  const [grid, key] = cpuAt(b, grids);
  return row(grid, key)?.cells ?? [];
};
/** Where the processor of a broker is read, for the curve, the peak and the latest point: its process, else its machine. */
const cpuAt = (b: BrokerFact, grids: BoardGrids | null | undefined): [Grid | null | undefined, string] => {
  const own = `${b.id}|process_cpu`;
  // As the value of now says it: an agent that has just gone silent leaves its curve with its value.
  const measured = b.cells.cpu ? !b.cells.cpu.of_machine : row(grids?.metrics, own)?.cells.some((v) => v !== null);
  return measured ? [grids?.metrics, own] : [grids?.memory, `${b.machine}|cpu_busy|`];
};

export interface TileData {
  up: Cells;
  down: Cells;
  /** The columns of `up` and of `down` that are floors: messages of unknown size are left out. */
  upPartial: number[];
  downPartial: number[];
  cpu: number | null;
  /** Part of the disk taken, 0 to 1; null when its size is not known. */
  disk: number | null;
}

export function tileData(b: BrokerFact, grids: BoardGrids | null): TileData {
  return {
    up: row(grids?.rates, `${b.id}|bytes_in`)?.cells ?? [],
    down: row(grids?.rates, `${b.id}|bytes_out`)?.cells ?? [],
    upPartial: row(grids?.rates, `${b.id}|bytes_in`)?.partial ?? [],
    downPartial: row(grids?.rates, `${b.id}|bytes_out`)?.partial ?? [],
    cpu: cpuNow(b, grids),
    disk: b.map.disk_total > 0 ? Math.min(1, Math.max(0, 1 - b.map.disk_usable / b.map.disk_total)) : null,
  };
}

/** The messages a second written to the cluster; null when no broker says it: not measured is not zero. */
export function messagesNow(grids: BoardGrids | null, name: 'messages_in' | 'messages_out' = 'messages_in', gone: number[] = []): number | null {
  const rows = (grids?.rates?.rows ?? []).filter((r) => r.key.endsWith(`|${name}`) && !gone.includes(Number(r.key.split('|')[0])));
  const all = rows.flatMap((r) => latest(grids!.rates, r.key) ?? []);
  return all.length ? all.reduce((a, v) => a + v, 0) : null;
}

/** The brokers of `ids` whose messages a second are not measured: the sum without them is a floor. */
export function messagesUnread(grids: BoardGrids | null, name: 'messages_in' | 'messages_out', ids: number[]): number {
  return messagesNow(grids, name) === null ? 0 : ids.filter((id) => latest(grids!.rates, `${id}|${name}`) == null).length;
}

/** The area and the line of a curve above (`side` 1) or below (-1) the axis at `y`, on the scale `most`; a hole cuts it. */
export function wavePaths(cells: Cells, x0: number, x1: number, y: number, half: number, most: number, side: 1 | -1): { area: string; line: string }[] {
  const runs: string[][] = [[]];
  cells.forEach((v, i) => {
    if (v === null) runs.push([]);
    else runs.at(-1)!.push(`${(x0 + ((i + 0.5) * (x1 - x0)) / cells.length).toFixed(1)} ${(y - side * (v / most) * half).toFixed(1)}`);
  });
  return runs.filter((r) => r.length > 1).map((r) => {
    const s = r.join('L');
    return { area: `M${r[0].split(' ')[0]} ${y}L${s}L${r.at(-1)!.split(' ')[0]} ${y}Z`, line: `M${s}` };
  });
}

export interface Square {
  x: number;
  y: number;
  kind: 'leader' | 'follower' | 'late';
}

/** The replicas of a broker as squares in a room of `w` by `h`, sized on `most`, the broker that holds the most. */
export function squares(w: number, h: number, b: { replicas: number; leaders: number; late: number }, most: number): { each: number; side: number; round: number; cells: Square[] } {
  let c = 15;
  const fits = (p: number) => Math.max(1, Math.floor(w / p) * Math.floor(h / p));
  while (c > 5.5 && fits(c) < most) c -= 0.5;
  const each = Math.max(1, Math.ceil(most / fits(c)));
  const n = b.replicas > 0 ? Math.max(1, Math.round(b.replicas / each)) : 0;
  const lead = Math.round(b.leaders / each), late = Math.ceil(b.late / each);
  const cols = Math.max(1, Math.floor(w / c));
  const cells = Array.from({ length: n }, (_, i): Square => ({ x: (i % cols) * c, y: Math.floor(i / cols) * c, kind: i >= n - late ? 'late' : i < lead ? 'leader' : 'follower' }));
  return { each, side: c - (c > 8 ? 2.5 : 1.5), round: c > 8 ? 2 : 1, cells };
}

/** The room of the squares in a big tile: between its word and the line of its leaders. */
export const squareRoom = (t: { w: number; h: number }) => ({ w: t.w - (t.w < 150 ? 16 : 22), h: t.h - 140 });

/** The two amounts a broker shows side by side: copies sent and received (bytes/s), or requests written and read (req/s). */
export function pairOf(id: number, copiedIn: number | undefined, grids: BoardGrids | null, axis: 'replication' | 'requests'): [number | null, number | null] {
  if (axis === 'requests') return [latest(grids?.metrics, `${id}|produce_requests`), latest(grids?.metrics, `${id}|fetch_requests`)];
  return [latest(grids?.served, `${id}|bytes_served`), copiedIn ?? null];
}

/** The room of the squares in a small tile: under its number, above its value when it is told. */
export const littleRoom = (t: { w: number; h: number }) => ({ w: t.w - (t.w >= 56 ? 14 : 10), h: t.h - 22 - (t.w >= 56 ? 21 : 6) });

/** How a broker stands out on the axis shown; a lagging replica speaks on all of them. */
export function toneOf(b: BrokerFact, axis: BoardAxis, cpu: number | null): 'bad' | 'warn' | '' {
  if (b.lost) return '';
  if (b.map.out_of_isr > 0) return 'bad';
  const uneven = (...m: ('bytes_in' | 'bytes_out' | 'disk' | 'leaders' | 'replicas')[]) => (m.some((k) => b.cells[k]?.uneven) ? 'warn' : '');
  if (axis === 'flow') return uneven('bytes_in', 'bytes_out');
  if (axis === 'disk') return b.disk;
  if (axis === 'leaders') return uneven('leaders', 'replicas');
  if (axis === 'load') return cpu === null ? '' : loadTone(cpu);
  return '';
}
