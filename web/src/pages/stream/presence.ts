// The geometry of the instances of a Streams application, in px: what each holds, then when it ran over the period. Pure: no Svelte,
// no DOM, no word, no clock. What is not known is null, never zero; the instances that left come first.
import type { StreamApp } from '../../lib/api/ecosystem';
import { timeAxis, type TimeAxis } from '../../lib/groupDraw.ts';
import type { StreamPeriod } from '../../lib/streamsDraw.ts';
import { viewAt } from './facts.ts';

const SECONDS: Record<StreamPeriod, number> = { '1h': 3600, '6h': 21_600, '24h': 86_400, '7d': 604_800, '15d': 1_296_000 };
/** Room of the fold of what was not collected (`TimeMarks`). */
const FOLD = 96;
const TOP = 62;
/** Up to this many instances, tall lines with a square a partition. */
export const TALL_MAX = 8;
/** Past this many partitions, squares no longer fit a line. */
const SQUARES_MAX = 24;
const PER = 12;

export interface Square { x: number; y: number; s: number; rep: boolean; got: boolean }
export interface Line {
  id: string; host: string; here: boolean; y: number; threads: number | null;
  /** Partitions of the topics read and of the repartition topics; null when not known. */
  reads: number | null; reps: number | null;
  squares: Square[] | null; bar: { reads: number; reps: number } | null;
  spans: { x: number; w: number }[];
  /** Share of what the history tells of the period, in %; null when it tells nothing. */
  share: number | null;
  /** The longest time away within it, in ms. */
  away: number | null;
}
export interface Mark { x: number; kind: 'arrival' | 'departure' | 'rebalance'; at: number; said: boolean }
export interface Presence {
  width: number; height: number; tall: boolean; h: number; top: number; end: number;
  columns: { n: number; p: number; f: number; a: number; b: number; v: number };
  axis: TimeAxis; folded: { from: number; y0: number; y1: number } | null;
  lines: Line[]; marks: Mark[]; rebalances: number; counts: boolean;
}

export function presence({ app, period, width, height, past, offsetMin }: { app: StreamApp; period: StreamPeriod; width: number; height: number; past: false | number; offsetMin: number | ((t: number) => number) }): Presence {
  const narrow = width < 1131;
  const W = Math.max(900, width);
  const columns = { n: 14, p: narrow ? 204 : 210, f: narrow ? 372 : 420, a: narrow ? 452 : 504, b: W - (narrow ? 96 : 112), v: W - 14 };
  const end = viewAt(app);
  const asked = end - SECONDS[period];
  const told = app.presence;
  const start = Math.max(app.history_start ?? 0, told?.since ?? 0, told?.from ?? 0) / 1000;
  const fold = start > asked;
  const from = fold ? Math.min(end - 1, start) : asked;
  const axis = timeAxis({ from, now: end, past, x0: fold ? columns.f + FOLD : columns.a, x1: columns.b, offsetMin, short: end - from < 20 * 3600 });
  const x = (t: number) => axis.x(Math.min(end, Math.max(from, t)));

  const items = app.instances?.items;
  const seen = told?.instances ?? [];
  const ids = [...new Set([...seen.map((s) => s.id), ...(items ?? []).map((i) => i.id)])];
  const reps = new Set(app.repartitions.map((r) => r.topic));
  const all = ids.map((id) => {
    const item = items?.find((i) => i.id === id);
    const history = seen.find((s) => s.id === id);
    const carried = app.instances?.carried?.find((c) => c.id === id);
    // Members not read: the history alone says who still runs.
    const here = items ? !!item : !!history?.spans.some((s) => s.to / 1000 >= end - 600);
    const count = (rep: boolean) => (item ? item.assigned.filter((a) => reps.has(a.topic) === rep).reduce((n, a) => n + a.partitions.length, 0) : null);
    const spans = (history?.spans ?? []).map((s) => [Math.max(from, s.from / 1000), Math.min(end, s.to / 1000)]).filter(([a, b]) => b > a).sort((a, b) => a[0] - b[0]);
    let away = 0, last = from, there = 0;
    for (const [a, b] of spans) { away = Math.max(away, a - last); there += Math.max(0, b - Math.max(a, last)); last = Math.max(last, b); }
    away = Math.max(away, end - last);
    return {
      id, host: item?.host || history?.host || carried?.host || '', here,
      threads: item ? item.threads.length : null,
      reads: item ? count(false) : (carried?.read ?? null), reps: item ? count(true) : (carried?.rep ?? null),
      got: item?.received ?? null,
      spans: spans.map(([a, b]) => ({ x: x(a), w: Math.max(2, x(b) - x(a)) })),
      share: history ? Math.min(100, Math.round((100 * there) / (end - from))) : null,
      away: history ? Math.round(away * 1000) : null,
    };
  }).sort((a, b) => Number(a.here) - Number(b.here) || a.host.localeCompare(b.host) || a.id.localeCompare(b.id));

  const tall = all.length <= TALL_MAX;
  const room = Math.max(120, height - 54 - TOP);
  const h = Math.max(tall ? 56 : 20, Math.min(74, room / Math.max(1, all.length)));
  const most = Math.max(1, ...all.map((l) => (l.reads ?? 0) + (l.reps ?? 0)));
  const lines: Line[] = all.map(({ got, ...l }, i) => {
    const y = TOP + i * h;
    const n = (l.reads ?? 0) + (l.reps ?? 0);
    const known = l.reads !== null && l.reps !== null;
    let squares: Square[] | null = null;
    if (tall && known && n <= SQUARES_MAX) {
      const k = Math.min(15, (columns.f - columns.p - 24) / Math.min(PER, Math.max(1, n)));
      squares = Array.from({ length: n }, (_, j) => {
        const rep = j >= l.reads!;
        const fresh = !!got && (rep ? j - l.reads! >= l.reps! - got.rep : j >= l.reads! - got.read);
        return { x: columns.p + (j % PER) * k, y: y + h / 2 - (n > PER ? 24 : 16) + Math.floor(j / PER) * k, s: k - 3, rep, got: l.here && fresh };
      });
    }
    const unit = (columns.f - columns.p - 62) / most;
    const bar = known && !squares ? { reads: l.reads! * unit, reps: l.reps! * unit } : null;
    return { ...l, y, squares, bar };
  });

  const foot = TOP + Math.max(1, lines.length) * h;
  const counted = told?.counted_at?.filter((a) => a / 1000 >= from && a / 1000 <= end);
  const turns = (told?.rebalances ?? []).filter((r) => r.at / 1000 >= from && r.at / 1000 <= end);
  // A label every time there is room for it, the departures served first.
  const taken: number[] = [];
  const marks: Mark[] = turns.map((r) => ({ x: x(r.at / 1000), kind: r.kind, at: r.at, said: false }));
  for (const m of [...marks].sort((a, b) => Number(b.kind === 'departure') - Number(a.kind === 'departure') || b.at - a.at)) {
    m.said = taken.every((t) => Math.abs(t - m.x) >= 100);
    if (m.said) taken.push(m.x);
  }

  return {
    width: W, height: foot + 40, tall, h, top: TOP, end: foot, columns, axis,
    folded: fold ? { from, y0: TOP, y1: foot } : null, lines, marks, rebalances: counted ? counted.length : turns.length, counts: !!counted,
  };
}
