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

/** The topics of a plan that name partitions they no longer have: nothing is asked for them, even when the counts match. A topic not read says nothing. */
export function goneParts(chosen: { name: string; picked: number[]; ids: number[] }[]): { name: string; missing: number[] }[] {
  return chosen.flatMap((c) => {
    const r = partitionLimit(c.picked, c.ids.length ? c.ids : null, c.picked);
    return r.refusal === 'gone' ? [{ name: c.name, missing: r.missing }] : [];
  });
}

/** The partitions the title of the gesture names: none once the whole topic is taken. */
export function namedPartitions(wanted: number[] | undefined, ids: number[] | null, picked: number[] | null): number[] {
  if (!wanted?.length) return [];
  if (partitionLimit(wanted, ids, picked).refusal) return wanted;
  const taken = picked ?? wanted;
  return taken.length < ids!.length || taken.length === wanted.length ? taken : [];
}

/** What the list of the consumer groups says of one that a transfer may go to. */
export function targetState(g: { members?: number; active?: string }): 'active' | 'stopped' | 'unknown' {
  if ((g.members ?? 0) > 0 || g.active === 'active') return 'active';
  return g.active === 'unknown' || (g.members === undefined && g.active === undefined) ? 'unknown' : 'stopped';
}
