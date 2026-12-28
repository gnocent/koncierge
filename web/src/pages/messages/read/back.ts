// What the reader says of a reading besides its list: the schemas its context does not have, the marks of a message, the second
// partition of a key and the weight of a reading. Pure: no Svelte, no DOM.
import type { Message } from '../../../lib/api/messages';

/** One entry by identifier that the context of the registry does not have, with the number of messages it leaves in bytes. */
export function unknownIn(items: Message[], context: string): { m: Message; n: number }[] {
  if (!context) return [];
  const by = new Map<number, { m: Message; n: number }>();
  for (const m of items) {
    if (m.value.undecoded_why !== 'message' || m.schema_id === undefined || !/is not in the Schema Registry/.test(m.value.undecoded ?? '')) continue;
    const e = by.get(m.schema_id);
    if (e) e.n++;
    else by.set(m.schema_id, { m, n: 1 });
  }
  return [...by.values()];
}

export type Mark = 'next' | 'pivot' | 'old' | 'masked';

/**
 * The marks of each message that has one, by `partition-offset`. `next` is the offset a consumer group reads next on a partition,
 * `pivot` the one that « around » asked for; an
 * old schema is a version below the highest one of its subject in the reading (no call to the registry).
 */
export function marksOf(items: Message[], next?: { partition: number; offset: number }, pivot?: { partition: number; offset: number }): Map<string, Mark[]> {
  const latest = new Map<string, number>();
  for (const { value: { schema: s } } of items) if (s?.subject && s.version !== undefined) latest.set(s.subject, Math.max(latest.get(s.subject) ?? 0, s.version));
  const out = new Map<string, Mark[]>();
  for (const m of items) {
    const s = m.value.schema;
    const marks: Mark[] = [];
    if (next && m.partition === next.partition && m.offset === next.offset) marks.push('next');
    else if (pivot && m.partition === pivot.partition && m.offset === pivot.offset) marks.push('pivot');
    if (s?.subject && s.version !== undefined && s.version < latest.get(s.subject)!) marks.push('old');
    if (m.masked?.some((f) => f.path === 'value' || f.path.startsWith('value.'))) marks.push('masked');
    if (marks.length) out.set(`${m.partition}-${m.offset}`, marks);
  }
  return out;
}

/** The partition of librdkafka (CRC32) for an exact key, when it is not the one of the Java clients. */
export const otherPartition = (java: number | undefined, crc32: number | undefined): number | undefined =>
  java === undefined || crc32 === java ? undefined : crc32;

/** The order of magnitude of what a reading brings over the network; undefined when the volume is not known. */
export const costLevel = (bytes: number | undefined): 'low' | 'mid' | 'high' | undefined =>
  bytes === undefined ? undefined : bytes < 1_048_576 ? 'low' : bytes < 16_777_216 ? 'mid' : 'high';
