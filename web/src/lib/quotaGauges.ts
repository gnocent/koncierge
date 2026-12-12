// The gauges of the quotas of Security (v34, O1.24): one row per entity, one column per limit, nothing read here (no clock, no
// language, no request). The gauge of a limit compares it with the others of its column: the highest of the column is the full bar.
import type { Quota } from './api';

/** The limits Kafka knows, in the order of the columns; any other limit a cluster tells follows, by name. */
const KNOWN = ['producer_byte_rate', 'consumer_byte_rate', 'request_percentage', 'controller_mutation_rate', 'connection_creation_rate'];

export interface GaugeCell {
  key: string;
  /** The limit of the entity itself; null when it has none. */
  value: number | null;
  /** The default of the type of its entity for this limit, when one is posed (and the entity is not that default). */
  fallback: number | null;
  /** The bar, 0 to 100 of the highest of the column: the limit, or the default when the entity has none of its own. */
  share: number;
  /** The mark of the default on the bar of an entity that has its own limit; null without one. */
  fallbackShare: number | null;
  /** No limit of its own: the default applies (the bar is the default's, hatched). */
  inherited: boolean;
}

export interface GaugeRow {
  /** `user=alice` or `client-id=c+user=u`: what `open=q:` carries. */
  id: string;
  entity: { type: string; name: string }[];
  /** The default of a type of entity: a single part, with no name. */
  isDefault: boolean;
  cells: GaugeCell[];
}

export interface QuotaGauges {
  /** The limits that at least one quota tells. */
  keys: string[];
  /** The highest value of each. */
  max: Record<string, number>;
  rows: GaugeRow[];
}

export const quotaId = (q: Quota): string => q.entity.map((e) => `${e.type}=${e.name}`).join('+');

const pct = (v: number, max: number): number => (max > 0 ? Math.min(100, Math.max(0, (100 * v) / max)) : 0);

export function quotaGauges(items: Quota[]): QuotaGauges {
  const seen = new Set<string>();
  for (const q of items) for (const k of Object.keys(q.values)) seen.add(k);
  const keys = [...KNOWN.filter((k) => seen.has(k)), ...[...seen].filter((k) => !KNOWN.includes(k)).sort()];
  const max: Record<string, number> = {};
  for (const k of keys) max[k] = Math.max(0, ...items.map((q) => q.values[k] ?? 0));
  // The default of a type of entity: the quota of one part that is nameless.
  const defaults = new Map<string, Record<string, number>>();
  for (const q of items) if (q.entity.length === 1 && q.entity[0].name === '') defaults.set(q.entity[0].type, q.values);
  const rows = items.map((q): GaugeRow => {
    const isDefault = q.entity.length === 1 && q.entity[0].name === '';
    const def = q.entity.length === 1 && !isDefault ? defaults.get(q.entity[0].type) : undefined;
    const cells = keys.map((key): GaugeCell => {
      const value = q.values[key] ?? null;
      const fallback = def?.[key] ?? null;
      const own = value !== null;
      return {
        key,
        value,
        fallback,
        share: own ? pct(value, max[key]) : fallback !== null ? pct(fallback, max[key]) : 0,
        fallbackShare: own && fallback !== null ? pct(fallback, max[key]) : null,
        inherited: !own && fallback !== null,
      };
    });
    return { id: quotaId(q), entity: q.entity.map((e) => ({ type: e.type, name: e.name })), isDefault, cells };
  });
  return { keys, max, rows };
}
