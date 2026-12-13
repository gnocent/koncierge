// The six indicators of the home of the fleet, from the totals, the environments and the clusters in the server's order. Pure (types
// only): the specs without a browser read it. Nothing is ordered or counted again here beyond what the server gave.
import type { FleetEnv, FleetItem, FleetTotals } from './api';
import type { Niveau } from './frame.svelte';
import { isLostState, lostCount } from './fleetSummary.ts';

export type FleetIndicatorId = 'clusters' | 'severe' | 'warn' | 'info' | 'upcoming' | 'unreachable';

export interface FleetIndicator {
  id: FleetIndicatorId;
  value: number;
  /** The share drawn, each between 0 and 1: one per environment for the clusters, a single one for the others. */
  parts: { key: string; share: number }[];
  /** `bad` for high ones, `warn` for medium ones, `ok` at zero; none for the others. */
  niveau?: Niveau;
  /** The first cluster concerned, in the order of the server; null when there is none (and for the clusters, which have no target). */
  first: string | null;
}

const share = (n: number, of: number): number => (of > 0 ? n / of : 0);

/** The six indicators, in the order of the screen. */
export function fleetIndicators(totals: FleetTotals, envs: FleetEnv[], items: Pick<FleetItem, 'id' | 'state' | 'counts'>[]): FleetIndicator[] {
  const findings = totals.severe + totals.warn + totals.info + totals.upcoming;
  const lost = lostCount(totals);
  const firstOf = (has: (c: Pick<FleetItem, 'state' | 'counts'>) => boolean): string | null => items.find(has)?.id ?? null;
  const level = (id: 'severe' | 'warn' | 'info' | 'upcoming'): FleetIndicator => {
    const value = totals[id];
    const niveau: Niveau | undefined = id === 'severe' || id === 'warn' ? (value > 0 ? (id === 'severe' ? 'bad' : 'warn') : 'ok') : undefined;
    return { id, value, parts: [{ key: id, share: share(value, findings) }], niveau, first: firstOf((c) => c.counts[id] > 0) };
  };
  return [
    { id: 'clusters', value: totals.clusters, parts: envs.map((e) => ({ key: e.environment, share: share(e.clusters, totals.clusters) })), first: null },
    level('severe'),
    level('warn'),
    level('info'),
    level('upcoming'),
    { id: 'unreachable', value: lost, parts: [{ key: 'unreachable', share: share(lost, totals.clusters) }], first: firstOf((c) => isLostState(c.state)) },
  ];
}
