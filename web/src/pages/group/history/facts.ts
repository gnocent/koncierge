// The facts that the History tab of a consumer group draws and says: the commits, the alerts, what somebody did, and the moment the lag began,
// with what held before and after it. Pure: no Svelte, no DOM, no clock. No sentence is written here: the component gives `say`, the words of a
// mark. It rests on `groupStory`, `around` and `marksOf`, and calculates again nothing they give. Times are in seconds.
import type { StoredEvent } from '../../../lib/api/alerts.ts';
import type { ChronicleItem } from '../../../lib/api/chronicle.ts';
import type { CurvePoint } from '../../../lib/api/flow.ts';
import type { GroupCommits, GroupDetail, LagByRow } from '../../../lib/api/groups.ts';
import { story as dayStory } from '../../../lib/groupDay.ts';
import type { LagSpell } from '../../../lib/groupFacts.ts';
import type { GroupModel } from '../../../lib/groupModel.ts';
import { stopKind, type StopKind } from '../../../lib/groupStops.ts';
import { isRebalancing } from '../../../lib/groupState.ts';
import { around, groupStory, type Around, type GroupStory } from '../../../lib/groupStory.ts';
import { marksOf, startOf, type Mark } from '../../../lib/marks.ts';
import { risesOf } from '../activity/frame.ts';

export interface CommitSlice { from: number; to: number; v: number }
export interface CommitFacts {
  /** Commits a minute. */
  slices: CommitSlice[];
  now: number | null;
  most: number | null;
  /** The last commit known. */
  last: number | null;
  /** All above 0, without a hole. */
  steady: boolean;
  /** The collection has read nothing since. */
  lateSince: number | null;
  /** The key of the reason of a band without a measure. */
  why: string | null;
}
/** `on` null: an alert of the group itself. */
export interface Rung { key: string; name: string; long?: string; type: string; since: number; until: number | null; on: { kind: string; name: string } | null }
export interface Done { at: number; mark: Mark; text: string; by?: string }
export interface Moment {
  at: number;
  kind: 'began' | 'rises' | 'gone';
  /** `gone`: how many left at once. */
  left?: number;
  around: Around | null;
  /** The machine at fault still reads under 85 % of what reaches it. */
  still: boolean;
  /** The last change less than an hour before. */
  change: Done | null;
  /** Rebalances less than 15 min away. */
  near: number;
  /** Commits a minute, before and after. */
  commits: [number | null, number | null];
  /** The two are within 15 %. */
  steady: boolean;
}
/** Under the consumer protocol Kafka tells neither the hour of a change of assignment nor its member: only an epoch that rises. */
export interface Changes {
  count: number;
  /** The last hour, or less when less is known. */
  from: number;
  /** The capture that saw it rise last. */
  last: number | null;
  /** So many that the consumer group is a problem of the cluster. */
  over: boolean;
}
const OFTEN = 0.05;

export interface HistoryFacts {
  story: GroupStory;
  since: number;
  restless: boolean;
  /** Stopped by its rebalances for more than OFTEN of the period. */
  often: boolean;
  /** Whether a rebalance stops all the members: a time stopped is said only for `all`, a full stop denied only for `none`. */
  stop: StopKind;
  rung: Rung[];
  near: Rung[];
  done: Done[];
  commits: CommitFacts;
  moment: Moment | null;
  caught: LagSpell | null;
  assignMs: number | null;
  /** A rebalance under way as this is read, and for how long at least when it is known; null when there is none, and at a past date. */
  going: { s: number | null } | null;
  /** The changes that no event tells; null when there are none, and at a past date. */
  changes: Changes | null;
  /** The chronicle was never read: no alert and no gesture there says nothing. */
  unread?: boolean;
}

/** The series counts by 30 s, and their mean past 72 h. */
const PER_MINUTE = 2;
const SLICE_S = 300;
/** A point further than this many slices from the one before leaves a hole. */
const HOLE = 1.6;
const HOUR = 3600;
const NEAR_S = 900;
const SLOWED = 0.85;
const STEADY = 0.15;
/** After all have left, the first minutes still hold their last commits. */
const GONE_S = 300;

const mean = (l: number[]) => (l.length ? l.reduce((a, v) => a + v, 0) / l.length : null);

function commitsOf(curve: CurvePoint[] | null, commits: GroupCommits | null, now: number, past: boolean): CommitFacts {
  // Of what is read, only the points before the hour drawn, each minute once: a slice past it would end before it starts.
  const points = [...new Map((curve ?? []).filter((p) => p.t < now).map((p) => [p.t, p])).values()].sort((a, b) => a.t - b.t);
  const gaps = points.slice(1).map((p, i) => p.t - points[i].t).sort((a, b) => a - b);
  const slice = gaps[gaps.length >> 1] ?? SLICE_S;
  const near = (a: number, b: number) => b - a < slice * HOLE;
  const slices = points.map((p, i) => {
    const next = points[i + 1]?.t;
    return { from: p.t, to: Math.min(next !== undefined && near(p.t, next) ? next : p.t + slice, now), v: p.v * PER_MINUTE };
  });
  const end = points.at(-1)?.t;
  const lateSince = end !== undefined && now - end > slice * HOLE + 30 ? end : null;
  const moved = points.filter((p) => p.v > 0).at(-1)?.t ?? null;
  return {
    slices,
    now: commits?.rate ?? (lateSince === null ? (slices.at(-1)?.v ?? null) : null),
    most: slices.length ? Math.max(...slices.map((s) => s.v)) : null,
    last: commits?.last_commit ? commits.last_commit / 1000 : moved,
    steady: slices.length > 0 && points.every((p, i) => p.v > 0 && (!i || near(points[i - 1].t, p.t))),
    lateSince,
    why: slices.length ? null : `group.commits.why.${reason(commits, past)}`,
  };
}

/** How long: what Kafka answers counts the stay in progress with the finished ones, so it is known only when none finished within the hour, or when
 * the epoch counts (it tells the stay in progress alone). */
function goingOf(group: GroupDetail, past: boolean): HistoryFacts['going'] {
  if (past || !isRebalancing(group.group.state)) return null;
  const r = group.summary.rebalances;
  const alone = !!r && r.longest_ms > 0 && (r.source === 'epoch' || r.count === 0);
  return { s: alone ? r.longest_ms / 1000 : null };
}

function changesOf(group: GroupDetail, story: GroupStory, now: number, past: boolean): Changes | null {
  const r = group.summary.rebalances;
  if (past || r?.source !== 'epoch' || !r.count) return null;
  const from = Math.max(story.since, now - HOUR);
  // An arrival or a departure that an event tells is drawn as itself.
  if (!r.over && story.moves.some((m) => m.at >= from)) return null;
  return { count: r.count, from, last: r.last === undefined ? null : r.last / 1000, over: !!r.over };
}

function reason(commits: GroupCommits | null, past: boolean): string {
  if (past) return 'past';
  if (commits?.untracked) return 'untracked';
  if (commits?.dropped) return 'dropped';
  if (commits?.capped) return 'capped';
  return commits && commits.stream !== 'live' ? commits.stream : 'noCurve';
}

/** A mark of one of the events of the group, which the chronicle is not asked for. */
const markOf = (e: StoredEvent): Mark => ({
  key: `event:${e.id}:${e.ts_hi}`, kind: 'change', source: 'event', type: e.type, at: e.ts_hi, from: e.ts_lo && e.ts_lo < e.ts_hi ? e.ts_lo : 0, near: false, count: 1,
  ongoing: false, actor: '', gesture: 0, ref: e.id, details: e.details, author: '', object: { kind: 'group', name: e.subject },
});
/** Told by the rebalances, or added from the events of the group. */
const TOLD = new Set(['group_rebalanced', 'group_members_changed']);
const FROM_EVENTS = new Set(['offsets_removed', 'group_clients_changed']);

export function facts({ model, group, events, limit, chronicle, noChronicle = false, curve, commits, at, say = (m) => m.type, long }: {
  model: GroupModel;
  group: GroupDetail;
  events: StoredEvent[];
  limit: number;
  chronicle: ChronicleItem[];
  noChronicle?: boolean;
  curve: CurvePoint[] | null;
  commits: GroupCommits | null;
  at: number | undefined;
  /** The words of a mark: the name of an alert, the sentence of a gesture, the text of a note. */
  say?: (m: Mark) => string;
  /** The full name of an alert whose words are its short one. */
  long?: (m: Mark) => string;
}): HistoryFacts {
  const { now } = model;
  const members = group.group?.members ?? [];
  const story = groupStory({ members, events, limit, since: Math.max(model.since, (commits?.since ?? 0) / 1000), now });
  const { since } = story;

  const marks = marksOf({ items: chronicle }, 'near');
  const rungs: Rung[] = marks.filter((m) => m.kind === 'alert').map((m) => ({
    key: m.key,
    name: say(m).replace(/^rule_crossed:/, ''),
    ...(long && long(m) !== say(m) ? { long: long(m) } : {}),
    type: m.type,
    since: (m.from || m.at) / 1000,
    until: m.ongoing ? null : m.at / 1000,
    on: m.near ? { kind: m.object.kind, name: m.object.name } : null,
  })).sort((a, b) => a.since - b.since);

  const others = marks.filter((m) => m.kind !== 'alert' && !(m.source === 'event' && (TOLD.has(m.type) || FROM_EVENTS.has(m.type))));
  const told = (m: Mark): Done => ({ at: startOf(m) / 1000, mark: m, text: say(m), ...(m.actor || m.author ? { by: m.actor || m.author } : {}) });
  // An event of the period is a dated fact even when it precedes the first column read (like the rebalances): the journal lists it, the drawing,
  // which begins at `since`, does not.
  const done: Done[] = [...others.map(told).filter((d) => d.at >= since), ...events.filter((e) => FROM_EVENTS.has(e.type) && !e.details.baseline).map(markOf).map(told)]
    .sort((a, b) => a.at - b.at);

  const series = commitsOf(curve, commits, now, at !== undefined);

  const commitsIn = (from: number, to: number) => mean(series.slices.filter((s) => s.from >= from && s.from < to).map((s) => s.v));
  const momentAt = (kind: Moment['kind'], t: number, around: Around | null, still: boolean): Moment => {
    const lag = kind === 'gone' ? GONE_S : 0;
    const before = commitsIn(t - HOUR, t);
    const after = commitsIn(t + lag, t + lag + HOUR);
    return {
      at: t,
      kind,
      around,
      still,
      // A change of state follows from what disturbs the group: it is not what did.
      change: done.filter((d) => d.mark.type !== 'group_state_changed' && d.at <= t && t - d.at < HOUR).at(-1) ?? null,
      near: story.moves.filter((m) => Math.abs(m.at - t) < NEAR_S).length,
      commits: [before, after],
      steady: kind !== 'gone' && before !== null && after !== null && Math.abs(after - before) < before * STEADY,
    };
  };
  const gridOf = (rows: Partial<LagByRow>[]) => ({ from: model.win.from, step: model.win.step, rows: rows as LagByRow[], rest: undefined });

  const stop = stopKind(group.summary);
  return {
    story,
    since,
    restless: model.restless,
    stop,
    often: stop === 'all' && story.stoppedMs / 1000 > (model.now - since) * OFTEN,
    rung: rungs.filter((r) => !r.on),
    near: rungs.filter((r) => r.on),
    done,
    commits: series,
    moment: moment(),
    caught: members.length && !model.total.late && model.spell?.until !== undefined ? model.spell : null,
    assignMs: group.roles?.leader?.assign_ms ?? null,
    going: goingOf(group, at !== undefined),
    changes: changesOf(group, story, now, at !== undefined),
    unread: noChronicle,
  };

  function moment(): Moment | null {
    if (!members.length) {
      const last = story.moves.filter((m) => m.left.length).at(-1);
      if (!last) return null;
      // Nobody is left to tell apart: the group alone, from its sums.
      const whole = around(gridOf([{ key: 'group', host: '', read: model.total.readCells, produced: model.total.producedCells }]), last.at);
      return { ...momentAt('gone', last.at, { ...whole, machines: [], members: [], slowed: { who: 'nobody' } }, false), left: last.left.length };
    }
    const catchup = group.summary.catchup;
    const rising = catchup?.trend === 'rising' && catchup.since !== undefined ? catchup.since / 1000 : null;
    const rises = risesOf(model, dayStory(model, events), rising);
    const began = model.spell && model.spell.until === undefined ? model.spell.since : undefined;
    const t = rises ?? began;
    if (t === undefined) return null;
    const a = around(gridOf(model.members.map((m) => ({ key: m.id, client_id: m.client, host: m.host, read: m.readCells, produced: m.producedCells }))), t);
    const { who, host } = a.slowed;
    const culprit = who === 'group' ? model.total : model.machines.find((m) => m.host === host);
    const still = !!culprit && culprit.read !== null && culprit.produced !== null && culprit.read < culprit.produced * SLOWED;
    return momentAt(rises !== null ? 'rises' : 'began', t, a, still);
  }
}
