// The geometry of the drawing of the Lag tab of a consumer group, in px: one line a partition from who produces to who reads, the boxes of
// the members and of the values of the axis, the ribbons, the marks of the beginning and of the rise. Pure: no Svelte, no DOM, no clock.
// No sentence and no colour: states and raw values. Times are in seconds, and a figure that is not measured is null.
import { partitionKey, type Chosen } from '../../../lib/groupChoice.ts';
import type { DayStory } from '../../../lib/groupDay.ts';
import { timeAxis, type TimeAxis } from '../../../lib/groupDraw.ts';
import { chain, type AxisCode, type AxisKey, type ChainLine, type LagChain, type Side } from '../../../lib/groupLagChain.ts';
import type { GroupModel, Row } from '../../../lib/groupModel.ts';

export type { Chosen };

/** `unknown`: its age is not measured, neither late nor up to date. */
export type State = 'late' | 'past' | 'ok' | 'unknown';

/** The two edges of each column: l (broker, or member), p (partition), a (its hours), m (member; only when the readers are on the axis), h (value of the axis). */
export interface Columns { l0: number; l1: number; p0: number; p1: number; a0: number; a1: number; m0: number | null; m1: number | null; h0: number; h1: number }

/** One partition: `c` the middle of its line, `ribbon` its thickness. */
export interface Line {
  row: Row;
  state: State;
  c: number;
  h: number;
  ribbon: number;
  chosen: boolean;
  /** Late only: the baseline of its area, which rises `areaK` px by message. */
  base: number | null;
  /** Late only: the box of its broker or member at the left; `low`: one line of words. */
  box: { y: number; h: number; low: boolean } | null;
  /** Not late: its strip over the hours. */
  strip: { y: number; h: number } | null;
}

/** The one name of the lines of a same state in a value, when they are too thin to carry their own. */
export interface Name {
  c: number;
  h: number;
  /** Room for a second line. */
  two: boolean;
  state: State;
  rows: Row[];
  /** Up to four, to be written one by one; null beyond. */
  partitions: number[] | null;
  /** More than one only when the consumer group reads several topics. */
  topics: string[];
  brokers: number;
  members: number;
}

/** A reader of a value. `member` null: no member reads these. */
export interface MemberBox { y: number; h: number; member: string | null; client: string | null; host: string | null; late: boolean; guilty: boolean; rows: Row[] }

/** `fault`: the large box of the value that carries the lag; `card`: a box of two lines; `line`: of one. */
export interface ValueBox {
  key: AxisKey;
  y: number;
  h: number;
  kind: 'fault' | 'card' | 'line';
  red: boolean;
  late: number;
  rows: Row[];
  /** Those declared by its members, or by its brokers, sorted. */
  racks: string[];
  lag: number | null;
  read: number | null;
  produced: number | null;
}

/** `y0`, `y1`: the top of each end, as `link` takes them. `from`: the broker of a late line, the line itself, or the box of its member. */
export interface Ribbon { from: 'source' | 'line' | 'member'; row: Row; state: State; x0: number; y0: number; x1: number; y1: number; w0: number; w1: number }

/** A trait through the late lines at `x`, from `y0`, full down to `low` then faint down to `y1`; its words at (`tx`, `ty`). */
export interface Mark { kind: 'began' | 'rises'; t: number; x: number; y0: number; low: number; y1: number; tx: number; ty: number; anchor: 'end' | 'start' }

export interface LagFrame {
  axis: AxisCode;
  side: Side;
  /** The height drawn, and the least one: under it the card scrolls. */
  h: number;
  minH: number;
  x: Columns;
  time: TimeAxis;
  /** The y of the hours, under the last line. */
  hoursY: number;
  /** px a message, the same for every late line; 0 when nothing is measured. */
  areaK: number;
  named: boolean;
  lines: Line[];
  names: Name[];
  members: MemberBox[];
  values: ValueBox[];
  /** From the calmest to the gravest, the chosen one last. */
  ribbons: Ribbon[];
  /** Without a member, on the side of the brokers: a plain trait from the empty box to each late line. */
  stubs: { x0: number; x1: number; y: number }[];
  /** The box that says there is no member; null when there is one, or when the readers are on the axis. */
  empty: { x0: number; x1: number; y0: number; y1: number } | null;
  marks: Mark[];
}

const TOP = 38;
/** The words of the marks have a line of their own under the heads, clear of every curve. */
const SAID = 17;
/** The least height: a few lines hold in a low window (1280 × 800); many need more. */
const MIN_H = 420;
const MIN_MANY = 480;
const MANY_LINES = 24;
const REFERENCE = 535;
const LOW = 34;
const DRAWN: Record<State, number> = { ok: 0, unknown: 0, past: 1, late: 2 };
const stateOf = (r: Row): State => (r.past > 0 ? 'past' : r.late ? 'late' : r.behind === null ? 'unknown' : 'ok');
const sum = <T>(l: T[], of: (v: T) => number) => l.reduce((a, v) => a + of(v), 0);
const uniq = <T>(l: T[]) => [...new Set(l)];

/** `ages`: px the widest age asks for after the name of its partition. */
function columns(side: Side, w: number, ages: number): Columns {
  const narrow = w < 1100, wide = Math.max(0, w - 1131), air = 0.07 * wide;
  const by = (normal: number, small: number) => (narrow ? small : normal);
  const list: [string, number | null][] = side === 'client'
    ? [['l', 128], ['', by(34, 26)], ['p', Math.max(136 + 0.02 * wide, 48 + ages)], ['a', null], ['', by(66, 40) + air], ['m', by(150, 144)], ['', by(64, 40) + air], ['h', by(243, 224)]]
    : [['l', 162], ['', by(38, 34)], ['p', Math.max(by(140, 138) + 0.02 * wide, 48 + ages)], ['a', null], ['', by(80, 50) + air], ['h', by(245, 236)]];
  const rest = w - 28 - sum(list, ([, n]) => n ?? 0);
  const x: Record<string, number | null> = { m0: null, m1: null };
  let at = 14;
  for (const [id, n] of list) {
    x[`${id}0`] = at;
    at += n ?? rest;
    x[`${id}1`] = at;
  }
  return x as unknown as Columns;
}

/** In each value the lines of a same member follow each other, the members that are late first: one box each, none over another. */
function gathered(c: LagChain): { value: LagChain['values'][number]; lines: (ChainLine & { c: number })[] }[] {
  return c.values.map((value) => {
    const members = uniq(value.lines.map((l) => l.row.member));
    let y = value.y0;
    const lines = members.flatMap((m) => value.lines.filter((l) => l.row.member === m)).map((l) => {
      const line = { ...l, y, c: y + l.h / 2 };
      y += l.h;
      return line;
    });
    return { value, lines };
  });
}

export function lagFrame({ model, story, axis, w, h, chosen, rises, past, offsetMin, ages = 0 }: {
  model: GroupModel;
  story: DayStory;
  axis: AxisCode;
  w: number;
  h: number;
  chosen: Chosen | null;
  /** When a lag already there began to rise again, s (`risesOf`). */
  rises: number | null;
  /** A past date: the hour of the view ends the axis. */
  past: false | number;
  offsetMin: number | ((t: number) => number);
  ages?: number;
}): LagFrame {
  const minH = model.rows.length > MANY_LINES ? MIN_MANY : MIN_H;
  const height = Math.max(minH, h);
  const { win, now } = model;
  // When it began, or rose again: a moment out of the period has no mark.
  const moments = ([['began', story.spell?.since ?? story.mark], ['rises', rises]] as const)
    .flatMap(([kind, t]) => (t === null || t === undefined || !model.total.late || t < win.from || t > now ? [] : [{ kind, t }]));
  const top = TOP + (moments.length ? SAID : 0);
  const c = chain(model, axis, height, top);
  const x = columns(c.side, w, ages);
  const tall = Math.min(1.5, height / REFERENCE);
  const none = !model.members.length;
  const time = timeAxis({ from: win.from, now, short: model.cut || now - win.from < 20 * 3600, past, x0: x.a0, x1: x.a1, offsetMin });

  const most = Math.max(0, ...model.rows.flatMap((r) => r.lagCells.map((v) => v ?? 0)));
  const areaK = most > 0 ? Math.max(0, c.lateH - 28) / most : 0;

  const groups = gathered(c);
  // A thickness is scaled on the late lines: where those of a reader would not hold in its height, all are thinned by the same factor.
  const fit = Math.min(1, ...groups.flatMap(({ lines: l }) => uniq(l.map((o) => o.row.member)).map((id) => {
    const m = l.filter((o) => o.row.member === id);
    return sum(m, (o) => o.h) / (sum(m, (o) => o.w) || 1);
  })));
  for (const g of groups) for (const l of g.lines) l.w *= fit;
  const picked = (r: Row) => chosen?.kind === 'partition' && chosen.key === partitionKey(r.topic, r.partition);
  const lines: Line[] = [];
  const names: Name[] = [];
  const members: MemberBox[] = [];
  const values: ValueBox[] = [];
  const ribbons: Ribbon[] = [];
  const stubs: LagFrame['stubs'] = [];
  const thick = (v: number) => Math.max(1, v - 0.8);
  let free = top; // under the last name

  for (const { value, lines: own } of groups) {
    for (const l of own) {
      const late = stateOf(l.row) === 'late';
      const boxH = Math.max(0, Math.min(48, l.h - 12));
      const stripH = c.named ? Math.min(10 * tall, l.h) : Math.min(l.h, Math.max(2, l.h * 0.72));
      lines.push({
        row: l.row, state: stateOf(l.row), c: l.c, h: l.h, ribbon: l.w, chosen: picked(l.row),
        base: late ? l.c + Math.max(0, l.h / 2 - 14) : null,
        box: late ? { y: l.c - boxH / 2, h: boxH, low: boxH < LOW } : null,
        strip: late ? null : { y: l.c - stripH / 2, h: stripH },
      });
    }

    // ── one name for each state, when the lines are too thin for their own
    if (!c.named) {
      const runs = (['past', 'ok', 'unknown'] as State[]).map((state) => ({ state, of: own.filter((l) => stateOf(l.row) === state) })).filter((r) => r.of.length).sort((a, b) => a.of[0].c - b.of[0].c);
      for (const { state, of } of runs) {
        const two = sum(of, (l) => l.h) >= LOW * tall;
        const rows = of.map((l) => l.row);
        const topics = uniq(rows.map((r) => r.topic));
        const nh = two ? (topics.length > 1 ? 48 : 34) : 16;
        const top = Math.max(free, sum(of, (l) => l.c) / of.length - nh / 2);
        // No room left: better unnamed than over another.
        if (top + nh > c.bottom + 1e-6) continue;
        free = top + nh;
        names.push({ c: top + nh / 2, h: nh, two, state, rows, partitions: rows.length <= 4 ? rows.map((r) => r.partition) : null, topics, brokers: uniq(rows.map((r) => r.leader)).length, members: uniq(rows.map((r) => r.member)).length });
      }
    }

    // ── who reads them, then the value of the axis
    const middle = (value.y0 + value.y1) / 2;
    let into = middle - sum(own, (l) => l.w) / 2;
    const toValue = (row: Row, from: 'line' | 'member', x0: number, y0: number, wide: number) => {
      ribbons.push({ from, row, state: stateOf(row), x0, y0, x1: x.h0, y1: into, w0: from === 'line' ? wide : thick(wide), w1: thick(wide) });
      into += Math.max(wide, thick(wide));
    };
    if (c.side === 'client' && !none) {
      for (const id of uniq(own.map((l) => l.row.member))) {
        const m = own.filter((l) => l.row.member === id);
        const y0 = m[0].y, span = sum(m, (l) => l.h), late = m.some((l) => l.row.late);
        const bh = late
          ? Math.max(Math.min(20, span - 2), span - 16)
          : Math.max(Math.min(20, span - 1), Math.min(38 * tall, span - 3));
        const mid = y0 + span / 2;
        members.push({ y: mid - bh / 2, h: Math.max(0, bh), member: id, client: m[0].row.client, host: m[0].row.host, late, guilty: late && c.guiltyMember, rows: m.map((l) => l.row) });
        let at = mid - sum(m, (l) => l.w) / 2;
        for (const l of m) {
          ribbons.push({ from: 'line', row: l.row, state: stateOf(l.row), x0: x.a1 + (picked(l.row) ? 8 : 3), y0: l.c - l.w / 2, x1: x.m0!, y1: at, w0: l.w, w1: thick(l.w) });
          toValue(l.row, 'member', x.m1!, at, l.w);
          at += Math.max(l.w, thick(l.w));
        }
      }
    } else if (!(c.side === 'client' && none)) {
      for (const l of own) toValue(l.row, 'line', x.a1 + (picked(l.row) ? 8 : 3), l.c - l.w / 2, l.w);
    }
    for (const l of own.filter((o) => stateOf(o.row) === 'late')) {
      if (none && c.side === 'broker') stubs.push({ x0: x.l1, x1: x.p0 - 8, y: l.c });
      else ribbons.push({ from: 'source', row: l.row, state: 'late', x0: x.l1, y0: l.c - l.w / 2, x1: x.p0 - 8, y1: l.c - l.w / 2, w0: l.w, w1: l.w });
    }

    const span = value.y1 - value.y0, late = value.late > 0;
    const full = Math.max(Math.min(20, span - 1), span - (late ? 8 : 3));
    const kind = late && full > 108 ? 'fault' : full > 38 && (c.side === 'client' || late || !c.named) ? 'card' : 'line';
    const vh = Math.max(0, kind === 'card' && !late ? Math.min(full, 62 * tall) : full);
    const rows = own.map((l) => l.row);
    values.push({
      key: value.key, y: middle - vh / 2, h: vh, kind, red: late && c.guilty, late: value.late, rows,
      racks: uniq(rows.map((r) => (c.side === 'client' ? r.hostRack : r.rack)).filter((r): r is string => !!r)).sort(),
      lag: value.lag, read: value.read, produced: value.produced,
    });
  }
  ribbons.sort((a, b) => Number(picked(a.row)) - Number(picked(b.row)) || DRAWN[a.state] - DRAWN[b.state]);

  const hoursY = c.bottom + 13;
  const low = Math.max(top, ...lines.filter((l) => l.base !== null).map((l) => l.base!));
  const marks = moments.map(({ kind, t }): Mark => {
    const at = time.x(t);
    return { kind, t, x: at, y0: TOP - 7, low, y1: hoursY - 7, tx: kind === 'began' ? at - 7 : at + 7, ty: TOP + 4, anchor: kind === 'began' ? 'end' : 'start' };
  });

  const empty = none && c.side === 'broker' && lines.length ? { x0: x.l0, x1: x.l1, y0: groups[0].value.y0 + 4, y1: c.bottom - 4 } : null;

  return { axis, side: c.side, h: height, minH, x, time, hoursY, areaK, named: c.named, lines, names, members, values, ribbons, stubs, empty, marks };
}
