// The bands of the Activity tab of a broker, a machine or a rack, from the answer of `through`: the flow, the lines that make it, what
// stays on the disk; their marks and what was not collected. Pure: the words are given, no Svelte, no DOM, no clock.
import type { FriezeBand, FriezeCell, FriezeHole, FriezeLane, FriezeMark } from '../../components/group/draw/frieze.types.ts';
import type { Rates, Scope, Through, ThroughBroker, ThroughGroup, ThroughTopic } from '../../lib/api/through.ts';
import { bytes, duration, fullRate, num, pct, rate, shortDate, sinceClock } from '../../lib/format.ts';
import { holeSpans } from '../../lib/frieze.ts';
import { lineSpan, type LineSeries } from '../../lib/friezeLayout.ts';
import { TINTS } from '../../lib/groupDraw.ts';
import { DASH } from '../../lib/groupSay.ts';
import { addedIsr, isrBand } from './isr.ts';
import { crossingBand, shareBand, type ShareLine } from './rack.ts';
import type { t, tn } from '../../lib/i18n';
import { fullDay, fullSoon } from '../../lib/fullDay.ts';

export interface Words { t: typeof t; tn: typeof tn }

export interface DiskSeries { id: number; cells: Rates; now: number | null; total: number | null; fullAt?: number | null; /** The directory that date is that of, when there are several. */ fullDir?: string }

export interface Input {
  scope: Scope;
  /** The id of the broker: the other scopes are named by their band. */
  name: string;
  answer: Through;
  /** The column looked at; null: the latest values. */
  at: number | null;
  family?: string | null;
  q?: string;
  /** Of a broker alone, from its own page (ms): the answer carries the brokers of a machine or a rack only. */
  mute?: number;
  lost?: { since: number | null };
  /** The brokers of a machine or a rack that are lost, and since when (ms) when it is known. */
  gone?: ReadonlyMap<number, number | null>;
  requests?: { written: Rates; read: Rates; queue: Rates };
  /** Of a rack: the replicas out of the ISR of its brokers, summed. */
  isr?: Rates;
  disks?: DiskSeries[];
  /** Its stops and returns (ms), of a broker alone. */
  runs?: { left_at?: number; back_at?: number }[];
  words: Words;
}

export type Line = LineSeries & { stoppedAt?: number; late?: boolean; layers?: { up: Rates; low: Rates }[]; /** What a disk gained or lost since the start. */ gained?: Rates; /** The scale several disks share. */ reach?: { hi: number; lo: number }; /** Said instead of a curve. */ quiet?: string; /** The disk a gain is read against. */ total?: number | null; /** From that instant this line is lost. */ lostAt?: number; share?: ShareLine; /** Alone on a scale that goes up to it. */ most?: number; /** Counted in messages. */ msgs?: boolean; /** The colour of a line alone on a scale. */ tint?: 'warn'; /** Counted in units, not in bytes: its most is written on it. */ count?: boolean };
export type SignKey = 'written' | 'read' | 'usual' | 'copied' | 'crossing' | 'unread' | 'stopped' | 'disk' | 'expected';

export interface Drawing {
  bands: FriezeBand[];
  /** By lane id, and the bands without lanes by their own: `flow`, `requests`, `disk`. */
  lines: Record<string, Line>;
  marks: FriezeMark[];
  before?: string;
  holes: FriezeHole[];
  signs: SignKey[];
  /** From that instant the curves stop: the broker is lost. */
  lostFrom?: number;
}

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;
const known = (l: Rates = []) => l.filter((v): v is number => v !== null);
const sum = (lists: (Rates | undefined)[]): Rates => {
  const l = lists.filter((x): x is Rates => !!x);
  return (l[0] ?? []).map((_, i) => {
    const v = l.map((c) => c[i]).filter((x): x is number => x !== null);
    return v.length ? v.reduce((a, b) => a + b, 0) : null;
  });
};
/** The value of the column looked at, else the last one known among the latest `n`: an older one is not of now. */
export const recent = (l: Rates | undefined, at: number | null = null, n = 3): number | null => (at !== null ? (l?.[at] ?? null) : (known(l?.slice(-n)).pop() ?? null));
/** How many of the latest columns are still « now »: a quarter of an hour of short ones, else the last, and the one before while the
 *  last has just opened. */
export const reach = (a: Pick<Through, 'at' | 'from' | 'to' | 'cols'>) => {
  const step = (a.to - a.from) / a.cols;
  if (step <= 5 * MINUTE) return 3;
  return step <= 15 * MINUTE || a.at - (a.to - step) < 5 * MINUTE ? 2 : 1;
};
export const stoppedGroup = (g: ThroughGroup) => !!g.stopped || g.stopped_at !== undefined;
/** The lag of a consumer group: « up to date » is only said of one whose age of the oldest unread message is known, and never of a
 *  stopped one. */
export function lagOf(g: ThroughGroup, n: number, { t }: Words): FriezeCell {
  const unknown: FriezeCell = { words: t('through.unknown'), muted: true };
  if (g.late) return { words: g.behind_ms === undefined ? t('through.unknown') : duration(g.behind_ms), tone: 'bad' };
  if (g.lag_unknown || (g.read ? recent(g.read, null, n) === null : g.behind_ms === undefined)) return unknown;
  if (stoppedGroup(g)) return g.behind_ms === undefined ? unknown : { words: duration(g.behind_ms) };
  return { words: t('through.upToDate'), muted: true };
}
/** Nothing of any consumer group was read: neither what it reads here nor its lag (its commits are refused). */
export const unreadable = (a: Through) => {
  const g = a.groups;
  if (!g?.total || g.late || a.flow.read_unknown || !g.rows?.length || g.others?.read || g.others?.late) return false;
  return g.rows.every((r) => !r.read && r.behind_ms === undefined && r.unread === undefined && r.stopped_at === undefined);
};
/** The size of the disks of a broker as the server adds them up (two directories on one disk count once); unknown while one is not read. */
export const wholeSize = (b: { disk_size?: number }) => b.disk_size ?? null;
/** A disk for each broker of a place, unknown for one that is not read; none when none of them is. */
export function placeDisks(brokers: { id: number; total: number | null }[], rows: { key: string; cells: Rates }[], cols: number): DiskSeries[] {
  const all = brokers.map((b): DiskSeries => {
    const cells = rows.find((r) => r.key === String(b.id))?.cells ?? Array<number | null>(cols).fill(null);
    return { id: b.id, cells, now: known(cells).at(-1) ?? null, total: b.total };
  });
  return all.some((d) => d.now !== null) ? all : [];
}
/** A broker that is there and has no value, or a sum short of something: what adds it up is a minimum, and has no parts. */
export const lacks = (b: ThroughBroker, way: 'written' | 'read', gone?: ReadonlyMap<number, unknown>, at: number | null = null, n = 3) => !gone?.has(b.id) && (!!b.partial || recent(b[way], at, n) === null);
/** A broker that is there has nothing to say of what it writes: no part is told. */
export const blind = (brokers: ThroughBroker[], gone?: ReadonlyMap<number, unknown>, at: number | null = null, n = 3) => brokers.some((b) => !gone?.has(b.id) && recent(b.written, at, n) === null);
/** What a disk gained or lost since the start. */
export const gained = (l: Rates): Rates => {
  const first = known(l)[0];
  return l.map((v) => (v === null ? null : v - first));
};
export const signed = (v: number) => `${v < 0 ? '−' : '+'}${bytes(Math.abs(v))}`;
export const share = (v: number) => (v > 0 && v < 0.005 ? '< 1 %' : pct(v * 100));
const span = (ms: number, { t }: Words) => {
  const hours = Math.round(ms / HOUR);
  return hours <= 48 ? t('through.hours', { n: hours }) : t('through.days', { n: Math.round(hours / 24) });
};
export const period = (a: Through, words: Words) => span(a.to - a.from, words);
/** What a disk was measured over: the period asked when the measures go from one end of it to the other. `old` is the date of a last
 *  measure that is not of now. */
export function measured(a: Through, cells: Rates, words: Words): { over: string; old?: number } {
  const first = cells.findIndex((v) => v !== null), last = cells.reduce<number>((l, v, i) => (v === null ? l : i), -1);
  const stale = last >= 0 && last < cells.length - 2;
  if (last < 0 || (first <= 1 && !stale)) return { over: period(a, words) };
  const step = (a.to - a.from) / cells.length;
  // A cluster just followed: from its first capture, and to now in the column under way.
  const ms = Math.min(a.from + (last + 1) * step, a.at) - Math.max(a.from + first * step, a.began ?? 0);
  return { over: ms < HOUR ? duration(ms) : span(ms, words), old: stale ? a.from + (last + 1) * step : undefined };
}
/** A sum that leaves something out, over the window or in the column that is read. */
export const minimum = (o: { partial?: boolean; partial_cols?: number[] }, l: Rates | undefined, at: number | null = null) => {
  if (o.partial) return true;
  const col = at ?? (l ?? []).reduce<number>((last, v, i) => (v === null ? last : i), -1);
  return !!o.partial_cols?.includes(col);
};
/** The sections have narrow columns: there a partial sum is « ≥ ». */
export function tight(bands: FriezeBand[], tr: Words['t']): FriezeBand[] {
  const long = tr('through.atLeast', { v: '' });
  return bands.map((b) => (b.section ? { ...b, lanes: b.lanes?.map((l) => ({ ...l, cells: l.cells?.map((c) => ({ ...c, words: c.words.replace(`≈ ${long}`, '≥ ').replace(long, '≥ ') })) })) } : b));
}
/** « 6 », « 2,5 »: how many times its usual. */
export const fold = (x: number) => num(x < 3 ? Math.round(x * 10) / 10 : Math.round(x));

/** What each band says under the pointer: the curves of its line, or of the line of it that is pointed at. */
function tellBands(bands: FriezeBand[], lines: Record<string, Line>, a: Through, { t }: Words) {
  const step = (a.to - a.from) / a.cols;
  const about = a.live ? '' : '≈ ';
  const speed = (v: number, l: Line, id: string) => l.count ? num(v) : t('through.perSecond', { v: id === 'requests' ? (v < 10_000 ? fullRate(v) : rate(v)) : l.msgs ? `${rate(v)} msg` : bytes(v) });
  for (const band of bands) {
    band.read = (col, _aimed, lane) => {
      const id = lane ?? band.id;
      const l = lines[id];
      if (!l || l.quiet) return [];
      const gone = l.lostAt !== undefined && a.from + (col + 0.5) * step >= l.lostAt;
      const one = (key: string, colour: string, name: string, cells: Rates | undefined, say: (v: number) => string) => {
        const v = gone ? null : (cells?.[col] ?? null);
        return { key, colour, name, value: v === null ? null : say(v), ...(v === null ? {} : { rank: v }) };
      };
      if (l.share) return l.share.racks.map((r) => one(r.name, TINTS[r.tint], r.name, r.cells, share));
      if (l.gained) return [one('up', 'var(--kept)', t('through.legend.disk'), l.gained, signed)];
      if (l.most !== undefined) return [one('up', TINTS[l.tint ?? 'plain'], band.lanes?.find((x) => x.id === id)?.name ?? band.name, l.up, (v) => speed(v, l, id))];
      const requests = id === 'requests';
      // The requests are measured: only the bytes worked out at a past date are « about ».
      const said = (v: number) => (requests ? '' : about) + speed(v, l, id);
      return [
        ...(l.wanted ? [one('wanted', TINTS.produced, t('through.legend.written'), l.wanted, said)] : [one('up', TINTS.produced, t(requests ? 'through.requests.write' : 'through.legend.written'), l.up, said)]),
        ...(l.low ? [one('low', TINTS.read, t(requests ? 'through.requests.read' : 'through.legend.read'), l.low, said)] : []),
        ...(l.over?.some((v) => (v ?? 0) > 0) ? [one('over', TINTS.plain, t('through.row.copied'), l.over, said)] : []),
        ...(l.usualUp ? [one('usualUp', 'var(--text)', t('through.row.usual'), l.usualUp, said)] : []),
        ...(l.usualLow ? [one('usualLow', 'var(--text)', `${t('through.row.usual')}, ${t('through.legend.read')}`, l.usualLow, said)] : []),
      ];
    };
  }
}

export function drawing(input: Input): Drawing {
  const { scope, answer: a, at, words, lost } = input;
  const { t, tn } = words;
  const { flow } = a;
  const past = !a.live;
  const now = a.to;
  const n = reach(a);
  const last = (l: Rates | undefined, col: number | null = null) => recent(l, col, n);
  const lines: Record<string, Line> = {};
  const bands: FriezeBand[] = [];
  const signs = new Set<SignKey>(['written']);

  // What a lost broker moves now is nothing, not the last value it had.
  const current = (l: Rates | undefined) => (lost && at === null ? null : last(l, at));
  // A value of a line: unknown is said, a partial sum is a minimum, and at a past date sizes and weights are today's.
  const value = (l: Rates | undefined, o: { partial?: boolean; msgs?: boolean } = {}): FriezeCell => {
    const v = current(l);
    if (v === null) return { words: t(lost ? 'through.nothing' : 'through.unknown'), muted: true };
    const said = o.msgs ? `${rate(v)} msg` : bytes(v);
    // Estimated and short of something at once is « ≥ » alone.
    if (o.partial) return { words: past ? `≥ ${said}` : t('through.atLeast', { v: said }) };
    return { words: (past ? '≈ ' : '') + said };
  };

  // ── the flow
  const read = flow.read_unknown ? undefined : flow.read;
  const usual = flow.usual?.written ? flow.usual : undefined;
  lines.flow = { up: flow.written, low: read, over: flow.copied, usualUp: usual?.written, usualLow: read && usual?.read };
  if (read) signs.add('read');
  if (usual) signs.add('usual');
  const copies = known(flow.copied).some((v) => v > 0);
  if (copies) signs.add('copied');
  const flowSaid = (l: Rates | undefined) => {
    const v = current(l);
    return v === null ? t(lost ? 'through.nothing' : 'through.unknown') : bytes(v);
  };
  const rowName = scope === 'broker' ? t('through.row.broker', { id: input.name }) : t(`through.row.${scope}`);
  const about = usual
    ? t('through.flow.usualTip')
    : flow.usual_missing === 'few_days'
      ? t('through.flow.fewDays')
      : flow.age_days === undefined
        ? t('through.flow.short')
        : tn('through.flow.shortDays', flow.age_days);
  bands.push({
    id: 'flow',
    icon: 'flow',
    name: t('through.flow'),
    sub: usual
      ? t('through.flow.usual')
      : t(flow.estimated ? 'through.flow.estimated' : 'through.flow.noUsual'),
    tip: flow.read_unknown ? `${about}. ${t(`through.read.${flow.read_unknown}`)}` : about,
    min: 90,
    most: 150,
    head: [t('through.written'), t('through.readHead')],
    rows: [
      // Two values side by side leave no room for « at least »: a partial sum says it as the name of its row.
      { name: flow.partial ? t('through.atLeast', { v: '' }).trim() : rowName, values: [flowSaid(flow.written), flowSaid(read)] },
      ...(usual ? [{ name: t('through.row.usual'), values: [flowSaid(usual.written), flowSaid(usual.read)] }] : []),
      ...(copies ? [{ name: t('through.row.copied'), values: [flow.copied_partial && current(flow.copied) !== null ? `≥ ${flowSaid(flow.copied)}` : flowSaid(flow.copied), ''] }] : []),
    ],
  });

  // ── the part of a rack, and what it copies with the others
  if (scope === 'rack') {
    const brokers = a.brokers ?? [];
    const units = Math.max(new Set(brokers.map((b) => b.machine)).size > 1 ? new Set(brokers.map((b) => b.machine)).size : brokers.length, 1);
    const isr = isrBand(a, input.isr, last(input.isr, at), period(a, words), words);
    const own = shareBand(a, input.name, at, units, words, !!isr);
    bands.push(own.band);
    lines.share = { share: own.share, quiet: own.quiet };
    if (own.share?.expected !== undefined) signs.add('expected');
    const crossing = crossingBand(a, input.name, at, words);
    if (crossing) {
      bands.push(crossing.band);
      signs.add('crossing');
      for (const [id, c] of Object.entries(crossing.curves)) lines[id] = { up: c.cells, most: c.most };
    }
    if (isr) {
      bands.push(isr.band);
      lines.isr = { up: input.isr, most: isr.most, tint: 'warn', count: true };
    }
  }

  const section = (id: string, icon: FriezeBand['icon'], name: string, s: NonNullable<FriezeBand['section']>, lanes: FriezeLane[]) => bands.push({ id, icon, name, section: s, lanes, rows: [] });
  const written = { words: t('through.written'), paint: 'produced' as const };
  const readCol = { words: t('through.readHead'), paint: 'read' as const };
  const unknown = (): FriezeCell => ({ words: t('through.unknown'), muted: true });

  // ── the brokers of a machine, the machines or the brokers of a rack
  const brokers = scope === 'broker' ? [] : (a.brokers ?? []);
  if (brokers.length) {
    const byMachine = scope === 'rack' && new Set(brokers.map((b) => b.machine)).size > 1;
    const groups: { id: string; mine: ThroughBroker[] }[] = byMachine
      ? [...new Set(brokers.map((b) => b.machine))].map((m) => ({ id: `machine:${m}`, mine: brokers.filter((b) => b.machine === m) }))
      : brokers.map((b) => ({ id: `broker:${b.id}`, mine: [b] }));
    const rows = groups
      .map((g) => ({ ...g, up: sum(g.mine.map((b) => b.written)), low: flow.read_unknown ? undefined : sum(g.mine.map((b) => b.read)) }))
      .sort((p, q) => (last(q.up) ?? 0) - (last(p.up) ?? 0));
    const total = rows.reduce((s, r) => s + (last(r.up, at) ?? 0), 0);
    // A rack of a few names its busiest and adds up the others, unless one of them has something of its own to say.
    const folded = scope === 'rack' && rows.length > 2 && rows.length <= 5 && !brokers.some((b) => b.mute_since !== undefined || input.gone?.has(b.id)) ? rows.slice(1) : [];
    // What each line should carry is that of its living brokers; with one alone nothing is uneven.
    const living = (l: ThroughBroker[]) => l.filter((b) => !input.gone?.has(b.id)).length;
    const alive = living(brokers);
    const several = rows.filter((r) => living(r.mine)).length > 1;
    const unsure = blind(brokers, input.gone, at, n);
    const short = (l: ThroughBroker[], way: 'written' | 'read') => l.some((b) => lacks(b, way, input.gone, at, n));
    const lanes = rows.slice(0, rows.length - folded.length).map((r): FriezeLane => {
      const [one] = r.mine;
      const mute = r.mine.some((b) => b.mute_since !== undefined);
      const gone = r.mine.every((b) => input.gone?.has(b.id));
      const v = gone && at === null ? null : last(r.up, at);
      const part = v !== null && total && !unsure ? v / total : null;
      const uneven = part !== null && several && part >= (2 * living(r.mine)) / alive;
      const left = r.mine.map((b) => input.gone?.get(b.id)).filter((x) => typeof x === 'number');
      lines[r.id] = {
        up: r.up,
        low: r.low,
        usualUp: scope === 'machine' ? one.usual : undefined,
        layers: byMachine && r.mine.length > 1 ? r.mine.map((b) => ({ up: b.written, low: b.read ?? [] })) : undefined,
        lostAt: gone ? (left.length ? Math.max(...left) : a.from) : undefined,
      };
      const nothing: FriezeCell = { words: t('through.nothing'), muted: true };
      return {
        id: r.id,
        name: byMachine ? one.machine : t(gone ? 'through.lostOne' : mute ? 'through.muted' : 'through.row.broker', { id: one.id }),
        values: [],
        pickable: true,
        sub: !byMachine && one.top?.topic ? t('through.mostly', { topic: one.top.topic }) : undefined,
        tip: tn('through.leaders', r.mine.reduce((s, b) => s + b.leaders, 0)),
        cells: [{ words: part === null ? DASH : share(part), tone: uneven ? 'warn' : undefined, muted: part === null }, gone && at === null ? nothing : value(r.up, { partial: short(r.mine, 'written') }), gone && at === null ? nothing : value(r.low, { partial: short(r.mine, 'read') })],
        min: byMachine && rows.length > 5 ? 19 : 24,
        most: scope === 'rack' ? 48 : 64,
        span: lineSpan(r.up, r.low),
      };
    });
    if (folded.length) {
      const up = sum(folded.map((r) => r.up)), low = flow.read_unknown ? undefined : sum(folded.map((r) => r.low));
      const v = last(up, at);
      lines['others-units'] = { up, low };
      lanes.push({
        id: 'others-units',
        name: tn(byMachine ? 'through.otherMachines' : 'through.otherBrokers', folded.length),
        values: [],
        rest: true,
        tip: folded.map((r) => `${byMachine ? r.mine[0].machine : t('through.row.broker', { id: r.mine[0].id })} : ${last(r.up) === null ? t('through.unknown') : t('through.perSecond', { v: bytes(last(r.up)!) })}`).join(' ; '),
        cells: [{ words: v !== null && total && !unsure ? share(v / total) : DASH, muted: true }, value(up, { partial: short(folded.flatMap((r) => r.mine), 'written') }), value(low, { partial: short(folded.flatMap((r) => r.mine), 'read') })],
        min: 24,
        most: 48,
        span: lineSpan(up, low ?? []),
      });
    }
    section(
      byMachine ? 'machines' : 'brokers',
      byMachine ? 'host' : 'broker',
      tn(byMachine ? 'through.machines' : 'through.brokers', rows.length),
      { note: t(byMachine ? 'through.sameScaleMachines' : 'through.sameScale'), common: true, cols: [{ words: t('through.part'), align: 'start' }, written, readCol] },
      lanes,
    );
  }

  // ── the topics
  const topics = a.topics;
  // A search that finds nothing keeps the section, with its field.
  if (scope !== 'rack' && topics && (topics.rows.length || topics.others?.n || input.q)) {
    const who = scope === 'machine' ? 'machine' : 'broker';
    const lane = (r: ThroughTopic, i: number): FriezeLane => {
      const id = `${r.kind}:${r.key}`;
      const msgs = r.unit === 'msgs';
      const low = flow.read_unknown ? undefined : r.read;
      lines[id] = { up: r.written, low, usualUp: r.usual, msgs };
      let odd: string | undefined;
      if (r.kind === 'family' && r.odd?.topic && r.odd.ratio !== undefined) odd = t('through.oddIn', { topic: r.odd.topic, x: fold(r.odd.ratio) });
      else if ((r.odd || r.odd_since !== undefined) && r.ratio !== undefined) odd = t('through.odd', { x: fold(r.ratio) });
      const led = r.led === undefined ? undefined : tn('through.led', r.led);
      const hot = r.hot?.share !== undefined && r.hot.share > 0.3 && r.hot.partition !== undefined ? t('through.hot', { p: share(r.hot.share), id: r.hot.partition }) : undefined;
      let plain: string | undefined;
      if (r.kind === 'family') plain = [r.topics === undefined ? '' : tn('through.ofFamily', r.topics), led].filter(Boolean).join(', ');
      else if (i === 0) plain = hot && r.led !== undefined ? `${tn('through.partitions', r.led)}, ${hot}` : led;
      const big = i === 0 && (r.share ?? 0) > 0.3;
      const sub = odd ?? (plain || undefined);
      return {
        id,
        name: r.key,
        values: [],
        pickable: true,
        sub,
        warn: !!odd || !!r.odd || r.odd_since !== undefined,
        cells: [
          { words: r.share === undefined ? DASH : share(r.share), muted: r.share === undefined },
          value(r.written, { partial: minimum(r, r.written, at), msgs }),
          low ? value(low, { partial: minimum(r, low, at), msgs }) : unknown(),
        ],
        // Only the first line is tall enough for a second one: under it, the bubble of the name says it.
        min: i === 0 && sub ? (big ? 44 : 38) : 22,
        most: i === 0 && sub ? (big ? 78 : 48) : 32,
      };
    };
    const lanes = topics.rows.map(lane);
    const rest = topics.others;
    if (rest?.n) {
      const families = !!topics.families && !input.family;
      // Nothing written is only said of a sum that leaves nothing out.
      const silent = !!rest.written?.length && rest.written.every((v) => v === 0) && !rest.partial && !rest.partial_cols?.length;
      const low = flow.read_unknown ? undefined : rest.read;
      const listed = topics.rows.reduce((s, r) => s + (r.share ?? 0), 0);
      const caughtUp = known(low).some((v) => v > 0);
      lines['others-topics'] = silent && !caughtUp ? { quiet: t('through.nothingWritten') } : { up: rest.written, low, usualUp: rest.usual };
      const nothing: FriezeCell = { words: t('through.nothing'), muted: true };
      // Shares are of all the topics led: in a family or a search, what the others carry is not told.
      const part = input.family || input.q ? undefined : Math.max(0, 1 - listed);
      const name = tn(families ? 'through.othersFamilies' : 'through.others', rest.n);
      const held = families && !input.q ? tn('through.ofFamily', topics.total - topics.rows.reduce((s, r) => s + (r.topics ?? 0), 0)) : '';
      let odd: string | undefined;
      if (rest.odd?.topic && rest.odd.ratio !== undefined) odd = t('through.oddIn', { topic: rest.odd.topic, x: fold(rest.odd.ratio) });
      else if (rest.ratio !== undefined && rest.ratio >= 2) odd = t('through.oddOthers', { x: fold(rest.ratio) });
      lanes.push({
        id: 'others-topics',
        name: held ? `${name}, ${held}` : name,
        values: [],
        rest: true,
        sub: odd,
        warn: !!odd,
        tip: topics.unsized ? tn('through.unsized', topics.unsized) : undefined,
        cells: silent
          ? [{ words: share(0), muted: true }, nothing, caughtUp ? value(low) : nothing]
          : [{ words: part === undefined || last(rest.written, at) === null ? DASH : share(part), muted: true }, value(rest.written, { partial: minimum(rest, rest.written, at) }), low ? value(low, { partial: minimum(rest, low, at) }) : unknown()],
        min: 22,
        most: 32,
      });
    }
    if (!lanes.length) lanes.push({ id: 'no-match', name: t('through.noMatch'), values: [], rest: true, min: 30, most: 32 });
    let name: string;
    // The total of the answer is that of the scope: the family has what is listed and what is added up.
    if (input.family) name = input.q ? input.family : tn('through.family', topics.rows.length + (topics.others?.n ?? 0), { family: input.family });
    // Back without a leader: what it led in the period, no longer what it leads.
    else if (topics.rows.length && topics.rows.every((r) => r.led === 0)) name = tn(topics.families ? 'through.families.before' : 'through.topics.before', topics.families || topics.total);
    else if (topics.families) name = tn(`through.families.${who}`, topics.families);
    else name = tn(`through.topics.${who}`, topics.total);
    section('topics', topics.families && !input.family ? 'folder' : 'messages', name, {
      note: t(topics.leaders === 'now' ? 'through.leadersNow' : topics.odd_partial ? 'through.oddPartial' : 'through.ownScale'),
      tip: t('through.estimatedTip'),
      cols: [{ words: t('through.part'), align: 'start' }, written, readCol],
    }, lanes);
  }

  // ── the consumer groups (of a broker alone)
  const groups = a.groups;
  if (groups?.rows?.length) {
    const lanes = groups.rows.map((g): FriezeLane => {
      const id = `group:${g.name}`;
      const low = flow.read_unknown ? undefined : g.read;
      const stopped = stoppedGroup(g);
      lines[id] = { wanted: low ? g.wanted : undefined, low, stoppedAt: g.stopped_at, late: g.late };
      if (g.late) signs.add('unread');
      if (stopped) signs.add('stopped');
      const lag = lagOf(g, n, words);
      const said: FriezeCell = stopped ? { words: t('through.stopped'), tone: 'bad' } : low ? value(low, { partial: g.partial }) : unknown();
      return { id, name: g.name, values: [], pickable: true, tip: g.topics === undefined ? undefined : tn('through.groupTopics', g.topics), cells: [lag, said], min: 22, most: 32 };
    });
    const rest = groups.others;
    if (rest?.n) {
      const low = flow.read_unknown ? undefined : rest.read;
      lines['others-groups'] = { wanted: low ? rest.wanted : undefined, low };
      // The stopped ones that no line shows.
      const stopped = groups.stopped - groups.rows.filter(stoppedGroup).length;
      lanes.push({
        id: 'others-groups',
        name: tn('through.groupsMore', rest.n) + (stopped > 0 ? `, ${tn('through.groupsStopped', stopped)}` : ''),
        values: [],
        rest: true,
        cells: [rest.late ? { words: tn('through.groupsLate', rest.late), tone: 'bad' } : { words: t(!rest.read || rest.partial || stopped > 0 || last(rest.read) === null ? 'through.unknown' : 'through.upToDate'), muted: true }, low ? value(low, { partial: rest.partial }) : unknown()],
        min: 22,
        most: 32,
      });
    }
    section('groups', 'people', tn('through.groups', groups.total), { note: t('through.groups.note'), cols: [{ words: t('through.lag'), align: 'start' }, readCol] }, lanes);
  }

  // ── its requests, its disks
  if (input.requests) {
    const q = input.requests;
    const per = (l: Rates) => {
      const v = last(l, at);
      // A count under ten thousand is written whole.
      return v === null ? t('through.requests.unknown') : t('through.perSecond', { v: v < 10_000 ? fullRate(v) : rate(v) });
    };
    const queued = last(q.queue, at);
    lines.requests = { up: q.written, low: q.read };
    bands.push({
      id: 'requests',
      icon: 'queue',
      name: t('through.requests'),
      sub: t('through.requests.sub'),
      min: 46,
      most: 62,
      rows: [
        { name: t('through.requests.write'), values: [per(q.written)] },
        { name: t('through.requests.read'), values: [per(q.read)] },
        known(q.queue).some((v) => v > 0)
          ? { name: t('through.requests.queued'), values: [queued === null ? t('through.requests.unknown') : num(queued)], level: 'warn' }
          : { name: t('through.requests.queue'), values: [t(known(q.queue).length ? 'through.requests.empty' : 'through.requests.unknown')] },
      ],
    });
  }
  const dated = (d: DiskSeries, said: string) => {
    const { old } = measured(a, d.cells, words);
    return old === undefined || d.now === null ? said : t('through.disk.usedOn', { v: said, day: shortDate(old) });
  };
  const change = (d: DiskSeries) => (d.now === null || !known(d.cells).length ? t('through.unknown') : signed(d.now - known(d.cells)[0]));
  const used = (d: DiskSeries) => (d.now === null ? t('through.unknown') : dated(d, d.total ? t('through.ofTotal', { p: share(d.now / d.total), total: bytes(d.total) }) : bytes(d.now)));
  if (input.disks?.length) {
    signs.add('disk');
    if (scope === 'broker') {
      const [d] = input.disks;
      const full = fullSoon(d.fullAt, now);
      lines.disk = { gained: gained(d.cells) };
      const { over } = measured(a, d.cells, words);
      bands.push({
        id: 'disk',
        icon: 'disk',
        name: t('through.disk'),
        sub: t(input.mute === undefined ? 'through.disk.since' : 'through.disk.estimated', { period: over }),
        min: full ? 50 : 46,
        most: full ? 68 : 62,
        pickable: true,
        rows: [
          { name: t('through.over', { period: over }), values: [change(d)] },
          { name: t('through.used'), values: [used(d)] },
          ...(full ? [{ name: d.fullDir ? t('through.disk.fullDir', { dir: d.fullDir }) : t('through.disk.full'), values: [fullDay(full, now)!], level: 'warn' as const }] : []),
        ],
      });
    } else if (scope === 'rack') {
      // One line for the rack: what its disks hold together, when every one of them is read.
      const ds = input.disks;
      const whole = ds.every((d) => d.now !== null && d.total);
      const cells = ds[0].cells.map((_, i) => (ds.every((d) => d.cells[i] !== null) ? ds.reduce((s, d) => s + d.cells[i]!, 0) : null));
      const all: DiskSeries = {
        id: 0,
        cells,
        now: ds.every((d) => d.now !== null) ? (known(cells).at(-1) ?? null) : null,
        total: whole ? ds.reduce((s, d) => s + d.total!, 0) : null,
      };
      const { over } = measured(a, cells, words);
      lines.disk = { gained: gained(all.cells), total: all.total };
      bands.push({
        id: 'disk',
        icon: 'disk',
        name: tn('through.disks.title', ds.length),
        sub: tn('through.disks.of', ds.length),
        min: 40,
        most: 56,
        rows: [{ name: t('through.over', { period: over }), values: [change(all)] }, { name: t('through.used'), values: [used(all)] }],
      });
    } else {
      // In the order of the brokers above.
      const rank = (id: number) => bands.find((b) => b.id === 'brokers')?.lanes?.findIndex((l) => l.id === `broker:${id}`) ?? 0;
      // One scale for all, so that a megabyte does not stand as high as a gigabyte.
      const moves = input.disks.flatMap((d) => known(gained(d.cells)));
      const reach = { hi: Math.max(0, ...moves), lo: Math.min(0, ...moves) };
      const total = Math.max(0, ...input.disks.map((d) => d.total ?? 0));
      const over = period(a, words);
      const lanes = [...input.disks].sort((p, q) => rank(p.id) - rank(q.id)).map((d): FriezeLane => {
        lines[`disk:${d.id}`] = { gained: gained(d.cells), reach, total };
        const own = measured(a, d.cells, words).over;
        const moved = d.now !== null && own !== over ? `${change(d)} ${t('through.over', { period: own })}` : change(d);
        return { id: `disk:${d.id}`, name: t('through.row.broker', { id: d.id }), values: [], cells: [{ words: moved }, { words: used(d) }], min: 22, most: 32 };
      });
      const cols = [{ words: t('through.over', { period: over }), align: 'start' as const }, { words: t('through.used') }];
      section('disks', 'disk', tn('through.disks', lanes.length), { note: t('through.disks.note', { period: over }), cols }, lanes);
    }
  }

  // ── what crosses every band: the loss, else the silence, else what took off, else what stopped
  const marks: FriezeMark[] = [];
  let before: string | undefined;
  const moment = (ms: number, said: string, tone: 'warn' | 'bad') => {
    if (ms < a.from) before ??= said;
    else marks.push({ at: ms, words: said, tone });
  };
  const silent = brokers.find((b) => b.mute_since !== undefined);
  const odd = a.topics?.rows.find((r) => r.odd_since !== undefined);
  if (lost) {
    if (lost.since !== null) moment(lost.since, t('through.mark.lost', { time: sinceClock(lost.since, now) }), 'bad');
  } else if (input.mute !== undefined) moment(input.mute, t('through.mark.mute', { time: sinceClock(input.mute, now) }), 'warn');
  else if (silent) moment(silent.mute_since!, t('through.mark.muteOf', { id: silent.id, time: sinceClock(silent.mute_since!, now) }), 'warn');
  else if (odd) {
    // Out of its usual since the edge of the window at least: when it began is not in it.
    const name = odd.odd?.topic ?? odd.key;
    if (odd.odd_since! <= a.from) before ??= t('through.mark.oddBefore', { name, time: sinceClock(a.from, now) });
    else moment(odd.odd_since!, t('through.mark.odd', { name, time: sinceClock(odd.odd_since!, now) }), 'warn');
  }
  else for (const g of groups?.rows ?? []) if (g.stopped_at !== undefined) moment(g.stopped_at, t('through.mark.stopped', { name: g.name, time: sinceClock(g.stopped_at, now) }), 'bad');

  if (!lost) {
    for (const r of input.runs ?? []) {
      if (r.left_at !== undefined && r.left_at >= a.from && r.left_at <= now) marks.push({ at: r.left_at, words: t('through.mark.left', { time: sinceClock(r.left_at, now) }), tone: 'bad' });
      if (r.back_at !== undefined && r.back_at >= a.from && r.back_at <= now) marks.push({ at: r.back_at, words: t('through.mark.back', { time: sinceClock(r.back_at, now) }) });
    }
  }

  // What was not measured: said once, in the flow; the lines that still have their values stay clear. After a loss the drawing says it
  // its own way.
  const step = (a.to - a.from) / a.cols;
  const gaps = holeSpans(flow.written, a.from, a.to).filter((h) => !lost || (lost.since !== null && h.from + step <= lost.since));
  const column = (ms: number) => Math.round(((ms - a.from) / (a.to - a.from)) * a.cols);
  const holes = gaps.flatMap((h): FriezeHole[] => {
    const empty = (l?: Rates) => !l || l.slice(column(h.from), column(h.to)).every((v) => v === null);
    const dark = bands.filter((b) => b.id !== 'flow' && b.id !== 'disks' && b.lanes?.every((l) => l.id !== 'no-match') && b.lanes.every((l) => empty(lines[l.id]?.up) && empty(lines[l.id]?.low))).map((b) => b.id);
    // A hole at the start is the start of the history only when the history is that old; else a broker may have been stopped.
    let words = t('through.unmeasured');
    if (h.from === a.from && h.to < a.to) {
      const back = input.runs?.map((r) => r.back_at).find((ms) => ms !== undefined && ms > h.from && ms <= h.to + step);
      if (flow.age_days !== undefined && Math.abs((a.to - h.to) / DAY - flow.age_days) < 1.5) words = t('through.collectedSince', { day: shortDate(h.to) });
      else if (back !== undefined) words = t('through.stoppedUntil', { time: sinceClock(back, now) });
    }
    return [{ ...h, bands: ['flow'], words }, ...(dark.length ? [{ ...h, bands: dark }] : [])];
  });

  tellBands(bands, lines, a, words);
  return { bands, lines, marks, before, holes, signs: [...signs], lostFrom: lost ? (lost.since ?? a.from) : undefined };
}
