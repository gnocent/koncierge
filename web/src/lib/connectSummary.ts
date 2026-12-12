// The band of the list of the Connect clusters, worked out from the list alone (its counts by health and its clusters): no other reading.
// The figures are plain numbers, the words are the page's (a change of language rewords the band without a new reading).
import type { ConnectHealth } from './api';
import type { Niveau } from './frame.svelte';

export interface ConnectFigure {
  id: 'clusters' | 'total' | 'failed' | 'paused' | 'running' | 'other';
  value: number;
  /** Clusters that do not answer (the tile of the clusters only). */
  down?: number;
  /** Part of the connectors, in whole percent; absent for the clusters and when there is no connector. */
  share?: number;
  /** The health that the tile sets in the address; absent for the clusters and the total. */
  state?: ConnectHealth;
  niveau: Niveau;
}

export interface ConnectSource {
  counts: Record<string, number>;
  clusters: { reachable: boolean; reading?: boolean }[];
}

const HEALTHS: [ConnectFigure['id'], ConnectHealth][] = [
  ['failed', 'FAILED'],
  ['paused', 'PAUSED'],
  ['running', 'RUNNING'],
  ['other', 'OTHER'],
];

/** The Connect clusters that were read and do not answer. */
export const silentClusters = <C extends { reachable: boolean; reading?: boolean }>(clusters: C[]): C[] => clusters.filter((c) => !c.reachable && !c.reading);

export function connectFigures(list: ConnectSource): ConnectFigure[] {
  const n = (k: string) => list.counts[k] ?? 0;
  const total = list.counts.ALL ?? HEALTHS.reduce((s, [, h]) => s + n(h), 0);
  const part = (v: number) => (total > 0 ? Math.round((100 * v) / total) : undefined);
  const down = silentClusters(list.clusters).length;
  const out: ConnectFigure[] = [
    { id: 'clusters', value: list.clusters.length, down, niveau: down > 0 ? 'bad' : list.clusters.length > 0 ? 'ok' : 'mute' },
    { id: 'total', value: total, niveau: total > 0 ? 'ok' : 'mute' },
  ];
  for (const [id, state] of HEALTHS) {
    const v = n(state);
    const niveau: Niveau = id === 'failed' ? (v > 0 ? 'bad' : 'ok') : id === 'running' ? (v > 0 ? 'ok' : 'mute') : v > 0 ? 'warn' : 'ok';
    out.push({ id, value: v, share: part(v), state, niveau });
  }
  return out;
}
