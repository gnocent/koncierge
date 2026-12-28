// The geometry of the life of a Streams application over one scale of time, in px: what waits, a band by step when they are many, its
// instances, and what happened. Pure: no Svelte, no DOM, no word, no clock. What is not known is null or hatched, never zero.
import type { StreamApp, StreamSeries } from '../../lib/api/ecosystem';
import { agePaint, strips, timeAxis, type TimeAxis } from '../../lib/groupDraw.ts';
import { areaOf, type StreamPeriod } from '../../lib/streamsDraw.ts';
import { viewAt } from './facts.ts';
import { waiting } from './topology.ts';

const SECONDS: Record<StreamPeriod, number> = { '1h': 3600, '6h': 21_600, '24h': 86_400, '7d': 604_800, '15d': 1_296_000 };
/** Room of the fold of what was not collected (`TimeMarks`). */
const FOLD = 96;
const TOP = 40;
const PITCH = 16;
/** Past this many steps, one band each; past this many bands, the worst. */
export const STEPS_FROM = 4, STEPS_MAX = 12, INSTANCES_MAX = 12;
const LINE = 10;
export const TOPICS_MAX = 6;
const ROW = 25;

export interface Area { cells: (number | null)[]; ages: (number | null)[]; x0: number; x1: number; base: number; k: number; /** ms: the first cell, and the width of one. */ from: number; step: number }
export interface StepRow { index: number; y: number; paints: { x: number; w: number; paint: string }[]; /** What the paints are of. */ series: ReturnType<typeof onAxis>; lag: number | null; behind_ms: number | null }
export interface Seat { id: string; host: string; here: boolean; y: number; spans: { x: number; w: number }[] }
/** Many instances: how many run at each moment, as a band `h` thick at its fullest. */
export interface Crowd { y: number; h: number; max: number; points: { /** Unix seconds. */ t: number; x: number; n: number }[] }
export type Said = 'written' | 'abandoned' | 'idle' | 'silent' | 'unknown';
/** An internal topic: written over `bar`, then not written over `off`; `gone` where its topology left it. Neither: not known. */
export interface TopicRow { topic: string; repartition: boolean; said: Said; y: number; bar: { x: number; w: number } | null; off: { x: number; w: number; gone: boolean } | null }
/** The topics with no line of their own: `moved` of them changed too, `blank` where one of them is not known. */
export interface Rest { y: number; n: number; moved: number; blank: boolean }
export interface Event { kind: 'change' | 'leave'; at: number; x: number; /** The internal topics that left the topology at this change. */ gone?: string[] }
export interface Life {
  width: number; height: number; axis: TimeAxis; folded: { from: number; y0: number; y1: number } | null;
  top: number; foot: number; columns: { t: number; a: number; b: number; v: number };
  lag: { y: number; h: number; area: Area | null };
  steps: StepRow[]; more: number;
  instances: { y: number; h: number; seats: Seat[]; crowd: Crowd | null; /** Before this x, the presence says nothing. */ from: number };
  topics: TopicRow[]; rest: Rest | null;
  events: Event[];
}

const known = (v: number | null | undefined): v is number => v !== null && v !== undefined;

/** The cells of a series that fall on the axis, and the x of their two ends. */
function onAxis(series: StreamSeries | null, axis: TimeAxis, from: number) {
  if (!series) return null;
  const cut = Math.max(0, Math.ceil((from - series.from / 1000) / series.step));
  const cells = series.lag.slice(cut), ages = series.behind.slice(cut);
  if (!cells.some(known)) return null;
  const start = series.from / 1000 + cut * series.step;
  return { cells, ages, from: start * 1000, step: series.step * 1000, x0: Math.max(axis.x0, axis.x(start)), x1: Math.min(axis.x1, axis.x(start + cells.length * series.step)) };
}

/** `room`: the height left in the window; the area of what waits gives up to 60 px of its own to hold in it, not for an unfolded list. */
export function life(args: { app: StreamApp; period: StreamPeriod; width: number; past: false | number; offsetMin: number | ((t: number) => number); all?: boolean; room?: number; most?: number }): Life {
  const { app, period, width, past, offsetMin, all = false, room, most = 140 } = args;
  const narrow = width < 1131;
  const columns = { t: 14, a: narrow ? 186 : 200, b: width - (narrow ? 150 : 172), v: width - (narrow ? 136 : 156) };
  const end = viewAt(app);
  const asked = end - SECONDS[period];
  // What was collected starts after the period asked: the axis starts there, the rest is folded.
  const start = app.history_start ? Math.min(end - 1, app.history_start / 1000) : 0;
  const fold = start > asked;
  const from = fold ? start : asked;
  const axis = timeAxis({ from, now: end, past, x0: columns.a + (fold ? FOLD : 0), x1: columns.b, offsetMin, short: end - from < 20 * 3600 });

  const many = app.subtopologies.length > STEPS_FROM;
  const lagH = many ? 90 : most;
  const lag = onAxis(areaOf(app.day, app.hours, period), axis, from);
  const max = Math.max(1, ...(lag?.cells.filter(known) ?? []));
  let y = TOP + lagH;
  const area = lag ? { ...lag, base: y, k: (lagH - 8) / (max * 1.08) } : null;
  y += 12;

  const steps: StepRow[] = [];
  let more = 0;
  if (many) {
    const all = app.subtopologies.map((s) => ({ index: s.index, ...waiting(app, s.index) }));
    const worst = [...all].sort((a, b) => (b.behind_ms ?? -1) - (a.behind_ms ?? -1) || (b.lag ?? -1) - (a.lag ?? -1)).slice(0, STEPS_MAX);
    more = all.length - worst.length;
    for (const s of worst.sort((a, b) => a.index - b.index)) {
      const l = app.lags?.find((x) => x.index === s.index);
      const series = onAxis(areaOf(l?.day, l?.hours, period), axis, from);
      const paints = series ? strips(series.cells.map((c, i) => (known(c) ? agePaint(series.ages[i]) : agePaint(null))), series.x0, series.x1) : [];
      steps.push({ ...s, y, paints, series });
      y += PITCH;
    }
    if (more) y += PITCH + 4;
    y += 8;
  }

  const presence = app.presence;
  const here = new Set(app.instances?.items?.map((i) => i.id));
  const list = [...(presence?.instances ?? [])].sort((a, b) => Number(here.has(a.id)) - Number(here.has(b.id)) || a.host.localeCompare(b.host));
  const crowded = list.length > INSTANCES_MAX;
  const h = crowded ? 34 : Math.max(1, list.length) * LINE;
  const x = (ms: number) => axis.x(Math.min(end, Math.max(from, ms / 1000)));
  const seats: Seat[] = crowded ? [] : list.map((i, n) => ({
    id: i.id, host: i.host, here: here.has(i.id), y: y + n * LINE,
    spans: i.spans.filter((s) => s.to / 1000 > from).map((s) => ({ x: x(s.from), w: Math.max(2, x(s.to) - x(s.from)) })),
  }));
  let crowd: Crowd | null = null;
  const seen = presence ? Math.max(from, presence.since / 1000, presence.from / 1000) : end;
  if (crowded) {
    const points = Array.from({ length: 101 }, (_, i) => {
      const t = seen + ((end - seen) * i) / 100;
      return { t, x: axis.x(t), n: list.filter((s) => s.spans.some((p) => p.from / 1000 <= t && t <= p.to / 1000)).length };
    });
    crowd = { y, h, max: Math.max(1, ...points.map((p) => p.n)), points };
  }
  const instances = { y, h, seats, crowd, from: axis.x(Math.min(end, seen)) };
  y += h + 12;

  // The internal topics: a line for those whose life changed in the period, in the order below.
  type Lived = NonNullable<StreamApp['lives']>[number];
  const lives = app.lives ?? [];
  const born = (l: Lived) => (l.appeared ?? 0) / 1000 > from;
  const rank = (l: Lived) => (born(l) ? 0 : ['abandoned', 'idle', 'silent'].indexOf(l.status) + 1 || 9);
  const moved = lives.filter((l) => rank(l) < 9).sort((a, c) => rank(a) - rank(c) || a.topic.localeCompare(c.topic));
  const told = all ? [...moved, ...lives.filter((l) => rank(l) === 9).sort((a, c) => a.topic.localeCompare(c.topic))] : moved.slice(0, TOPICS_MAX);
  const topics: TopicRow[] = told.map((l) => {
    // Alive with no known last write is not said written.
    const said: Said = l.status !== 'live' ? (l.status as Said) : l.last_write ? 'written' : 'unknown';
    const since = l.last_write || l.open_since || 0;
    const a = x(born(l) ? l.appeared! : from * 1000);
    const stopped = said !== 'written' && said !== 'unknown' && since > 0;
    const stop = said === 'written' ? axis.x1 : stopped ? Math.max(a, x(since)) : a;
    const row = {
      topic: l.topic, repartition: l.repartition, said, y,
      bar: stop > a ? { x: a, w: stop - a } : null,
      off: stopped && axis.x1 > stop ? { x: stop, w: axis.x1 - stop, gone: said === 'abandoned' } : null,
    };
    y += ROW;
    return row;
  });
  // Not read: the topics the application has are said, hatched.
  const unread = app.lives ? 0 : (app.stores?.length ?? 0) + app.repartitions.length;
  const folded = lives.length - told.length;
  let rest: Rest | null = null;
  if (folded || unread) {
    const out = lives.filter((l) => !told.includes(l));
    rest = { y, n: folded || unread, moved: moved.filter((l) => !told.includes(l)).length, blank: unread > 0 || out.some((l) => l.status === 'unknown') };
    y += ROW;
  }

  const b = app.instances?.before;
  const dated: { kind: Event['kind']; at: number; gone?: string[] }[] = [
    ...(app.changes ?? []).map((c) => ({ kind: 'change' as const, at: c.at, gone: c.disappeared?.length ? c.disappeared : undefined })),
    ...(b && (b.state === 'dropped' || b.state === 'absent') && b.drop_to > 0 ? [{ kind: 'leave' as const, at: b.drop_to }] : []),
  ];
  const events = dated.filter((e) => e.at / 1000 >= from && e.at / 1000 <= end).sort((a, c) => a.at - c.at).map((e) => ({ ...e, x: axis.x(e.at / 1000) }));

  const over = room === undefined || all ? 0 : y + 24 - room;
  if (over > 0 && !many && lagH > 80) return life({ ...args, room: undefined, most: Math.max(80, lagH - over) });
  return {
    width, height: y + 24, axis, folded: fold ? { from: start, y0: TOP, y1: y } : null, top: TOP, foot: y, columns,
    lag: { y: TOP, h: lagH, area }, steps, more, instances, topics, rest, events,
  };
}
