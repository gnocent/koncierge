// The lines of the table of the Flow screen, one layout an axis, and their order. Pure: no Svelte, no DOM. A figure not known is null.
import type { Flow, FlowLink, FlowNode } from '../../lib/api/flow';
import { addWeights, weightOf, type Weight } from '../../lib/weight.ts';
import type { ListAxis, Lu } from './address.ts';
import { loadWeights } from './brokers.ts';

export type Col =
  | 'name' | 'topics' | 'noReader' | 'producers' | 'produced' | 'reads' | 'late' | 'unread'
  | 'group' | 'members' | 'read' | 'oldest' | 'day'
  | 'rack' | 'copied' | 'total' | 'ofMedian' | 'led' | 'state';

/** Under the late reads of a line: nothing is painted sound while the collection is silent. */
export const lateBase = (reads: number | null | undefined, mute: boolean): string => (mute ? 'url(#fl-mute)' : reads ? 'url(#fl-ok)' : 'url(#gd-missing)');

export const COLUMNS: Record<ListAxis, Col[]> = {
  family: ['name', 'topics', 'noReader', 'producers', 'produced', 'reads', 'late', 'unread'],
  topic: ['name', 'producers', 'produced', 'group', 'members', 'read', 'unread', 'oldest', 'day'],
  broker: ['name', 'rack', 'produced', 'read', 'copied', 'total', 'ofMedian', 'led', 'state'],
};
/** The widths of the card under which a column goes: what it says stays in the detail and in a tooltip. */
const NEEDS: Partial<Record<Col, number>> = {
  members: 1350, day: 1060,
  // A phone keeps the name and the column of the trouble.
  topics: 600, noReader: 600, producers: 600, produced: 600, reads: 600, group: 600, read: 600, rack: 600, copied: 600, total: 600, ofMedian: 600, led: 600, unread: 500,
};
export const shownColumns = (axis: ListAxis, width: number): Col[] => COLUMNS[axis].filter((c) => width >= (NEEDS[c] ?? 0));

export const SORTED: Record<ListAxis, Col> = { family: 'late', topic: 'oldest', broker: 'total' };

export interface Row {
  key: string;
  /** What a click chooses; null for the line of the others. */
  lu: Lu | null;
  /** The others, folded: `count` of them. */
  rest: boolean;
  name: string;
  count: number;
  topics?: number;
  noReader?: number | null;
  producers?: number | null;
  produced?: number | null;
  reads?: number;
  late?: number;
  bad?: number;
  unread?: number | null;
  /** The id of the node of the consumer group; no `group` on a topic nobody reads. */
  groupId?: string;
  group?: string;
  members?: NonNullable<FlowNode['people']>;
  membersTotal?: number;
  read?: number | null;
  approx?: boolean;
  /** Seconds. */
  age?: number | null;
  stopped?: boolean;
  /** Of a family: its readings left with messages unread by a consumer group that is stopped. */
  halted?: number;
  /** The reading is not judged: neither late nor up to date. */
  unjudged?: boolean;
  readPartial?: boolean;
  readUnknown?: boolean;
  trend?: 'up' | 'down';
  /** The server's share of the produce that is not read, with a rising trend. */
  net?: number;
  rack?: string;
  copied?: number;
  total?: number;
  ofMedian?: number | null;
  led?: number;
  state?: 'down' | 'empty' | 'uneven';
  partial?: boolean;
  /** The bytes a second behind the rates of the line, for their bubbles: only those that are known. */
  weights?: Partial<Record<Rated, Weight>>;
}
/** The columns that hold a rate. */
export type Rated = 'produced' | 'read' | 'copied' | 'total';
const weigh = (of: Partial<Record<Rated, Weight>>): Pick<Row, 'weights'> => {
  const known = Object.entries(of).filter(([, w]) => w.known && w.sum > 0);
  return known.length ? { weights: Object.fromEntries(known) } : {};
};

const sum = <T>(l: T[], of: (v: T) => number) => l.reduce((a, v) => a + of(v), 0);
const makersOf = (flow: Flow) => new Map((flow.producers ?? []).map((p) => [p.id, p.uncounted ? null : p.count]));

function families(flow: Flow): Row[] {
  const makers = makersOf(flow);
  const nodes = flow.topics ?? [];
  const shown = nodes.filter((n) => n.kind !== 'others').length;
  const stopped = new Set((flow.groups ?? []).filter((g) => g.stopped).map((g) => g.id));
  const halted = new Map<string, number>();
  for (const l of flow.links ?? []) if (l.kind === 'read' && l.lag && stopped.has(l.target)) halted.set(l.source, (halted.get(l.source) ?? 0) + (l.pairs || 1));
  return nodes.map((n): Row => {
    const rest = n.kind === 'others';
    return {
      key: n.id,
      lu: rest ? null : { kind: 'family', name: n.name },
      rest,
      name: n.name,
      count: rest ? Math.max(1, flow.whole.families - shown) : n.count,
      topics: n.count,
      noReader: flow.no_reader_unknown ? null : (n.no_reader ?? 0),
      producers: makers.get(`p:${n.id}`) ?? null,
      produced: n.rate,
      partial: n.rate_partial,
      reads: n.pairs,
      late: n.trouble,
      halted: halted.get(n.id),
      bad: n.bad ?? 0,
      unread: n.lag_unknown ? null : (n.lag ?? 0),
      ...weigh({ produced: weightOf([n]) }),
    };
  });
}

/** The slope of what a reading has not read: the server's (catchup.trend, from the same speeds as the delay), never the curve's. */
const trendOf = (l: FlowLink): 'up' | 'down' | undefined => (l.catchup?.trend === 'rising' ? 'up' : l.catchup?.trend === 'falling' ? 'down' : undefined);

function readings(flow: Flow): Row[] {
  const makers = makersOf(flow);
  const topics = new Map((flow.topics ?? []).map((n) => [n.id, n]));
  const groups = new Map((flow.groups ?? []).map((n) => [n.id, n]));
  const folded: FlowLink[] = [];
  const rows: Row[] = [];
  for (const l of flow.links ?? []) {
    if (l.kind !== 'read') continue;
    const t = topics.get(l.source);
    const g = groups.get(l.target);
    if (!t || !g || t.kind === 'others' || g.kind === 'others') {
      folded.push(l);
      continue;
    }
    const stopped = !!g.stopped;
    const behind = g.behind?.age ?? g.behind?.lo;
    rows.push({
      key: `${l.source} ${l.target}`,
      lu: { kind: g.kind === 'group_family' ? 'group_family' : 'group', name: g.name },
      rest: false,
      name: t.name,
      count: 1,
      producers: makers.get(`p:${t.id}`) ?? null,
      produced: t.rate,
      partial: t.rate_partial,
      groupId: g.id,
      group: g.name,
      members: g.people,
      membersTotal: g.members,
      read: l.rate,
      approx: l.approx,
      unread: g.lag_unknown ? null : l.lag,
      late: l.trouble,
      bad: l.bad ?? 0,
      // A reading that is abandoned is not judged, so has no delay: the age of its consumer group stands for it.
      age: l.delay ?? (stopped && behind !== undefined ? behind / 1000 : null),
      stopped,
      unjudged: !stopped && l.pairs === 0,
      readPartial: (g as { rate_partial?: boolean }).rate_partial,
      readUnknown: g.rate_unknown,
      trend: trendOf(l),
      net: l.catchup?.net_pct,
      ...weigh({ produced: weightOf([t]), read: weightOf([l]) }),
    });
  }
  for (const t of topics.values()) {
    if (t.kind === 'others' || t.readers || !t.no_reader) continue;
    rows.push({ key: t.id, lu: { kind: 'topic', name: t.name }, rest: false, name: t.name, count: 1, producers: makers.get(`p:${t.id}`) ?? null, produced: t.rate, partial: t.rate_partial, ...weigh({ produced: weightOf([t]) }) });
  }
  const others = [...topics.values()].filter((n) => n.kind === 'others');
  if (others.length || folded.length) {
    const count = sum(others, (n) => n.count) || folded.length;
    rows.push({
      key: 'rest',
      lu: null,
      rest: true,
      name: '',
      count,
      produced: others.length ? sum(others, (n) => n.rate) : null,
      read: sum(folded, (l) => l.rate),
      ...weigh({ produced: weightOf(others), read: weightOf(folded) }),
      unread: sum(folded, (l) => l.lag),
      late: sum(folded, (l) => l.trouble),
      bad: sum(folded, (l) => l.bad ?? 0),
    });
  }
  return rows;
}

function brokers(flow: Flow): Row[] {
  const median = flow.broker_median;
  return (flow.broker_load ?? []).map((b): Row => {
    const total = b.rate + b.read + b.replication;
    const w = loadWeights([b]);
    return {
      key: `b:${b.id}`,
      lu: { kind: 'broker', name: String(b.id) },
      rest: false,
      name: String(b.id),
      count: 1,
      rack: b.rack,
      produced: b.down ? null : b.rate,
      read: b.down ? null : b.read,
      copied: b.down ? undefined : b.replication,
      total: b.down ? undefined : total,
      ofMedian: !b.down && median ? total / median : null,
      led: b.partitions,
      partial: b.rate_partial,
      state: b.down ? 'down' : b.replicas === 0 ? 'empty' : b.uneven ? 'uneven' : undefined,
      ...weigh({ ...w, total: addWeights(Object.values(w)) }),
    };
  });
}

/** What a column is sorted on; a list compares item by item, and null comes last whatever the way. */
function valueOf(r: Row, col: Col): (number | string | null)[] {
  switch (col) {
    case 'name':
      return [r.rack === undefined ? r.name : Number(r.name)];
    case 'group':
      return [r.group ?? null];
    case 'rack':
      return [r.rack || null];
    case 'members':
      return [r.membersTotal ?? null];
    case 'oldest':
      // What is to treat, what is late, what is stopped, then by age and by rate; a topic nobody reads last.
      return r.group === undefined ? [null, null, r.produced ?? 0] : [r.bad ? 3 : r.late ? 2 : r.stopped ? 1 : 0, r.late || r.stopped ? (r.age ?? 0) : 0, r.read ?? 0];
    case 'late':
      return [r.reads ? (r.late ?? 0) / r.reads : 0, r.late ?? 0];
    case 'state':
      return [r.state ?? null];
    case 'day':
      return [null];
    default:
      return [r[col] ?? null];
  }
}

function compare(a: Row, b: Row, col: Col, down: boolean): number {
  const [x, y] = [valueOf(a, col), valueOf(b, col)];
  for (let i = 0; i < x.length; i++) {
    const [u, v] = [x[i], y[i]];
    if (u === v) continue;
    if (u === null) return 1;
    if (v === null) return -1;
    const d = typeof u === 'string' ? u.localeCompare(String(v)) : u - Number(v);
    if (d) return down ? -d : d;
  }
  return a.key.localeCompare(b.key, undefined, { numeric: true });
}

export function flowRows(flow: Flow, axis: ListAxis, sort: Col, down: boolean): Row[] {
  const rows = axis === 'family' ? families(flow) : axis === 'topic' ? readings(flow) : brokers(flow);
  return rows.sort((a, b) => Number(a.rest) - Number(b.rest) || compare(a, b, sort, down));
}

const isOf = (r: Row, lu: Lu) => (r.lu?.kind === lu.kind && r.lu.name === lu.name) || (lu.kind === 'topic' && r.rack === undefined && r.name === lu.name);

/** The line that is lit first: that of the chosen object; without a choice, the first. */
export function chosenRow(rows: Row[], lu: Lu | null): string | undefined {
  if (!lu) return rows.find((r) => !r.rest)?.key;
  return rows.find((r) => isOf(r, lu))?.key;
}

/** Every line of the chosen object: a consumer group has one a topic. */
export const litRows = (rows: Row[], lu: Lu | null): string[] => (lu ? rows.filter((r) => isOf(r, lu)).map((r) => r.key) : []);

/** The export of the table: one line a topic or family read by a consumer group, then the topics nobody reads. A figure not known is null. */
export function pairRows(flow: Flow): Record<string, unknown>[] {
  const topics = new Map([...(flow.scope ?? []), ...(flow.topics ?? [])].map((n) => [n.id, n]));
  const groups = new Map((flow.groups ?? []).map((n) => [n.id, n]));
  // The producers are counted for the whole stage: only a zoom on one topic tells them for it.
  const producers = flow.level === 'topic' ? sum(flow.producers ?? [], (p) => (p.uncounted ? 0 : p.count)) : null;
  const read = new Set<string>();
  const out: Record<string, unknown>[] = [];
  for (const l of flow.links ?? []) {
    const topic = topics.get(l.source);
    const group = groups.get(l.target);
    if (l.kind !== 'read' || !topic || !group) continue;
    read.add(topic.id);
    out.push({ topic: topic.name, producers, produced: topic.rate, group: group.name, read: l.rate, lag: group.lag_unknown ? null : (l.lag ?? null), delay: l.delay ?? null, state: l.state === '' ? 'mute' : l.state });
  }
  for (const n of topics.values()) {
    if (!read.has(n.id) && (n.readers === 0 || (n.no_reader ?? 0) > 0)) out.push({ topic: n.name, producers, produced: n.rate, group: null, read: null, lag: null, delay: null, state: 'warn' });
  }
  return out;
}
