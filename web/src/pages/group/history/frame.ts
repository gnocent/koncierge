// The frame of the drawing of the History tab of a consumer group: its columns, its one scale of time, the height and the place of its five
// bands, and all that the rebalances and the members draw. Pure: no Svelte, no DOM, no clock. Times are in seconds, lengths in px.
// The bands, from the top: the rebalances, the members, the alerts and gestures, the commits, the lag.
import type { StoredEvent } from '../../../lib/api/alerts.ts';
import { agePaint, strips, timeAxis, type TimeAxis } from '../../../lib/groupDraw.ts';
import type { GroupModel, Member } from '../../../lib/groupModel.ts';
import type { MemberBand, Move } from '../../../lib/groupStory.ts';
import { crowdHeights, crowdLanes, crowdLayout, keyOfMember, MANY, type CrowdLayout } from './crowd.ts';
import type { Done, HistoryFacts, Rung } from './facts.ts';
import { movesOf } from './pick.ts';

export interface Band { y: number; h: number }
/** What the filter of the card shows; all of it unless said. The members and the lag are always there. */
export type Shown = Partial<Record<'move' | 'alerts' | 'done' | 'commit', boolean>>;

export interface Span { x: number; w: number }
export interface Paint extends Span { paint: string }
/** A rebalance: up who comes, down who leaves, as wide as it lasted. `id`: of its event, when it is given. */
export interface Mark extends Span { y: number; h: number; id: string; move: Move; out: boolean; exact: boolean; members: number | null; generation: number | null; previous: number | null }
/** A group of marks less than 15 min apart: its hour, and the time to the next one. */
export interface Burst { x: number; at: number; next: { gap: number; x0: number; x1: number } | null }
export interface Lane {
  id: string;
  member: Member;
  /** Its centre and its thickness. */
  y: number;
  t: number;
  departures: number;
  /** It is what slowed when the lag began. */
  culprit: boolean;
  /** Where it was there, and where it was not. */
  present: [number, number][];
  gaps: [number, number][];
  /** The colour of the worst age of its partitions, run by run: of those it holds now, over the whole period. */
  colours: Paint[];
  /** What the colours show through: where it reads, or, late, as thick as the share it reads. `r`: rounded ends. */
  clip: (Span & { h: number; r: number })[];
  /** Stopped with the whole group. */
  stopped: Span[];
  /** Its partitions, in order. */
  held: number[];
}
/** Nobody is left: a ribbon for each who left, until that minute. */
export interface Gone { x: number; at: number; colours: Paint[]; ribbons: { name: string; y: number; h: number }[] }

/** `episodes`: the line stands for one rule that rang several times; `rung` sums them up. `more`: the lines that are not drawn. */
export type RungLine = { kind: 'own' | 'near'; rung: Rung; episodes?: Rung[] } | { kind: 'done'; done: Done } | { kind: 'more'; n: number };

/** Past this many lines, one line a rule; past this many rules, the last line counts the others. */
const ROWS_MOST = 6;
export const MORE_LINES = 'more';
export const ruleKey = (kind: 'own' | 'near', r: Rung) => `rules:${kind}:${r.type}`;

/** The gravest first: what still rings, a consumer group stopped, then what rang last. */
const gravity = (r: Rung) => (r.until === null ? 2 : 0) + (r.type === 'stopped_with_lag' ? 1 : 0);
const byRule = (kind: 'own' | 'near', rungs: Rung[]): RungLine[] => {
  const rules = new Map<string, Rung[]>();
  for (const v of rungs) rules.set(v.type, [...(rules.get(v.type) ?? []), v]);
  return [...rules.values()]
    .map((l) => {
      const until = l.some((v) => v.until === null) ? null : Math.max(...l.map((v) => v.until!));
      const rung: Rung = l.length === 1 ? l[0] : { ...l[0], key: ruleKey(kind, l[0]), since: Math.min(...l.map((v) => v.since)), until };
      return { kind, rung, ...(l.length > 1 ? { episodes: l } : {}) };
    })
    .sort((p, q) => gravity(q.rung) - gravity(p.rung) || (q.rung.until ?? Infinity) - (p.rung.until ?? Infinity) || q.rung.since - p.rung.since);
};

function linesOf(own: Rung[], done: Done[], near: Rung[]): RungLine[] {
  const gestures = done.map((v): RungLine => ({ kind: 'done', done: v }));
  if (own.length + done.length + near.length <= ROWS_MOST) {
    return [...own.map((rung): RungLine => ({ kind: 'own', rung })), ...gestures, ...near.map((rung): RungLine => ({ kind: 'near', rung }))];
  }
  const all = [...byRule('own', own), ...gestures, ...byRule('near', near)];
  return all.length <= ROWS_MOST ? all : [...all.slice(0, ROWS_MOST - 1), { kind: 'more', n: all.length - ROWS_MOST + 1 }];
}

export interface HistoryFrame {
  share: boolean;
  model: GroupModel;
  whole: GroupModel;
  /** `model` is a part of `whole`. */
  filtered: boolean;
  facts: HistoryFacts;
  w: number;
  h: number;
  /** The height under which the card scrolls. */
  minH: number;
  none: boolean;
  late: boolean;
  /** The ribbons are as thick as the share they read: late, and not because it keeps stopping. */
  shares: boolean;
  /** `t`: the titles; `n`: the names of the members; `a` to `b`: the time; `v` to `e`: the values at the right. */
  cols: { t: number; n: number; a: number; b: number; v: number; e: number };
  axis: TimeAxis;
  x(t: number): number;
  /** As `x`, with the stops widened to 3 px at least. */
  warp(t: number): number;
  /** The start of what is known, as it is said: that of the first hour collected, unless a column or more comes after it. */
  since: number;
  /** Before this, nothing is known of the events: the right edge of the hatching; null when all of the period is known. */
  unknown: number | null;
  bands: Record<'move' | 'who' | 'alert' | 'commit' | 'lag', Band | null>;
  /** The share of the time columns that are read, for a bubble. */
  read: { x0: number; x1: number; n: number };
  stops: { from: number; to: number; u: number; v: number }[];
  /** The ribbon of the group at work, between the rebalances. */
  rest: Span[];
  moves: Mark[];
  /** When the changes that are only counted happened: somewhere in there. */
  changes: Span | null;
  bursts: Burst[];
  /** Those who have a ribbon of their own: all of them, or past ten those of `crowd` that are one member. */
  lanes: Lane[];
  /** Past ten members, when the drawing folds them. */
  crowd: CrowdLayout | null;
  gone: Gone | null;
  /** What the band of the alerts and gestures says, a line each: its own alerts, then the gestures, then those of the neighbours. */
  told: RungLine[];
  /** Their centres: `rows[i]` is that of `told[i]`. */
  rows: number[];
  /** The column `j` starts at this time: at the minute the lag began, in the column where it did. */
  edge(j: number): number;
}

const TOP = 40;
const FOOT = 28;
const GAP = 25;
export const FOLD = 96;
/** The height of the drawing at the screen of reference, and the least it keeps. */
const REFERENCE = 568;
const LEAST = 420;
/** Folded, a row keeps the height of its name. */
const SMALL = 0.9;
/** The half height of the ribbon of the group at work. */
export const REST = 6;
const BURST_S = 900;
const BURSTS_MOST = 24;

const r = (n: number) => Math.round(n * 10) / 10;

export function historyFrame({ model, facts, w, h: given, events = [], shown = {}, offsetMin = 0, past = false, whole = model, share }: {
  model: GroupModel;
  facts: HistoryFacts;
  w: number;
  h: number;
  /** Those of the group: the identifier, the generation and the members of each rebalance. */
  events?: StoredEvent[];
  shown?: Shown;
  offsetMin?: number | ((t: number) => number);
  /** The drawing stops at a date gone by: its hour is written in place of « now ». */
  past?: false | number;
  /** The whole consumer group, when `model` is the part a filter keeps: the rebalances are those of all. */
  whole?: GroupModel;
  /** A share group: the partitions assigned to each member, several reading the same one. It does not rebalance, and its ages are estimates. */
  share?: ReadonlyMap<string, number[]>;
}): HistoryFrame {
  const { win, now } = model;
  const { story, moment } = facts;
  const none = !whole.members.length;
  const late = model.total.late > 0;
  const shares = late && !facts.often && !share;
  const cols = { t: 14, n: 158, a: 262 + (model.cut ? FOLD : 0), b: w - 205, v: w - 189, e: w - 14 };
  const { a, b } = cols;
  const time = timeAxis({ from: win.from, now, short: model.cut || now - win.from < 20 * 3600, x0: a, x1: b, offsetMin, past });
  const x = (t: number) => time.x(Math.min(now, Math.max(win.from, t)));
  const axis: TimeAxis = { ...time, x, hours: time.hours.filter((m) => m.x > a + 20 && m.x < b - 56) };

  // ── the heights: what moves takes the room, what is calm stays thin
  const last = none ? story.moves.filter((m) => m.left.length).at(-1) : undefined;
  const left = last?.left ?? [];
  const n = model.members.length;
  const keyOf = keyOfMember;
  const folded = n > MANY ? crowdLanes(model.machines, new Set(story.moves.flatMap((m) => [...m.joined, ...m.left]))) : null;
  const sizes = folded ? crowdHeights(folded, late) : null;
  const on = { move: shown.move !== false, who: true, alert: shown.alerts !== false || shown.done !== false, commit: shown.commit !== false, lag: true };
  const told = linesOf(shown.alerts === false ? [] : facts.rung, shown.done === false ? [] : facts.done.filter((d) => d.at >= facts.since), shown.alerts === false ? [] : facts.near);
  const lines = told.length;
  const gaps = (Object.values(on).filter(Boolean).length - 1) * GAP;
  const size = (k: number) => {
    const alert = on.alert ? Math.max(1, lines) * (lines > 2 ? 25 : none ? 34 : 30) * k : 0;
    const move = !on.move ? 0 : (none ? (left.length ? 64 : 44) : story.moves.length || facts.changes ? 92 : 30) * k;
    const who = sizes ? sizes.who * k : none ? Math.min(92, Math.max(44, 14 * left.length)) * k : Math.min(late ? 32 : 36, late ? Math.max(18, 184 / n) : 132 / n) * n * k;
    // Up to date, the commits and the lag are thin and the rebalances take the room; else the lag takes what is left.
    const commit = !on.commit ? 0 : (none ? (left.length ? 66 : 44) : 66) * k;
    const needed = TOP + FOOT + gaps + alert + who + (sizes ? move + (late ? (on.commit ? 84 : 40) : commit + 40 * k) : none || late ? move + (none ? commit + 60 : on.commit ? 84 : 40) : (on.move ? 30 * k : 0) + commit + 40 * k);
    return { alert, move, who, commit, needed };
  };
  // Never under what its bands ask: the card scrolls.
  const least = sizes ? SMALL : LEAST / REFERENCE;
  const minH = Math.max(LEAST, size(least).needed);
  const h = Math.max(given, minH);
  const wished = Math.min(1.5, h / REFERENCE);
  const k = sizes ? Math.max(SMALL, wished) : size(wished).needed <= h ? wished : least;
  const s = size(k);
  const free = h - FOOT - TOP - gaps;
  const height = { move: s.move, who: s.who, alert: s.alert, commit: s.commit, lag: 0 };
  if (none) height.lag = free - s.move - s.who - s.alert - s.commit;
  else if (late) {
    const room = free - s.move - s.who - s.alert;
    height.commit = on.commit ? room * 0.44 : 0;
    height.lag = room - height.commit;
  } else if (sizes) {
    height.commit = on.commit ? 66 * k : 0;
    height.lag = free - s.move - s.who - s.alert - height.commit;
  } else {
    height.lag = 40 * k;
    const commit = on.commit ? 66 * k : 0;
    if (on.move) height.move = Math.min(story.moves.length || facts.changes ? 200 : 110, free - s.alert - commit - height.lag - s.who);
    const room = free - height.move - s.who - s.alert - height.lag;
    if (on.commit) height.commit = room;
    else height.lag += room;
  }
  let y = TOP;
  const bands = { move: null, who: null, alert: null, commit: null, lag: null } as HistoryFrame['bands'];
  for (const id of ['move', 'who', 'alert', 'commit', 'lag'] as const) {
    if (!on[id]) continue;
    bands[id] = { y, h: height[id] };
    y += height[id] + GAP;
  }

  // ── the stops, three pixels at least, shared between what they hold
  const stops = story.stops.map(([from, to]) => {
    const u = x(from), v = x(to), more = Math.max(0, 3 - (v - u)) / 2;
    const end = Math.min(b, v + more);
    return { from, to, u: r(Math.min(u - more, end - 3)), v: r(end) };
  });
  const warp = (t: number) => {
    const g = stops.find((v) => t >= v.from && t <= v.to);
    return g ? r(g.u + ((t - g.from) / (g.to - g.from || 1)) * (g.v - g.u)) : x(t);
  };

  // ── the rebalances
  const number = (v: unknown) => (typeof v === 'number' ? v : null);
  const centre = bands.move ? bands.move.y + bands.move.h / 2 : 0;
  const tall = bands.move ? Math.max(4, bands.move.h / 2 - REST - 4) : 0;
  const perSecond = (b - a) / (now - win.from || 1);
  const moves: Mark[] = !bands.move ? [] : movesOf(story, events).map(({ id, move, event: e }) => {
    const out = move.left.length > 0;
    const lasted = ((move.durationMs ?? 0) / 1000) * perSecond;
    const wide = Math.max(4, lasted);
    const at = lasted < 4 && !out ? x(move.at - (move.durationMs ?? 0) / 1000) : x(move.at) - wide;
    return {
      x: r(Math.min(b - wide, Math.max(a, at))), w: r(wide), y: out ? centre : centre - REST - tall, h: tall + REST,
      id, move, out, exact: move.exact,
      members: number(e?.details.members) ?? number(e?.details.to), generation: number(e?.details.generation), previous: number(e?.details.previous_generation),
    };
  });
  const counted = facts.changes ? x(facts.changes.from) : b;
  const changes = bands.move && facts.changes ? { x: r(Math.min(counted, b - 8)), w: r(Math.max(8, b - counted)) } : null;
  const rest: Span[] = [];
  if (!none || left.length) {
    let t = facts.since;
    for (const m of [...story.moves.filter((m) => m.exact), ...(none ? [] : [{ from: now, at: now }])]) {
      if (m.from > t) rest.push({ x: x(t), w: r(Math.max(0.8, x(m.from) - x(t))) });
      t = Math.max(t, m.at);
    }
  }
  const groups: Move[][] = [];
  if (bands.move && !none && story.moves.length <= BURSTS_MOST) {
    for (const m of story.moves) {
      const g = groups.at(-1);
      if (g && m.at - g[g.length - 1].at < BURST_S) g.push(m);
      else groups.push([m]);
    }
  }
  const bursts: Burst[] = groups.map((g, i) => {
    const px = x(g[0].at) + 15, next = groups[i + 1];
    return { x: r(Math.min(px, b - 40)), at: g[0].at, next: next ? { gap: next[0].at - g[0].at, x0: r(px + 44), x1: r(x(next[0].at) - 12) } : null };
  });

  // A colour that changes in the column where the lag began changes at that minute.
  const began = model.spell?.since;
  const edge = (j: number) => {
    const t = win.from + j * win.step;
    return began !== undefined && t < began && began - t < win.step ? began : t;
  };
  const read = { x0: a, x1: x(win.from + win.cols * win.step), n: win.cols };

  /** The runs of one value over the columns, from `since` on. */
  const runs = <T>(value: (j: number) => T, since: number) => {
    const out: (Span & { value: T })[] = [];
    for (let j = 0, e = 0; j < win.cols; j = e) {
      const v = value(j);
      for (e = j + 1; e < win.cols && value(e) === v; e++);
      const from = Math.max(since, edge(j)), to = e === win.cols ? now : edge(e);
      if (to > from) out.push({ x: x(from), w: r(x(to) - x(from)), value: v });
    }
    return out;
  };

  // ── the members, in the order of their machines
  const bandOf = (m: Member): MemberBand | undefined => story.bands.find((v) => v.key === keyOf(m) && v.hosts.includes(m.host));
  const slowed = moment?.around?.slowed;
  const ratio = (m: { read: [number | null, number | null] }) => (m.read[0] && m.read[1] !== null ? m.read[1] / m.read[0] : 1);
  const onHost = (moment?.around?.members ?? []).filter((m) => m.host === slowed?.host);
  const broke = onHost.filter((m) => ratio(m) < 0.85);
  const culprits = new Set(
    slowed?.who === 'member' ? onHost.filter((m) => m.name === slowed.member).map((m) => m.id) : slowed?.who === 'machine' ? (broke.length ? broke : onHost).map((m) => m.id) : [],
  );
  const all = model.machines.flatMap((m) => m.members);
  // Folded, only those who have a ribbon of their own are lanes, at the place of their row.
  const members = folded ? folded.named.flatMap((v) => (v.of.length === 1 ? v.of : [])) : all;
  const row = !bands.who || !all.length ? 0 : sizes ? sizes.row * k : bands.who.h / all.length;
  const centreOf = (member: Member, i: number) => (bands.who?.y ?? 0) + row * ((folded ? folded.named.findIndex((v) => v.of[0] === member) : i) + 0.5);
  const thick = Math.max(6, Math.min(18 * k, row - 7 * k));
  const lanes: Lane[] = members.map((member, i) => {
    const band = bandOf(member);
    const present: [number, number][] = (band ? band.spans : [[facts.since, now] as [number, number]]).map(([p, q]): [number, number] => [warp(p), warp(q)]).filter(([u, v]) => v > u);
    const holes: [number, number][] = [];
    let at = x(facts.since);
    for (const [u, v] of [...present, [b, b]]) {
      if (u - at > 0.5) holes.push([at, u]);
      at = v;
    }
    const colours: Paint[] = runs((j) => agePaint((share ? model.total.behindCells : member.behindCells)[j]), win.from).map(({ value, ...p }) => ({ ...p, paint: value }));
    const stopped = present.flatMap(([u, v]) => stops.filter((g) => g.u < v && g.v > u).map((g) => ({ x: Math.max(u, g.u), w: r(Math.min(v, g.v) - Math.max(u, g.u)) })));
    const lane = { id: member.id, member, y: r(centreOf(member, i)), t: r(thick), departures: band?.departures ?? 0, culprit: culprits.has(member.id), present, gaps: holes, colours, stopped, held: [...(share ? (share.get(member.id) ?? []) : member.rows.map((v) => v.partition))].sort((p, q) => p - q) };
    return { ...lane, clip: shares ? byShare(member, lane.t) : reading(present, lane.t) };
  });

  /** Where it reads: there, and not stopped. */
  function reading(present: [number, number][], t: number): Lane['clip'] {
    return present.flatMap(([from, to]) => {
      const out: Lane['clip'] = [];
      let at = from;
      for (const g of [...stops, { u: to, v: to }]) {
        if (g.v <= at || g.u > to) continue;
        if (g.u - at >= 0.05) out.push({ x: at, w: r(g.u - at), h: t, r: g.u - at > 14 ? 4 : 0 });
        at = Math.max(at, g.v);
      }
      return out;
    });
  }
  /** Late: as thick as the share it reads of what comes to it, in quarters of a pixel. */
  function byShare(m: Member, t: number): Lane['clip'] {
    const of = (j: number) => {
      const got = m.readCells[j], due = m.producedCells[j];
      // Unmeasured: whole, there is nothing to tell.
      if (got === null || got === undefined || !due) return t;
      const v = got / due;
      return v > 0.97 ? t : Math.max(2, Math.round(t * v * 4) / 4);
    };
    // In the column where the lag began, the share of the one before holds until that minute.
    const high = (j: number) => of(j > 0 && edge(j) !== win.from + j * win.step ? j - 1 : j);
    return runs(high, win.from).map(({ value, ...p }) => ({ ...p, w: r(p.w + 0.4), h: value, r: value === t ? 4 : 0 }));
  }

  const crowd = !folded || !bands.who ? null : crowdLayout({
    lanes: folded, y0: bands.who.y, heights: sizes!, k, culprits,
    colours: (m) => runs((j) => agePaint(m.behindCells[j]), win.from).map(({ value, ...p }) => ({ ...p, paint: value })),
  });

  // ── nobody left
  let gone: Gone | null = null;
  if (none && bands.who) {
    const at = last?.at;
    const each = bands.who.h / (left.length || 1);
    gone = {
      x: at === undefined ? a : x(at), at: at ?? facts.since,
      colours: at === undefined ? [] : runs((j) => agePaint(model.total.behindCells[j]), facts.since).filter((p) => p.x < x(at)).map(({ value, ...p }) => ({ x: p.x, w: r(Math.min(p.w, x(at) - p.x)), paint: value })),
      ribbons: left.map((name, i) => ({ name, y: r(bands.who!.y + i * each), h: r(Math.max(0.7, each * 0.78)) })),
    };
  }

  const rows = bands.alert ? Array.from({ length: lines }, (_, i) => r(bands.alert!.y + (bands.alert!.h / lines) * (i + 0.5))) : [];
  const since = facts.since - model.since < win.step ? model.since : facts.since;
  const unknown = since - win.from > 60 ? x(since) : null;

  return { model, whole, share: !!share, filtered: whole !== model, facts, w, h, minH, none, late, shares, cols, axis, x, warp, unknown, bands, read, stops, rest, moves, changes, bursts, lanes, crowd, gone, told, rows, edge, since };
}
