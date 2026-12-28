// The lines of the table of the Flow tab of a connector: one a topic and reader, and their order. Pure: no Svelte, no DOM, no clock.
// A figure that is not had is null, never 0.
import type { Connector, ConnectorFlow, ConnectorLoss, ConnectorReader } from '../../../lib/api/ecosystem';
import { amount, fold, laneOf, otherReaders, sumKnown, topicsOf, unsent } from './facts.ts';
import { CROWD_TOPICS } from './frame.ts';

export type Col = 'topic' | 'produced' | 'reader' | 'read' | 'unread' | 'oldest' | 'loss';
export const COLUMNS: Record<'sink' | 'source', Col[]> = {
  sink: ['topic', 'produced', 'reader', 'read', 'unread', 'oldest', 'loss'],
  source: ['topic', 'produced', 'reader', 'read', 'oldest'],
};

export interface Row {
  key: string;
  topic: string;
  produced: number | null;
  /** The consumer group; null when there is none to name (`none`), or when it is not had. */
  group: string | null;
  own: boolean;
  /** A source: it is known that nobody reads the topic. */
  none: boolean;
  health?: ConnectorReader['health'];
  read: number | null;
  unread: number | null;
  /** Ms: the age of the oldest message not read, 0 when nothing waits. */
  oldest: number | null;
  /** `oldest` is a lower bound. */
  oldestOpen: boolean;
  /** `read` is a lower bound. */
  readPartial?: boolean;
  /** Absent: nothing waits, when `known`. */
  loss?: ConnectorLoss;
  /** The reader is had: what it does not say is nothing to say. */
  known: boolean;
}

export function rowsOf(c: Connector): Row[] {
  const sink = c.type === 'sink';
  const one = (c.flows ?? []).length === 1;
  return topicsOf(c).flatMap(({ flow, own, others }) => {
    const readers = [...(own ? [own] : []), ...others];
    const rows = readers.map((r) => row(c, flow, r, one));
    // Its own reading of the topic is had from the flow even when the readers are not.
    if (sink && !own) rows.unshift(row(c, flow, undefined, one));
    return rows.length ? rows : [row(c, flow, undefined, one)];
  });
}

function row(c: Connector, flow: ConnectorFlow, r: ConnectorReader | undefined, one: boolean): Row {
  const sink = c.type === 'sink';
  const own = sink && (r ? !!r.own : true);
  const mine = own && flow.sink?.read ? flow.sink : undefined;
  const unread = r?.lag ?? mine?.lag ?? null;
  // Its own on a single topic is the age of the connector; elsewhere the age the reader says, or else its delay.
  const age = own && one ? (c.sink?.behind_ms ?? c.behind_ms) : (r?.behind?.age ?? (r?.delay === undefined ? undefined : r.delay * 1000));
  const none = !sink && !r && (!!flow.no_reader || flow.readers_total === 0);
  return {
    key: `${flow.topic}/${r?.group ?? ''}`,
    topic: flow.topic,
    produced: flow.read ? (flow.rate ?? null) : null,
    group: r?.group ?? (sink ? (c.sink?.group ?? null) : null),
    own,
    none,
    health: r?.health,
    // The speed of its own reading is that of the flow, never replaced by another.
    read: (sink && own ? mine?.read_rate : r?.rate) ?? null,
    unread,
    oldest: unread === 0 ? 0 : (age ?? null),
    oldestOpen: unread !== 0 && age !== undefined && !!r?.behind?.open,
    loss: r?.loss,
    known: !!r,
  };
}

const value = (r: Row, col: Col): number | string | null => {
  if (col === 'topic') return r.topic;
  if (col === 'reader') return r.group;
  if (col === 'loss') return r.loss?.lost ? 0 : (r.loss?.ms ?? null);
  return r[col];
};

/** What is not had stays last, both ways; a tie goes to the busiest topic, its own reader first. */
export function sortRows(rows: Row[], col: Col, down: boolean): Row[] {
  return [...rows].sort((a, b) => {
    const [x, y] = [value(a, col), value(b, col)];
    const by = x === null || y === null ? (x === null ? 1 : 0) - (y === null ? 1 : 0)
      : (typeof x === 'string' ? x.localeCompare(y as string) : x - (y as number)) * (down ? -1 : 1);
    return by || (b.produced ?? -1) - (a.produced ?? -1) || Number(b.own) - Number(a.own) || a.key.localeCompare(b.key);
  });
}

/** The readers of the listed topics that the server did not send. */
export const readersHidden = (c: Connector) => (c.flows ?? []).reduce((n, f) => n + Math.max(0, (f.readers_total ?? 0) - (f.readers?.length ?? 0)), 0);

/** How late a reader is, in one word: what has no age is never up to date. */
export function delaySaid(r: Row, retention?: number): 'late' | 'upToDate' | 'ageUnknown' | 'unknown' {
  const { state } = laneOf(r, retention);
  if (state !== 'read') return state === 'waiting' ? 'late' : 'unknown';
  return (r.health && !r.own) || r.oldest !== null || r.unread === 0 ? 'upToDate' : 'ageUnknown';
}

const behindOnes = (r: Pick<ConnectorReader, 'health'>) => r.health === 'warn' || r.health === 'bad';
const lateRow = (r: Row) => delaySaid(r) === 'late';

export interface Fold {
  shown: Row[];
  hidden: number;
  /** Of the hidden ones that were sent. */
  late: number;
  /** All sent, all judged, none late. */
  upToDate: boolean;
  /** `late` is a lower bound: some of the hidden were not sent. */
  latePartial: boolean;
  /** `hidden` is a lower bound: groups may be missing. */
  partial: boolean;
}

/** The first `max` readers, the late and the stopped ones first, and what the others may be said to be. */
export function foldReaders(rows: Row[], max: number, total: number, partial: boolean): Fold {
  const ordered = [...rows].sort((a, b) => Number(lateRow(b)) - Number(lateRow(a)));
  const { shown, hidden } = fold(ordered, max, lateRow, total);
  const rest = ordered.slice(max);
  const sent = total <= rows.length && !partial;
  return { shown, hidden, late: rest.filter(lateRow).length, upToDate: sent && rest.every((r) => !!r.health && delaySaid(r) === 'upToDate'), latePartial: !sent, partial };
}
/** null as soon as one is not had: a partial sum would pass for the whole. */
const sumAll = (values: (number | null)[]) => (values.some((v) => v === null) ? null : sumKnown(values as number[]));

export interface CrowdLine {
  topic: string;
  made: number | null;
  /** Its own reading; for a source, its worst reader, if any. */
  own: Row;
  /** Some readers of the topic may not be in the list. */
  unsent: boolean;
  /** The other readers; null when the readers are not had. */
  others: number | null;
  late: number;
  /** Every other reader has a state. */
  judged: boolean;
  flow: ConnectorFlow;
}

/** The drawing of several topics: a line a topic in the order of `topicsOf`, those past `max` in one, and the other readers, each once. */
export function crowdOf(c: Connector, max: number) {
  const sink = c.type === 'sink';
  const rows = rowsOf(c);
  const topics = topicsOf(c);
  const all: CrowdLine[] = topics.map(({ flow, own, others }) => ({
    flow,
    topic: flow.topic,
    made: flow.read ? (flow.rate ?? null) : null,
    own: rows.find((r) => r.topic === flow.topic && (!sink || r.own))!,
    unsent: unsent(flow),
    others: flow.readers_total === undefined ? null : flow.readers_total - (own ? 1 : 0),
    late: others.filter(behindOnes).length,
    judged: !unsent(flow) && others.every((r) => r.health),
  }));
  const rest = all.slice(max);
  const readers = otherReaders(c).map((r) => {
    const on = topics.flatMap((t) => t.others.filter((o) => o.group === r.group).map((o) => ({ topic: t.flow.topic, ...o })));
    const worst = worstOf(rows.filter((x) => !x.own && x.group === r.group));
    return { group: r.group, topics: on, ...worst, judged: on.every((o) => o.health) };
  });
  const made = amount(all.map((l) => l.made));
  const read = amount(all.map((l) => l.own.read));
  return {
    lines: all.slice(0, max),
    rest: rest.length ? {
      topics: rest.map((l) => l.topic),
      made: sumAll(rest.map((l) => l.made)),
      read: sumAll(rest.map((l) => l.own.read)),
      late: rest.filter((l) => delaySaid(l.own) === 'late' || l.late).length,
      // Never said of topics whose production or reading is not had.
      upToDate: rest.every((l) => l.made !== null && l.own.read !== null && delaySaid(l.own) === 'upToDate' && !l.late && l.judged),
    } : undefined,
    readers,
    made: made.v,
    madePartial: made.partial,
    // A 0 with a topic missing is not « nothing is read ».
    read: read.partial && !read.v ? null : read.v,
    readPartial: read.partial,
    /** Some consumer groups may be missing from the lists. */
    unsent: !!c.readers_cut || all.some((l) => l.unsent),
    missing: all.some((l) => l.flow.readers_partial),
  };
}

/** The oldest of what is late among the readings of one consumer group. */
export function worstOf(rows: Row[]) {
  const late = rows.filter((r) => behindOnes(r) || lateRow(r));
  const ages = late.map((r) => r.oldest).filter((v): v is number => v !== null);
  return { late: late.length > 0, oldest: ages.length ? Math.max(...ages) : null, oldestOpen: late.some((r) => r.oldestOpen) };
}

/** What the column at the right tells: what `node=` names, when the drawing has it; else the first topic of a sink whose own reading is had. */
export function chosenOf(c: Connector, node: string | null): { topic: string } | { group: string } | { rest: string[] } | null {
  // No topic has a « + » in its name: the topics folded in the drawing of a crowd.
  if (node === '+rest') {
    const rest = topicsOf(c).slice(CROWD_TOPICS).map((t) => t.flow.topic);
    if (rest.length) return { rest };
  }
  if (node?.startsWith('group:')) {
    const group = node.slice(6);
    if ((c.flows ?? []).some((f) => f.readers?.some((r) => r.group === group && !r.own))) return { group };
  } else if (node && (c.flows ?? []).some((f) => f.topic === node)) return { topic: node };
  const first = topicsOf(c)[0];
  return c.type === 'sink' && first?.own ? { topic: first.flow.topic } : null;
}
