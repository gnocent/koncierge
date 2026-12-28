/** A cluster still answers with the last it holds when its collection no longer reads it: the state of its two main
    sources says so. Not their level: a mute broker or a partial refusal warns on a reading that is fresh. */
export const silentSources = <C extends { source: string; state: string }>(cells: C[]): C[] =>
  cells.filter((c) => (c.source === 'metadata' || c.source === 'offsets') && ['lost', 'late', 'failing', 'never'].includes(c.state));

export const clusterSilent = (cells: { source: string; state: string }[]): boolean => silentSources(cells).length > 0;
