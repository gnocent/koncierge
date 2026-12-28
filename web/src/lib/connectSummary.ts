/** The Connect clusters that were read and do not answer. */
export const silentClusters = <C extends { reachable: boolean; reading?: boolean }>(clusters: C[]): C[] => clusters.filter((c) => !c.reachable && !c.reading);
