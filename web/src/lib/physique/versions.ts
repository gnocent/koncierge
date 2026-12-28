// v34 P5a v2: what the versions screen says of itself, as pure functions of the answer of `api.versions` (no clock, no store: the time is an argument).
import type { Versions } from '../api';
import { compareLabels, labelOf, rankOf, spanAt, standingAt, tally } from '../versionsPure';
import type { VersionsFacts } from './state';

/** The formats of the page: a time of day, and an age from a duration in ms. */
export interface VersionsFmt {
  at: (ms: number) => string;
  age: (ms: number) => string;
  /** What follows « depuis »; `at` when not given. */
  since?: (ms: number) => string;
}

/** The facts of the state of the versions. `v` is `null` when nothing is read: the state is then « unreadable », « since » the last contact when known. */
export function versionsFacts(v: Versions | null, now: number, lastContact: number | undefined, fmt: VersionsFmt): VersionsFacts {
  if (!v) return { versions: 0, unread: 0, unreadable: true, ...(lastContact ? { lastContact: fmt.at(lastContact) } : {}) };
  const t0 = tally(v, now);
  return {
    // "3.9" and "3.9.2" without a mix are one version whose fix a broker did not give.
    versions: t0.mixed ? t0.versions.length : Math.min(1, t0.versions.length),
    unread: t0.unread,
    unreadable: false,
    ...(t0.mixed ? { mixedSince: (fmt.since ?? fmt.at)(t0.since) } : {}),
    ...(v.stale && v.read_at ? { stale: { at: fmt.at(v.read_at), age: fmt.age(Math.max(0, now - v.read_at)) } } : {}),
    ...(v.partial ? { partial: true } : {}),
  };
}

export interface VersionFigures {
  /** The newest version read ('' when none), the brokers that run it, and the brokers of the cluster. */
  newest: string;
  onNewest: number;
  total: number;
  /** The older versions read, newest first, with their brokers. */
  older: { label: string; n: number }[];
  /** The start of the mix (ms), « at least » when no moment without it was read; none without a mix. */
  mixedSince?: number;
  atLeast: boolean;
  /** The first broker, by number, still in an older version; `null` when there is none. */
  next: number | null;
}

/** The figures of the strip of the versions at `now`. */
export function versionFigures(v: Versions, now: number): VersionFigures {
  const t0 = tally(v, now);
  const newest = t0.versions[0]?.label ?? '';
  const brokers = v.brokers ?? [];
  const lower = brokers
    .filter((b) => {
      const st = standingAt(b, now);
      return st.kind === 'version' && compareLabels(st.label, newest) < 0;
    })
    .map((b) => b.broker);
  return {
    newest,
    onNewest: t0.versions[0]?.n ?? 0,
    total: brokers.length,
    older: t0.versions.slice(1),
    ...(t0.mixed ? { mixedSince: t0.since } : {}),
    atLeast: t0.mixed && t0.atLeast,
    next: lower.length ? Math.min(...lower) : null,
  };
}

export interface VersionRow {
  broker: number;
  machine: string;
  rack: string;
  /** What the broker is at `now`: running a version, away, or never read. */
  state: 'up' | 'down' | 'unread';
  /** The version it runs ('' when away or never read: a version is never guessed) and its rank among those read (0 = the newest; -1 without a version). */
  version: string;
  rank: number;
  /** Since when the broker has been in this state (ms); `null` when not known. */
  since: number | null;
  /** The part of the period (0 to 1) the broker spent in this version; 0 without a version. */
  share: number;
  /** The stops that touch the period. */
  stops: number;
}

/** One row per broker, by number: its machine, rack, state, version, since when, the share of the period in this version, and the stops. The time is an argument. */
export function versionRows(v: Versions, now: number): VersionRow[] {
  const t0 = tally(v, now);
  const from = v.from;
  const to = v.to || now;
  const span = Math.max(1, to - from);
  return [...(v.brokers ?? [])]
    .sort((a, b) => a.broker - b.broker)
    .map((b) => {
      const st = standingAt(b, now);
      const spans = b.spans ?? [];
      const stops = b.stops ?? [];
      const group = (v.groups ?? []).find((g) => g.brokers.includes(b.broker));
      let since: number | null = null;
      let share = 0;
      if (st.kind === 'version') {
        // The start of the run of spans that carry this label up to the one holding now.
        const cur = spanAt(b, now)!;
        let i = spans.indexOf(cur);
        while (i > 0 && labelOf(spans[i - 1]!) === st.label && spans[i - 1]!.to === spans[i]!.from) i--;
        since = spans[i]!.from;
        const own = spans.filter((s) => labelOf(s) === st.label).reduce((n, s) => n + Math.max(0, Math.min(s.to || to, to) - Math.max(s.from, from)), 0);
        share = Math.min(1, own / span);
      } else if (st.kind === 'down') {
        since = stops.find((s) => s.from <= now && (s.to === 0 || now < s.to))?.from ?? null;
      }
      return {
        broker: b.broker,
        machine: b.host || group?.host || '',
        rack: b.rack ?? group?.rack ?? '',
        state: st.kind === 'version' ? 'up' : st.kind,
        version: st.kind === 'version' ? st.label : '',
        rank: st.kind === 'version' ? rankOf(t0, st.label) : -1,
        since,
        share,
        stops: stops.filter((s) => (s.to || to) > from && s.from < to).length,
      };
    });
}
