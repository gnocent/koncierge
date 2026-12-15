import type { Flow, FlowCurve, FlowLink, FlowNode, FlowState } from '../api/flow';

// v34 D2 (b20): the columns and the links of "Qui écrit, qui lit" (S-1) of a topic, from the answer of `flow?topic=` (logical view). Pure
// functions: no date, no request. The producers write to the topic node; its partitions share what it produces by their measured rates,
// and the groups read the partitions. The link from a producer to a partition is therefore a share worked out here (`prorata`), never a
// measure by producer: the drawing says so. Beyond PARTS_MAX partitions the middle column is the node of the topic alone.

/**
 * The partitions drawn one by one; above it the middle column is the node of the topic. Six, not twelve (0.38): a dozen partitions made the
 * Description pane two screens high, and the partitions have their own lane in the fil and their own pane.
 */
export const PARTS_MAX = 6;

export type TopicFlowKind = 'producers' | 'partition' | 'topic' | 'group';

/** The curves of a node over the columns of `TopicFlowColumns.from` and `step`. */
export interface TopicFlowSeries {
  produced?: FlowCurve;
  read?: FlowCurve;
  lag?: FlowCurve;
}

export interface TopicFlowNode {
  id: string;
  kind: TopicFlowKind;
  name: string;
  /** msg/s: produced (producers, partition, topic) or read (group). */
  rate: number;
  lag?: number;
  /** Seconds. */
  delay?: number;
  state?: FlowState;
  /** The partitions the node stands for (the topic node), the members of a group are in `node`. */
  partitions?: number;
  /** The node of the answer, for the panel and the facts. */
  node: FlowNode;
  series: TopicFlowSeries;
}

export interface TopicFlowLink {
  source: string;
  target: string;
  kind: 'produced' | 'read';
  rate: number;
  /** The width of the ribbon, 0 to 1 against the widest of the flow. */
  weight: number;
  state: FlowState | '';
  lag: number;
  delay?: number;
  /** An estimate: a producer → partition link is a share of the topic's rate by the partitions' rates, not a measure. */
  prorata: boolean;
  /** A share group reads without a commit: the rate is what its partitions produce. */
  approx: boolean;
  /** Nothing flows through it. */
  stopped: boolean;
}

export interface TopicFlowColumns {
  producers: TopicFlowNode[];
  /** The partitions, or the topic alone when it has more than PARTS_MAX. */
  middle: TopicFlowNode[];
  groups: TopicFlowNode[];
  links: TopicFlowLink[];
  /** The middle column is the topic node: too many partitions to draw them. */
  folded: boolean;
  /** How many partitions the topic has (the ones with a leader), whatever is drawn. */
  partitions: number;
  /** The start (Unix seconds) and the width (seconds) of the columns of the series, when the answer has them. */
  from?: number;
  step?: number;
  /** The series could not be read. */
  seriesUnavailable: boolean;
}

const RANK: Record<string, number> = { bad: 0, warn: 1, ok: 2, '': 3 };
const worse = (a: FlowState | '', b: FlowState | ''): FlowState | '' => (RANK[a] <= RANK[b] ? a : b);

/** The partitions in numeric order, the producers by name, the groups with the worst first and then by rate. */
const byPartition = (a: FlowNode, b: FlowNode) => Number(a.name) - Number(b.name) || a.name.localeCompare(b.name);
const byGroup = (a: TopicFlowNode, b: TopicFlowNode) => RANK[a.state ?? ''] - RANK[b.state ?? ''] || b.rate - a.rate || a.name.localeCompare(b.name);

function seriesOf(flow: Flow, id: string, producedId = id): TopicFlowSeries {
  const s: TopicFlowSeries = {};
  const produced = flow.produced_series?.[producedId];
  const read = flow.read_series?.[id];
  const lag = flow.lag_series?.[id];
  if (produced) s.produced = produced;
  if (read) s.read = read;
  if (lag) s.lag = lag;
  return s;
}

function nodeOf(flow: Flow, n: FlowNode, kind: TopicFlowKind, producedId = n.id): TopicFlowNode {
  return {
    id: n.id,
    kind,
    name: n.name,
    rate: n.rate,
    lag: kind === 'group' ? n.lag : undefined,
    delay: n.delay,
    state: n.state,
    partitions: kind === 'topic' ? n.partitions : undefined,
    node: n,
    series: seriesOf(flow, n.id, producedId),
  };
}

const finish = (links: Omit<TopicFlowLink, 'weight'>[]): TopicFlowLink[] => {
  const top = Math.max(0, ...links.map((l) => l.rate));
  return links.map((l) => ({ ...l, weight: top > 0 ? l.rate / top : 0 }));
};

/**
 * The columns of S-1 of the answer of `flow?topic=` (logical view), or null when nothing flows (no link, or an answer that is not that of a
 * topic). Producers, partitions or the topic node beyond PARTS_MAX, groups; the links between them.
 */
export function topicFlowColumns(flow: Flow | null | undefined): TopicFlowColumns | null {
  if (!flow || flow.level !== 'topic' || flow.view === 'physical') return null;
  const links = flow.links ?? [];
  const topic = (flow.topics ?? [])[0];
  if (!topic || !links.length) return null;
  const parts = [...(flow.brokers ?? [])].filter((n) => n.kind === 'partition').sort(byPartition);
  const folded = parts.length > PARTS_MAX;
  const producers = (flow.producers ?? []).map((n) => nodeOf(flow, n, 'producers', topic.id));
  const groups = (flow.groups ?? []).map((n) => nodeOf(flow, n, 'group')).sort(byGroup);
  const middle = folded ? [nodeOf(flow, topic, 'topic')] : parts.map((n) => nodeOf(flow, n, 'partition'));
  const ids = new Set([...producers, ...middle, ...groups].map((n) => n.id));
  const out: Omit<TopicFlowLink, 'weight'>[] = [];

  const produced = links.filter((l) => l.kind === 'produced' && l.target === topic.id);
  const share = links.filter((l) => l.kind === 'partition' && l.source === topic.id);
  const shareSum = share.reduce((s, l) => s + l.rate, 0);
  const reads = links.filter((l) => l.kind === 'read');
  const plain = (l: FlowLink, source: string, target: string, kind: 'produced' | 'read', rate: number, prorata: boolean): Omit<TopicFlowLink, 'weight'> => ({
    source,
    target,
    kind,
    rate,
    state: l.state,
    lag: l.lag,
    delay: l.delay,
    prorata,
    approx: !!l.approx,
    stopped: rate <= 0,
  });

  for (const p of produced) {
    if (folded) {
      out.push(plain(p, p.source, topic.id, 'produced', p.rate, false));
      continue;
    }
    // Each partition has the part of the topic's rate that it measures; evenly when none is measured.
    for (const s of share) {
      const part = shareSum > 0 ? s.rate / shareSum : 1 / share.length;
      out.push(plain(p, p.source, s.target, 'produced', p.rate * part, true));
    }
  }
  if (folded) {
    // The groups read the partitions: seen from the topic node, what they read is added up by group, the worst state kept.
    const byGroupId = new Map<string, Omit<TopicFlowLink, 'weight'>>();
    for (const r of reads) {
      const sum = byGroupId.get(r.target);
      if (!sum) {
        byGroupId.set(r.target, plain(r, topic.id, r.target, 'read', r.rate, false));
        continue;
      }
      sum.rate += r.rate;
      sum.lag += r.lag;
      sum.state = worse(sum.state, r.state);
      sum.delay = sum.delay === undefined ? r.delay : r.delay === undefined ? sum.delay : Math.max(sum.delay, r.delay);
      sum.approx = sum.approx || !!r.approx;
      sum.stopped = sum.rate <= 0;
    }
    out.push(...byGroupId.values());
  } else {
    for (const r of reads) out.push(plain(r, r.source, r.target, 'read', r.rate, false));
  }

  return {
    producers,
    middle,
    groups,
    links: finish(out.filter((l) => ids.has(l.source) && ids.has(l.target))),
    folded,
    partitions: parts.length || topic.partitions || 0,
    from: flow.series_from,
    step: flow.series_step,
    seriesUnavailable: !!flow.series_unavailable,
  };
}

export const linkKey = (l: Pick<TopicFlowLink, 'source' | 'target'>): string => `${l.source}>${l.target}`;

// v34 D2 (b22): the state of a link and the layers of the drawing. The state is a word and a stroke, never the colour alone.

/** What a link is: stopped (nothing flows), approached (a share group has no commit: an estimate), or the state of its pairs. */
export type LinkState = 'stopped' | 'approx' | 'bad' | 'warn' | 'ok';

export function linkState(l: Pick<TopicFlowLink, 'stopped' | 'approx' | 'state'>): LinkState {
  if (l.stopped) return 'stopped';
  if (l.approx) return 'approx';
  return l.state === 'bad' || l.state === 'warn' ? l.state : 'ok';
}

/** The layer of the drawing: what the ribbons are as wide as. */
export type Calque = 'messages' | 'lag';

/** The width of each ribbon (0 to 1, by `linkKey`) for a layer: the rate of the messages, or the lag against the largest of the flow. */
export function calqueWeights(cols: Pick<TopicFlowColumns, 'links'>, calque: Calque): Map<string, number> {
  const top = Math.max(0, ...cols.links.map((l) => l.lag));
  return new Map(cols.links.map((l) => [linkKey(l), calque === 'lag' ? (top > 0 ? l.lag / top : 0) : l.weight]));
}

// v34 D2 (b23): the node chosen, what it lights, and the panel of the column.

/** The nodes and the ribbons of the path of a node: what it is fed by, up to the producers, and what it feeds, down to the groups. */
export function around(cols: Pick<TopicFlowColumns, 'links'>, id: string): { nodes: Set<string>; links: Set<string> } {
  const nodes = new Set<string>([id]);
  const links = new Set<string>();
  for (const up of [true, false]) {
    const seen = new Set<string>([id]);
    for (let todo = [id]; todo.length; ) {
      const x = todo.pop() as string;
      for (const l of cols.links) {
        if ((up ? l.target : l.source) !== x) continue;
        links.add(linkKey(l));
        const next = up ? l.source : l.target;
        nodes.add(next);
        if (!seen.has(next)) {
          seen.add(next);
          todo.push(next);
        }
      }
    }
  }
  return { nodes, links };
}

const enc = encodeURIComponent;

/** The topic a node belongs to: the topic node, the producers of `p:t:<topic>` or a partition `pa:<topic>/<n>`. */
export function topicOf(n: Pick<TopicFlowNode, 'id' | 'kind' | 'name'>): string {
  if (n.kind === 'partition') return n.id.slice(3, n.id.lastIndexOf('/'));
  if (n.kind === 'producers') return n.id.startsWith('p:t:') ? n.id.slice(4) : n.name;
  return n.name;
}

/** An address of the cluster, as a path under its base and its parameters. */
export interface Where {
  path: string;
  extra?: Record<string, string>;
}

/** The shortcut of a node: the page of the group it is, or the topic it belongs to. */
export function shortcutOf(n: Pick<TopicFlowNode, 'id' | 'kind' | 'name'>): Where & { key: 'group' | 'topic' } {
  return n.kind === 'group' ? { key: 'group', path: `/g/${enc(n.name)}` } : { key: 'topic', path: `/t/${enc(topicOf(n))}` };
}

/** The ways out of a node to the tabs where the same object is seen; `label` is a key of the catalogue. */
export function exitsOf(n: Pick<TopicFlowNode, 'id' | 'kind' | 'name'>): { key: string; picto: 'people' | 'cylinder' | 'messages'; label: string; path: string; extra?: Record<string, string> }[] {
  const tp = topicOf(n);
  if (n.kind === 'group') {
    const g = `/g/${enc(n.name)}`;
    return [
      { key: 'groups', picto: 'people', label: 'flow.exit.groups', path: g },
      { key: 'group-topics', picto: 'cylinder', label: 'flow.exit.groupTopics', path: g, extra: { view: 'topics' } },
    ];
  }
  if (n.kind === 'partition')
    return [
      { key: 'partition', picto: 'cylinder', label: 'flow.exit.partition', path: `/t/${enc(tp)}`, extra: { tab: 'activity', view: 'curves', partition: n.name } },
      { key: 'around', picto: 'messages', label: 'flow.exit.around', path: '/messages', extra: { topic: tp, partition: n.name } },
    ];
  return [
    { key: 'topics', picto: 'cylinder', label: 'flow.exit.topics', path: `/t/${enc(tp)}` },
    { key: 'messages', picto: 'messages', label: 'flow.exit.messages', path: '/messages', extra: { topic: tp } },
    { key: 'groups', picto: 'people', label: 'flow.exit.groups', path: `/t/${enc(tp)}`, extra: { tab: 'consumers' } },
  ];
}

/** What the panel needs of the page: the address of a path, the words and the figures. Given by the caller, so that this stays pure. */
export interface PanelCtx {
  href: (path: string, extra?: Record<string, string | undefined>) => string;
  t: (key: string, vars?: Record<string, string | number>) => string;
  rate: (v: number) => string;
  lag: (v: number) => string;
}

/** What `FlowPanel` takes of a node, but its place and its date: the node, its title, the ways out and the curves on the period of the band. */
export function panelOf(
  n: TopicFlowNode,
  cols: Pick<TopicFlowColumns, 'from' | 'step' | 'partitions'>,
  ctx: PanelCtx,
): { node: FlowNode; title: string; zoom: null; exits: { key: string; picto: 'people' | 'cylinder' | 'messages'; label: string; href: string; note?: string }[]; curves: PanelCurveOf[] } {
  const title = n.kind === 'partition' ? ctx.t('donnees.flow.partName', { name: n.name }) : n.name;
  const exits = exitsOf(n).map((x) => ({ key: x.key, picto: x.picto, label: ctx.t(x.label), href: ctx.href(x.path, x.extra), note: x.key === 'messages' ? ctx.t('flow.exit.messages.note') : undefined }));
  const curves: PanelCurveOf[] = [];
  if (cols.from !== undefined && cols.step !== undefined) {
    const add = (key: 'produced' | 'read' | 'lag', c: FlowCurve | undefined, fmt: (v: number) => string) => {
      if (c) curves.push({ key, cells: c.cells ?? [], from: cols.from as number, step: cols.step as number, na: c.na ? ctx.t(c.na === 'old' ? 'flow.curve.old' : 'flow.curve.capped') : undefined, fmt });
    };
    if (n.kind === 'group') {
      add('lag', n.series.lag, ctx.lag);
      add('read', n.series.read, ctx.rate);
    } else add('produced', n.series.produced, ctx.rate);
  }
  return { node: n.node, title, zoom: null, exits, curves };
}

export interface PanelCurveOf {
  key: 'produced' | 'read' | 'lag';
  cells: (number | null)[];
  from: number;
  step: number;
  na?: string;
  fmt: (v: number) => string;
}
