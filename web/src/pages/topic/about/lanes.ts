// Where the columns of the Description tab of a topic stand, and what goes between them. Pure.
import type { TopicReader } from '../../../lib/api/topics';

export interface Columns { p0: number; p1: number; t0: number; t1: number; g0: number; g1: number; narrow: boolean }

/** Who writes, where the topic is laid, who reads: the gaps between them are where the ribbons go. */
export function columns(width: number): Columns {
  const narrow = width < 1050;
  const spare = Math.max(0, width - 1131);
  const p = (narrow ? 140 : 152) + spare * 0.05, a = (narrow ? 38 : 62) + spare * 0.22;
  const g = (narrow ? 250 : 292) + spare * 0.1, b = (narrow ? 50 : 92) + spare * 0.3;
  return { p0: 14, p1: 14 + p, t0: 14 + p + a, t1: width - 14 - g - b, g0: width - 14 - g, g1: width - 14, narrow };
}

/** A line of the drawing (a broker, or a rack of a crowded cluster): where the ribbons touch it, and what goes through it, msg/s. */
export interface Anchor { node: string; left: number; right: number; y: number; written: number; reads: number[] }
/** The box of a consumer group: its left edge, its middle and its height. */
export interface Target { x: number; y: number; h: number }
type Points = [{ x: number; y: number; w: number }, { x: number; y: number; w: number }];

const sum = (l: number[]) => l.reduce((a, b) => a + b, 0);

/** Pixels of one msg/s, the same for what is written and what is read. */
export function scale({ anchors, made, line, height, card }: { anchors: Anchor[]; made: number; line: number; height: number; card: number }): number {
  const most = Math.max(...anchors.map((a) => a.written), 1e-9);
  const read = Math.max(...anchors.map((a) => sum(a.reads)), 1e-9);
  const groups = anchors[0]?.reads.length ?? 0;
  const widest = Math.max(...Array.from({ length: groups }, (_, g) => sum(anchors.map((a) => a.reads[g]))), 1e-9);
  return Math.min((line - 6) / most, (line - 5) / read, (height * 0.6) / (made || 1), (card * 0.62) / widest);
}

export function ribbons({ anchors, from, groups, k }: { anchors: Anchor[]; from: { x: number; y0: number; y1: number }; groups: Target[]; k: number }) {
  const written: { node: string; points: Points }[] = [];
  const live = anchors.filter((a) => a.written > 0);
  const w = live.map((a) => Math.max(1.6, a.written * k));
  const room = from.y1 - from.y0;
  const gap = Math.max(0, Math.min(16, (room - 40 - sum(w)) / Math.max(1, live.length - 1)));
  const tall = sum(w) + gap * (live.length - 1);
  const mean = sum(live.map((a) => a.y)) / (live.length || 1);
  let at = Math.max(from.y0 + 18, Math.min(from.y1 - 18 - tall, mean - tall / 2));
  live.forEach((a, i) => {
    written.push({ node: a.node, points: [{ x: from.x, y: at + w[i] / 2, w: w[i] }, { x: a.left, y: a.y, w: w[i] }] });
    at += w[i] + gap;
  });

  const read: { node: string; group: number; points: Points }[] = [];
  const wide = (v: number) => (v > 0 ? Math.max(1.4, v * k) : 0);
  groups.forEach((g, j) => {
    const from = anchors.filter((a) => a.reads[j] > 0);
    const gw = from.map((a) => wide(a.reads[j]));
    const sp = Math.max(0, Math.min(5, (g.h * 0.8 - sum(gw)) / Math.max(1, from.length - 1)));
    let y = g.y - (sum(gw) + sp * (from.length - 1)) / 2;
    from.forEach((a, i) => {
      const mine = a.reads.map(wide);
      const start = a.y - sum(mine) / 2 + sum(mine.slice(0, j)) + mine[j] / 2;
      read.push({ node: a.node, group: j, points: [{ x: a.right, y: start, w: gw[i] }, { x: g.x, y: y + gw[i] / 2, w: gw[i] }] });
      y += gw[i] + sp;
    });
  });
  return { written, read };
}

/** A consumer group of the topic as it is drawn; null: not measured. */
export interface Seen { group: string; members: number; rate: number | null; lag: number | null; /** s */ age: number | null; /** `age` is only a floor. */ open: boolean; stopped: boolean; late: boolean; cross: number | null; lost: boolean; stoppedAt?: number }
type Read = Pick<TopicReader, 'group' | 'members' | 'rate' | 'lag' | 'health' | 'behind' | 'rate_unknown' | 'last_advance'> & { lost_messages?: number };
type Node = { name: string; stopped?: boolean; copies?: { cross_rack: number; unknown_rack?: number } };

/** Partitions read from another rack; null: the rack of the readers is not known. */
export const across = (node: Node | undefined): number | null => (!node?.copies || node.copies.unknown_rack ? null : node.copies.cross_rack);

export type Delay = { kind: 'unknown' | 'upToDate' | 'unread' } | { kind: 'behind' | 'atLeast'; ms: number };

/** How late a reader is. Only a closed age under a minute, or nothing waiting, is up to date. */
export function delayOf({ lag, age, open, late }: { lag: number | null; /** s */ age: number | null; open: boolean; late: boolean }): Delay {
  if (lag === null) return { kind: 'unknown' };
  if (lag === 0) return { kind: 'upToDate' };
  if (age === null || (open && age < 60)) return { kind: 'unread' };
  if (open) return { kind: 'atLeast', ms: age * 1000 };
  return late || age >= 60 ? { kind: 'behind', ms: age * 1000 } : { kind: 'upToDate' };
}

/** Stopped first, then those read late from the oldest, then the greatest. */
export function seen(readers: Read[], nodes: Node[]): Seen[] {
  const of = new Map(nodes.map((n) => [n.name, n]));
  return readers
    .map((r): Seen => {
      const stopped = !!of.get(r.group)?.stopped;
      return {
        group: r.group, members: r.members, stopped, late: !stopped && r.health === 'bad', lost: !!r.lost_messages, stoppedAt: r.last_advance,
        rate: r.rate_unknown ? null : r.rate, lag: r.lag ?? null, age: r.behind === undefined ? null : ((r.behind.open ? r.behind.lo : r.behind.age) ?? r.behind.lo) / 1000, open: !!r.behind?.open, cross: across(of.get(r.group)),
      };
    })
    .sort((a, b) => Number(b.stopped) - Number(a.stopped) || Number(b.late) - Number(a.late) || (a.late ? (b.age ?? 0) - (a.age ?? 0) : 0) || (b.rate ?? -1) - (a.rate ?? -1));
}

/** Where the consumer groups stand, between `top` and `foot`: a card each up to three, then a line each; past seven, the last box holds the rest. */
export function arrange(n: number, faults: number, top: number, foot: number, stopped = 0) {
  const all = foot - top;
  if (n <= 3) {
    const h = Math.min(all, n < 2 ? 280 : (all - 14 * (n - 1)) / n);
    const y = n < 2 ? top + (all - h) / 2 : top;
    return { cards: true, folded: 0, boxes: Array.from({ length: n }, (_, i) => ({ y0: y + i * (h + 14), h })) };
  }
  let kept = n > 7 ? Math.max(5, Math.min(6, faults)) : n;
  // A stopped reader keeps its line, as long as lines of 36 px hold above the fold.
  if (stopped > kept) kept = Math.min(stopped, Math.max(kept, Math.floor((all * 2 / 3) / 44)));
  const folded = n - kept;
  const rest = folded ? Math.min(all / 3, 30 + Math.ceil(folded / 2) * 19) : 0;
  const h = Math.min(96, (all - (folded ? rest + 8 : 0) - 8 * (kept - 1)) / kept);
  const boxes = Array.from({ length: kept }, (_, i) => ({ y0: top + i * (h + 8), h }));
  if (folded) boxes.push({ y0: top + kept * (h + 8), h: rest });
  return { cards: false, folded, boxes };
}
