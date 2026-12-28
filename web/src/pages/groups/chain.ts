// The axes of the list of consumer groups, in px: the rows of `plan` on the left, on the right the values of the axis that hold what
// waits, in the order of their consumer groups so that the ribbons do not cross, and all the others together. Pure: no Svelte, no DOM,
// no clock. No sentence and no colour.
import type { Board, BoardRow, BoardValue } from '../../lib/api/groups';
import { timeAxis, type TimeAxis } from '../../lib/groupDraw.ts';
import type { Place, Plan } from './plan.ts';

/** The narrowest a box of the right may be, with what separates it from the next. */
const SLOT = 27, REST_MIN = 48, REST_MAX = 120, REF_H = 568, LOW = 44;

/** The box of a name from n0 to n1, its lag, the curve from h0 to h1, the values from v0 to v1. */
export interface Columns { n0: number; n1: number; a: number; h0: number; h1: number; v0: number; v1: number }

interface Spot { y: number; h: number; c: number; /** One line of words. */ low: boolean }

export type Box = Spot & (
  | {
      kind: 'value';
      value: BoardValue;
      /** Shared by several consumer groups, or the only late one of its group among several: it is the one at fault. */
      red: boolean;
      alone: boolean;
      /** The only group late on it; null when several are. */
      single: { row: BoardRow; entry: BoardValue['groups'][number] } | null;
    }
  /** A late group that no value names. */
  | { kind: 'orphan'; row: BoardRow }
  /** The late values that have no box. */
  | { kind: 'more'; count: number }
);

/** A ribbon from the end of the curves to a box, `y0` and `y1` the top of each end as `link` takes them; `none`: a trait, to what nobody holds. */
export interface Ribbon { kind: 'late' | 'none' | 'more' | 'calm'; x0: number; y0: number; x1: number; y1: number; w0: number; w1: number }

export interface Chain {
  x: Columns;
  time: TimeAxis;
  boxes: Box[];
  /** The values where nothing waits. */
  rest: (Spot & { kind: 'rest'; count: number; names: string[] }) | null;
  ribbons: Ribbon[];
}

export interface ChainInput {
  plan: Plan;
  /** As served, with `more` and `rest`. */
  values: BoardValue[];
  more?: number;
  rest?: Board['rest'];
  from: number;
  now: number;
  past: false | number;
  offsetMin: number | ((t: number) => number);
  /** The age is known by topic, not by partition: no value can be said to be at fault. */
  byTopic?: boolean;
}

export function chain({ plan, values, more = 0, rest, from, now, past, offsetMin, byTopic }: ChainInput): Chain {
  const { w, top, foot, narrow } = plan;
  const x: Columns = { n0: 14, n1: narrow ? 262 : 290, a: narrow ? 272 : 306, h0: narrow ? 356 : 410, h1: w - (narrow ? 350 : 410), v0: w - (narrow ? 290 : 330), v1: w - 14 };
  const shown = plan.late, calm = plan.calmFold ? [plan.calmFold] : plan.calm;
  const rank = new Map(shown.map((p, i) => [p.row.name, i]));
  const firstOf = (v: BoardValue) => Math.min(...v.groups.map((g) => rank.get(g.name) ?? Infinity));

  // Where the late ones end, and where the calm ones do.
  const last = (l: { y: number; h: number }[]) => (l.length ? l[l.length - 1].y + l[l.length - 1].h : top);
  const split = calm.length ? calm[0].y : last(plan.lateFold ? [plan.lateFold] : shown);
  const end = calm.length ? last(calm) : split;
  const restH = rest?.count ? Math.max(REST_MIN, Math.min(end - split, REST_MAX)) : 0;
  const restY = Math.max(top, Math.min(split + Math.max(0, (end - split - restH) / 2), foot - restH));
  const bottom = restH ? Math.min(split, restY) : split;

  let hot = values.filter((v) => Number.isFinite(firstOf(v))).sort((a, b) => firstOf(a) - firstOf(b) || (b.lag ?? 0) - (a.lag ?? 0));
  const named = new Set(values.flatMap((v) => v.groups.map((g) => g.name)));
  let orphans = more ? [] : shown.filter((p) => !named.has(p.row.name));
  const slots = Math.max(1, Math.floor((bottom - top) / SLOT));
  let others = more + values.length - hot.length;
  if (hot.length + orphans.length + (others ? 1 : 0) > slots) {
    // The groups that no value names leave the values half of the boxes at least.
    const kept = Math.max(0, slots - Math.min(orphans.length, Math.floor(slots / 2)) - 1);
    others += hot.length - Math.min(kept, hot.length);
    hot = hot.slice(0, kept);
    orphans = orphans.slice(0, Math.max(0, slots - hot.length - (others ? 1 : 0)));
  }

  const n = hot.length + orphans.length + (others ? 1 : 0);
  const gap = n > 10 ? 4 : 8, each = Math.min(84 * Math.min(1.5, plan.h / REF_H), (bottom - top - gap * n) / Math.max(1, n));
  let y = top + 3;
  const spot = (): Spot => {
    const s = { y, h: each - 3, c: y + (each - 3) / 2, low: each < LOW };
    y += each + gap;
    return s;
  };
  const rowOf = new Map(shown.map((p) => [p.row.name, p.row]));
  const boxes: Box[] = [];
  const orphan = new Set(orphans.map((p) => p.row.name));
  for (const p of shown) {
    for (const value of hot.filter((v) => firstOf(v) === rank.get(p.row.name))) {
      const entry = value.groups.length === 1 ? value.groups[0] : null;
      const alone = !!entry && entry.of > 1 && entry.late_of === 1;
      boxes.push({ ...spot(), kind: 'value', value, alone, red: !byTopic && (alone || value.groups.length > 1), single: entry && { row: rowOf.get(entry.name)!, entry } });
    }
    if (orphan.has(p.row.name)) boxes.push({ ...spot(), kind: 'orphan', row: p.row });
  }
  if (others) boxes.push({ ...spot(), kind: 'more', count: others });

  const ribbons: Ribbon[] = [];
  const x0 = x.h1 + 6, x1 = x.v0;
  const trait = (kind: Ribbon['kind'], y0: number, y1: number) => ribbons.push({ kind, x0, y0, x1, y1, w0: 0, w1: 0 });
  /** By group, how many ribbons have left its row. */
  const left = new Map<string, number>();
  const leave = (p: Place) => {
    const mine = hot.filter((v) => v.value !== '' && v.groups.some((g) => g.name === p.row.name)).length;
    const low = !plan.tall, width = Math.min(Math.max(low ? 4 : 8, (low ? 14 : 26) / mine), p.h / mine);
    const i = left.get(p.row.name) ?? 0;
    left.set(p.row.name, i + 1);
    return { y0: p.c - (width * mine) / 2 + i * width, w0: width };
  };
  for (const b of boxes) {
    if (b.kind === 'orphan') trait('none', shown[rank.get(b.row.name)!].c, shown[rank.get(b.row.name)!].c);
    if (b.kind !== 'value') continue;
    const seen = b.value.groups.flatMap((g) => (rank.has(g.name) ? [shown[rank.get(g.name)!]] : []));
    if (b.value.value === '') {
      for (const p of seen) trait('none', p.c, b.c);
      continue;
    }
    const thick = Math.min(b.low ? 7 : 12, b.h / seen.length);
    seen.forEach((p, i) => ribbons.push({ kind: 'late', x0, x1, ...leave(p), y1: b.c - (seen.length * thick) / 2 + i * thick, w1: thick }));
  }

  const box = boxes.at(-1);
  if (box?.kind === 'more') {
    const boxed = new Set(hot.map((v) => v.value));
    const names = new Set(values.filter((v) => !boxed.has(v.value)).flatMap((v) => v.groups.map((g) => g.name)));
    const starts = shown.filter((p) => names.has(p.row.name)).map((p) => p.c);
    if (plan.lateFold?.rows.some((r) => names.has(r.name))) starts.push(plan.lateFold.c);
    starts.forEach((c, i) => ribbons.push({ kind: 'more', x0, y0: c - 2, x1, y1: box.c - 9 + (18 * i) / starts.length, w0: 4, w1: 18 / starts.length }));
  }

  if (restH) {
    const c = restY + restH / 2;
    calm.forEach((p, i) => {
      // The thin lines of a fold leave as one, over its height.
      const w0 = plan.calmFold ? p.h : p.h * 0.44;
      ribbons.push({ kind: 'calm', x0, y0: p.c - w0 / 2, x1, y1: c - 16 + (32 * i) / calm.length, w0, w1: 32 / calm.length });
    });
  }

  return {
    x,
    time: timeAxis({ from, now, past, x0: x.h0, x1: x.h1, offsetMin }),
    boxes,
    rest: restH ? { kind: 'rest', y: restY, h: restH, c: restY + restH / 2, low: false, count: rest!.count, names: rest!.names ?? [] } : null,
    ribbons,
  };
}
