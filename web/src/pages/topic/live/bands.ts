// The bands of the Activity tab of a topic: the flow and its usual, its partitions in one bundle, what each consumer group reads of what
// is written for it, the age of its lag. Pure: the words are given. An unknown column draws nothing.
import type { FriezeBand, FriezeLane, FriezeMark } from '../../../components/group/draw/frieze.types.ts';
import { bytes, duration, pct } from '../../../lib/format.ts';
import { holeSpans } from '../../../lib/frieze.ts';
import { agePaint, TINTS } from '../../../lib/groupDraw.ts';
import type { LineSeries } from '../../../lib/friezeLayout.ts';
import { DASH, kilo, list, part, per } from '../../../lib/groupSay.ts';
import type { t, tn } from '../../../lib/i18n';
import { fewest, type ReadLine } from '../../../lib/readout.ts';
import type { Line, Reader, partitions, readers } from './facts.ts';

type Cells = (number | null)[];
export type Pace = 'slower' | 'same' | 'faster';
export interface Words { t: typeof t; tn: typeof tn }
/** `behind`: the age of the lag of a consumer group by column, in seconds. */
export type TopicLine = LineSeries & { stoppedAt?: number; late?: boolean; behind?: Cells };

/** `list` added column by column; unknown where no series knows. */
const added = (lists: (Cells | undefined)[], n: number): Cells =>
  Array.from({ length: n }, (_, i) => {
    const known = lists.map((l) => l?.[i]).filter((v): v is number => typeof v === 'number');
    return known.length ? known.reduce((a, b) => a + b, 0) : null;
  });
const last = (l: Cells, at: number | null) => (at !== null ? (l[at] ?? null) : ([...l.slice(-3)].reverse().find((v) => v !== null && v !== undefined) ?? null));
/** A line of the bubble of a curve: null where nothing was measured. */
const readLine = (key: string, colour: string, name: string, v: number | null | undefined, say: (v: number) => string, also?: (v: number) => string | undefined): ReadLine => ({ key, colour, name, value: v === null || v === undefined ? null : say(v), ...(v && also?.(v) ? { also: also(v) } : {}) });
const top = (l: Cells) => l.reduce<number | null>((a, v) => (v === null || v === undefined ? a : Math.max(a ?? 0, v)), null);

/** The hourly usual (points in seconds, msg/s) on the columns of the drawing. */
export function usualCells(points: { t: number; v: number | null }[] | null, from: number, step: number, n: number): Cells | undefined {
  if (!points?.length) return undefined;
  const cells = Array.from({ length: n }, (_, i) => {
    const s = from + (i + 0.5) * step;
    return points.find((p) => s >= p.t && s < p.t + 3600)?.v ?? null;
  });
  return cells.some((v) => v !== null) ? cells : undefined;
}

export interface Input {
  n: number;
  /** Seconds. */
  from: number;
  step: number;
  /** Msg/s by column. */
  made: Cells;
  /** The read series by consumer group, msg/s; absent for one that has none. */
  read: Record<string, Cells | undefined>;
  behind: Record<string, Cells | undefined>;
  usualMade?: Cells;
  usualRead?: Cells;
  /** The period compared, column by column: what was produced, msg/s, and the age of each lag, seconds. */
  past?: { made?: Cells; behind: Record<string, Cells | undefined> };
  /** The name of the period compared. */
  pastName?: string;
  /** Bytes of a message; undefined: the flow is said in messages. */
  size?: number;
  parts: ReturnType<typeof partitions>;
  readers: ReturnType<typeof readers>;
  /** When each consumer group last advanced, ms. */
  advanced: Record<string, number | undefined>;
  at: number | null;
  /** The view is at a past date: its last column is not now. */
  dated?: boolean;
  /** Msg/s produced now, as the readings of the consumer groups are taken against it. */
  produced?: number;
  /** What « What to do? » says of the pace of a consumer group, else its catch-up. */
  paces?: Record<string, Pace | undefined>;
  words: Words;
}

export interface Drawing {
  bands: FriezeBand[];
  /** By lane id; the flow by `flow`. */
  lines: Record<string, TopicLine>;
  /** The greatest age shown, seconds: the lines of the lag share it. */
  oldest: number;
}

export function drawing({ n, from, step, made, read, behind, usualMade, usualRead, past, pastName = '', size, parts, readers: groups, advanced, at, dated, produced, paces = {}, words: { t, tn } }: Input): Drawing {
  const lines: Record<string, TopicLine> = {};
  const bands: FriezeBand[] = [];
  const all = groups?.all ?? [];
  const times = (l: Cells | undefined) => (l && size ? l.map((v) => (v === null ? null : v * size)) : l);
  const msg = (v: number | null) => (v === null ? DASH : per(v));
  const rateSaid = (v: number) => t('tlive.top.msg', { rate: per(v) });

  // ── the flow
  const readMsgs = all.length ? added(all.map((r) => read[r.group]), n) : undefined;
  const partial = !!groups?.read.atLeast || all.some((r) => !read[r.group]);
  lines.flow = { up: times(made), low: times(readMsgs), usualUp: times(usualMade), usualLow: readMsgs ? times(usualRead) : undefined, past: times(past?.made) };
  // A column where one of the series is missing adds up to less than is read.
  const column = at ?? [n - 1, n - 2, n - 3].find((i) => readMsgs?.[i] != null) ?? n - 1;
  const fromTotal = at === null && typeof groups?.read.total === 'number';
  const short = !fromTotal && all.some((r) => read[r.group] && (read[r.group]![column] ?? null) === null);
  const readSaid = (v: number | null, unit: (v: number) => string) => {
    if (groups === null) return DASH;
    if (!all.length) return t('tlive.flow.nothing');
    if (v === null) return DASH;
    return partial || short ? t('tlive.flow.atLeast', { v: unit(v) }) : unit(v);
  };
  // The values of the moment are those of the readings; under the cursor, those of the column.
  const made1 = at === null && produced !== undefined ? produced : last(made, at);
  const read1 = at === null && typeof groups?.read.total === 'number' ? groups.read.total : readMsgs ? last(readMsgs, at) : null;
  const usual1 = usualMade ? last(usualMade, at) : null;
  const usualRead1 = usualRead ? last(usualRead, at) : null;
  const usualCell = (v: number | null, unit: (v: number) => string) => (lines.flow.usualLow ? (v === null ? DASH : unit(v)) : '');
  // Bytes are messages times their mean size of now: estimated.
  const about = (v: number) => `≈ ${bytes(v)}`;
  const volume = (v: number) => about(v * size!);
  /** A rate of messages in bytes: the second column of a bubble, once the size of a message is known. */
  const weight = (v: number) => (size ? `${volume(v)}/s` : undefined);
  // The curves of the flow are already in the unit of the screen: their bubble says both.
  const flowSaid = (v: number) => rateSaid(size ? v / size : v);
  const flowWeight = (v: number) => (size ? `${about(v)}/s` : undefined);
  const drawnFlow = lines.flow;
  bands.push({
    id: 'flow',
    anchor: 'debit',
    read: (col) => {
      const q = drawnFlow;
      const floor = !!q.low && all.some((r) => (read[r.group]?.[col] ?? null) === null);
      return [
        ...(q.up ? [readLine('made', TINTS.produced, t('tlive.sign.made'), q.up[col], flowSaid, flowWeight)] : []),
        ...(q.low ? [readLine('read', TINTS.read, t('tlive.sign.read'), q.low[col], (v) => (floor ? t('tlive.flow.atLeast', { v: flowSaid(v) }) : flowSaid(v)), (v) => (size && floor ? t('tlive.flow.atLeast', { v: `${bytes(v)}/s` }) : flowWeight(v)))] : []),
        ...(q.usualUp ? [readLine('usual-made', 'var(--text)', `${t('tlive.flow.usualRow')}, ${t('tlive.sign.made')}`, q.usualUp[col], flowSaid, flowWeight)] : []),
        ...(q.usualLow ? [readLine('usual-read', 'var(--text)', `${t('tlive.flow.usualRow')}, ${t('tlive.sign.read')}`, q.usualLow[col], flowSaid, flowWeight)] : []),
        ...(q.past ? [readLine('past-made', 'var(--muted)', `${t('tlive.sign.made')}, ${pastName}`, q.past[col], flowSaid, flowWeight)] : []),
      ];
    },
    icon: 'flow',
    name: t('tlive.flow'),
    sub: t(usualMade ? 'tlive.flow.usual' : 'tlive.flow.noUsual'),
    tip: t('tlive.flow.tip'),
    min: 90,
    most: 150,
    head: [t('tlive.flow.made'), t('tlive.flow.read')],
    rows: [
      ...(size ? [{ name: t('tlive.flow.rate'), values: [made1 === null ? DASH : volume(made1), readSaid(read1, volume)] }] : []),
      ...(size && usualMade ? [{ name: t('tlive.flow.usualRow'), values: [usual1 === null ? DASH : volume(usual1), usualCell(usualRead1, volume)] }] : []),
      { name: t('tlive.flow.msgs'), values: [msg(made1), readSaid(read1, per)] },
      ...(!size && usualMade ? [{ name: t('tlive.flow.usualRow'), values: [msg(usual1), usualCell(usualRead1, per)] }] : []),
    ],
  });

  // ── its partitions, on one scale
  const count = parts.rows.length;
  if (count) {
    const rates = parts.rows.map((r) => r.now).filter((v): v is number => v !== null);
    const lo = rates.length === count ? Math.min(...rates) : null, hi = rates.length === count ? Math.max(...rates) : null;
    const hot = parts.hot.length && parts.share !== null ? list(parts.hot.map((p) => `p${p.partition}`)) : '';
    const range = lo === null ? t('tlive.parts.unmeasured') : t('tlive.parts.range', { lo: per(lo, hi!), hi: per(hi!) });
    bands.push({
      id: 'partitions',
      anchor: 'partitions',
      read: (col, aimed) => {
        const on = aimed ?? `p${thick(parts)[0].partition}`;
        const said = parts.rows.map((r): ReadLine => ({ ...readLine(`p${r.partition}`, TINTS.produced, `p${r.partition}`, r.cells[col], rateSaid, weight), rank: r.cells[col] ?? undefined, bytes: size ? (r.cells[col] ?? 0) * size : undefined, on: `p${r.partition}` === on }));
        if (said.every((l) => l.value === null)) return { lines: [{ colour: TINTS.produced, name: tn('tlive.parts', count), value: null }] };
        return fewest(said);
      },
      icon: 'balance',
      name: tn('tlive.parts', count),
      section: { note: hot ? t('tlive.parts.hot', { list: hot, part: part(parts.share!, 1) }) : t('tlive.parts.scale'), cols: [{ words: t('tlive.flow.msgs') }] },
      lanes: [{ id: 'bundle', pickable: true, name: hot || range, sub: hot || lo === null || !parts.judged ? undefined : t('tlive.parts.alike'), values: [], cells: [], min: hot ? 74 : 60, most: all.length ? (hot ? 128 : 92) : 150 }],
      rows: [],
    });
  }

  // ── its consumer groups
  const several = all.length > 1;
  const cols = [{ words: t('tlive.groups.share'), align: 'start' as const }, { words: t('tlive.flow.msgs') }];
  if (groups && !all.length) {
    bands.push({ id: 'groups', anchor: 'lecteurs', icon: 'people', name: t('tlive.groups.none'), section: { note: t('tlive.groups.noneNote'), cols }, lanes: [{ id: 'free', name: t('tlive.groups.free'), rest: true, values: [], cells: [{ words: t('tlive.flow.nothing'), muted: true }, { words: '0', muted: true }], min: 40, most: 56 }], rows: [] });
  } else if (groups === null) {
    bands.push({ id: 'groups', anchor: 'lecteurs', icon: 'people', name: t('tlive.groups.unread'), section: { cols }, lanes: [{ id: 'unread', name: DASH, values: [], cells: [], min: 40, most: 40 }], rows: [] });
  }
  if (groups && all.length) {
    const rate = produced ?? last(made, null);
    const sub = (r: Reader) => {
      if (r.stopped) return t('tlive.groups.stopped');
      if (r.late) return t(`tlive.groups.pace.${paces[r.group] ?? 'late'}`);
      if (r.age === null) return t('tlive.groups.lagUnknown');
      return r.rate === null ? t('tlive.top.rateUnknown') : t('tlive.groups.all');
    };
    const lanes = groups.shown.map((r): FriezeLane => {
      const id = `group:${r.group}`;
      lines[id] = { wanted: read[r.group] ? times(made) : undefined, low: times(read[r.group]), stoppedAt: r.stopped ? advanced[r.group] : undefined, late: r.late };
      // Above 100 %: it is catching up.
      // Under the cursor, what was read and produced in its column.
      const lit = at === null ? r.rate : (read[r.group]?.[at] ?? null);
      const of = at === null ? rate : made[at];
      const floor = at === null && r.floor;
      const stopped = at === null && r.stopped;
      const share = stopped ? t('tlive.groups.halted') : lit === null || !of || floor ? DASH : pct((100 * lit) / of);
      const short = r.late && lit !== null && !!of && lit < of;
      return {
        id, objet: r.group, name: r.group, sub: sub(r), values: [], pickable: true,
        cells: [{ words: share, tone: short || stopped ? 'bad' : undefined }, { words: stopped ? t('tlive.flow.nothing') : lit === null ? DASH : floor ? t('tlive.flow.atLeast', { v: per(lit) }) : per(lit) }],
        min: all.length < 3 ? 44 : 30, most: all.length < 3 ? 62 : 44,
      };
    });
    if (groups.rest.count)
      lanes.push({
        id: 'others-groups', rest: true, values: [], pickable: true,
        name: tn('tlive.groups.more', groups.rest.count),
        cells: [groups.rest.late ? { words: tn('tlive.groups.moreLate', groups.rest.late), tone: 'bad' } : { words: DASH, muted: true }],
        min: 24, most: 28,
      });
    const readOf = (col: number, _aimed: string | undefined, lane: string | undefined): ReadLine[] => {
      const focus = lanes.find((l) => l.id === lane && !l.rest)?.id ?? lanes[0].id;
      return [
        { ...readLine(`made:${focus}`, TINTS.produced, t(all.length > 1 ? 'tlive.read.made' : 'tlive.read.madeOne'), made[col], rateSaid, weight), on: false },
        ...groups.shown.map((r): ReadLine => {
          const id = `group:${r.group}`, stop = r.stopped ? advanced[r.group] : undefined;
          const value = stop !== undefined && (from + (col + 0.5) * step) * 1000 >= stop ? t('tlive.flow.nothing') : null;
          const said = readLine(id, TINTS.read, r.group, read[r.group]?.[col], rateSaid, weight);
          return { ...said, ...(value ? { value, also: undefined } : {}), on: id === focus };
        }),
      ];
    };
    bands.push({ read: readOf, id: 'groups', anchor: 'lecteurs', icon: 'people', name: several ? tn('tlive.groups.several', all.length) : t('tlive.groups.one'), section: { note: t(several ? 'tlive.groups.note' : 'tlive.groups.noteOne'), cols }, lanes, rows: [] });
  }

  // ── their lag
  let oldest = 0;
  const lagThen = (s: number | null) =>
    s === null ? { words: t('tlive.lag.unknown'), muted: true } : s < 60 ? { words: t('tlive.lag.upToDate'), muted: true } : { words: duration(s * 1000), tone: 'bad' as const };
  if (groups && all.length) {
    const lanes = groups.shown.map((r): FriezeLane => {
      const id = `lag:${r.group}`;
      const cells = behind[r.group];
      const before = past?.behind[r.group];
      lines[id] = { behind: cells, past: before };
      const worst = cells ? top(cells) : null;
      oldest = Math.max(oldest, worst ?? 0, (before && top(before)) ?? 0);
      const tall = r.stopped || (worst ?? 0) >= 60;
      return {
        id, name: r.group, values: [], pickable: true,
        cells: [
          { words: worst === null ? DASH : worst < 60 ? t('tlive.lag.none') : duration(worst * 1000), muted: worst === null || worst < 60 },
          at !== null ? lagThen(cells?.[at] ?? null) : r.age === null ? { words: t('tlive.lag.unknown'), muted: true } : r.late ? { words: r.ageFloor ? t('tlive.flow.atLeast', { v: duration(r.age) }) : duration(r.age), tone: 'bad' } : { words: t('tlive.lag.upToDate'), muted: true },
        ],
        min: tall ? 40 : 30, most: r.stopped ? 150 : tall ? 64 : 32,
      };
    });
    const age = (s: number) => (s < 60 ? t('tlive.lag.upToDate') : duration(s * 1000));
    const paint = (s: number | null) => (s === null || agePaint(s).startsWith('url') ? 'var(--muted)' : agePaint(s));
    const readLag = (col: number, aimed: string | undefined, lane: string | undefined): ReadLine[] => {
      const focus = lane ?? aimed?.replace('past:', '') ?? lanes[0].id;
      return groups.shown.flatMap((r) => {
        const id = `lag:${r.group}`, v = behind[r.group]?.[col] ?? null, then = past?.behind[r.group];
        const said = { ...readLine(id, paint(v), r.group, v, age), on: id === focus };
        return id === focus && then ? [said, { ...readLine(`past:${id}`, 'var(--muted)', `${r.group}, ${pastName}`, then[col], age), on: false }] : [said];
      });
    };
    bands.push({ read: readLag, id: 'lag', anchor: 'retard', icon: 'hourglass', name: t(several ? 'tlive.lag.several' : 'tlive.lag.one'), section: { note: t('tlive.lag.note'), cols: [{ words: t('tlive.lag.worst'), align: 'start' }, { words: t(at === null && !dated ? 'tlive.lag.now' : 'tlive.lag.then') }] }, lanes, rows: [] });
  }
  return { bands, lines, oldest };
}

/** What one copy keeps at the end of each column, and what it has gained or lost since its first measure. Points in seconds, every copy. */
export function keptCells(points: { t: number; v: number | null }[], copies: number, from: number, step: number, n: number) {
  const bytes = Array.from({ length: n }, (_, i) => {
    const end = from + (i + 1) * step;
    const p = [...points].reverse().find((q) => q.t <= end);
    // A measure older than two columns says nothing of this one.
    return p && p.v !== null && copies > 0 && end - p.t <= Math.max(2 * step, 3600) ? p.v / copies : null;
  });
  const first = bytes.find((v) => v !== null) ?? null;
  return { bytes, delta: bytes.map((v) => (v === null || first === null ? null : v - first)) };
}

/** The scale of what was gained or lost in a band `h` high from `y`: its words go under a curve that goes down, above one that goes up. */
export function keptFrame(delta: Cells, y: number, h: number) {
  const known = delta.filter((v): v is number => v !== null);
  // A change under a five-hundredth of nothing still draws a flat line.
  const hi = Math.max(1, ...known), lo = Math.min(0, ...known);
  const down = (known.at(-1) ?? 0) < 0;
  const k = (h - 23) / (hi - lo);
  return { k, base: y + (down ? 3 : 20) + hi * k, textY: down ? y + h - 4 : y + 13 };
}

export interface Store {
  bytes: Cells;
  /** « 7 j », « sans fin »; a dash when not known. */
  during: string;
  /** The retention in ms, when there is one. */
  retention?: number;
  /** The hour of its first measure, when it starts after the window. */
  since?: string;
  /** The server did not give the size: nothing to choose. */
  failed?: boolean;
  /** Said under a column without a measure: from when to when nothing was. */
  gap?: (col: number) => string | undefined;
}

/** The band of what it keeps: then how far the slowest reader is from losing a message. */
export function storeBand(store: Store, groups: ReturnType<typeof readers>, over: string, at: number | null, { t }: Words): FriezeBand {
  const held = last(store.bytes, at);
  const worst = groups?.shown[0];
  const lost = worst?.stopped && worst.lost ? worst.lost : 0;
  // « Up to date » of the slowest only when every reader is measured.
  const age = !worst || worst.age === null || (!worst.late && groups!.all.some((r) => r.age === null)) ? null : worst.late && worst.ageFloor ? t('tlive.flow.atLeast', { v: duration(worst.age) }) : duration(worst.age);
  return {
    id: 'kept',
    anchor: 'garde',
    read: (col) => {
      if (store.failed) return [];
      const v = store.bytes[col] ?? null;
      return { lines: [readLine('kept', 'var(--accent)', t('tlive.read.kept'), v, bytes)], more: v === null ? store.gap?.(col) : undefined };
    },
    pickable: !store.failed,
    icon: 'cylinder',
    name: t('tlive.kept'),
    sub: store.since === undefined ? t('tlive.kept.since', { span: over }) : t('tlive.kept.sinceTime', { time: store.since }),
    min: groups?.all.length ? 58 : 84,
    most: groups?.all.length ? 66 : 96,
    rows: [
      { name: t('tlive.kept.held'), values: [held === null ? DASH : bytes(held)] },
      { name: t('tlive.kept.during'), values: [store.during] },
      ...(lost
        ? [{ name: t('tlive.kept.erased'), values: [t('tlive.kept.unread', { n: kilo(lost) })], level: 'bad' as const }]
        : worst
          ? [{ name: t('tlive.kept.slowest'), values: [age === null ? DASH : worst.late ? t('tlive.kept.at', { v: age }) : t('tlive.lag.upToDate')], ...(worst.late ? { level: 'bad' as const } : {}) }]
          : []),
    ],
  };
}

export interface Event { source: string; relation?: string; type?: string; ts: number; ts_lo?: number; ongoing?: boolean; object: { name?: string } }

/** What crosses every band, instants in ms: a reader that stopped, what it lost, the messages replayed, the alerts. */
export function marks({ from, to, groups, advanced, lostFrom, events, said, words: { t, tn } }: {
  from: number;
  to: number;
  groups: ReturnType<typeof readers>;
  advanced: Record<string, number | undefined>;
  lostFrom: Record<string, number | undefined>;
  events: Event[];
  /** The hour of an instant, ms. */
  said: (ms: number) => string;
  words: Words;
}): FriezeMark[] {
  const out: FriezeMark[] = [];
  const inside = (ms: number | undefined): ms is number => ms !== undefined && ms >= from && ms <= to;
  for (const r of groups?.shown ?? []) {
    const stop = advanced[r.group], lost = lostFrom[r.group];
    if (r.stopped && inside(stop)) out.push({ at: stop, words: t('tlive.mark.stopped', { time: said(stop) }), tone: 'bad' });
    if (inside(lost)) out.push({ at: lost, words: t('tlive.mark.lost', { time: said(lost) }), tone: 'bad', side: 'right' });
  }
  for (const e of events) if (e.type === 'action.topic.replay' && inside(e.ts)) out.push({ at: e.ts, words: t('tlive.mark.replay', { time: said(e.ts) }) });
  const alerts = events.filter((e) => e.source === 'episode' && (e.relation === 'self' || e.relation === 'read_by') && (e.ts_lo ?? e.ts) <= to && e.ts >= from).sort((a, b) => (b.ts_lo ?? b.ts) - (a.ts_lo ?? a.ts));
  alerts.forEach((e) => {
    const start = Math.max(from, e.ts_lo ?? e.ts);
    out.push({ at: start, ...(e.ts > start ? { to: Math.min(to, e.ts) } : {}), tone: 'warn', fold: (n) => (n > 1 ? tn('tlive.mark.alerts', n, { time: said(start) }) : t(e.ongoing ? 'tlive.mark.alertOn' : 'tlive.mark.alert', { time: said(start) })) });
  });
  return out;
}

/** What was not collected of the flow, from its column of msg/s. */
export const holes = (made: Cells, from: number, step: number) => holeSpans(made, from * 1000, (from + made.length * step) * 1000);

/** The thick lines of the bundle: the hot ones, else the one that does most. */
export const thick = (parts: ReturnType<typeof partitions>): Line[] => (parts.hot.length ? parts.hot : parts.rows.slice(0, 1));
