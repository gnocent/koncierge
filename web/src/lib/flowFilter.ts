import type { Flow } from './api/flow';

/** « Topics sans lecteur »: only the topics nobody reads (readers 0) and the producers that write into them; no group, member or read link. */
export function onlyUnread(flow: Flow): Flow {
  const topics = (flow.topics ?? []).filter((n) => n.readers === 0);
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
  return { ...flow, groups: (flow.groups ?? []).filter((n) => !gone.has(n.id)), members, links };
}
