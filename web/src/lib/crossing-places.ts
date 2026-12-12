// The places of the views of a crossing (v33 names) in the page of the group (v34): a pane (`view`) and, but for the opening one, a sub-view (`sub`).
// The inverse of `blocPart` of `pages/Group.svelte`, and the same table as `CROSSING_VIEW_V34` of `e2e/conso-helpers.ts`.
// `tiles` is the opening view of the pane Retard with a topic open; the v33 `partitions` is then its sub-view « Tableau » (`messages`).
export type CrossingName = 'tiles' | 'partitions' | 'flow' | 'timeline' | 'retention' | 'history' | 'rebalances' | 'members' | 'access';

const PLACES: Record<CrossingName, { view: string; sub?: string }> = {
  tiles: { view: 'topics' },
  partitions: { view: 'topics', sub: 'messages' },
  flow: { view: 'topics', sub: 'flow' },
  timeline: { view: 'topics', sub: 'time' },
  retention: { view: 'topics', sub: 'retention' },
  history: { view: 'topics', sub: 'curves' },
  rebalances: { view: 'activity' },
  members: { view: 'members' },
  access: { view: 'access' },
};

/** The query of a jump to a view of the crossing, for an address: in a block of the page of the group, the place of the view; otherwise the v33 view itself, as before. */
export function crossingParams(name: CrossingName, bloc: boolean): { view: string; sub?: string } {
  if (bloc) return PLACES[name];
  return { view: name === 'tiles' ? 'partitions' : name };
}

/** The same for `router.set`: in a block the sub-view is cleared when the place has none; otherwise only `view`, as before. */
export function crossingSet(name: CrossingName, bloc: boolean): { view: string; sub?: string | null } {
  const p = crossingParams(name, bloc);
  return bloc ? { view: p.view, sub: p.sub ?? null } : p;
}
