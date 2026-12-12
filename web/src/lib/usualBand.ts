// The usual band behind a curve (v25): for each hour of the window the usual value of that hour (the median of the same hour
// over the last 7 days, read from `usual-band`), drawn ±25 % around it. Which series have one, and the hours as boxes to draw.
// The server gives a point for each hour whose usual is known, and none for the others: a window with no point has no usual.
import type { CurveKind, CurvePoint } from './api';
import { THRESHOLD } from './usual';

/** The series the server computes a usual for: the rate produced into a topic, the rate and the lag of a group on a topic, the lag of a group. */
export const BAND_KINDS: CurveKind[] = ['topic_end', 'group_commit', 'group_lag', 'group_total', 'broker_metric'];

/** The metrics of a broker that have a usual (`broker_metric` key `4|bytes_in`): the bytes in and out, the messages in and the CPU; no latency. */
export const BROKER_USUAL_METRICS = ['bytes_in', 'bytes_out', 'messages_in', 'process_cpu'];

/** The longest window a band is read for: past a day the curve already shows what the days are like. */
export const BAND_WINDOW_MS = 24 * 3_600_000;

/** Why the band cannot be asked for: this series has no usual (a partition, a latency, a disk), or the window is longer than a day. */
export type NoBand = 'kind' | 'window';

export function bandOff(kind: CurveKind, key: string, windowMs: number): NoBand | undefined {
  if (!BAND_KINDS.includes(kind)) return 'kind';
  if (kind === 'broker_metric' && !BROKER_USUAL_METRICS.includes(key.split('|')[1] ?? '')) return 'kind';
  return windowMs > BAND_WINDOW_MS ? 'window' : undefined;
}

/** One hour of the band, in seconds: the usual `v` and the two edges of the band. */
export interface BandHour {
  from: number;
  to: number;
  v: number;
  lo: number;
  hi: number;
}

export const bandHours = (points: CurvePoint[]): BandHour[] =>
  points.map((p) => ({ from: p.t, to: p.t + 3600, v: p.v, lo: (p.v * (100 - THRESHOLD)) / 100, hi: (p.v * (100 + THRESHOLD)) / 100 }));

/** The hour that holds a time (seconds), if the band has it. */
export const bandAt = (hours: BandHour[], t: number): BandHour | undefined => hours.find((h) => t >= h.from && t < h.to);
