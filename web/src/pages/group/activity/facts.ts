// The rules Activity and Description share, so that their words and drawings cannot disagree. Pure: no Svelte, no DOM, no clock.
import type { RebalanceEvent } from '../../../lib/groupFacts.ts';
import { story, type DayStory } from '../../../lib/groupDay.ts';
import { endedNow, type GroupModel, type Row, type Sums, type Topic } from '../../../lib/groupModel.ts';

/** The topics said past the end of their log: every one of their positions is, and what is read of them is known. */
export const unreadTopics = (model: GroupModel): Topic[] => model.topics.filter((x) => x.rows.length > 0 && x.rows.length >= x.partitions && x.read !== null && x.rows.every((r) => r.past > 0));

/** « Nothing to read » : every produced rate is known, and 0. */
export const nothingProduced = (rows: Pick<Row, 'produced'>[]): boolean => rows.every((r) => r.produced === 0);

/** What is not read and can still be. */
export const readable = (total: Pick<Sums, 'lag' | 'lost'>): number | null => (total.lag === null ? null : total.lag - (total.lost ?? 0));

/** The day of the group: a stretch without end while nothing is late nor unknown ended in the last column. */
export function dayStory(model: GroupModel, events: RebalanceEvent[]): DayStory {
  const day = story(model, events);
  return { ...day, spell: endedNow(day.spell, model.total, model.now) };
}

/** The partitions of a folded line, by name: with several topics read, under the topic of each. */
export function partsSaid(rows: Pick<Row, 'topic' | 'partition'>[], several: boolean): string {
  const by = new Map<string, string[]>();
  for (const r of rows) by.set(r.topic, [...(by.get(r.topic) ?? []), `p${r.partition}`]);
  return [...by].map(([topic, names]) => (several ? `${topic} ${names.join(', ')}` : names.join(', '))).join(' · ');
}
