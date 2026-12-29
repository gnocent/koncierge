// The same measures over the window of the foot: one line per broker, grouped by rack. Pure geometry; a column that
// is not measured stays empty, never 0.
import type { Grid } from '../../../lib/api.ts';
import type { Band } from '../../../lib/period.ts';
import type { BoardAxis } from '../board/address.ts';
import type { BrokerFact, Facts } from '../board/facts.ts';
import { clamp, filterRacks } from '../board/plan.ts';
import type { BoardGrids } from '../board/read.svelte.ts';
import { cpuCells, toneOf, type Cells } from '../board/tiles.ts';
import type { Writes } from '../../../lib/api/writes.ts';
import { sinceColumn, writePlan, writeShapes, type StackShape, type WriteLines, type WritePlan } from './writeTime.ts';

export type TimeKind = 'up' | 'down' | 'disk' | 'replicas' | 'leaders' | 'cpu' | 'mem';

export interface TimeRow {
  b: BrokerFact;
  cy: number;
  h: number;
  tone: 'bad' | 'warn' | '';
  /** Curves; `full` draws the ceiling of a disk. */
  shapes: { kind: TimeKind; area: string; line: string }[];
  full?: number;
  /** Lines too low for a curve: the darker, the more. */
  stripes: { kind: TimeKind; x: number; y: number; w: number; h: number; opacity: number }[];
  /** From where nothing is read of an absent broker. */
  gone?: number;
  unmeasured: boolean;
  /** Up to where nothing was collected yet, at the start of the window. */
  blind?: number;
  /** The axis Write: the steps stacked above `base`, the bytes under it, and what the pointer reads. */
  write?: { stack: StackShape[]; bytes: { area: string; line: string }[]; base: number; lines: WriteLines };
}

export interface TimeColumn {
  x: number;
  w: number;
  x0: number;
  x1: number;
  racks: { name: string; y: number; h: number; rows: TimeRow[] }[];
}

export interface TimeLayout {
  columns: TimeColumn[];
  /** Several racks side by side, or a narrow screen: the name of a rack stands above its lines. */
  headed: boolean;
  wavy: boolean;
  /** Under the lines, where the hours are written. */
  low: number;
  height: number;
  shown: number;
  /** The axis Write: the plan of the durations (one scale), and the x of `since` on each column. */
  plan?: WritePlan;
  since?: (c: TimeColumn) => number | null;
  /** ms: when the amber line stands. */
  sinceMs?: number;
}

/**
 * The room of a line when there are few brokers: half of what it has over 44 px goes to the gap, up to 20, and a curve
 * never passes 110. `each` is the room of a line, `racks` and `lines` those of the fullest column. No gap: nothing changes.
 */
export function airLines(each: number, lines: number, racks: number) {
  const gap = clamp((each - 44) / 2, 0, 20);
  if (!gap) return { gap, line: each, between: 10 };
  return { gap, line: Math.min(110, each - gap - (racks > 1 ? (12 * (racks - 1)) / lines : 0)), between: racks > 1 ? 10 + Math.min(12, gap) : 10 };
}

const rowOf = (grid: Grid | null | undefined, key: string): Cells => grid?.rows.find((r) => r.key === key)?.cells ?? [];

/** What a broker says over the window, by the axis: what is drawn above (or alone) and what below or over it. */
export function series(b: BrokerFact, grids: BoardGrids, axis: BoardAxis, unit: 'bytes' | 'msgs'): [TimeKind, Cells][] {
  if (axis === 'disk') return [['disk', rowOf(grids.diskRatio, String(b.id))]];
  if (axis === 'leaders') return [['replicas', rowOf(grids.replicas, String(b.id))], ['leaders', rowOf(grids.leaders, String(b.id))]];
  if (axis === 'load') return [['mem', rowOf(grids.memory, `${b.machine}|memory_used_ratio|`)], ['cpu', cpuCells(b, grids)]];
  // The axis Write is drawn by `writeTime.ts`.
  if (axis === 'write') return [];
  const what = unit === 'msgs' ? 'messages' : 'bytes';
  return [['up', rowOf(grids.rates, `${b.id}|${what}_in`)], ['down', rowOf(grids.rates, `${b.id}|${what}_out`)]];
}

/** The column of the window under the pointer, at `part` of its width: when it starts and what each curve reads there; null outside. */
export function columnAt(of: [TimeKind, Cells][], from: number, step: number, part: number) {
  const n = Math.max(0, ...of.map(([, c]) => c.length));
  if (!n || part < 0 || part >= 1) return null;
  const i = Math.floor(part * n);
  return { t: from + i * step, values: of.map(([kind, c]): [TimeKind, number | null] => [kind, c[i] ?? null]) };
}

const highest = (cells: Cells) => cells.reduce<number>((m, v) => (v !== null && v > m ? v : m), 0);

/** The areas and lines of a curve from `base`, `k` pixels per unit, upwards (`side` 1) or downwards; a hole cuts it. */
function curve(kind: TimeKind, cells: Cells, x0: number, x1: number, base: number, k: number, side: 1 | -1) {
  const runs: string[][] = [[]];
  const step = (x1 - x0) / (cells.length || 1);
  cells.forEach((v, i) => {
    if (v === null) return void runs.push([]);
    const y = (base - side * v * k).toFixed(1);
    runs.at(-1)!.push(`${(x0 + i * step).toFixed(1)} ${y}`, `${(x0 + (i + 1) * step).toFixed(1)} ${y}`);
  });
  return runs.filter((r) => r.length).map((r) => {
    const line = r.join('L');
    return { kind, line: `M${line}`, area: `M${r[0].split(' ')[0]} ${base}L${line}L${r.at(-1)!.split(' ')[0]} ${base}Z` };
  });
}

export function timeLayout({ facts, grids, axis, unit, width, height, q, writes }: { facts: Facts; grids: BoardGrids; axis: BoardAxis; unit: 'bytes' | 'msgs'; width: number; height: number; q: string; writes?: Writes | null }): TimeLayout {
  const brokerOf = new Map(facts.brokers.map((b) => [b.id, b]));
  const shape = facts.racks.map((r) => ({ name: r.name, machines: r.machines.map((m) => ({ name: m.name, brokers: m.brokers.map((b) => b.id) })) }));
  const racks = filterRacks(shape, q).map((r) => ({ name: r.name, brokers: r.machines.flatMap((m) => m.brokers.map((id) => brokerOf.get(id)!)) }));
  const shown = racks.reduce((n, r) => n + r.brokers.length, 0);
  const small = width < 600;
  const cols = facts.brokers.length <= 14 || small ? 1 : Math.max(1, Math.min(3, racks.length));
  const headed = cols > 1 || small;
  const top = facts.brokers.length > 14 ? 42 : 14, gap = 10, head = headed ? 30 : 0;
  const bottom = height - 54;
  const perColumn = Array.from({ length: cols }, (_, c) => racks.filter((_, i) => i % cols === c));
  const most = Math.max(1, ...perColumn.map((l) => l.reduce((n, r) => n + r.brokers.length, 0)));
  const deep = Math.max(1, ...perColumn.map((l) => l.length));
  const rowH = Math.max(12, (bottom - top - (deep - 1) * gap - deep * (head + 8)) / most);
  const wavy = rowH >= 20;
  const air = airLines(rowH, most, deep);

  // One scale for all the brokers, filtered or not.
  const all = new Map(facts.brokers.map((b) => [b.id, series(b, grids, axis, unit)]));
  const scale = Math.max(...[...all.values()].flatMap((s) => s.map(([, c]) => highest(c))), 0) || 1;
  const two = axis === 'flow';
  const plan = axis === 'write' ? writePlan(facts.brokers.map((b) => b.id), grids.metrics, grids.rates, rowH < 20 ? 72 : 200) : undefined;
  // The first slow broker gives the moment that the amber line marks.
  const slowSince = axis === 'write' ? (writes?.since ?? Math.min(Infinity, ...(writes?.brokers ?? []).flatMap((b) => (b.state === 'slow' && b.since !== undefined ? [b.since] : [])))) : undefined;
  const writeOf = new Map((writes?.brokers ?? []).map((b) => [b.id, b]));
  const peaks = (id: number) => all.get(id)!.map(([, c]) => highest(c));
  // In one column, a line of rates is as tall as what its broker does; those shown take together the height of the other axes. When none
  // of them does anything, the lines are even.
  let each = 0;
  const does = (id: number) => peaks(id)[0] + peaks(id)[1];
  const tall = (id: number, k: number) => Math.max(20, does(id) * k + 8);
  const drawn = racks.flatMap((r) => r.brokers.map((b) => b.id));
  const busiest = two ? Math.max(0, ...drawn.map(does)) : 0;
  if (cols === 1 && wavy && busiest) {
    let a = 0, z = (air.line * most) / busiest;
    for (let i = 0; i < 50; i++) {
      const m = (a + z) / 2;
      if (drawn.reduce((n, id) => n + tall(id, m), 0) > air.line * most) z = m;
      else a = m;
    }
    each = a;
  }

  const gutter = 12, cw = (width - 28 - (cols - 1) * gutter) / cols;
  const narrow = width < 1000;
  const lineOf = (id: number) => (each ? tall(id, each) : air.line);
  // With room to spare, a third of it goes above and two thirds below.
  const heights = perColumn.map((l) => l.reduce((n, r) => n + head + 8 + r.brokers.reduce((m, b) => m + lineOf(b.id) + air.gap, 0), 0) + (l.length - 1) * air.between);
  const start = air.gap ? top + Math.max(0, bottom - top - Math.max(0, ...heights)) / 3 : top;
  const columns = perColumn.map((list, c): TimeColumn => {
    const x = 14 + c * (cw + gutter);
    const wide = axis === 'write';
    const x0 = x + (headed ? 44 : wide ? (narrow ? 150 : 170) : narrow ? 176 : 196), x1 = x + cw - (headed ? 74 : wide ? (narrow ? 232 : 244) : narrow ? 168 : 196);
    let y = start;
    return {
      x, w: cw, x0, x1,
      racks: list.map((r) => {
        let at = y + head + 4;
        const rows = r.brokers.map((b): TimeRow => {
          const room = lineOf(b.id), h = room + air.gap, cy = at + h / 2, half = room / 2 - 1.5;
          at += h;
          const s = all.get(b.id)!, unmeasured = s.every(([, cells]) => cells.every((v) => v === null));
          const row: TimeRow = { b, cy, h, shapes: [], stripes: [], unmeasured, tone: toneOf(b, axis, b.lost ? null : (axis === 'load' ? (s[1][1].filter((v) => v !== null).at(-1) ?? null) : null)) };
          if (plan) {
            const lines = plan.of(b.id), top = cy - room / 2, up = room * 0.74, below = room * 0.2, base = top + up;
            const w = writeOf.get(b.id), fault = w?.state === 'slow' ? w.step : undefined;
            row.write = { ...writeShapes(lines, { x0, x1, base, k: up / plan.scale, below, bytesMax: plan.bytesMax, fault, amberFrom: sinceColumn(w?.since ?? (Number.isFinite(slowSince) ? slowSince : undefined), plan) }), base, lines };
            row.unmeasured = lines.first >= 1;
            row.stripes = [];
          } else if (two && !wavy) {
            row.stripes = s.flatMap(([kind, cells], k) => {
              const n = Math.min(48, cells.length), per = cells.length / (n || 1), w = (x1 - x0) / (n || 1);
              return Array.from({ length: n }, (_, j) => {
                const part = cells.slice(Math.floor(j * per), Math.floor((j + 1) * per)).filter((v): v is number => v !== null);
                return part.length ? { kind, x: x0 + j * w, y: cy + (k ? 0.3 : -half), w: Math.max(0.5, w - 0.4), h: half - 0.3, opacity: 0.08 + 0.8 * (Math.max(...part) / scale) } : null;
              }).filter((v) => v !== null);
            });
          } else if (two) {
            const [up, down] = peaks(b.id);
            const k = each || half / scale, base = each ? cy + ((up - down) * each) / 2 : cy;
            row.shapes = s.flatMap(([kind, cells], i) => curve(kind, cells, x0, x1, base, k, i ? -1 : 1));
          } else {
            const base = cy + half, max = axis === 'leaders' ? scale : 1;
            row.shapes = s.flatMap(([kind, cells]) => curve(kind, cells, x0, x1, base, (2 * half) / max, 1));
            if (axis === 'disk') row.full = base - 2 * half;
          }
          const first = row.write ? row.write.lines.first : Math.min(...s.map(([, cells]) => { const i = cells.findIndex((v) => v !== null); return i < 0 ? 1 : i / cells.length; }));
          if (!row.unmeasured && first > 0) row.blind = x0 + first * (x1 - x0);
          const since = b.lot?.lost_since, grid = grids.rates ?? grids.replicas ?? grids.diskRatio;
          if (b.lost && grid) {
            const span = grid.cols * grid.step;
            // The lot gives milliseconds, the grid counts in seconds.
            row.gone = since === undefined ? x0 : x0 + Math.min(1, Math.max(0, (since / 1000 - grid.from) / span)) * (x1 - x0);
          }
          return row;
        });
        const rack = { name: r.name, y, h: at - y + 4, rows };
        y += rack.h + air.between;
        return rack;
      }),
    };
  });
  const ends = columns.flatMap((c) => c.racks.map((r) => r.y + r.h));
  // With room to spare, the hours come up under the last rack.
  const low = air.gap ? Math.max(top, ...ends) : Math.max(bottom, ...ends);
  // The line stands at the start of the column where the amber starts: the same column for both.
  const sinceAt = (c: TimeColumn) => {
    const i = plan && Number.isFinite(slowSince) ? sinceColumn(slowSince, plan) : null;
    return plan && i !== null ? c.x0 + (i / plan.n) * (c.x1 - c.x0) : null;
  };
  return { columns, headed, wavy, low, height: Math.max(height, low + 54), shown, plan, since: plan ? sinceAt : undefined, sinceMs: slowSince !== undefined && Number.isFinite(slowSince) ? slowSince : undefined };
}

/** The moments of work within the window, on a column of hours: an open one runs to now. */
export function moments(bands: readonly Band[], from: number, now: number, x0: number, x1: number) {
  const x = (t: number) => x0 + (Math.min(1, Math.max(0, (t - from) / (now - from || 1)))) * (x1 - x0);
  return bands
    .filter((b) => b.from < now && (b.open || (b.to ?? b.from) >= from))
    .map((b) => {
      const a = x(b.from), w = Math.max(3, x(b.open ? now : (b.to ?? b.from)) - a);
      return { ...b, x: Math.min(a, x1 - w), w };
    });
}
