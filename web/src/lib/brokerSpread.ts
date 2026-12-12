// The tab « Écarts » of the overview: one measure of the brokers (or of the racks) as bars, each with its gap to the mean of those online
// that have a figure. The same rule as `diag.Deviation` (Go, which `list_brokers` answers with): a lost broker or one with no figure is not
// in the mean and has no gap; a single one counted has none; with a mean of zero there is no percentage, the values stand alone.
import type { ClusterMap } from './api';
import type { BrokerFigures, Health } from './brokerHealth.svelte';
import { eachBroker } from './eachBroker';

export type SpreadMeasure = 'replicas' | 'leaders' | 'disk' | 'produced' | 'read' | 'cpu' | 'ram';
export const SPREAD_MEASURES: SpreadMeasure[] = ['replicas', 'leaders', 'disk', 'produced', 'read', 'cpu', 'ram'];
export type SpreadBy = 'broker' | 'rack';
export type SpreadSort = 'gap' | 'number';
/** At most this many lines are drawn; the others are said by their count and their range. */
export const SPREAD_SHOWN = 40;
/** A gap from here is warm, then hot (the hot point of the cards, 1.5 times the mean, is the second). */
export const GAP_WARM = 0.25;
export const GAP_HOT = 0.5;

/** A figure of a share (0 to 1) is judged as it is; the others on the scale of the highest. */
export const isShare = (m: SpreadMeasure) => m === 'disk' || m === 'cpu' || m === 'ram';

export interface SpreadRow {
  /** The broker id, or the rack name. */
  key: string;
  id?: number;
  online: boolean;
  value: number | null;
  estimated: boolean;
  gap: number | null;
  /** A rack sum short of the brokers lost or without a figure: `value` is a floor, so no gap and no place in the mean. */
  missing?: number;
}

export interface Spread {
  rows: SpreadRow[];
  online: number;
  mean: number | null;
  min: number | null;
  max: number | null;
}

const pick = (f: BrokerFigures, m: SpreadMeasure): number | null => f[m];
const estimatedOf = (f: BrokerFigures, m: SpreadMeasure) => (m === 'produced' ? f.producedEstimated : m === 'read' ? f.readEstimated : false);

/** Gives the gap of each reading to the mean of those online with a figure. */
export function deviation(rows: Omit<SpreadRow, 'gap'>[]): Spread {
  const ok = rows.filter((r) => r.online && r.value !== null && !r.missing).map((r) => r.value as number);
  const mean = ok.length ? ok.reduce((a, b) => a + b, 0) / ok.length : null;
  return {
    online: ok.length,
    mean,
    min: ok.length ? Math.min(...ok) : null,
    max: ok.length ? Math.max(...ok) : null,
    rows: rows.map((r) => ({ ...r, gap: r.online && r.value !== null && !r.missing && ok.length >= 2 && mean !== null && mean > 0 ? r.value / mean - 1 : null })),
  };
}

/** The figures of the brokers, or of the racks: the counts and the throughput added up, the shares averaged. */
export function spreadOf(health: Health, map: ClusterMap, measure: SpreadMeasure, by: SpreadBy): Spread {
  if (by === 'broker') {
    const rows: Omit<SpreadRow, 'gap'>[] = [];
    for (const f of health.figures.values()) rows.push({ key: String(f.id), id: f.id, online: f.online, value: pick(f, measure), estimated: estimatedOf(f, measure) });
    return deviation(rows);
  }
  const racks = new Map<string, BrokerFigures[]>();
  eachBroker(map, (b, _host, rack) => {
    const f = health.figures.get(b.id);
    if (f) racks.set(rack, [...(racks.get(rack) ?? []), f]);
  });
  const rows = [...racks].map(([rack, fs]) => {
    const live = fs.filter((f) => f.online);
    const vals = live.map((f) => pick(f, measure)).filter((v): v is number => v !== null);
    const sum = vals.reduce((a, b) => a + b, 0);
    // A sum of counts or throughput that leaves out a broker (lost, or with no figure) is a floor, not the rack's total; a mean of shares is not.
    const missing = isShare(measure) ? 0 : fs.length - vals.length;
    return {
      missing: missing || undefined,
      key: rack,
      online: live.length > 0,
      value: vals.length ? (isShare(measure) ? sum / vals.length : sum) : null,
      estimated: live.some((f) => estimatedOf(f, measure)),
    };
  });
  return deviation(rows);
}

/** From the widest gap, up or down, to the narrowest (those with none last), or by number. */
export function sorted(rows: SpreadRow[], sort: SpreadSort): SpreadRow[] {
  const order = (a: SpreadRow, b: SpreadRow) => (a.id !== undefined && b.id !== undefined ? a.id - b.id : a.key.localeCompare(b.key));
  return [...rows].sort((a, b) => {
    if (sort === 'number') return order(a, b);
    if ((a.gap === null) !== (b.gap === null)) return a.gap === null ? 1 : -1;
    if (a.gap !== null && b.gap !== null && Math.abs(a.gap) !== Math.abs(b.gap)) return Math.abs(b.gap) - Math.abs(a.gap);
    return order(a, b);
  });
}

/** The lines drawn, and what the others are: their count and their lowest and highest figure. */
export function cut(rows: SpreadRow[]): { shown: SpreadRow[]; others: { n: number; min: number; max: number } | null } {
  if (rows.length <= SPREAD_SHOWN) return { shown: rows, others: null };
  const rest = rows.slice(SPREAD_SHOWN);
  const vals = rest.filter((r) => r.online && r.value !== null).map((r) => r.value as number);
  return { shown: rows.slice(0, SPREAD_SHOWN), others: vals.length ? { n: rest.length, min: Math.min(...vals), max: Math.max(...vals) } : { n: rest.length, min: NaN, max: NaN } };
}

/** All the measures of all the brokers, for the export (the whole, whatever is drawn). */
export function exportRows(health: Health, map: ClusterMap): Record<string, unknown>[] {
  const rackOf = new Map<number, string>();
  eachBroker(map, (b, _h, rack) => rackOf.set(b.id, rack));
  const per = Object.fromEntries(SPREAD_MEASURES.map((m) => [m, deviation([...health.figures.values()].map((f) => ({ key: String(f.id), id: f.id, online: f.online, value: pick(f, m), estimated: estimatedOf(f, m) })))]));
  return [...health.figures.values()]
    .sort((a, b) => a.id - b.id)
    .map((f) => {
      const row: Record<string, unknown> = { broker: f.id, rack: rackOf.get(f.id) ?? '', online: f.online };
      for (const m of SPREAD_MEASURES) {
        const r = (per[m] as Spread).rows.find((x) => x.id === f.id);
        row[m] = r?.value ?? null;
        row[`${m}_gap`] = r?.gap ?? null;
        if (m === 'produced' || m === 'read') row[`${m}_estimated`] = r?.estimated ?? false;
      }
      return row;
    });
}

/**
 * Why no broker has a figure, when that is only because the bytes of `/brokers` are not here: still being read, or the reading failed.
 * Null when the measure does not depend on them or they are in (then the absence is real).
 */
export function noFigureWhy(measure: SpreadMeasure, live: boolean, volume: 'idle' | 'reading' | 'failed' | 'ok'): 'reading' | 'failed' | null {
  if (!live || (measure !== 'produced' && measure !== 'read')) return null;
  return volume === 'reading' || volume === 'failed' ? volume : null;
}

/** The address of the Evolution tab for the same measure: the bytes of a throughput, not the messages that tab opens on. */
export function evolutionQuery(measure: SpreadMeasure): { measure: SpreadMeasure; unit: string | null } {
  return { measure, unit: measure === 'produced' || measure === 'read' ? 'bytes' : null };
}
