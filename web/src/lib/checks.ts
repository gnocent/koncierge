// The six checks of the configuration and the line of the home, in pure functions. The texts come through `Tr`.
import type { CheckId, CheckSeverity, MorningCluster } from './api/checks.ts';
import { isLostState } from './fleetSummary.ts';
import type { Tr } from './fleetSummary.ts';

/** The six checks. */
export const CHECK_IDS: CheckId[] = ['broker_config_differs', 'listeners_differ', 'unclean_election', 'min_isr_one', 'auto_create', 'family_outlier'];
/** The severities, the gravest first. */
export const SEVERITIES: CheckSeverity[] = ['severe', 'warn', 'info'];

/** How old a reading is, in ms, against the time of the answer that holds it (never the clock of the browser). */
export const readingAge = (answerAt: number, readAt: number): number => Math.max(0, answerAt - readAt);

/** A reading older than this, on a cluster still online, is shown as an old one. */
export const STALE_MS = 30 * 60_000;

/** « 9 heures », « 25 minutes », « 3 jours »: through the keys `checks.age.{minutes,hours,days}.{one,other}`. */
export function ageText(ms: number, tr: Tr): string {
  const m = Math.floor(ms / 60_000);
  if (m < 60) return tr.tn('checks.age.minutes', Math.max(m, 1));
  const h = Math.floor(m / 60);
  return h < 48 ? tr.tn('checks.age.hours', h) : tr.tn('checks.age.days', Math.floor(h / 24));
}

/** What the card of a cluster shows of its configuration, in the line of the home. */
export interface ConfigLine {
  /** No configuration was ever read: nothing is said of the six checks. */
  unread: boolean;
  /** One row per level that has findings, the gravest first (« à traiter » then « à surveiller » then « pour information »). */
  rows: { level: CheckSeverity; count: number; mode: 'icons' | 'number' }[];
  /** How many of the six checks were not judged. */
  unjudged: number;
  /** All six judged, no finding. */
  clear: boolean;
  /** The reading is an old one (cluster lost, or older than STALE_MS): the counts are drawn hatched. */
  stale: boolean;
  /** Age of the reading against the answer's `at`. */
  ageMs: number;
}

/** A pictogram per finding up to this many, a number beyond. */
export const ICONS_MAX = 8;

/** The « Configuration » line of a cluster of the morning check; `answerAt` is the `at` of the answer. */
export function configLine(c: MorningCluster, answerAt: number): ConfigLine {
  const cfg = c.config;
  if (!cfg) return { unread: true, rows: [], unjudged: CHECK_IDS.length, clear: false, stale: false, ageMs: 0 };
  const rows = SEVERITIES.map((level) => ({ level, count: cfg[level], mode: (cfg[level] <= ICONS_MAX ? 'icons' : 'number') as 'icons' | 'number' })).filter((r) => r.count > 0);
  const ageMs = readingAge(answerAt, cfg.at);
  return {
    unread: false,
    rows,
    unjudged: cfg.unjudged,
    clear: rows.length === 0 && cfg.unjudged === 0,
    stale: isLostState(c.state) || ageMs > STALE_MS,
    ageMs,
  };
}
