// The projection of the disks (server: internal/diag/saturation.go): how a delay to the full
// disk is written, and the state it is in. The thresholds are the server's, written here once:
// a disk full in under two days is a severe problem, one full within the delay of the alerts a
// warning, and a later one is only told.
import { t, tn } from './i18n';

/** Below this many days the problem is severe. */
export const SATURATION_SEVERE_DAYS = 2;

/** A delay in days, written in hours under two days and in days after: "16 h", "3 jours". */
export function fullDelay(days: number): string {
  if (days < SATURATION_SEVERE_DAYS) return t('sat.hours', { n: Math.max(1, Math.round(days * 24)) });
  return tn('sat.days', Math.round(days));
}

/** The same, from the hours that the items of a problem carry. */
export const fullDelayHours = (hours: number): string => fullDelay(hours / 24);

/** The state of a disk that fills: severe, warn (within `limit` days), or null when it is only told. */
export function fillTone(days: number, limit: number): 'severe' | 'warn' | null {
  if (days < SATURATION_SEVERE_DAYS) return 'severe';
  return days < limit ? 'warn' : null;
}
