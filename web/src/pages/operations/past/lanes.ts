// What History gives the frieze of lanes: the moment opened in it, the four lines of its open lane and how its bars are stacked. Pure:
// the words are given, no Svelte, no DOM, no clock.
import type { Focus, LanesData, Mark } from '../../../components/lanes/types';
import type { OperationDetail, OperationUnit } from '../../../lib/api/operations';
import type { Picto } from '../../../lib/pictos';
import { hour, span } from '../../../lib/groupSay.ts';
import type { Origin } from '../address.ts';
import { rowTone, type Row, type Words } from './rows.ts';

const MARGIN = 5 * 60_000;
/** Above it in one line, a bar is named only inside the moment. */
const CROWD = 12;
/** The lines of bars of one origin, at most. */
const RANKS = 6;
/** The head of the open lane, and what is left under its lines. */
const HEAD = 32;
const FOOT = 4;

/** The object asked for by the address, else the last operation declared, else the last restart nobody declared. */
export function chosenRow(rows: Row[], asked: { op?: number; job?: number; seen?: number }): Row | undefined {
  if (asked.op !== undefined) return rows.find((r) => r.op?.id === asked.op);
  if (asked.job !== undefined) return rows.find((r) => r.job?.id === asked.job);
  if (asked.seen !== undefined) return rows.find((r) => r.seen && (r.seen.from === asked.seen || r.seen.restarts.some((x) => x.down === asked.seen)));
  const latest = (origin: Origin) => rows.filter((r) => r.origin === origin && !r.cancelled).sort((a, b) => b.from - a.from)[0];
  return latest('declared') ?? latest('seen');
}

/** The first stop and the last check of the units of an operation, when its detail is read and is this one's. */
function followed(row: Row, detail: OperationDetail | undefined): { from: number; to?: number } {
  const units = row.op && detail?.operation.id === row.op.id ? (detail.units ?? []).filter((u) => u.down) : [];
  if (!units.length) return { from: row.from, to: row.to };
  const ends = units.map((u) => u.checks?.at ?? u.synced ?? u.back);
  return { from: Math.min(...units.map((u) => u.down!)), to: ends.every((e) => e) ? Math.max(...(ends as number[])) : row.to };
}

/** Nothing opens on what was done outside: there is no detail of it. */
export function focusOf(row: Row | undefined, detail: OperationDetail | undefined, now: number, words: Words): Focus | undefined {
  if (!row || row.origin === 'outside') return;
  const { from, to } = followed(row, detail);
  const seen = row.origin === 'seen';
  const icon: Picto = seen ? 'broker' : row.origin === 'job' ? 'reassign' : 'operations';
  const lasted = span(((to ?? now) - from) / 1000);
  return {
    kind: seen ? 'cause' : 'operation',
    id: row.id,
    from: from - MARGIN,
    to: Math.min(now, (to ?? now) + MARGIN),
    at: from,
    end: to,
    icon,
    title: row.short,
    sub: words.t(seen ? 'opb.h.focus.seen' : 'opb.h.focus.at', { time: hour(from / 1000), d: lasted }),
    tone: rowTone(row),
  };
}

export interface TallLine {
  origin: Origin;
  icon: Picto;
  name: string;
  rows: Row[];
  crowded: boolean;
}

const LINES: [Origin, Picto][] = [['declared', 'operations'], ['job', 'reassign'], ['seen', 'broker'], ['outside', 'fence']];

/** The four lines, always all of them: an empty one says that nothing of that origin happened. */
export function tallLines(rows: Row[], words: Words): TallLine[] {
  return LINES.map(([origin, icon]) => {
    const mine = rows.filter((r) => r.origin === origin).sort((a, b) => a.from - b.from);
    return { origin, icon, name: words.t(`opb.h.line.${origin}`), rows: mine, crowded: mine.length > CROWD };
  });
}

export const named = (line: TallLine, inside: boolean): boolean => !line.crowded || inside;

/** The height of each line under the head. `stairs`: the units of the operation opened, 0 when none is; `crowd`: more than a dozen
 *  interventions in all, where what is not declared needs less than what Koncierge started. */
export function places(y: number, h: number, stairs: number, crowd: boolean): { y: number; h: number }[] {
  const room = Math.max(0, h - HEAD - FOOT);
  const tall = stairs ? Math.max(room * 0.42, Math.min(room * 0.58, stairs * (crowd && room < 330 ? 14 : 17) + 12)) : room / 4;
  const small = (room - tall) / (crowd ? (stairs ? 4.9 : 3.8) : 3);
  let at = y + HEAD;
  return [tall, room - tall - 2 * small, small, small].map((mine) => {
    const place = { y: at, h: mine };
    at += mine;
    return place;
  });
}

export interface Bar {
  row: Row;
  a: number;
  b: number;
  rank: number;
}

/** Bars on as many ranks as they need; past the last one, on the rank that frees first. `x`: the clock of the frieze. */
export function ranks(rows: Row[], x: (ms: number) => number, now: number): { bars: Bar[]; used: number } {
  const ends: number[] = [];
  const bars = [...rows].sort((p, q) => p.from - q.from).map((row) => {
    const a = x(row.from);
    const b = Math.max(a + 6, x(row.to ?? now));
    let rank = ends.findIndex((e) => e + 2 < a);
    if (rank < 0) rank = ends.length < RANKS ? ends.length : ends.indexOf(Math.min(...ends));
    ends[rank] = b;
    return { row, a, b, rank };
  });
  return { bars, used: Math.max(1, ends.length) };
}

/** The thin lanes as `/chronicle/lanes` gives them, the open one and the moment from the list of the operations alone. */
export function pastLanes(base: LanesData, rows: Row[], focus: Focus | undefined): LanesData {
  const items: Mark[] = rows.map((r) => ({
    id: r.id,
    at: r.from,
    to: r.to,
    open: r.to === undefined,
    tone: r.failed ? 'bad' : 'grey',
    look: r.cancelled ? 'cancelled' : r.origin === 'seen' ? 'seen' : r.origin === 'outside' ? 'outside' : undefined,
    text: r.what,
    short: r.short,
    title: r.what,
  }));
  return { ...base, focus, effects: undefined, expected: undefined, lanes: { ...base.lanes, operations: { total: rows.length, items } } };
}

export interface Shape {
  row: Row;
  x: number;
  w: number;
  y: number;
  h: number;
  /** Began before the period: drawn cut. */
  cut: boolean;
  /** Still going on: no right end. */
  open: boolean;
  /** Absent: no room for it, the bubble says it. */
  text?: { x: number; y: number; anchor: 'start' | 'end'; said: string };
}

/** The clock of the frieze as a line needs it: `a` and `b` the edges of the frame, `gaps` what was not collected. */
export interface Scale {
  x: (ms: number) => number;
  x0: number;
  x1: number;
  a: number;
  b: number;
  lens: boolean;
  now: number;
  /** The start of the period. */
  from?: number;
  gaps: { from: number; to: number }[];
}

/** The bars of one line and their names: in the bar, under it, after it or before it, never over another bar, another name, a hole of
 *  the collection or an edge of the frame. What failed or was called off is named first. */
export function lineShapes(line: TallLine, box: { y: number; h: number }, c: Scale, name: (r: Row, inside: boolean) => string, width: (s: string) => number): Shape[] {
  const { bars, used } = ranks(line.rows, c.x, c.now);
  const gap = used > 2 ? 2 : 4;
  const h = Math.max(4, Math.min(14, (box.h - 6) / used - gap));
  const below = box.h - used * (h + gap) >= 18;
  const top = box.y + box.h / 2 - (used * (h + gap) - gap) / 2 - (below ? 7 : 0);
  const UNDERNEATH = -1;
  const busy: [number, number, number][] = c.gaps.flatMap((g) => [UNDERNEATH, 0, 1, 2, 3, 4, 5].map((k): [number, number, number] => [k, c.x(g.from), c.x(g.to)]));
  for (const p of bars) busy.push([p.rank, p.a, p.b]);
  const zone = (v: number) => (!c.lens || v < c.a - 1 ? 0 : v <= c.b ? 1 : 2);
  const zones = [[c.x0, c.lens ? c.a - 5 : c.x1], [c.a + 5, c.b - 5], [c.b + 5, c.x1]];

  const shapes = bars.map((p): Shape => ({ row: p.row, x: p.a, w: p.b - p.a, y: top + p.rank * (h + gap), h, cut: c.from !== undefined && p.row.from < c.from, open: p.row.to === undefined }));
  const weight = (i: number) => (bars[i].row.failed || bars[i].row.cancelled ? 1 : 0);
  const order = bars.map((_, i) => i).sort((i, j) => weight(j) - weight(i) || bars[j].b - bars[j].a - (bars[i].b - bars[i].a));
  for (const i of order) {
    const { row, a, b, rank } = bars[i];
    const inside = c.lens && zone(a) === 1;
    if (h < 11 || !named(line, inside)) continue;
    const said = name(row, inside);
    const tw = width(said);
    const free = (from: number, to: number, on: number) =>
      from >= c.x0 - 2 && to <= c.x1 && zone(from) === zone(a) && zone(to) === zone(a) && !busy.some(([k, p, q]) => k === on && q > from - 2 && p < to + 2 && !(p === a && q === b));
    const narrow = b - a <= tw + 10;
    const mid = top + rank * (h + gap) + h / 2 + 4.2;
    if (below && narrow) {
      const [low, high] = zones[zone(a)];
      const from = Math.max(low, Math.min((a + b) / 2 - tw / 2, high - tw));
      if (free(from, from + tw, UNDERNEATH)) {
        busy.push([UNDERNEATH, from, from + tw]);
        shapes[i].text = { x: from, y: top + used * (h + gap) + 10, anchor: 'start', said };
        continue;
      }
    }
    if (!narrow && zone(a) === zone(a + tw + 8)) shapes[i].text = { x: a + 6, y: mid, anchor: 'start', said };
    else if (free(b + 5, b + 5 + tw, rank)) {
      busy.push([rank, b + 5, b + 5 + tw]);
      shapes[i].text = { x: b + 5, y: mid, anchor: 'start', said };
    } else if (free(a - 5 - tw, a - 5, rank)) {
      busy.push([rank, a - 5 - tw, a - 5]);
      shapes[i].text = { x: a - 5, y: mid, anchor: 'end', said };
    }
  }
  return shapes;
}

/** Past this many units the stairs stop, the rest is counted. */
export const STEPS_MOST = 8;

export interface Step {
  unit: string;
  y: number;
  parts: { kind: 'down' | 'catching' | 'checked' | 'review'; x: number; w: number }[];
  /** Where the bars of this unit start and end. */
  x0: number;
  x1: number;
  /** The end of the unit above, when it was done before this one stopped. */
  after?: { x: number; y: number };
}

/** The units of the operation opened on the clock of the frieze, one line each in the order they stopped. A unit nobody saw stop has no
 *  line; an instant not measured ends the line where it is known to run: up to `end`. */
export function stepsOf(units: OperationUnit[], x: (ms: number) => number, box: { y: number; h: number }, end: number): { steps: Step[]; more: number; rowH: number } {
  const all = units.filter((u) => u.down).sort((a, b) => a.down! - b.down!);
  const shown = all.slice(0, STEPS_MOST);
  const more = all.length - shown.length;
  const rowH = Math.min(22, (box.h - 8 - (more ? 14 : 0)) / Math.max(1, shown.length));
  const top = box.y + 4 + Math.max(0, (box.h - 8 - (more ? 14 : 0) - rowH * shown.length) / 2);
  const steps: Step[] = [];
  shown.forEach((u, i) => {
    const marks: [Step['parts'][number]['kind'], number, number | undefined][] = [['down', u.down!, u.back ?? (u.state === 'down' ? end : undefined)]];
    if (u.back) marks.push(['catching', u.back, u.synced ?? (u.state === 'catching_up' ? end : undefined)]);
    // The rule of In progress: a check still waited for is not drawn, one that came out worse is to review.
    if (u.synced && u.checks?.at && (u.state === 'checked' || u.state === 'marked' || u.state === 'worse')) marks.push([u.state === 'worse' ? 'review' : 'checked', u.synced, u.checks.at]);
    const parts = marks.flatMap(([kind, a, b]) => (b === undefined ? [] : [{ kind, x: x(a), w: Math.max(kind === 'checked' || kind === 'review' ? 8 : 3, x(b) - x(a)) }]));
    const x0 = x(u.down!);
    const prev = steps[i - 1];
    steps.push({
      unit: u.unit, y: top + rowH * i + rowH / 2, parts, x0, x1: Math.max(x0 + 3, ...parts.map((p) => p.x + p.w)),
      ...(prev && prev.x1 <= x0 ? { after: { x: prev.x1, y: prev.y } } : {}),
    });
  });
  return { steps, more, rowH };
}
