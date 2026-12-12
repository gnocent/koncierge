// The corridor of retention of a group (v16, track E): what the page says of a partition, and the little geometry of its drawing.
// The server judges (zones, dates, rates); this file only reads what it says and draws the lines it does not give.
import type { RetentionPartition, RetentionTopic } from './api';
import { duration } from './format';
import { t } from './i18n';
import { prefs } from './prefs.svelte';

export const HOUR = 3_600_000;

/** What a partition is told to be: the badge and the sentence follow it. */
export type RetentionStatus = 'overrun' | 'resumed' | 'danger' | 'risk' | 'beyond' | 'due' | 'safe' | 'compacted' | 'short' | 'segments' | 'past' | 'unknown';

/** The server made a projection of this partition (dates, or the reason why none is to be feared). */
export const projected = (p: RetentionPartition): boolean => p.method !== undefined || p.purge_rate !== undefined || p.read_rate !== undefined;

/** `at` is the date of the answer, Unix ms: a date before it has come, and no reading says yet what it did. */
export function statusOf(p: RetentionPartition, at: number): RetentionStatus {
  if (p.zone) return p.zone;
  if (p.overrun_seen_at) return 'resumed';
  // The latest date known: by age, the earliest may have passed while the segment is still there.
  const last = p.eta_late ?? p.eta;
  if (last !== undefined) return last > at ? 'beyond' : 'due';
  if (p.no_projection === 'compacted') return 'compacted';
  if (p.no_projection === 'short_history') return 'short';
  if (p.no_projection === 'segments') return 'segments';
  if (p.no_projection === 'past') return 'past';
  // A projection was made and nothing is to be feared (the trends do not meet, or not within a year).
  return projected(p) ? 'safe' : 'unknown';
}

/** The index of the last value read of a series, -1 when none. */
export const lastKnown = (vals: number[]): number => {
  for (let i = vals.length - 1; i >= 0; i--) if (vals[i] >= 0) return i;
  return -1;
};

/**
 * The slope of a series, in offsets an hour, by least squares through its points since its last reset (a point
 * under the one before: a topic made again), as the server fits the trends it gives. The server gives the trends
 * of the start and of the position; the end it draws is fitted here.
 */
export function slopeOf(vals: number[], stepMs: number): number | undefined {
  let n = 0;
  let sx = 0;
  let sy = 0;
  let sxy = 0;
  let sxx = 0;
  let t0 = 0;
  let v0 = 0;
  let prev = 0;
  for (let i = 0; i < vals.length; i++) {
    const v = vals[i];
    if (v < 0) continue;
    if (n > 0 && v < prev) {
      n = sx = sy = sxy = sxx = 0;
    }
    if (n === 0) {
      t0 = i;
      v0 = v;
    }
    const x = ((i - t0) * stepMs) / HOUR;
    const y = v - v0;
    n++;
    sx += x;
    sy += y;
    sxy += x * y;
    sxx += x * x;
    prev = v;
  }
  const den = n * sxx - sx * sx;
  return n < 2 || den <= 0 ? undefined : (n * sxy - sx * sy) / den;
}

/** The runs of consecutive steps where every series is read: [first, last] indexes. */
export function runs(...series: number[][]): [number, number][] {
  const out: [number, number][] = [];
  const n = Math.min(...series.map((s) => s.length));
  let from = -1;
  for (let i = 0; i <= n; i++) {
    const known = i < n && series.every((s) => s[i] >= 0);
    if (known && from < 0) from = i;
    if (!known && from >= 0) {
      out.push([from, i - 1]);
      from = -1;
    }
  }
  return out;
}

/** An offset on an axis, short, with the digits that tell the two ends of the axis apart: 8,01 M, 1,009 M, 52 k. */
export function axisLabel(v: number, range: number): string {
  const unit = Math.abs(v) >= 1e6 ? 1e6 : Math.abs(v) >= 1e3 ? 1e3 : 1;
  const suffix = unit === 1e6 ? ' M' : unit === 1e3 ? ' k' : '';
  const digits = unit === 1 ? 0 : Math.min(3, Math.max(0, Math.ceil(-Math.log10(Math.max(range, 1) / unit / 20))));
  return `${(v / unit).toLocaleString(prefs.lang === 'fr' ? 'fr-FR' : 'en-GB', { minimumFractionDigits: digits, maximumFractionDigits: digits })}${suffix}`;
}

/** A retention or a segment: whole days or hours as they are, else a length. -1 is no limit. */
export function spanWords(ms: number): string {
  if (ms < 0) return t('retention.unlimited');
  if (ms >= 86_400_000 && ms % 86_400_000 === 0) return t('retention.span.days', { n: ms / 86_400_000 });
  if (ms >= HOUR && ms % HOUR === 0) return t('retention.span.hours', { n: ms / HOUR });
  return duration(ms);
}

/** The retention and the segments of a topic, in a sentence. */
export function topicWords(tp: RetentionTopic): string {
  if (tp.retention_ms === undefined) return '';
  const ret = spanWords(tp.retention_ms);
  return tp.segment_ms ? t('retention.sum.retentionSeg', { topic: tp.topic, ret, seg: spanWords(tp.segment_ms) }) : t('retention.sum.retention', { topic: tp.topic, ret });
}
