// The table of the axis Bout en bout: the chain of the drawing, one line a topic and consumer group, then the topics nobody reads. Pure.
// Every figure comes from `pathModel`, the one reading of `flow.paths`: nothing is counted twice.
import type { Flow, FlowPair } from '../../lib/api/flow';
import { addWeights, type Weight } from '../../lib/weight.ts';
import type { Lu } from './address';
import { pathModel, type PathModel } from './path';

export type PathCol = 'producers' | 'topic' | 'written' | 'brokers' | 'consumers' | 'group' | 'read' | 'lag';
export const PATH_COLUMNS: PathCol[] = ['producers', 'topic', 'written', 'brokers', 'consumers', 'group', 'read', 'lag'];
/** The same on a phone: the topic comes first. */
export const NARROW_COLUMNS: PathCol[] = ['topic', 'written', 'group', 'read', 'lag', 'producers', 'brokers', 'consumers'];
export const PATH_SORTED: PathCol = 'written';

export interface PathRow {
  key: string;
  topic: string;
  /** The folded rest of the topics: `topicCount` of them, no choice. */
  topicRest: boolean;
  topicCount: number;
  topicLu: Lu | null;
  color: string;
  producers: number | null;
  writers: string[];
  written: number;
  /** The bytes of what is written, and of what the group reads of it; absent when they are not known. */
  weight?: Weight;
  readWeight?: Weight;
  partial: boolean;
  brokers: number | null;
  /** A line without a consumer group: `all`, nobody reads the topic; `part`, the line of the `nobodyCount` topics of a family nobody reads, with their rate; `unknown`, the readers are not measured, or the topic is empty. */
  nobody?: 'all' | 'part' | 'unknown';
  nobodyCount?: number;
  /** Absent on a line without a consumer group. */
  group?: string;
  groupRest?: boolean;
  /** Consumer groups behind a folded line. */
  groupCount?: number;
  groupLu?: Lu | null;
  consumers?: number | null;
  /** Absent on a line without a consumer group, and when the rate of the pair is not measured. */
  read?: number;
  /** The rate read is a floor. */
  readPartial?: boolean;
  stopped?: boolean;
  state?: 'ok' | 'warn' | 'bad' | 'unknown';
  /** Seconds the oldest message of the pair has waited; null when it is not measured. */
  late?: number | null;
  /** The rate read is an even share, not a measure. */
  approx: boolean;
}

export function chainRows(flow: Flow, model: PathModel = pathModel(flow)): PathRow[] {
  const brokersOf = new Map<string, Set<string>>();
  for (const w of model.writes) {
    const s = brokersOf.get(w.t) ?? brokersOf.set(w.t, new Set()).get(w.t)!;
    if (w.p.startsWith('b:')) s.add(w.p);
    else for (const p of model.places) if (p.rack === w.p.slice(2)) s.add(`b:${p.n}`);
  }
  const groups = new Map(model.groups.map((g) => [g.id, g]));
  const pairs = new Map<string, { t: string; g: string; read: number; weights: Weight[]; members: Set<string> }>();
  for (const c of model.chains) {
    const k = `${c.t}|${c.g}`;
    const e = pairs.get(k) ?? pairs.set(k, { t: c.t, g: c.g, read: 0, weights: [], members: new Set() }).get(k)!;
    e.read += c.r;
    e.weights.push(c.weight);
    if (c.m) e.members.add(c.m);
  }
  // The lag, the age, the state and the rate read of a line are those of its pair (what the read link of the logical view says, by the ids of the nodes, the folded ones too), never those of the whole consumer group.
  const told = new Map<string, FlowPair>((flow.pairs ?? []).map((p) => [`${p.topic}|${p.group}`, p]));
  const rows: PathRow[] = [];
  for (const q of model.topics) {
    const lu: Lu | null = q.kind === 'others' ? null : { kind: q.kind === 'family' ? 'family' : 'topic', name: q.name };
    const base = {
      topic: q.name,
      topicRest: q.kind === 'others',
      topicCount: q.count,
      topicLu: lu,
      color: q.color,
      producers: q.producers.count,
      writers: q.producers.writers,
      written: q.written,
      weight: q.weight,
      partial: q.partial,
      brokers: model.writes.some((w) => w.t === q.id) ? (brokersOf.get(q.id)?.size ?? 0) : null,
    };
    const mine = [...pairs.values()].filter((e) => e.t === q.id);
    // A node of topics has a line at least: its couples, or the word that says why it has none.
    if (!mine.length) {
      if (q.unread) rows.push({ ...base, key: q.id, nobody: 'all', approx: false });
      else if (q.noReader > 0) rows.push({ ...base, key: `${q.id}|lost`, nobody: 'part', nobodyCount: q.noReader, written: q.noReaderRate, weight: undefined, approx: false });
      else rows.push({ ...base, key: q.id, nobody: 'unknown', approx: false });
      continue;
    }
    for (const e of mine) {
      const g = groups.get(e.g);
      if (!g) continue;
      const pair = flow.pairs ? told.get(`${q.id}|${g.id}`) : undefined;
      rows.push({
        ...base,
        key: `${q.id}|${g.id}`,
        group: g.name,
        groupRest: g.kind === 'others',
        groupCount: g.count,
        groupLu: g.kind === 'others' ? null : { kind: g.kind === 'group_family' ? 'group_family' : 'group', name: g.name },
        consumers: e.members.size || g.memberCount,
        // Without the pairs the rate is that of the chains, and the lag is not told.
        read: flow.pairs ? pair?.rate : e.read,
        readWeight: addWeights(e.weights),
        readPartial: !!pair?.rate_partial,
        stopped: pair?.stopped,
        state: pair?.state,
        late: pair?.delay ?? null,
        approx: flow.pairs ? !!pair?.approx : model.approx || model.even,
      });
    }
    if (q.noReader > 0 && !q.unread) rows.push({ ...base, key: `${q.id}|lost`, nobody: 'part', nobodyCount: q.noReader, written: q.noReaderRate, weight: undefined, approx: false });
  }
  return rows;
}

function valueOf(r: PathRow, col: PathCol): (number | string | null)[] {
  switch (col) {
    case 'topic':
      return [r.topic];
    case 'group':
      return [r.group ?? null];
    case 'lag':
      return r.group === undefined || (!r.stopped && !r.state) ? [null] : [r.stopped ? 3 : r.state === 'ok' ? 0 : r.state === 'bad' ? 2 : 1, r.late ?? null];
    default:
      return [r[col] ?? null];
  }
}

/** Sorted on a column; a line without the figure comes last whatever the way, and equal lines keep the order of the topics. */
export function sortPathRows(rows: PathRow[], col: PathCol, down: boolean): PathRow[] {
  const order = new Map(rows.map((r, i) => [r.key, i]));
  return [...rows].sort((a, b) => {
    if (a.topicRest !== b.topicRest) return Number(a.topicRest) - Number(b.topicRest);
    const [x, y] = [valueOf(a, col), valueOf(b, col)];
    for (let i = 0; i < x.length; i++) {
      const [u, v] = [x[i], y[i]];
      if (u === v) continue;
      if (u === null) return 1;
      if (v === null) return -1;
      const d = typeof u === 'string' ? u.localeCompare(String(v), undefined, { numeric: true }) : u - Number(v);
      if (d) return down ? -d : d;
    }
    return (order.get(a.key) ?? 0) - (order.get(b.key) ?? 0);
  });
}

const is = (lu: Lu | null | undefined, w: Lu | null) => !!lu && !!w && lu.kind === w.kind && lu.name === w.name;
/** The lines of the chosen object: a topic or a consumer group has several. */
export const litPathRows = (rows: PathRow[], lu: Lu | null): string[] => (lu ? rows.filter((r) => is(lu, r.topicLu) || is(lu, r.groupLu ?? null)).map((r) => r.key) : []);
/** What is chosen is lit by its first line; the other lines are lit with it. Without a choice, none is marked (the column speaks of the cluster). */
export const chosenPathRow = (rows: PathRow[], lu: Lu | null): string | undefined => (lu ? litPathRows(rows, lu)[0] : undefined);

/** The export of the table: its lines, in the order of its default sort; a figure not known is null. */
export const pathExportRows = (flow: Flow): Record<string, unknown>[] =>
  sortPathRows(chainRows(flow), PATH_SORTED, true).map((r) => ({
    topic: r.topicRest ? null : r.topic,
    topics_folded: r.topicRest ? r.topicCount : null,
    producers: r.producers,
    written: r.written,
    written_partial: r.partial,
    brokers: r.brokers,
    nobody_reads: r.nobody ?? null,
    topics_unread: r.nobody === 'part' ? r.nobodyCount : null,
    group: r.group === undefined || r.groupRest ? null : r.group,
    consumers: r.consumers ?? null,
    read: r.read ?? null,
    read_partial: r.read === undefined ? null : !!r.readPartial,
    read_approx: r.read === undefined ? null : r.approx,
    delay: r.late ?? null,
    state: r.group === undefined ? null : r.stopped ? 'stopped' : (r.state ?? null),
  }));
