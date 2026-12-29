// Topics, axis Lots: which topics send their messages in lots too small, and what the brokers would receive if the lots were full.
// Pure: no DOM, no router, no clock. The figures are those of GET batching; one absent is not measured, never 0.
import type { Batching, BatchTopic } from '../../../lib/api/writes';
import { crateShape } from '../../../lib/writes/crate.ts';

export { crateShape };

/** The topics drawn before « n others » leads to the table. */
export const MORE_AFTER = 8;
/** The lot that Kafka producers make by default. */
export const DEFAULT_LOT = 16 * 1024;
/** Under this much measure the figures are those of a short while: the screen says how long. */
export const FULL_WINDOW_S = 900;

/** The lots the topic writes today for one it would write if they were full; absent when the topic has no target. */
export function gainOf(t: BatchTopic): number | undefined {
  return t.lots > 0 && t.target_lots !== undefined && t.target_lots > 0 ? t.lots / t.target_lots : undefined;
}

/** A gain as said: a decimal under 3 (1,5 times fewer), whole above. */
export const gainRounded = (g: number): number => (g < 3 ? Math.round(g * 10) / 10 : Math.round(g));

/** The lots a second that the regrouping would spare. */
const saved = (t: BatchTopic): number => (t.target_lots !== undefined ? t.lots - t.target_lots : 0);
/** Nothing to gain: the lots are as full as they can be (« 1 time fewer » says nothing). */
export const noGain = (t: BatchTopic): boolean => gainRounded(gainOf(t) ?? 1) <= 1;
const byWork = (a: BatchTopic, b: BatchTopic): number => saved(b) - saved(a) || a.topic.localeCompare(b.topic);

/** The topics to regroup, the most work spared first. */
export const regrouped = (b: Batching): BatchTopic[] => (b.topics ?? []).filter((t) => t.regroup).sort(byWork);
/** Every topic measured, the same order: the table lists those with nothing to gain too. */
export const measuredTopics = (b: Batching): BatchTopic[] => [...(b.topics ?? [])].sort(byWork);
/** The topics judged that would gain too little. */
export const littleCount = (b: Batching): number => Math.max(0, (b.judged ?? 0) - (b.regroup ?? 0));

/**
 * The lot aimed at as it is: the server limits the messages aimed at to what a partition receives in one second, so `target_messages` may be far
 * under `target_bytes / message_bytes`. Under 0,75 of the target, and fewer messages than the target holds, the lot weighs what those messages weigh (`limited`); else the target stands.
 */
export function aimed(t: BatchTopic): { bytes: number; messages: number; limited: boolean } | undefined {
  if (t.target_bytes === undefined || !t.target_messages) return undefined;
  if (t.message_bytes !== undefined && t.target_messages * t.message_bytes < 0.75 * t.target_bytes && t.target_messages < Math.floor(t.target_bytes / t.message_bytes)) return { bytes: t.target_messages * t.message_bytes, messages: t.target_messages, limited: true };
  return { bytes: t.target_bytes, messages: t.target_messages, limited: false };
}

/** The key of the legend of the crate: with a key (`keyed_messages`) a lot limited to a second is what the topic receives, else what a partition does. */
export function captionKey(t: BatchTopic, a: { limited: boolean }) {
  if (a.limited) return t.keyed_messages !== undefined ? ('tboard.lots.crateKeyed' as const) : ('tboard.lots.crateSecond' as const);
  return t.target_bytes === DEFAULT_LOT ? ('tboard.lots.crate' as const) : ('tboard.lots.crateAimed' as const);
}

/** The words of the wait: « without a key » when the figure is that of messages without a key (`keyed_messages` present). */
export const waitKeys = (t: BatchTopic) =>
  t.keyed_messages === undefined
    ? ({ in: 'tboard.lots.waitIn', cell: 'tboard.lots.waitCell' } as const)
    : ({ in: 'tboard.lots.waitNoKey', cell: 'tboard.lots.waitCellKeyed' } as const);

/** The part of the lots of the cluster that the topics to regroup would spare, in whole percent; absent when the server does not say. */
export const sparedPercent = (b: Batching): number | undefined => (b.spared === undefined ? undefined : Math.round(b.spared * 100));

/** What a lot holds of the target it is compared to. */
export const attente = (ms: number): number => Math.round((ms / 1000) * (ms < 1000 ? 100 : 10)) / (ms < 1000 ? 100 : 10);

const WINDOWS = [1, 2, 3, 4, 5, 6, 8, 10, 15, 20, 25, 30, 40, 50, 60, 80, 100, 150, 200, 250, 300, 400, 500, 600, 800, 1000, 1500, 2000, 2500, 3000, 4000, 5000, 6000, 8000, 10000, 15000, 20000, 30000, 40000, 60000];

/** The slice of time the two conveyors show: the longest one that holds ten lots at most (one at least), in ms. */
export function windowOf(lots: number): { ms: number; n: number } {
  let best = WINDOWS[0];
  for (const ms of WINDOWS) {
    if (Math.round((lots * ms) / 1000) <= 10) best = ms;
  }
  const n = Math.round((lots * best) / 1000);
  if (n >= 1) return { ms: best, n: Math.min(10, n) };
  // So few lots that even the longest slice holds none: one lot, over the time it takes.
  return { ms: Math.round((1000 / lots) * 10) / 10, n: 1 };
}

export interface Conveyors {
  ms: number;
  /** The messages of each lot as they are today, and as they would be if the lots were full: the same messages. */
  today: number[];
  full: number[];
  total: number;
}

/** The two conveyors of a topic; absent when what they need is not measured. */
export function conveyors(t: BatchTopic): Conveyors | undefined {
  if (!(t.lots > 0) || t.messages_per_lot === undefined || !t.target_messages) return undefined;
  const { ms, n } = windowOf(t.lots);
  const total = Math.max(1, Math.round(n * t.messages_per_lot));
  const today = Array.from({ length: n }, (_, i) => Math.floor(((i + 1) * total) / n) - Math.floor((i * total) / n));
  const full: number[] = [];
  for (let left = total; left > 0; left -= t.target_messages) full.push(Math.min(left, t.target_messages));
  return { ms, today, full, total };
}

/** The messages one square stands for, for the legend: the same in every crate of a topic. */
export const squareOf = (plein: number): number => crateShape(40, 1, plein).per;

/** The duration a conveyor shows, said in ms or in s. */
export const sliceSaid = (ms: number): { unit: 'ms' | 's'; v: number } => (ms < 1000 ? { unit: 'ms', v: ms } : { unit: 's', v: ms / 1000 });

export type SortKey = 'topic' | 'lot' | 'lots' | 'target' | 'gain' | 'wait';
/** The rows of the table sorted on a head; a figure not measured comes last whatever the way. */
export function sortRows(rows: BatchTopic[], key: SortKey, down: boolean): BatchTopic[] {
  const of = (t: BatchTopic): number | string | undefined => {
    switch (key) {
      case 'topic': return t.topic;
      case 'lot': return t.messages_per_lot;
      case 'lots': return t.lots;
      case 'target': return aimed(t)?.bytes;
      case 'gain': return noGain(t) ? undefined : saved(t);
      case 'wait': return noGain(t) ? undefined : t.wait_ms;
    }
  };
  return [...rows].sort((a, b) => {
    const [x, y] = [of(a), of(b)];
    if (x === undefined || y === undefined) return x === y ? 0 : x === undefined ? 1 : -1;
    const d = typeof x === 'string' ? x.localeCompare(y as string) : (x as number) - (y as number);
    return down ? -d : d;
  });
}

/** A name on one line if it fits, else on two cut after a dot, a dash or an underscore, else shortened in the middle. */
export function breakName(name: string, fits: (s: string) => boolean, abbreviate: (s: string) => string): string[] {
  if (fits(name)) return [name];
  let cut = 0;
  for (let i = 0; i < name.length - 1; i++) {
    if ('.-_'.includes(name[i]) && fits(name.slice(0, i + 1))) cut = i + 1;
  }
  if (cut === 0) return [abbreviate(name)];
  const rest = name.slice(cut);
  return [name.slice(0, cut), fits(rest) ? rest : abbreviate(rest)];
}
