// v34 P3a c17: what the loss of a broker touches (BR-14), as a pure function: broker -> exposed topics -> groups when a group names its topics,
// otherwise broker -> groups. It is given the reply `BrokerImpact` already returns; no clock, no format, no read of its own.
// The width of a ribbon is the partitions the broker leads that were read: a topic or a group with no count read (the groups coordinated in the
// real mode carry none) is `thin`, said by a field, never given a zero. The ribbon between a topic and a group has no count either (the reply does
// not split a group's partitions by topic): it is always thin. Past a dozen nodes in a column, the next ones are gathered in one « others » node
// that carries their number and their sum.
import type { BrokerGroup, BrokerImpact, ExposedTopic, ImpactMode } from '../api/home';

/** At most this many nodes by column before the others are gathered. */
export const IMPACT_MAX_NODES = 12;

/** A group as the reply gives it; `topics` is read when the reply names them (it does not today). */
export type ImpactGroup = Partial<BrokerGroup> & { group: string; topics?: string[]; now?: number; moved?: boolean };

export type ImpactInput = Pick<BrokerImpact, 'mode'> & { topics?: ExposedTopic[]; groups?: ImpactGroup[]; coordinated?: { group: string; now: number; moved: boolean }[] };

export interface ImpactNode {
  id: string;
  kind: 'topic' | 'group' | 'others';
  /** The topic or the group; empty for `others`. */
  name: string;
  /** Partitions led that were read; null when no count is read (never 0 by default). */
  partitions: number | null;
  /** No count read: drawn at the minimal width. */
  thin: boolean;
  /** 0 to 1, against the widest node of the flow (a node with no count is 0). */
  weight: number;
  /** `others`: how many nodes are gathered (their sum is in `partitions`, null when none of them has a count). */
  count: number;
  // Topics.
  offline?: number;
  underMinIsr?: number;
  underReplicated?: number;
  // Groups.
  coordinator?: boolean;
  lag?: number;
  lagKnown?: boolean;
  /** Real mode: the coordinator now (-1: the group no longer exists) and whether it moved. */
  now?: number;
  moved?: boolean;
}

export interface ImpactLink {
  from: string;
  to: string;
  /** Partitions of the ribbon when it is the one of a node with a count; null otherwise (thin). */
  partitions: number | null;
  weight: number;
  thin: boolean;
}

export interface Impact {
  mode: ImpactMode;
  /** Nothing is exposed and no group is concerned. */
  empty: boolean;
  /** The groups hang from the topics (a group names its topics) or directly from the broker. */
  viaTopics: boolean;
  topics: ImpactNode[];
  groups: ImpactNode[];
  links: ImpactLink[];
}

const BROKER = 'broker';
const OTHERS_TOPICS = 'topic-others';
const OTHERS_GROUPS = 'group-others';

const sumRead = (xs: (number | null)[]): number | null => {
  const read = xs.filter((x): x is number => x !== null);
  return read.length ? read.reduce((a, b) => a + b, 0) : null;
};

function cap(nodes: ImpactNode[], othersId: string): ImpactNode[] {
  if (nodes.length <= IMPACT_MAX_NODES) return nodes;
  const rest = nodes.slice(IMPACT_MAX_NODES);
  const partitions = sumRead(rest.map((n) => n.partitions));
  return [...nodes.slice(0, IMPACT_MAX_NODES), { id: othersId, kind: 'others', name: '', partitions, thin: partitions === null, weight: 0, count: rest.length }];
}

export function impactFlow(impact: ImpactInput): Impact {
  const real = impact.mode === 'real';
  const topics: ImpactNode[] = (impact.topics ?? []).map((x) => ({
    id: `topic:${x.name}`,
    kind: 'topic',
    name: x.name,
    partitions: x.partitions,
    thin: false,
    weight: 0,
    count: 1,
    offline: x.offline,
    underMinIsr: x.under_min_isr,
    underReplicated: x.under_replicated,
  }));
  const named = new Map<string, ImpactGroup>();
  if (real) for (const c of impact.coordinated ?? []) named.set(c.group, { group: c.group, now: c.now, moved: c.moved });
  else for (const g of impact.groups ?? []) named.set(g.group, g);
  const raw = [...named.values()];
  const groups: ImpactNode[] = raw.map((g) => ({
    id: `group:${g.group}`,
    kind: 'group',
    name: g.group,
    partitions: g.partitions ?? null,
    thin: g.partitions === undefined,
    weight: 0,
    count: 1,
    coordinator: g.coordinator,
    lag: g.lag,
    lagKnown: g.lag_known,
    now: g.now,
    moved: g.moved,
  }));
  const empty = !topics.length && !groups.length;
  const viaTopics = topics.length > 0 && raw.some((g) => (g.topics ?? []).length > 0);

  const shownTopics = cap(topics, OTHERS_TOPICS);
  const shownGroups = cap(groups, OTHERS_GROUPS);
  const widest = Math.max(0, ...[...shownTopics, ...shownGroups].map((n) => n.partitions ?? 0));
  for (const n of [...shownTopics, ...shownGroups]) {
    n.thin = n.partitions === null;
    n.weight = n.partitions === null || widest === 0 ? 0 : n.partitions / widest;
  }

  // Where a node went once the others are gathered.
  const topicId = (name: string) => (shownTopics.some((n) => n.id === `topic:${name}`) ? `topic:${name}` : topics.some((n) => n.name === name) ? OTHERS_TOPICS : '');
  const groupId = (name: string) => (shownGroups.some((n) => n.id === `group:${name}`) ? `group:${name}` : OTHERS_GROUPS);
  const links: ImpactLink[] = [];
  const seen = new Set<string>();
  const add = (from: string, to: string, node: ImpactNode | undefined) => {
    const key = `${from}>${to}`;
    if (!from || !to || seen.has(key)) return;
    seen.add(key);
    links.push({ from, to, partitions: node?.partitions ?? null, weight: node?.weight ?? 0, thin: !node || node.partitions === null });
  };
  for (const n of shownTopics) add(BROKER, n.id, n);
  if (viaTopics) {
    for (const g of raw) {
      const to = groupId(g.group);
      const tops = (g.topics ?? []).map(topicId).filter(Boolean);
      if (tops.length) for (const from of tops) add(from, to, undefined);
      else add(BROKER, to, shownGroups.find((n) => n.id === to));
    }
  } else {
    for (const n of shownGroups) add(BROKER, n.id, n);
  }
  return { mode: impact.mode, empty, viaTopics, topics: shownTopics, groups: shownGroups, links };
}

export { BROKER as IMPACT_BROKER };
