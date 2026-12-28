// Who reads the messages shown: each consumer group, the worst first, and the boxes that stand at the left of the rail. Pure: no Svelte,
// no DOM, no clock. A group of which no position is known is never « up to date ».
import type { LogPartition, Message, ReadBy } from '../../../lib/api/messages.ts';
import { AGE_STEPS } from '../../../lib/groupDraw.ts';
import { hasRead } from './facts.ts';

/** `fresh`: not all read, for less than a minute. */
export type State = 'bad' | 'warn' | 'unknown' | 'fresh' | 'done';
const RANK: State[] = ['bad', 'warn', 'unknown', 'fresh', 'done'];

export interface Group {
  group: string;
  state: State;
  unread: number;
  /** The index of the oldest message not read; null: none. */
  at: number | null;
  /** The partitions of the page where it has not read all, and how many the page has. */
  parts: number[];
  of: number;
}

export const isLate = (g: Group): boolean => g.state === 'bad' || g.state === 'warn';

/** `partitions`, the log of the topic: a consumer group that it says late is late, however recent the messages shown. */
export function groupsOf(by: ReadBy, items: Pick<Message, 'partition' | 'offset' | 'timestamp'>[], partitions: LogPartition[] = []): Group[] {
  const of = new Set(items.map((m) => m.partition)).size;
  const list = by.groups.map((group, i): Group => {
    let known = false;
    let unread = 0;
    let at: number | null = null;
    const parts = new Set<number>();
    items.forEach((m, k) => {
      const read = hasRead(by, i, m);
      if (read === null) return;
      known = true;
      if (read) return;
      unread++;
      parts.add(m.partition);
      if (at === null || m.timestamp < items[at].timestamp) at = k;
    });
    const age = at === null ? 0 : (by.at - items[at].timestamp) / 1000;
    const state: State = !known ? 'unknown' : !unread ? 'done' : age < AGE_STEPS[0] ? 'fresh' : age < AGE_STEPS[1] ? 'warn' : 'bad';
    const log = cellsOf(partitions, group, undefined);
    const worst = worstOf(log.cells);
    if ((worst === 'bad' || worst === 'warn') && RANK.indexOf(worst) < RANK.indexOf(state)) {
      const waits = log.cells.filter((c) => c.state !== 'done' && c.state !== 'unknown').map((c) => c.partition);
      return { group, state: worst, unread: log.unread ?? unread, at, parts: waits, of: log.cells.length };
    }
    return { group, state, unread, at, parts: [...parts].sort((a, b) => a - b), of };
  });
  const age = (g: Group) => (g.at === null ? Infinity : items[g.at].timestamp);
  return list.sort((a, b) => RANK.indexOf(a.state) - RANK.indexOf(b.state) || age(a) - age(b) || b.unread - a.unread || a.group.localeCompare(b.group));
}

/** The heights of the boxes, and the side of a square. */
const LATE = 92;
const CALM = 76;
const MORE = 30;
const HEAD = 50;
export const SQUARE = 14;
/** The most late groups drawn large, and the most groups that each have a box. */
const LARGE = 3;
const EACH = 4;

export type Box = { y: number; h: number } & (
  | { kind: 'group'; group: Group }
  | { kind: 'more'; n: number }
  | { kind: 'many'; groups: Group[]; hidden: number }
);

/** The calm ones at the top, where their ribbon goes; those that wait below. Past a few, the calm ones are squares. */
export function boxesOf(groups: Group[], { top, bottom, width }: { top: number; bottom: number; width: number }): Box[] {
  const late = groups.filter(isLate);
  const calm = groups.filter((g) => !isLate(g));
  const below: Box[] = late.slice(0, LARGE).map((group) => ({ kind: 'group', group, y: 0, h: LATE }));
  if (late.length > LARGE) below.push({ kind: 'more', n: late.length - LARGE, y: 0, h: MORE });
  let above: Box[] = [];
  if (groups.length <= EACH) above = calm.map((group) => ({ kind: 'group', group, y: 0, h: CALM }));
  else if (calm.length) {
    const per = Math.max(1, Math.floor((width - 20) / SQUARE));
    const room = bottom - top - below.reduce((n, b) => n + b.h + 8, 0) - HEAD - 8;
    const rows = Math.max(1, Math.min(Math.ceil(calm.length / per), Math.floor((room - 16) / SQUARE)));
    const shown = calm.slice(0, rows * per);
    const hidden = calm.length - shown.length;
    above = [{ kind: 'many', groups: shown, hidden, y: 0, h: HEAD + rows * SQUARE + 8 + (hidden ? 16 : 0) }];
  }
  const boxes = [...above, ...below];
  const spare = bottom - top - boxes.reduce((n, b) => n + b.h, 0);
  const gap = Math.max(6, Math.min(40, spare / Math.max(1, boxes.length)));
  let y = top;
  for (const b of boxes) {
    b.y = y;
    y += b.h + gap;
  }
  return boxes;
}

/** For one message: how many of those whose position is known have read it, and the state of the worst that has not. */
export function readOf(by: ReadBy, groups: Group[], m: { partition: number; offset: number }): { read: number; of: number; waiting: string[]; unknown: number; state: State } {
  let read = 0;
  let unknown = 0;
  const waiting: Group[] = [];
  for (const g of groups) {
    const has = hasRead(by, by.groups.indexOf(g.group), m);
    if (has === null) unknown++;
    else if (has) read++;
    else waiting.push(g);
  }
  const state = waiting.length ? waiting.map((g) => g.state).reduce((a, b) => (RANK.indexOf(b) < RANK.indexOf(a) ? b : a)) : 'done';
  return { read, of: read + waiting.length, waiting: waiting.map((g) => g.group), unknown, state };
}

export interface Cells {
  cells: { partition: number; state: State }[];
  /** Messages that wait over the partitions that say it; null: none says it. */
  unread: number | null;
  /** When the oldest of them was written; null: none waits, or it is not dated. */
  since: number | null;
}

/** Where a consumer group stands on each partition of the topic, from its log. */
export function cellsOf(partitions: LogPartition[], group: string, offsetsAt: number | undefined): Cells {
  let unread: number | null = null;
  let oldest = 0;
  const cells = partitions.map((p) => {
    const g = p.groups?.find((x) => x.group === group);
    let state: State = 'unknown';
    if (g?.lag !== undefined) {
      unread = (unread ?? 0) + g.lag;
      if (!g.lag) state = 'done';
      else if (g.behind !== null && g.behind !== undefined) {
        oldest = Math.max(oldest, g.behind);
        state = g.behind / 1000 < AGE_STEPS[0] ? 'fresh' : g.behind / 1000 < AGE_STEPS[1] ? 'warn' : 'bad';
      }
    }
    return { partition: p.partition, state };
  });
  return { cells, unread, since: oldest && offsetsAt !== undefined ? offsetsAt - oldest : null };
}

/** The worst state of the boxes of a consumer group: its line in the panel says what the log says, not only the messages shown. */
export const worstOf = (cells: Cells['cells']): State => cells.reduce<State>((w, c) => (RANK.indexOf(c.state) < RANK.indexOf(w) ? c.state : w), 'done');

/** Where a consumer group stands on the partition where it waits the longest (then the most messages); null: it waits nowhere. */
export function waitingAt(partitions: LogPartition[], group: string): { partition: number; offset: number } | null {
  let best: { partition: number; offset: number; behind: number; lag: number } | null = null;
  for (const p of partitions) {
    const g = p.groups?.find((x) => x.group === group);
    if (!g?.lag || g.offset === undefined) continue;
    const behind = g.behind ?? 0;
    if (!best || behind > best.behind || (behind === best.behind && g.lag > best.lag)) best = { partition: p.partition, offset: g.offset, behind, lag: g.lag };
  }
  return best && { partition: best.partition, offset: best.offset };
}
