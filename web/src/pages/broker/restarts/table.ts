// The lines of the Table of the tab Restarts: a topic held by what stops, one line per consumer group that reads it. Pure: no Svelte, no DOM.
import type { RestartReady } from '../../../lib/api/operations';

type Topic = NonNullable<RestartReady['topics']>[number];
export interface Line {
  topic: Topic;
  /** The first line of the topic says it; the next ones only their group. */
  first: boolean;
  /** Absent: nobody reads it. */
  group?: NonNullable<Topic['groups']>[number];
}

/** The leaders of a topic that another broker can take over. */
export const toElect = (x: Topic): number => x.leaders - (x.leaders_stuck ?? 0);

/** The topics with the most leaders to elect first, then the most partitions here. */
export const lines = (topics: Topic[]): Line[] =>
  [...topics]
    .sort((a, b) => toElect(b) - toElect(a) || b.here - a.here || a.topic.localeCompare(b.topic))
    .flatMap((topic) => (topic.groups?.length ? topic.groups.map((group, i): Line => ({ topic, first: i === 0, group })) : [{ topic, first: true }]));

/** « Under the minimum » of a topic after an absence: while some minimum was not read, a zero is not « none ». */
export const underMinCell = (n: number, unknown: number | undefined, none: string, num: (n: number) => string): string => (n ? num(n) : unknown ? '—' : none);
