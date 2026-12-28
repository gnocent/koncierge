// The options a group of the filter drawer draws at once: a consumer group may have 2 000 topics and 200 members.

export const DRAWN = 50;

/** The options of `query` (part of the title, any case) and those already taken, DRAWN at most, the taken first served, in their order;
 *  `more` counts those of the query left out. */
export function drawnOptions<O extends { titre: string }>(options: O[], taken: (o: O) => boolean, query = ''): { drawn: O[]; more: number } {
  const q = query.trim().toLocaleLowerCase();
  const matching = options.filter((o) => taken(o) || o.titre.toLocaleLowerCase().includes(q));
  const kept = new Set([...matching.filter(taken), ...matching.filter((o) => !taken(o))].slice(0, DRAWN));
  return { drawn: matching.filter((o) => kept.has(o)), more: matching.length - kept.size };
}
