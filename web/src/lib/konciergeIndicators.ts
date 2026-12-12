// The indicators of the health of Koncierge: sources out of limits, volume, days kept, memory, errors counted. Pure (types only):
// the specs without a browser read it. The levels are those the page already gives its dials (volume 85 % and 95 %, less than a day left).
import type { HealthCluster, KonciergeHealth } from './api';
import type { Niveau } from './frame.svelte';

export type HealthIndicatorId = 'sources' | 'volume' | 'days' | 'memory' | 'errors';

export interface HealthIndicator {
  id: HealthIndicatorId;
  /** The count (sources out of limits, errors), the percent used (volume), the days left (days; -1 for no end in sight, null when unknown), the heap in bytes (memory). */
  value: number | null;
  /** The sources judged (those that are not grey), for `sources`; the same as `value` elsewhere is not repeated. */
  of?: number;
  niveau?: Niveau;
  /** The first cluster concerned in the order of the server (`sources`), else null. */
  first: string | null;
}

const judged = (c: HealthCluster) => c.cells.filter((x) => x.level !== 'none').length;

/** The indicators, in the order of the screen. Those of the resources are absent while the server has not measured them yet. */
export function healthIndicators(h: KonciergeHealth): HealthIndicator[] {
  const cells = h.clusters.flatMap((c) => c.cells);
  const out = cells.filter((x) => x.level === 'warn' || x.level === 'bad');
  const sources: HealthIndicator = {
    id: 'sources',
    value: out.length,
    of: h.clusters.reduce((n, c) => n + judged(c), 0),
    niveau: cells.some((x) => x.level === 'bad') ? 'bad' : out.length ? 'warn' : 'ok',
    first: h.clusters.find((c) => c.cells.some((x) => x.level === 'warn' || x.level === 'bad'))?.id ?? null,
  };
  const errors = h.errors.reduce((n, e) => n + e.count, 0);
  const list: HealthIndicator[] = [sources];
  const res = h.resources;
  if (res && res.at) {
    list.push(
      { id: 'volume', value: res.volume_known ? Math.round(res.used_ratio * 100) : null, niveau: !res.volume_known ? undefined : res.used_ratio >= 0.95 ? 'bad' : res.used_ratio >= 0.85 ? 'warn' : 'ok', first: null },
      { id: 'days', value: res.volume_known ? res.projection_days : null, niveau: res.volume_known && res.projection_days >= 0 && res.projection_days < 1 ? 'bad' : res.volume_known ? 'ok' : undefined, first: null },
      { id: 'memory', value: res.heap_bytes, first: null },
    );
  }
  list.push({ id: 'errors', value: errors, niveau: errors > 0 ? 'warn' : 'ok', first: null });
  return list;
}
