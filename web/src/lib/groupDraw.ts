// The geometry shared by the drawings of a consumer group. Pure: no Svelte, no DOM, no clock. Coordinates are rounded to a tenth, and an
// unknown column (`null`) stays unknown: nothing is drawn there, nothing is joined across it.
import type { Cells } from './fil.ts';

const r = (n: number) => Math.round(n * 10) / 10;

/** Seconds: under 1 min, 5 min, 15 min, 2 h, then more. */
export const AGE_STEPS = [60, 300, 900, 7200] as const;
const AGE_PAINTS = ['a0', 'a19', 'a26', 'a33', 'a39'];

/** The colour of a lag in time; grey hatching when it is not known. */
export function agePaint(seconds: number | null | undefined): string {
  if (seconds === null || seconds === undefined) return 'url(#gd-missing)';
  const i = AGE_STEPS.findIndex((s) => seconds < s);
  return `var(--hm-${AGE_PAINTS[i < 0 ? AGE_STEPS.length : i]})`;
}

/** The colour of a rack by its rank in the sorted list; slate from the fourth on, and for an unknown one. A rack is always named too. */
export function rackPaint(rack: string | null | undefined, racks: readonly string[]): string {
  const i = rack ? racks.indexOf(rack) : -1;
  return i >= 0 && i < 3 ? `var(--rack-${i + 1})` : 'var(--rack-n)';
}

/** What a colour says, the same in every drawing. Three gradients each, laid by `DrawDefs`: `chip` a small object, `flow` a ribbon that fades
 *  in where it starts, `bed` the body of a bar or of a curve. */
export const TINTS = {
  produced: 'var(--series-1)',
  read: 'var(--series-2)',
  kept: 'var(--kept)',
  ok: 'var(--ok)',
  warn: 'var(--warn)',
  bad: 'var(--bad)',
  plain: 'var(--disk)',
  rack0: 'var(--rack-1)',
  rack1: 'var(--rack-2)',
  rack2: 'var(--rack-3)',
  rackn: 'var(--rack-n)',
  gesture: 'var(--gesture)',
  cpu: 'var(--rack-n)',
  ink: 'var(--text)',
} as const;
export type Tint = keyof typeof TINTS;

export const tint = (name: Tint, shape: 'chip' | 'flow' | 'bed'): string => `url(#gt-${name}-${shape})`;

/** The tint of a rack, with the ranks of `rackPaint`. */
export function rackTint(rack: string | null | undefined, racks: readonly string[]): Tint {
  const i = rack ? racks.indexOf(rack) : -1;
  return i >= 0 && i < 3 ? (`rack${i}` as Tint) : 'rackn';
}

export interface TimeAxis { x(t: number): number; x0: number; x1: number; now: number; /** A past date: the hour of the view, with its day when it is not today, written at the end of the axis in place of « now ». */ past: string | null; hours: { t: number; x: number; label: string }[] }

const SHORT_STEPS = [300, 900, 1800, 3600, 14400];
const two = (n: number) => String(n).padStart(2, '0');
// Of a time already set on the wall clock, s.
const date = (wall: number) => `${two(new Date(wall * 1000).getUTCDate())}/${two(new Date(wall * 1000).getUTCMonth() + 1)}`;
const clock = (wall: number) => `${two(new Date(wall * 1000).getUTCHours())}:${two(new Date(wall * 1000).getUTCMinutes())}`;

/** Times are in seconds. `ahead`: what is drawn after now; `short`: the period was cut, the marks are closer, as they are under 20 h; `past`: the view is at a past date; a number is the real instant,
 *  which says whether the day of the view has to be written; `offsetMin`: of the local time, asked for each date when it is a function, so that a change of clock inside the window does not shift the hours before it. */
export function timeAxis(o: { from: number; now: number; ahead?: number; short?: boolean; past?: false | number; x0: number; x1: number; offsetMin: number | ((t: number) => number) }): TimeAxis {
  const { from, now, ahead = 0, x0, x1, offsetMin } = o;
  const end = now + ahead, span = end - from || 1;
  const x = (t: number) => r(x0 + ((t - from) / span) * (x1 - x0));
  const offset = typeof offsetMin === 'number' ? () => offsetMin * 60 : (t: number) => offsetMin(t) * 60;
  const long = now - from > 26 * 3600;
  const every = long
    ? ([15, 30, 60, 120, 360, 720, 1440, 2880].find((m) => span / (m * 60) <= 8) ?? 2880) * 60
    : o.short || now - from < 20 * 3600 ? (SHORT_STEPS.find((s) => span / s <= 8) ?? 14400) : 14400;
  const marks: { t: number; label: string }[] = [];
  // Round hours of the wall clock; one that the clock skips has no mark.
  const first = offset(from);
  for (let wall = Math.ceil((from + first) / every) * every; ; wall += every) {
    const t = wall - offset(wall - first);
    if (long ? t >= end : t > end) break;
    if (t < from || t + offset(t) !== wall) continue;
    // Past a day, an hour alone does not say which one: midnight is written as its date.
    marks.push({ t, label: every >= 86_400 || (long && wall % 86_400 === 0) ? date(wall) : clock(wall) });
  }
  const clear = ahead ? 58 : 92;
  // On a narrow axis an hour that would touch the one before it goes.
  let last = -Infinity;
  const hours = marks.map((m) => ({ ...m, x: x(m.t) })).filter((m) => Math.abs(m.x - x(now)) >= clear && m.x - x0 >= 8 && m.x - last >= 42 && ((last = m.x), true));
  const view = now + offset(now);
  const day = (wall: number) => Math.floor(wall / 86_400);
  const other = typeof o.past === 'number' && day(view) !== day(o.past + offset(o.past));
  return { x, x0, x1, now, past: o.past === undefined || o.past === false ? null : other ? `${date(view)} ${clock(view)}` : clock(view), hours };
}

/** `k`: pixels of one unit, negative downwards; `base`: the y of zero. */
export interface Plot { x0: number; x1: number; base: number; k: number }
export interface Shape { fill: string; line: string }

/** The runs [from, to) of the columns that pass. */
function runs(n: number, ok: (i: number) => boolean): { from: number; to: number }[] {
  const out: { from: number; to: number }[] = [];
  for (let i = 0; i < n; i++) {
    if (!ok(i)) continue;
    const last = out.at(-1);
    if (last && last.to === i) last.to++;
    else out.push({ from: i, to: i + 1 });
  }
  return out;
}

const known = (v: number | null | undefined): v is number => v !== null && v !== undefined;
const path = (points: [number, number][]) => points.map(([x, y], i) => `${i ? 'L' : 'M'}${r(x)} ${r(y)}`).join('');

/** One piece per run of known columns, from the left edge of its first one to the right edge of its last one. */
export function area(cells: Cells, p: Plot): Shape[] {
  const w = (p.x1 - p.x0) / (cells.length || 1), y = (i: number) => p.base - cells[i]! * p.k;
  return runs(cells.length, (i) => known(cells[i])).map(({ from, to }) => {
    const points: [number, number][] = [[p.x0 + from * w, y(from)]];
    for (let i = from; i < to; i++) points.push([p.x0 + (i + 0.5) * w, y(i)]);
    points.push([p.x0 + to * w, y(to - 1)]);
    const line = path(points);
    return { line, fill: `${line}L${r(p.x0 + to * w)} ${r(p.base)}L${r(p.x0 + from * w)} ${r(p.base)}Z` };
  });
}

/** What separates `high` from `low` where it exceeds it by more than 0.2 %; `line` follows `high`. */
export function between(low: Cells, high: Cells, p: Plot): Shape[] {
  const n = low.length, w = (p.x1 - p.x0) / (n || 1), y = (v: number) => p.base - v * p.k, at = (i: number) => p.x0 + (i + 0.5) * w;
  const both = (i: number) => known(low[i]) && known(high[i]);
  const gap = (i: number) => both(i) && high[i]! - low[i]! > 0.002 * Math.max(high[i]!, 1);
  return runs(n, gap).map(({ from, to }) => {
    const top: [number, number][] = [], bottom: [number, number][] = [];
    const push = (x: number, h: number, l: number) => (top.push([x, y(h)]), bottom.push([x, y(l)]));
    // A neighbour known on both sides closes the piece on `low`; otherwise it ends at the edge of its own column.
    if (from > 0 && both(from - 1)) push(at(from - 1), low[from - 1]!, low[from - 1]!);
    else push(p.x0 + from * w, high[from]!, low[from]!);
    for (let i = from; i < to; i++) push(at(i), high[i]!, low[i]!);
    if (to < n && both(to)) push(at(to), low[to]!, low[to]!);
    else push(p.x0 + to * w, high[to - 1]!, low[to - 1]!);
    const line = path(top);
    return { line, fill: `${line}L${path(bottom.reverse()).slice(1)}Z` };
  });
}

/** One rectangle per run of the same paint, edge to edge. */
export function strips(paints: string[], x0: number, x1: number): { x: number; w: number; paint: string }[] {
  const n = paints.length, edge = (i: number) => (i === n ? r(x1) : r(x0 + (i * (x1 - x0)) / n));
  const out: { x: number; w: number; paint: string }[] = [];
  for (let i = 0, j = 0; i < n; i = j) {
    while (j < n && paints[j] === paints[i]) j++;
    out.push({ x: edge(i), w: r(edge(j) - edge(i)), paint: paints[i] });
  }
  return out;
}

/** The stops of a gradient that says an age column by column: the centre of each, but none inside a run of the same colour, nor where
 *  nothing is `drawn` (the colour of a hole would show on the edges of its neighbours). */
export function ageStops(ages: Cells, drawn: Cells = ages.map(() => 0)): { at: number; paint: string }[] {
  const all = ages.map((a, i) => ({ at: (i + 0.5) / ages.length, paint: agePaint(a) })).filter((_, i) => known(drawn[i]));
  return all.filter((s, i) => !(i && all[i - 1].paint === s.paint && all[i + 1]?.paint === s.paint));
}

/** The runs of unknown columns: from the column `from` to the column `to`, excluded. */
export function holes(cells: Cells): { from: number; to: number }[] {
  return runs(cells.length, (i) => !known(cells[i]));
}

/** A ribbon between two vertical sides, `w0` thick then `w1`, with flat tangents. */
export function link(x0: number, y0: number, x1: number, y1: number, w0: number, w1: number): string {
  const [a, b, c, d, m, e, f] = [x0, y0, x1, y1, (x0 + x1) / 2, y1 + w1, y0 + w0].map(r);
  return `M${a} ${b}C${m} ${b} ${m} ${d} ${c} ${d}L${c} ${e}C${m} ${e} ${m} ${f} ${a} ${f}Z`;
}

/** A ribbon through several points, each its `x`, its middle `y` and its thickness, with flat tangents; `sides`: its two edges alone. */
export function ribbon(points: readonly { x: number; y: number; w: number }[]): { body: string; sides: string } {
  const edge = (l: readonly { x: number; y: number; w: number }[], k: 1 | -1) =>
    l
      .slice(1)
      .map((p, i) => {
        const m = r((l[i].x + p.x) / 2), from = r(l[i].y + (k * l[i].w) / 2), to = r(p.y + (k * p.w) / 2);
        return `C${m} ${from} ${m} ${to} ${r(p.x)} ${to}`;
      })
      .join('');
  const back = [...points].reverse(), [a, b] = [points[0], back[0]];
  const top = `M${r(a.x)} ${r(a.y - a.w / 2)}${edge(points, -1)}`;
  return { body: `${top}L${r(b.x)} ${r(b.y + b.w / 2)}${edge(back, 1)}Z`, sides: `${top}M${r(a.x)} ${r(a.y + a.w / 2)}${edge(points, 1)}` };
}
