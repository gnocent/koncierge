// The card of a rule (v34, AL-10): what the list of the rules already serves, ready to draw. The state of the rule, where it applies,
// and a frieze of the last 7 days with the episodes it would have opened (the replay of the route; no new reading). Pure, the instant given;
// it imports only types (the words come from the component, which has the language): the spec reads it with no browser.
import type { ClusterEventRule, ClusterRule } from './api';

const DAY = 86_400_000;
/** The days of the frieze of a card. */
export const CARD_DAYS = 7;
/** An episode keeps a visible width: at least this much of the frieze, in %. */
const MIN_WIDTH = 0.6;

/** One episode on the frieze, in % of the 7 days (0 is 7 days ago, 100 is now). */
export interface CardSegment {
  left: number;
  width: number;
  /** It was not over at the end of the history: the segment ends in an arrow. */
  open: boolean;
  /** It began before the 7 days: the segment is cut on the left. */
  cutLeft: boolean;
  /** The start, ms, for the bubble. */
  start: number;
  duration: number;
}

export interface RuleCard {
  name: string;
  /** A rule on events (one notification a batch) or a threshold. */
  event: boolean;
  severity: 'info' | 'warn' | 'severe';
  /** `crossed` or `calm` for a threshold; `none` for a rule on events (it has no state). */
  state: 'crossed' | 'calm' | 'none';
  /** How many objects are in the problem now (crossed only). */
  objects: number;
  /** Since when it rings, ms; absent when unknown. `sinceBefore`: it began before that date. */
  since?: number;
  sinceBefore: boolean;
  /** Where it applies: every cluster, this one alone, or this one and the others (listed). */
  scope: 'all' | 'this' | 'also';
  others: string[];
  match?: string;
  brokers: number[];
  /** What the replay says: its state, and when `ok`, the episodes of the last 7 days. */
  replay: 'ok' | 'pending' | 'unreplayable' | 'failed';
  reason?: string;
  segments: CardSegment[];
  /** Episodes that overlap the 7 days, and the time they rang in them (ms; for a threshold). */
  count7: number;
  total7: number;
  /** Where what is known starts, in %: the route lists the latest 50, so before that the frieze is hatched, not empty. 0 when all is known. */
  knownFrom: number;
}

const clamp = (v: number) => Math.max(0, Math.min(100, v));

export function ruleCardOf(r: ClusterRule | ClusterEventRule, now: number, days = CARD_DAYS): RuleCard {
  const event = r.kind === 'event';
  const span = days * DAY;
  const from = now - span;
  const rep = r.replay;
  const x = (ms: number) => clamp(((ms - from) / span) * 100);
  const segments: CardSegment[] = [];
  let total7 = 0;
  let knownFrom = 0;
  if (rep?.state === 'ok') {
    const eps = rep.episodes ?? [];
    for (const e of eps) {
      const end = e.end ?? now;
      const stop = event ? e.start : end;
      if (stop < from || e.start > now) continue;
      const left = x(e.start);
      const right = event ? left : x(end);
      segments.push({ left, width: Math.max(MIN_WIDTH, right - left), open: e.end === undefined, cutLeft: e.start < from, start: e.start, duration: e.duration_ms });
      if (!event) total7 += Math.max(0, Math.min(end, now) - Math.max(e.start, from));
    }
    // The route lists the latest 50 episodes: past that, the days before the oldest one listed are unknown.
    if ((rep.count ?? 0) > eps.length && eps.length) knownFrom = x(Math.min(...eps.map((e) => e.start)));
    segments.sort((a, b) => a.left - b.left);
  }
  const s = event ? undefined : (r as ClusterRule).state_now;
  const crossed = !event && s?.state === 'crossed';
  return {
    name: r.name,
    event,
    severity: r.severity,
    state: event ? 'none' : crossed ? 'crossed' : 'calm',
    objects: crossed ? (s?.objects ?? 0) : 0,
    since: crossed ? s?.since : undefined,
    sinceBefore: crossed && !!s?.since_before,
    scope: !r.clusters?.length ? 'all' : r.clusters.length === 1 ? 'this' : 'also',
    others: (r.clusters ?? []).slice(1),
    match: r.match,
    brokers: event ? [] : ((r as ClusterRule).brokers ?? []),
    replay: rep?.state ?? 'pending',
    reason: rep?.reason,
    segments,
    count7: segments.length,
    total7,
    knownFrom,
  };
}
