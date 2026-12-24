// What a gesture opened on some partitions may ask: never the whole topic in place of the partitions asked.

export type PartitionLimit = { only?: number[]; refusal?: undefined } | { refusal: 'unread' } | { refusal: 'gone'; missing: number[] };

/** `wanted`: the partitions asked; `ids`: those of the topic, null while not read; `picked`: those taken in the form. */
export function partitionLimit(wanted: number[] | undefined, ids: number[] | null, picked: number[] | null): PartitionLimit {
  if (wanted?.length) {
    if (!ids) return { refusal: 'unread' };
    const missing = wanted.filter((p) => !ids.includes(p));
    if (missing.length) return { refusal: 'gone', missing };
  }
  const taken = picked ?? wanted;
  return ids && taken && taken.length < ids.length ? { only: taken } : {};
}

/** The partitions the title of the gesture names: none once the whole topic is taken. */
export function namedPartitions(wanted: number[] | undefined, ids: number[] | null, picked: number[] | null): number[] {
  if (!wanted?.length) return [];
  if (partitionLimit(wanted, ids, picked).refusal) return wanted;
  const taken = picked ?? wanted;
  return taken.length < ids!.length || taken.length === wanted.length ? taken : [];
}
