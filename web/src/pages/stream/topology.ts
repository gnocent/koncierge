// The geometry of the topology of a Streams application, in px: what it reads, its steps with the state they keep, the repartition topics
// between them, its outputs. Pure: no Svelte, no DOM, no clock, no word. A size or a lag that is not known is null.
import type { StreamApp } from '../../lib/api/ecosystem';

export interface Source { topic: string; x: number; y: number; w: number; h: number; lag: number | null; behind_ms: number | null; produced: number | null; thick: number }
export interface Kept { name: string; changelog: string; y: number; h: number; approx: boolean; bytes: number | null; copies: number | null; /** Against the heaviest store, 0 to 1. */ part: number | null }
export interface Step { index: number; partitions: number; x: number; y: number; w: number; h: number; stores: Kept[]; moreStores: number; /** A store of it has one copy. */ bad: boolean }
export interface Pipe { topic: string; name: string; partitions: number; from: number; to: number; x0: number; x1: number; c: number; certain: boolean; lag: number | null; behind_ms: number | null; stuck: boolean; /** The other groups that read it. */ foreign: string[] }
export interface Output { /** Null: the outputs are not seen. */ topic: string | null; x: number; y: number; w: number; h: number }
export interface Topology { width: number; height: number; sources: Source[]; moreSources: number; steps: Step[]; pipes: Pipe[]; outputs: Output[]; moreOutputs: number }

const TOP = 44;
const GAP = 42;
const STORE = { min: 34, max: 58 };
/** Room between two pipes into the same step. */
const PIPE = 70;

/** As many boxes of `min` px as `h` holds, spread around `c`, the others counted. */
function column<T>(items: T[], c: number, h: number, max: number): { boxes: { item: T; y: number; h: number }[]; more: number } {
  const n = Math.min(items.length, Math.max(1, Math.floor((h + 10) / 46)));
  const bh = Math.min(max, (h - 10 * (n - 1)) / Math.max(1, n));
  const from = c - (n * (bh + 10) - 10) / 2;
  return { boxes: items.slice(0, n).map((item, i) => ({ item, y: from + i * (bh + 10), h: bh })), more: items.length - n };
}

/** A repartition topic laid from `x0` to `x1` at the height `c`. */
export function pipeOf(app: StreamApp, r: StreamApp['repartitions'][number], x0: number, x1: number, c: number): Pipe {
  return {
    topic: r.topic, name: r.name, partitions: r.partitions, from: r.from, to: r.to, x0, x1, c,
    certain: r.certain, lag: r.lag_known ? r.lag : null, behind_ms: r.behind_ms ?? null,
    stuck: !!app.checks?.some((k) => k.check === 'repart_stuck' && k.topic === r.topic),
    foreign: app.anomalies.filter((a) => a.topic === r.topic).map((a) => a.group),
  };
}

/** What waits for a step: on the sources for the first, on its repartition topics for the others. */
export function waiting(app: StreamApp, index: number): { lag: number | null; behind_ms: number | null } {
  const of = index ? app.repartitions.filter((r) => r.to === index) : app.sources;
  const ages = of.map((o) => o.behind_ms).filter((v): v is number => v !== null && v !== undefined);
  const oldest = ages.length ? Math.max(...ages) : null;
  // Beside a backlog that is not dated, the age of a topic on time would pass for that of the step.
  const undated = of.some((o) => (!o.lag_known || o.lag > 0) && (o.behind_ms === null || o.behind_ms === undefined));
  return { lag: of.length && of.every((o) => o.lag_known) ? of.reduce((n, o) => n + o.lag, 0) : null, behind_ms: undated && oldest !== null && oldest < 60_000 ? null : oldest };
}

/** `width` and `height` of the card; the drawing is wider when its steps need it. */
export function topology(app: StreamApp, width: number, height: number): Topology {
  const narrow = width < 1131;
  const left = narrow ? 158 : 186;
  const right = narrow ? 96 : 112;
  const link = narrow ? 98 : 104;
  const slim = narrow ? 104 : 118;
  const n = app.subtopologies.length;
  const a1 = 14 + left;
  const start = a1 + GAP;
  const W = Math.max(width, start + n * slim + link * (n - 1) + 40 + right);
  const o0 = W - right;
  const room = o0 - 40 - start - link * (n - 1);

  const heaviest = Math.max(1, ...(app.kept_state?.stores ?? []).map((s) => s.bytes ?? 0));
  const of = (index: number) => app.stores.filter((s) => s.subtopology === index);
  const full = app.subtopologies.filter((s) => of(s.index).length).length;
  const widths = app.subtopologies.map((s) => (n === 1 ? Math.min(430, room) : of(s.index).length ? Math.max(slim, Math.min(330, (room - slim * (n - full)) / full)) : slim));

  const fits = Math.max(1, Math.floor((height - TOP - 190) / STORE.min));
  const tallest = Math.min(fits, Math.max(1, ...app.subtopologies.map((s) => of(s.index).length)));
  const sh = Math.max(STORE.min, Math.min(STORE.max, (height - TOP - 190) / tallest));
  const h = 42 + tallest * sh + 108;
  const c = TOP + h / 2;

  let x = start + Math.max(0, (o0 - 40 - start - widths.reduce((a, w) => a + w, 0) - link * (n - 1)) / 2);
  const steps: Step[] = app.subtopologies.map((s, i) => {
    const all = of(s.index);
    // One line is left to say how many more there are.
    const shown = all.length > tallest ? all.slice(0, Math.max(1, tallest - 1)) : all;
    const kept = (changelog: string) => app.kept_state?.stores.find((k) => k.changelog === changelog);
    const step: Step = {
      index: s.index, partitions: s.partitions, x, y: TOP, w: widths[i], h,
      stores: shown.map((store, j) => {
        const k = kept(store.changelog);
        const bytes = k?.bytes ?? null;
        return { name: store.name, changelog: store.changelog, y: TOP + 38 + j * sh, h: sh, approx: store.approx, bytes, copies: k?.copies ?? null, part: bytes === null ? null : bytes / heaviest };
      }),
      moreStores: all.length - shown.length,
      bad: all.some((store) => kept(store.changelog)?.copies === 1),
    };
    x += widths[i] + link;
    return step;
  });

  const pipes: Pipe[] = steps.flatMap((step) => {
    const into = app.repartitions.filter((r) => r.to === step.index);
    return into.map((r, k) => pipeOf(app, r, step.x - link, step.x, c + (k - (into.length - 1) / 2) * PIPE));
  });

  const read = column(app.sources, c, h, 64);
  const produced = app.sources.reduce((a, s) => a + (s.produced ?? 0), 0);
  const sources: Source[] = read.boxes.map(({ item: s, y, h }) => ({
    topic: s.topic, x: 14, y, w: left, h, lag: s.lag_known ? s.lag : null, behind_ms: s.behind_ms ?? null, produced: s.produced ?? null,
    thick: 5 + (produced ? (26 * (s.produced ?? 0)) / produced : 0),
  }));

  const seen = app.written_seen && app.written.length;
  const written = column<string | null>(seen ? app.written : [null], c, h, 64);
  const outputs: Output[] = written.boxes.map(({ item, y, h }) => ({ topic: item, x: o0, y, w: right - 14, h }));

  return { width: W, height: TOP + h + 58, sources, moreSources: read.more, steps, pipes, outputs, moreOutputs: written.more };
}
