// The corridor of retention of a group (v16, track E): what the page says of a partition, and the little geometry of its drawing.
// The server judges (zones, dates, rates); this file only reads what it says and draws the lines it does not give.
import type { RetentionPartition, RetentionTopic } from './api';
import { duration } from './format';
import { t } from './i18n';
import { prefs } from './prefs.svelte';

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
