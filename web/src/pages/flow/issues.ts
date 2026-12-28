// What is wrong or not known on the Flow screen, read by the verdict, « Que faire ? » and the tiles alike. Pure: no Svelte, no DOM.
import type { Flow } from '../../lib/api/flow';
import { unreadTopics } from '../../lib/flowFilter.ts';

export interface Issues {
  total: number;
  late: number;
  bad: number;
  /** Readings that are not judged: nothing says they are up to date. */
  unjudged: number;
  /** Topics nobody reads; null when not known. */
  unread: number | null;
  stopped: number;
  mute: boolean;
}

export function issuesOf(flow: Flow, mute: boolean): Issues {
  const { total, late, bad, unjudged = 0 } = flow.reads;
  return { total, late, bad, unjudged, unread: flow.no_reader_unknown ? null : unreadTopics(flow.topics), stopped: flow.stopped_groups ?? 0, mute };
}

export const allRead = (i: Issues): boolean => !i.late && !i.unjudged && i.unread === 0 && !i.stopped && !i.mute;

/** A rate as it can be written: null when a sum that lacks a rate has nothing else, a floor when it has something. */
export function floorRate(v: number, partial: boolean | undefined, write: (v: number) => string): string | null {
  if (partial && !v) return null;
  return `${partial ? '≥ ' : ''}${write(v)}`;
}

/** Under the filter of the nature, the figures of the server still count the consumer groups taken off: they are counted again. */
export function recounted(flow: Flow): Flow {
  const links = (flow.links ?? []).filter((l) => l.kind === 'read');
  const add = (of: (l: (typeof links)[number]) => number) => links.reduce((a, l) => a + of(l), 0);
  return {
    ...flow,
    reads: { total: add((l) => l.pairs), late: add((l) => l.trouble), bad: add((l) => l.bad ?? 0), unjudged: links.filter((l) => !l.pairs).length },
    stopped_groups: (flow.groups ?? []).filter((n) => n.stopped).length,
    groups_total: undefined as unknown as number,
  };
}
