// What the history of a subject of the Schema Registry is made of on screen: its changes in order, each with how well its date is
// known, who made it, what it changed in the content; the periods; where the reading of the topic stands. Pure functions, no screen.
import type { SchemaHistory, SchemaHistoryChange, SchemaSummary } from './api';
import { dateTime, duration, shortDate, timeOfDay } from './format';
import { t, tn } from './i18n';

export type Period = 'all' | '12m' | '30d';
const DAY = 86_400_000;
export const periodMs: Record<Period, number> = { all: 0, '12m': 365 * DAY, '30d': 30 * DAY };

/** A change of the subject itself (a version, or its level), not of the registry as a whole. */
export const isVersion = (c: SchemaHistoryChange) => c.kind === 'registered' || c.kind === 'soft_deleted' || c.kind === 'hard_deleted';

/** The date to sort and to draw by: the exact one, or the high bound of a bounded one; undefined when unknown. */
export const at = (c: SchemaHistoryChange): number | undefined => (c.precision === 'unknown' || !c.at_ms ? undefined : c.at_ms);

/** The changes that fall in a period, the newest first; the ones with no date are only in "Tout". */
export function inPeriod(changes: SchemaHistoryChange[], period: Period, now: number): SchemaHistoryChange[] {
  const from = periodMs[period] ? now - periodMs[period] : 0;
  return changes.filter((c) => (period === 'all' ? true : (at(c) ?? 0) >= from));
}

/** Newest first; what has no date comes last, as it is the oldest. */
export function newestFirst(changes: SchemaHistoryChange[]): SchemaHistoryChange[] {
  return [...changes].sort((a, b) => (at(b) ?? -1) - (at(a) ?? -1) || (b.version ?? 0) - (a.version ?? 0));
}

/** The date of a change in words, from how well it is known. */
export function when(c: SchemaHistoryChange, sinceMs?: number): { text: string; small?: string; title: string } {
  const ms = at(c);
  if (c.precision === 'exact' && ms) return { text: dateTime(ms), title: dateTime(ms, true) };
  if (c.precision === 'bounded' && ms) {
    if (c.lo_ms) return { text: t('sreg.when.between', { from: timeOfDay(c.lo_ms), to: timeOfDay(ms) }), small: shortDate(ms), title: `${dateTime(c.lo_ms, true)} – ${dateTime(ms, true)}` };
    return { text: t('sreg.when.before', { date: dateTime(ms) }), title: dateTime(ms, true) };
  }
  return { text: sinceMs ? t('sreg.when.before', { date: shortDate(sinceMs) }) : t('sreg.when.unknown'), title: '' };
}

/** How long ago, for a change that is not old: « il y a 7 j ». */
export const ago = (ms: number, now: number) => t('sreg.ago', { d: duration(Math.max(0, now - ms)) });

/** The version that a change is compared with: the highest registered version below its own. */
export function previousVersion(changes: SchemaHistoryChange[], version: number): number | undefined {
  const lower = changes.filter((c) => c.kind === 'registered' && (c.version ?? 0) < version).map((c) => c.version ?? 0);
  return lower.length ? Math.max(...lower) : undefined;
}

/** What a change did to the content of a version, in a few words: « +1 champ (channel), 7 champs ». */
export function summaryParts(s: SchemaSummary | undefined): { sign?: string; text: string; names?: string[] }[] {
  if (!s) return [];
  const parts: { sign?: string; text: string; names?: string[] }[] = [];
  if (s.added) parts.push({ sign: '+', text: tn('sreg.sum.added', s.added), names: s.added_names });
  if (s.removed) parts.push({ sign: '−', text: tn('sreg.sum.removed', s.removed), names: s.removed_names });
  if (s.changed) parts.push({ text: tn('sreg.sum.changed', s.changed), names: s.changed_names });
  if (s.fields !== undefined) parts.push({ text: tn('sreg.sum.fields', s.fields) });
  return parts;
}

/** The level of a change in words: the value (set on the subject), or « suit le global ». */
export const levelWord = (value: string | undefined) => (value ? t('sreg.hist.level.own', { level: value }) : t('sreg.hist.level.follows'));

/** Where the reading of the topic stands, as a share of its records (0 to 100). */
export function topicShare(topic: SchemaHistory['topic']): number {
  const span = topic.end - topic.start;
  return span <= 0 ? 100 : Math.max(0, Math.min(100, Math.round(((topic.next - topic.start) / span) * 100)));
}

/** The counts that the source line says: the versions, and how many of them have an exact date. */
export function versionCounts(changes: SchemaHistoryChange[]): { versions: number; exact: number } {
  const reg = changes.filter((c) => c.kind === 'registered');
  return { versions: reg.length, exact: reg.filter((c) => c.precision === 'exact').length };
}

/** A change that Koncierge saw, after it began to follow the registry, and did not make: « changement constaté ». */
export const observed = (c: SchemaHistoryChange, sinceMs?: number) => c.source !== 'gesture' && c.precision !== 'unknown' && !!sinceMs && (at(c) ?? 0) >= sinceMs;

/** The same as `at`, for a segment of level. */
export const known = (c: SchemaHistoryChange) => c.precision !== 'unknown';

/** The real gap between two marks of the timeline, written: 45 min, 3 h 05, 12 j, 4 mois. */
export function gapWord(ms: number): string {
  return ms >= 60 * DAY ? tn('sreg.gap.months', Math.round(ms / (30 * DAY))) : duration(ms);
}

/** Above this many marks, the oldest are folded into one that says how many and over which period. */
export const MAX_MARKS = 12;
