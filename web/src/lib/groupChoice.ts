// What is chosen in the drawing of a tab of a consumer group, as the address holds it (`lu=<kind>:<key>`, the same for the six tabs), and
// the object at fault when the address chooses nothing. Pure: no Svelte, no DOM.
import { story } from './groupDay.ts';
import type { GroupModel, Machine } from './groupModel.ts';

export type ChoiceKind = 'host' | 'member' | 'topic' | 'partition' | 'family';
/** `key`: the host, the id of the member, the name of the topic, `<topic>/<partition>`, or for a large group the family of its topics. */
export interface Chosen { kind: ChoiceKind; key: string }

const KINDS: ChoiceKind[] = ['host', 'member', 'topic', 'partition', 'family'];

/** The key of a partition in the address: a topic has no « / » in its name. */
export const partitionKey = (topic: string, partition: number) => `${topic}/${partition}`;

export const writeChoice = (c: Chosen): string => `${c.kind}:${c.key}`;

/** What the link of a tab carries of the object a tab shows by itself: the tab would choose another one. Membres draws no topic. */
export function carried(view: string, shown: Chosen | null | undefined): string | undefined {
  if (!shown || (view !== 'topics' && view !== 'members') || (view === 'members' && shown.kind === 'topic')) return undefined;
  return writeChoice(shown);
}

/** The choice an address holds; null when it holds none, or an object the group no longer has. A value without « : » is an older link, the name of a topic. */
export function readChoice(value: string | null | undefined, model: GroupModel): Chosen | null {
  if (!value) return null;
  const cut = value.indexOf(':');
  const c: Chosen = cut < 0 ? { kind: 'topic', key: value } : { kind: value.slice(0, cut) as ChoiceKind, key: value.slice(cut + 1) };
  if (!KINDS.includes(c.kind)) return null;
  const has = {
    host: () => model.machines.some((m) => m.host === c.key),
    member: () => model.members.some((m) => m.id === c.key),
    topic: () => model.topics.some((t) => t.name === c.key),
    partition: () => model.rows.some((r) => partitionKey(r.topic, r.partition) === c.key),
    // Only the drawings of a large group gather the topics by family.
    family: () => model.crowd && model.topics.some((t) => t.family === c.key),
  };
  return has[c.kind]() ? c : null;
}

/**
 * The object in question: without a member that Kafka knows, the partition with the most left to read; a topic whose every position is past the end of its
 * log; else the machine with the most lag, then the worst age of the period. One member and no lag: nothing.
 */
export function atFault(model: GroupModel): Chosen | null {
  if (!model.members.length || model.manual) {
    const readable = (r: GroupModel['rows'][number]) => (r.lag ?? 0) - (r.lost ?? 0);
    const worst = [...model.rows].sort((a, b) => readable(b) - readable(a))[0];
    return worst ? { kind: 'partition', key: partitionKey(worst.topic, worst.partition) } : null;
  }
  const off = model.topics.find((t) => t.rows.length > 0 && t.rows.every((r) => r.past > 0));
  if (off) return { kind: 'topic', key: off.name };
  if (model.members.length === 1 && !model.total.late && !story(model, []).spell) return null;
  const age = (m: Machine) => Math.max(0, ...m.rows.flatMap((r) => r.behindCells.map((v) => v ?? 0)));
  const worst = [...model.machines].sort((a, b) => (b.lag ?? 0) - (a.lag ?? 0) || age(b) - age(a))[0];
  return worst ? { kind: 'host', key: worst.host } : null;
}
