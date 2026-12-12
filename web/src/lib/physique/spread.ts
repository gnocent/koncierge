// v34 P5c q1: what the screen of the gaps says of itself, as pure functions of a `Spread` (no clock, no store).
import { GAP_HOT, GAP_WARM, spreadOf, type Spread, type SpreadRow } from '../brokerSpread';
import type { Health } from '../brokerHealth.svelte';
import type { ClusterMap, ConfigGaps, PeerValue } from '../api';
import type { SpreadFacts } from './state';

/** The facts of the state of the gaps: the brokers with no figure, the rack totals that fall short, and « no figure at all ». */
export function spreadFacts(spread: Spread): SpreadFacts {
  const offline = spread.rows.filter((r) => r.id !== undefined && (!r.online || r.value === null)).map((r) => r.id as number).sort((a, b) => a - b);
  return { offline, partial: spread.rows.filter((r) => r.missing).length, none: spread.online === 0 };
}

export type GapLevel = 'ok' | 'warm' | 'hot' | 'none';
export interface GapBar {
  key: string;
  /** Below or above the mean; `null` when the line has no gap. */
  side: 'under' | 'over' | null;
  /** The share of the half-bar to draw, 0 to 1 (a gap beyond 100 % is bounded). */
  width: number;
  level: GapLevel;
}

/** The bar of each line: which side of the mean, how wide (the gap bounded to 100 %), and how hot (`GAP_WARM`, `GAP_HOT`). */
export function gapBars(rows: SpreadRow[]): GapBar[] {
  return rows.map((r) => {
    if (r.gap === null) return { key: r.key, side: null, width: 0, level: 'none' as const };
    const a = Math.abs(r.gap);
    return { key: r.key, side: r.gap < 0 ? ('under' as const) : ('over' as const), width: Math.min(a, 1), level: a >= GAP_HOT ? ('hot' as const) : a >= GAP_WARM ? ('warm' as const) : ('ok' as const) };
  });
}

export interface ConfigCell {
  broker: number;
  /** The broker is off the majority on this key (every broker is, on a tie). */
  differs: boolean;
  /** What it holds, when it differs; empty otherwise (it holds the majority). */
  value: string;
  absent: boolean;
}
export interface ConfigRow {
  key: string;
  /** The value of the majority; `null` on a tie, where there is none. */
  majority: string | null;
  majorityAbsent: boolean;
  tie: boolean;
  cells: ConfigCell[];
}
export interface ConfigMatrix {
  /** The keys the collection follows. */
  tracked: number;
  /** The keys on which the brokers agree. */
  identical: number;
  rows: ConfigRow[];
}

/** The keys that differ, a cell per broker (the majority's, or its own value), the count of identical keys and of keys followed; an empty answer gives zeros. */
export function configMatrix(gaps: ConfigGaps | null | undefined, brokers: number[]): ConfigMatrix {
  const list = gaps?.gaps ?? [];
  const rows = list.map((g): ConfigRow => {
    const own = new Map<number, PeerValue>(g.differ.map((d) => [d.broker, d]));
    return {
      key: g.key,
      majority: g.tie ? null : (g.majority ?? ''),
      majorityAbsent: !!g.majority_absent,
      tie: !!g.tie,
      cells: brokers.map((id) => {
        const d = own.get(id);
        return { broker: id, differs: !!d, value: d?.value ?? '', absent: !!d?.absent };
      }),
    };
  });
  const tracked = gaps?.tracked ?? 0;
  return { tracked, identical: Math.max(0, tracked - rows.length), rows };
}

/** The four measures of the band of the gaps, in the order it draws them. */
export const BAND_MEASURES = ['produced', 'read', 'disk', 'leaders'] as const;
export type BandMeasure = (typeof BAND_MEASURES)[number];
export interface SpreadFigure {
  measure: BandMeasure;
  /** The broker the farthest from the mean (up or down); `null` when no broker has a gap. */
  broker: number | null;
  /** Its gap to the mean (0.4 is « + 40 % »); `null` with the broker. */
  gap: number | null;
  level: GapLevel;
}

/** The broker the farthest from the mean for produced, read, disk and leaders, and its gap (the first of the lowest numbers on a tie). */
export function spreadFigures(health: Health, map: ClusterMap): SpreadFigure[] {
  return BAND_MEASURES.map((measure) => {
    let best: SpreadRow | null = null;
    for (const r of spreadOf(health, map, measure, 'broker').rows) {
      if (r.gap === null || r.id === undefined) continue;
      if (!best || Math.abs(r.gap) > Math.abs(best.gap as number) || (Math.abs(r.gap) === Math.abs(best.gap as number) && r.id < (best.id as number))) best = r;
    }
    if (!best) return { measure, broker: null, gap: null, level: 'none' as const };
    return { measure, broker: best.id as number, gap: best.gap, level: gapBars([best])[0].level };
  });
}
