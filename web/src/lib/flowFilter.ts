import type { Flow, FlowNode } from './api/flow';

/** The nodes of topics that hold at least one topic without a reader (a family is kept for a single one). */
export const unreadNodes = (flow: Flow): FlowNode[] => (flow.topics ?? []).filter((n) => (n.no_reader ?? 0) > 0);

/** The topics without a reader behind some nodes: the number of the list of topics, not that of the nodes. */
export const unreadTopics = (nodes: FlowNode[] | null | undefined): number => (nodes ?? []).reduce((n, x) => n + (x.no_reader ?? 0), 0);

/** « Topics sans lecteur »: only the topics nobody reads (their `no_reader`) and the producers that write into them; no group, member or read link. */
export function onlyUnread(flow: Flow): Flow {
  const topics = unreadNodes(flow);
  const ids = new Set(topics.map((n) => n.id));
  const links = (flow.links ?? []).filter((l) => (l.kind === 'produced' || l.kind === 'contains') && (ids.has(l.target) || ids.has(l.source)));
  const linked = new Set(links.flatMap((l) => [l.source, l.target]));
  return {
    ...flow,
    topics,
    producers: (flow.producers ?? []).filter((n) => linked.has(n.id)),
    scope: flow.scope,
    brokers: null,
    members: null,
    groups: [],
    links,
  };
}

export const NATURES = ['app', 'connect', 'streams'] as const;
export type Nature = (typeof NATURES)[number];

/** The natures asked for (?nature=app,connect,streams); unknown words are ignored, none means no filter. */
export function parseNatures(raw: string | null | undefined): Nature[] {
  return NATURES.filter((n) => (raw ?? '').split(',').includes(n));
}

/** « Nature du groupe »: only the group nodes of the natures kept (`app` is a group with no nature) and the links that still reach them. */
export function onlyNatures(flow: Flow, keep: Nature[]): Flow {
  if (!keep.length) return flow;
  const gone = new Set((flow.groups ?? []).filter((n) => n.kind === 'group' && !keep.includes(n.nature ?? 'app')).map((n) => n.id));
  const links = (flow.links ?? []).filter((l) => !gone.has(l.source) && !gone.has(l.target));
  const linked = new Set(links.flatMap((l) => [l.source, l.target]));
  const members = flow.members?.filter((n) => linked.has(n.id) || !(flow.links ?? []).some((l) => l.source === n.id || l.target === n.id)) ?? flow.members;
  // End to end, the chains and the pairs of the groups put away go with them.
  const kept = <T extends { group: string }>(l: T[] | undefined) => l?.filter((x) => !gone.has(x.group));
  return { ...flow, groups: (flow.groups ?? []).filter((n) => !gone.has(n.id)), members, links, ...(flow.paths ? { paths: kept(flow.paths) } : {}), ...(flow.pairs ? { pairs: kept(flow.pairs) } : {}) };
}
