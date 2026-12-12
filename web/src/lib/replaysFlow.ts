// The flow of the replays (v34, S-7): source topics on the left, the replays in the middle, target topics on the right. A ribbon from a source to
// a replay is what there is to replay (`messages`), a ribbon from a replay to its target is what was produced (`done_messages`). The target
// carries its cluster in its key: the same topic name on two clusters is two nodes. Pure, nothing read here (no clock, no language): the
// spec reads it with no browser. The state of a replay is a level, as everywhere: an error stops it (bad), a pause or lost offsets warn,
// a cancelled one is a stopped flow (mute), the others are fine.
import type { ReplayJob, ReplayState } from './api';

export type FlowLevel = 'ok' | 'warn' | 'bad' | 'mute';
export type ReplayNodeKind = 'source' | 'job' | 'target';

export interface ReplayNode {
  /** `s:<topic>`, `j:<id>`, `t:<cluster>|<topic>` (the cluster is empty for the one of the page). */
  id: string;
  kind: ReplayNodeKind;
  /** The topic, or the number of the replay. */
  name: string;
  /** A target on another cluster: that cluster. */
  cluster?: string;
  level: FlowLevel;
  /** The replays that go through it. */
  jobs: number[];
  /** Messages to replay (source, replay) or received (target), and what is done of them. */
  messages: number;
  done: number;
  /** A replay: its state, and its number. */
  state?: ReplayState;
  job?: number;
}

export interface ReplayLink {
  id: string;
  source: string;
  target: string;
  job: number;
  /** `plan`: what there is to replay; `made`: what was produced. */
  kind: 'plan' | 'made';
  messages: number;
  level: FlowLevel;
}

export interface ReplaysFlow {
  sources: ReplayNode[];
  jobs: ReplayNode[];
  targets: ReplayNode[];
  links: ReplayLink[];
}

/** The filters of the line: states, who launched them (`mine`, the account's name given), and where they go. */
export interface ReplayFilters {
  states?: ReplayState[];
  who?: ('mine' | 'others')[];
  where?: ('here' | 'elsewhere')[];
}

export function jobLevel(j: Pick<ReplayJob, 'state' | 'reason' | 'lost'>): FlowLevel {
  if (j.state === 'cancelled') return 'mute';
  if (j.state === 'paused' && (j.reason ?? '').startsWith('error:')) return 'bad';
  if (j.state === 'paused' || j.lost > 0) return 'warn';
  return 'ok';
}

const RANK: Record<FlowLevel, number> = { bad: 3, warn: 2, ok: 1, mute: 0 };
/** The worst level of several: a mute one only when all are mute. */
export function worstLevel(levels: FlowLevel[]): FlowLevel {
  return levels.reduce<FlowLevel>((w, l) => (RANK[l] > RANK[w] ? l : w), 'mute');
}

/** The replays that pass the filters of the line; a filter with no choice lets everything through. */
export function replaysFiltered(jobs: ReplayJob[], f: ReplayFilters, me: string): ReplayJob[] {
  return jobs.filter(
    (j) =>
      (!f.states?.length || f.states.includes(j.state)) &&
      (!f.who?.length || (f.who.includes('mine') && j.actor === me) || (f.who.includes('others') && j.actor !== me)) &&
      (!f.where?.length || (f.where.includes('here') && !j.target_cluster) || (f.where.includes('elsewhere') && !!j.target_cluster)),
  );
}

export const targetKey = (j: Pick<ReplayJob, 'target' | 'target_cluster'>) => `${j.target_cluster ?? ''}|${j.target}`;

/** The three columns and the two ribbons of each replay, in the order the replays come. */
export function replaysFlowOf(jobs: ReplayJob[]): ReplaysFlow {
  const sources: ReplayNode[] = [];
  const targets: ReplayNode[] = [];
  const links: ReplayLink[] = [];
  const bySource = new Map<string, ReplayNode>();
  const byTarget = new Map<string, ReplayNode>();
  const levels = new Map<string, FlowLevel[]>();
  const nodes: ReplayNode[] = [];
  for (const j of jobs) {
    const level = jobLevel(j);
    let s = bySource.get(j.source);
    if (!s) {
      s = { id: `s:${j.source}`, kind: 'source', name: j.source, level, jobs: [], messages: 0, done: 0 };
      bySource.set(j.source, s);
      sources.push(s);
    }
    const tk = targetKey(j);
    let tg = byTarget.get(tk);
    if (!tg) {
      tg = { id: `t:${tk}`, kind: 'target', name: j.target, cluster: j.target_cluster, level, jobs: [], messages: 0, done: 0 };
      byTarget.set(tk, tg);
      targets.push(tg);
    }
    for (const n of [s, tg]) {
      n.jobs.push(j.id);
      n.messages += j.messages;
      n.done += j.done_messages;
      levels.set(n.id, [...(levels.get(n.id) ?? []), level]);
    }
    nodes.push({ id: `j:${j.id}`, kind: 'job', name: String(j.id), level, jobs: [j.id], messages: j.messages, done: j.done_messages, state: j.state, job: j.id });
    links.push({ id: `${j.id}:plan`, source: s.id, target: `j:${j.id}`, job: j.id, kind: 'plan', messages: j.messages, level });
    links.push({ id: `${j.id}:made`, source: `j:${j.id}`, target: tg.id, job: j.id, kind: 'made', messages: j.done_messages, level });
  }
  for (const n of [...sources, ...targets]) n.level = worstLevel(levels.get(n.id) ?? []);
  return { sources, jobs: nodes, targets, links };
}

/** What a node has done, 0 to 100 (a node with nothing to replay is whole). */
export const advance = (n: Pick<ReplayNode, 'messages' | 'done'>) => (n.messages > 0 ? Math.min(100, Math.round((n.done / n.messages) * 100)) : 100);
