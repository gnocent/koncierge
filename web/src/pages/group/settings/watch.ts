// What watches a consumer group, for the axis « Alertes » of the Settings tab: what rings, what is past its threshold without having rung, what watches,
// what another problem covers, what has nothing to measure or is not judged yet, what is cut here, and the rule that would have told sooner. The state of a rule is the one the
// server judged: a shipped rule rings once its alert is open (`episode`), before that it is past its threshold; only the rebalances are compared
// here, as the server's `over` says it. Pure: no Svelte, no DOM, no clock. No sentence is written
// here, and a measure that is not known is null, never 0. Times are in seconds, except the dates of a silence (ms).
import type { ClusterRule, ClusterRulesView, GroupCoverage, RuleObject, StoredEvent } from '../../../lib/api/alerts.ts';
import type { CurvePoint } from '../../../lib/api/flow.ts';
import type { GroupDetail } from '../../../lib/api/groups.ts';
import type { Cells } from '../../../lib/fil.ts';
import { countedTurns } from '../../../lib/countedTurns.ts';
import type { DayStory } from '../../../lib/groupDay.ts';
import type { GroupModel } from '../../../lib/groupModel.ts';

export type Measure =
  | { type: 'lag'; lag: number; cells: Cells; produced: number | null; read: number | null }
  /** `lastAdvance`: the last time a position moved. */
  | { type: 'members'; count: number; lastAdvance: number | null }
  /** `allRead`: nothing waits, there is no margin to count. `reason`: why the retention gives none. */
  | { type: 'margin'; ms: number | null; retentionMs: number | null; open: boolean; allRead: boolean; lost: number | null; lag: number | null; reason: 'compacted' | 'no_retention' | null }
  | { type: 'commits'; perMinute: number; points: CurvePoint[] }
  | { type: 'positions'; committed: number; total: number }
  /** `times`: the dates of the rebalances of the window. `hour`: counted over the last hour, by the epochs or by the server; `times` may be empty.
   * `since`: the events before it were not read, `count` is a least; null: the whole window. */
  | { type: 'rebalances'; count: number; times: number[]; threshold: number; hour?: boolean; since: number | null }
  | { type: 'coordinator'; id: number }
  /** `shares`: what each member reads over, msg/s; `fair`: the equal share; `worst`: the busiest over it. */
  | { type: 'shares'; shares: (number | null)[]; fair: number | null; worst: number }
  /** One mark a member: at the epoch of the group or not. */
  | { type: 'epoch'; epoch: number; at: boolean[] }
  | { type: 'none'; why: 'consumer' | 'classic' | 'share' | 'manual' }
  /** A rule created on a figure of the group: what it compares. */
  | { type: 'threshold'; metric: string; value: number | null; threshold: number };

export type Silence = GroupCoverage['silences'][number];
export type RuleState = 'ringing' | 'past' | 'covered' | 'idle' | 'unmeasured' | 'calm' | 'off';

export interface Rule {
  /** The kind of a shipped rule; `rule:<name>` for a created one. */
  kind: string;
  /** The name of a created rule. */
  name?: string;
  state: RuleState;
  /** Of a covered one: the kind of the problem that explains it. */
  by?: string;
  /** A rule cut here that is true at this moment. */
  true: boolean;
  /** Of a rule cut here: left out by alerts.exclude, or cut in the environment of the cluster. */
  cut?: 'excluded' | 'environment';
  /** Ringing: when its alert opened; null when not known. */
  since: number | null;
  episode?: number;
  /** The silence that keeps it from telling anyone. */
  silence: Silence | null;
  measure: Measure | null;
}

export interface Created extends Rule {
  rule: GroupCoverage['rules'][number];
  /** The rule as the settings have it, with its replay, when the view gives it. */
  item: ClusterRule | null;
  /** Several conditions, or a relative one, and the server does not say where this group stands. */
  unjudged: boolean;
}

/** A rule past its threshold that has not rung yet. */
export interface Over {
  rule: Rule;
  /** How long it stays past before it rings, s. */
  hold: number | null;
  /** When Koncierge started, while it has not watched as long as `hold`. */
  started: number | null;
  /** Of the rule of the rebalances only: what it counts over a sliding hour. */
  loop: Loop | null;
}

export interface Loop {
  count: number;
  threshold: number;
  /** The longest, s; null when not known. */
  longest: number | null;
  /** Past by their number; false: by one that lasted too long. */
  often: boolean;
  /** The rebalances over a sliding hour, every 5 minutes of the window; null where not read, empty where no date is known. */
  hourly: { t: number; count: number | null }[];
  /** Before it, the events were not read; null: the whole window was. */
  since: number | null;
}

export interface Proposed {
  /** The age of the oldest unread message it asks, and how long that must hold, s. */
  seconds: number;
  holdS: number;
  /** When it would have rung. */
  at: number;
  /** `at` is inside the window of the drawing. */
  drawn: boolean;
}

export interface WatchFacts {
  /** The oldest first; those whose start is not known last. */
  ringing: Rule[];
  /** The rule of the rebalances first: it is the one with a curve. */
  over: Over[];
  watching: Rule[];
  covered: Rule[];
  idle: Rule[];
  unmeasured: Rule[];
  off: Rule[];
  created: Created[];
  silences: Silence[];
  /** The group is late now, whether or not the start is known. */
  late?: boolean;
  /** When the lag began, while it lasts. */
  began: number | null;
  /** From `began` to the first alert, s. */
  wait: number | null;
  /** The last time a position moved, when nobody reads. */
  lastRead: number | null;
  proposed: Proposed | null;
}

const HOUR = 3600;
const SLICE_S = 300;
/** A point further than this many slices from the one before leaves a hole. */
const HOLE = 1.6;
const HOLD_S = 600;
/** The series counts by 30 s. */
const PER_MINUTE = 2;
const LOOP = 'group_rebalancing';
/** Those that read the progress of the members: without one they have nothing to measure. */
const NEED_MEMBERS = new Set(['growing_lag', 'group_late', 'group_stuck']);
/** Those that read positions, rebalances or a part of its own for each member: a share group has none, the broker shares out. */
const NOT_SHARED = new Set(['group_stuck', 'group_no_position', LOOP, 'eager_rebalances', 'members_unbalanced', 'group_member_lagging']);
/** Those that read the members themselves: Kafka knows none of a manual group. */
const OF_MEMBERS = new Set(['stopped_with_lag', 'group_emptied', 'members_unbalanced', 'group_member_lagging', LOOP, 'eager_rebalances']);

/** Whether a figure is past the threshold of a rule. */
function crosses(v: number, op: string, threshold: number): boolean {
  if (op === '<') return v < threshold;
  if (op === '<=') return v <= threshold;
  return op === '>=' ? v >= threshold : v > threshold;
}

/** When the age of the oldest unread message last went past `at`, to the minute, interpolated in its column; null: never, or before the window. */
function crossing(model: GroupModel, at: number): number | null {
  const all = model.total.behindCells;
  let end = all.length - 1;
  while (end >= 0 && !((all[end] ?? -1) >= at)) end--;
  if (end < 0) return null;
  let i = end;
  while (i > 0 && (all[i - 1] ?? -1) >= at) i--;
  if (i === 0) return null;
  const a = all[i - 1] ?? 0;
  return Math.round((model.win.from + (i + (at - a) / (all[i]! - a)) * model.win.step) / 60) * 60;
}

/** When a rule of `seconds` held HOLD_S would have rung: still past then. */
function wouldRing(model: GroupModel, seconds: number): number | null {
  const crossed = crossing(model, seconds);
  if (crossed === null) return null;
  const t = crossed + HOLD_S;
  const col = Math.min(model.win.cols - 1, Math.floor((t - model.win.from) / model.win.step));
  return t <= model.now && (model.total.behindCells[col] ?? -1) >= seconds ? t : null;
}

export function watch({ view, model, story, group, events, commits = null, startedAt, holdMs, noEvents = false, eventsSince = null, now }: {
  view: ClusterRulesView;
  model: GroupModel;
  story: DayStory;
  group: GroupDetail;
  events: StoredEvent[];
  /** The points of the series `group_commits` over the period. */
  commits?: CurvePoint[] | null;
  /** When Koncierge started, ms. */
  startedAt?: number;
  /** How long a problem lasts before it is an alert, ms. */
  holdMs?: number;
  /** The events were never read: `events` says nothing. */
  noEvents?: boolean;
  /** s: the events before it were not read. */
  eventsSince?: number | null;
  now: number;
}): WatchFacts {
  const summary = group.summary;
  const members = group.group.members ?? [];
  const type = group.group.type ?? summary.type;
  const lost = group.coord_lost !== undefined || !!summary.coordinator_unreachable;
  /** Of a group whose coordinator is lost, Kafka tells no member: that is not "no member". */
  const count = !members.length && lost ? null : members.length;
  const manual = summary.coordination === 'manual';
  /** Somebody Kafka does not know reads a manual group not judged stopped: its progress is measured all the same. */
  const unnamed = manual && summary.active !== 'inactive';
  const silences = view.coverage?.silences ?? [];
  const advanced = model.rows.reduce<number | null>((a, r) => (r.lastAdvance === null ? a : Math.max(a ?? 0, r.lastAdvance)), null);
  const total = model.total;
  const times = countedTurns(events).map((e) => e.ts_hi / 1000);
  const inWindow = times.filter((t) => t >= model.win.from);
  const threshold = summary.rebalances?.threshold;

  /** The epochs count the rebalances of a group of the consumer protocol: the events do not tell them. */
  const epoch = summary.rebalances?.source === 'epoch';
  const since = eventsSince !== null && eventsSince > model.win.from ? eventsSince : null;

  const silenceOf = (kind: string) => silences.filter((s) => s.scope !== 'kind' || s.object === kind).sort((a, b) => b.until - a.until)[0] ?? null;

  const membersMeasure = (): Measure | null => (count === null ? null : { type: 'members', count, lastAdvance: advanced });
  const rebalances = (): Measure | null => {
    const r = summary.rebalances;
    if (threshold === undefined) return null;
    if (epoch) return { type: 'rebalances', count: r!.restarts, times: [], threshold, hour: true, since: null };
    // None read in a part of the window is not none.
    // What the server counts is the last hour, whatever the dates of the window say: the sentence says so and the dates stay drawn.
    if (noEvents || (since !== null && !inWindow.length) || (!r && !times.length)) return null;
    if (r) return { type: 'rebalances', count: r.restarts, times: inWindow, threshold, hour: true, since };
    return { type: 'rebalances', count: inWindow.length, times: inWindow, threshold, since };
  };
  const margin = (): Measure | null => {
    const left = summary.retention_left;
    const base = { type: 'margin' as const, ms: left?.ms ?? null, retentionMs: left?.retention_ms ?? null, open: !!left?.open, allRead: false, lost: total.lost ?? summary.lost ?? null, lag: total.lag, reason: null };
    // What is deleted already is the measure, whatever else is not known.
    if (base.lost) return base;
    if (!left) return total.lag === 0 ? { ...base, allRead: true } : null;
    if (left.reason === 'compacted' || left.reason === 'no_retention') return { ...base, reason: left.reason };
    return left.ms === undefined && !left.lost ? null : base;
  };
  const committed = (): Measure | null => {
    const whole = total.partitions;
    if (!whole || model.rows.length < whole) return null;
    return { type: 'positions', committed: model.rows.filter((r) => r.commit !== null).length, total: whole };
  };
  const pace = (): Measure | null => {
    const points = commits ?? [];
    const last = points.at(-1);
    const gaps = points.slice(1).map((p, i) => p.t - points[i].t).sort((a, b) => a - b);
    const slice = gaps[gaps.length >> 1] ?? SLICE_S;
    return last && now - last.t <= slice * HOLE + 30 ? { type: 'commits', perMinute: last.v * PER_MINUTE, points } : null;
  };
  const shares = (): Measure | null => {
    if (count === 0) return membersMeasure();
    const b = group.balance;
    if (b?.worst_x === undefined) return null;
    return { type: 'shares', shares: (b.members ?? []).map((m) => m.rate ?? null), fair: b.fair_rate ?? null, worst: b.worst_x };
  };
  const epochs = (): Measure | null => {
    if (type !== 'consumer') return type === 'classic' ? { type: 'none', why: 'classic' } : null;
    const epoch = group.group.assignment_epoch ?? group.group.epoch;
    if (epoch === undefined || !members.length || members.some((m) => m.member_epoch === undefined)) return null;
    return { type: 'epoch', epoch, at: members.map((m) => m.member_epoch === epoch) };
  };
  const coordinator = (): Measure | null => {
    const id = group.group.coordinator ?? summary.coordinator;
    return id === undefined || lost ? null : { type: 'coordinator', id };
  };
  const lagMeasure = (): Measure | null => (total.lag === null ? null : { type: 'lag', lag: total.lag, cells: total.lagCells, produced: total.produced, read: total.read });
  const measures: Record<string, () => Measure | null> = {
    growing_lag: lagMeasure,
    group_late: lagMeasure,
    stopped_with_lag: membersMeasure,
    group_emptied: membersMeasure,
    retention_risk: margin,
    group_stuck: pace,
    group_no_position: committed,
    group_rebalancing: rebalances,
    eager_rebalances: () => (type === 'consumer' ? { type: 'none', why: 'consumer' } : rebalances()),
    group_coordinator_lost: coordinator,
    members_unbalanced: shares,
    group_member_lagging: epochs,
  };

  const shipped: Rule[] = (view.coverage?.shipped ?? []).map((s) => {
    const measure = measures[s.kind]?.() ?? null;
    const rule: Rule = { kind: s.kind, state: 'calm', true: false, since: null, silence: silenceOf(s.kind), measure };
    const unknown: Measure | null = manual && OF_MEMBERS.has(s.kind) ? { type: 'none', why: 'manual' } : null;
    if (!s.active) return { ...rule, state: 'off', true: s.crossed, cut: s.excluded ? 'excluded' : 'environment', measure: unknown ?? measure };
    if (type === 'share' && NOT_SHARED.has(s.kind)) return { ...rule, state: 'idle', measure: { type: 'none', why: 'share' } };
    // Crossed with no alert open: it has not lasted long enough to ring.
    if (s.crossed) return s.episode === undefined ? { ...rule, state: 'past' } : { ...rule, state: 'ringing', since: s.since === undefined ? null : s.since / 1000, episode: s.episode };
    if (unknown) return { ...rule, state: 'idle', measure: unknown };
    // Before the cover: without a member, what it lacks is said rather than the problem that explains it.
    if (NEED_MEMBERS.has(s.kind) && count === 0 && !unnamed) return { ...rule, state: 'idle', measure: membersMeasure() };
    if (s.state === 'covered') return { ...rule, state: 'covered', by: s.covered_by, measure: null };
    // A calm verdict without the measure that shows it is not drawn as a tick.
    if (s.state === 'idle') return { ...rule, state: 'idle' };
    if (s.state === 'unknown' || s.state === 'unmeasured') return { ...rule, state: 'unmeasured', measure: null };
    // Nothing to measure is not watching: counted once, with those.
    if (measure?.type === 'none') return { ...rule, state: 'idle' };
    return measure === null ? { ...rule, state: 'unmeasured' } : rule;
  });

  const created: Created[] = (view.coverage?.rules ?? []).map((r) => {
    const item = (view.items ?? []).find((i): i is ClusterRule => i.kind !== 'event' && i.name === r.name) ?? null;
    const figure = r.metric === 'group.lag_seconds' ? total.behind : r.metric === 'group.lag_messages' ? total.lag : null;
    // One figure judges neither several conditions nor a variation: only what the server read of this group does.
    const whole = !!(item?.and?.length || item?.vs);
    const listed = (l?: RuleObject[]) => !!l?.some((o) => o.name === view.coverage!.group);
    const judged = !whole ? null : listed(item?.state_now?.over) ? 'past' : listed(item?.state_now?.calm) ? 'calm' : null;
    const unjudged = !r.crossed && whole && judged === null;
    return {
      kind: `rule:${r.name}`,
      name: r.name,
      // Past its threshold for less than the time it waits: not calm, not rung yet.
      state: r.crossed ? 'ringing' : whole ? (judged ?? 'unmeasured') : figure === null ? 'unmeasured' : crosses(figure, r.op, r.value) ? 'past' : 'calm',
      true: false,
      since: r.crossed && r.since !== undefined ? r.since / 1000 : null,
      episode: r.crossed ? r.episode : undefined,
      silence: silenceOf(`rule:${r.name}`),
      // The threshold of a relative rule is a percentage: the figure is not set against it.
      measure: item?.vs ? null : { type: 'threshold', metric: r.metric, value: figure, threshold: r.value },
      rule: r,
      item,
      unjudged,
    };
  });

  const ringing = [...shipped, ...created].filter((r) => r.state === 'ringing').sort((a, b) => (a.since ?? Infinity) - (b.since ?? Infinity));
  const loop = shipped.find((r) => r.kind === LOOP);
  if (loop && summary.rebalances?.over && loop.state !== 'off' && loop.state !== 'ringing' && type !== 'share') loop.state = 'past';
  const of = (state: RuleState) => shipped.filter((r) => r.state === state);
  const all: Rule[] = [...shipped, ...created];
  const over = all.filter((r) => r.state === 'past').sort((a, b) => Number(b.kind === LOOP) - Number(a.kind === LOOP)).map(past);
  const turning = over.some((o) => o.loop);
  const began = story.spell && story.spell.until === undefined ? (story.spell.since ?? null) : null;
  const first = ringing[0];

  return {
    ringing,
    over,
    watching: of('calm'),
    covered: of('covered'),
    idle: of('idle'),
    unmeasured: all.filter((r) => r.state === 'unmeasured'),
    off: of('off'),
    created,
    silences,
    late: !!story.spell && story.spell.until === undefined,
    began,
    wait: began !== null && first?.since != null && first.since > began ? first.since - began : null,
    lastRead: count === 0 && !unnamed ? advanced : null,
    proposed: proposed(),
  };

  function past(rule: Rule): Over {
    // A created rule waits its own time.
    const own = rule.name ? (rule as Created).rule.for || undefined : holdMs;
    const hold = own === undefined ? null : own / 1000;
    const started = startedAt === undefined || hold === null || now - startedAt / 1000 >= hold ? null : startedAt / 1000;
    return { rule, hold, started, loop: rule.kind === LOOP ? looping() : null };
  }

  function looping(): Loop | null {
    const r = summary.rebalances;
    if (!r || threshold === undefined) return null;
    const dated = !epoch && !noEvents;
    const n = dated ? Math.max(r.count, times.filter((t) => t > now - HOUR).length) : r.count;
    const hourly = Array.from({ length: dated ? Math.ceil((now - model.win.from) / SLICE_S) : 0 }, (_, i) => {
      const t = Math.min(now, model.win.from + (i + 1) * SLICE_S);
      return { t, count: since !== null && t < since ? null : times.filter((e) => e > t - HOUR && e <= t).length };
    });
    return { count: n, threshold, longest: r.longest_ms ? r.longest_ms / 1000 : null, often: n >= threshold, hourly, since: dated ? since : null };
  }

  /** Only when it would have served: rung, and before what rang. A rule created for the group takes its place. */
  function proposed(): Proposed | null {
    if (created.length || turning) return null;
    let seconds = 900;
    let at: number | null;
    if (count === 0 && !unnamed) {
      // Nothing waiting, or a last reading not known: nothing says it would have rung.
      at = advanced !== null && (total.lag ?? 0) > 0 ? advanced + seconds + HOLD_S : null;
      if (at !== null && at > now) at = null;
    } else {
      at = wouldRing(model, seconds);
      if (at === null) at = wouldRing(model, (seconds = 300));
    }
    if (at === null || (first && (first.since === null || at >= first.since))) return null;
    return { seconds, holdS: HOLD_S, at, drawn: at >= model.win.from };
  }
}

/** The shipped rules that would say a group is late. */
const LAG_RULES = new Set(['growing_lag', 'group_late', 'group_stuck']);

/** Why nothing rings for a late group: its lag rules are within their thresholds, cut here, or there is none. */
export function lateWhy(f: Pick<WatchFacts, 'watching' | 'covered' | 'idle' | 'off' | 'created'>): 'lagBelow' | 'lagOff' | 'lagNoRule' {
  const onLag = (r: { kind: string; measure?: { type: string; metric?: string } | null }) => LAG_RULES.has(r.kind) || r.measure?.metric === 'group.lag_seconds' || r.measure?.metric === 'group.lag_messages';
  if ([...f.watching, ...f.covered, ...f.idle, ...f.created.filter((r) => !f.off.includes(r))].some(onLag)) return 'lagBelow';
  return f.off.some(onLag) ? 'lagOff' : 'lagNoRule';
}
