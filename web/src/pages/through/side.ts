// What the right column of an Activity tab says of the choice: a topic, a family, a consumer group, the disk, or what stays known of a
// silent broker. Pure: the words and the addresses are given, no Svelte, no DOM, no router. A figure that is not known says so, never 0.
import type { DashboardBlock } from '../../lib/api';
import type { Rates, Through, ThroughBroker, ThroughGroup, ThroughTopic } from '../../lib/api/through.ts';
import { bytes, duration, num, rate, shortDate, sinceClock } from '../../lib/format.ts';
import type { Picto } from '../../lib/pictos';
import type { Way } from '../../lib/ways.ts';
import { blind, fold, lacks, lagOf, measured, minimum, reach, recent, share, signed, stoppedGroup, type DiskSeries, type Words } from './bands.ts';
import { fullDay, fullSoon } from '../../lib/fullDay.ts';

export interface Row { label: string; value: string; tone?: 'warn' | 'bad' }
export interface Pin { object: DashboardBlock['object']; measure: string; name: string }
export interface Detail {
  icon: Picto;
  title: string;
  rows: Row[];
  links: Way[];
  pin?: Pin;
}

/** The addresses of the ways out; `alert` is absent for a reader and at a past date. */
export interface SideWays {
  /** Absent for a machine or a rack: the partitions are those of a broker. */
  partitions?: (topic: string) => string;
  topic: (name: string) => string;
  family: (name: string) => string;
  group: (name: string) => string;
  growth: string;
  history: string;
  silent?: string;
  alert?: (metric: string, scope: 'topic' | 'group' | 'broker', object: string) => string;
}

export interface SideInput {
  answer: Through;
  ways: SideWays;
  words: Words;
  /** The broker is lost: what moves now is nothing. */
  lost?: boolean;
  /** The brokers of a machine or a rack that are lost. */
  gone?: ReadonlyMap<number, unknown>;
}

const DAY = 86_400_000;

function said({ answer, words, lost }: SideInput) {
  const { t } = words;
  const about = answer.live ? '' : '≈ ';
  const now = (l: (number | null)[] | undefined) => (lost ? null : recent(l, null, reach(answer)));
  const speed = (l: (number | null)[] | undefined, o: { partial?: boolean; msgs?: boolean } = {}) => {
    const v = now(l);
    if (v === null) return t(lost ? 'through.nothing' : 'through.unknown');
    const s = t('through.perSecond', { v: o.msgs ? `${rate(v)} msg` : bytes(v) });
    return o.partial ? t('through.atLeast', { v: s }) : about + s;
  };
  return { t, now, speed };
}

const alertWay = (i: SideInput, metric: string, scope: 'topic' | 'group' | 'broker', object: string): Way[] =>
  i.ways.alert ? [{ href: i.ways.alert(metric, scope, object), testid: 'through-alert-here' }] : [];

export function topicSide(i: SideInput, r: ThroughTopic): Detail {
  const { t, now, speed } = said(i);
  const msgs = r.unit === 'msgs';
  const low = i.answer.flow.read_unknown ? undefined : r.read;
  const rows: Row[] = [{ label: t('through.side.written'), value: speed(r.written, { partial: minimum(r, r.written), msgs }) }];
  if (r.usual && recent(r.usual, null, reach(i.answer)) !== null) rows.push({ label: t('through.side.usual'), value: speed(r.usual, { msgs }) });
  rows.push({ label: t('through.side.read'), value: speed(low, { partial: minimum(r, low), msgs }) });
  if (r.kind === 'family') {
    if (r.topics !== undefined) rows.push({ label: t('through.side.topics'), value: num(r.topics) });
    if (r.led !== undefined) rows.push({ label: t('through.side.led'), value: num(r.led) });
    return { icon: 'folder', title: r.key, rows, links: [{ icon: 'cylinder' as const, name: t('through.side.familyTopics'), href: i.ways.family(r.key) }] };
  }
  if (r.led !== undefined) rows.push({ label: t('through.side.led'), value: r.partitions === undefined ? num(r.led) : t('through.side.ledOf', { led: num(r.led), of: num(r.partitions) }) });
  const hot = r.hot;
  if (hot?.partition !== undefined) {
    // Its share of the period on what is written now: the served rate is the mean of the period, which does not compare with the lines above.
    const here = now(r.written);
    if (hot.share !== undefined && here !== null) rows.push({ label: t('through.side.hot', { id: hot.partition }), value: `≈ ${t('through.perSecond', { v: msgs ? `${rate(here * hot.share)} msg` : bytes(here * hot.share) })}` });
    if (hot.share !== undefined) rows.push({ label: t('through.side.hotShare'), value: share(hot.share) });
  }
  return {
    icon: 'messages',
    title: r.key,
    rows,
    links: [
      ...(i.ways.partitions ? [{ href: i.ways.partitions(r.key), more: t('ways.onTopic') }] : []),
      { href: i.ways.topic(r.key) },
      ...alertWay(i, 'topic.produced', 'topic', r.key),
    ],
    pin: i.answer.live ? { object: 'topic', measure: 'topic_rate', name: r.key } : undefined,
  };
}

export function groupSide(i: SideInput, g: ThroughGroup): Detail {
  const { t, speed } = said(i);
  const low = i.answer.flow.read_unknown ? undefined : g.read;
  const rows: Row[] = [];
  if (stoppedGroup(g)) {
    const { from, to, cols } = i.answer;
    const cut = g.stopped_at === undefined ? 0 : Math.floor((g.stopped_at - from) / ((to - from) / cols));
    const before = low?.slice(0, Math.max(0, cut)).filter((v): v is number => v !== null && v > 0).at(-1);
    rows.push({ label: t('through.side.stoppedAt'), value: g.stopped_at === undefined ? t('through.unknown') : sinceClock(g.stopped_at, to), tone: 'bad' });
    rows.push({ label: t('through.side.readHere'), value: t('through.nothing'), tone: 'bad' });
    if (before !== undefined) rows.push({ label: t('through.side.was'), value: t('through.perSecond', { v: bytes(before) }) });
  } else {
    const lag = lagOf(g, reach(i.answer), i.words);
    rows.push({ label: t('through.side.lag'), value: lag.words, ...(g.late ? { tone: 'bad' as const } : {}) });
    rows.push({ label: t('through.side.readHere'), value: speed(low, { partial: g.partial }), ...(g.late ? { tone: 'bad' as const } : {}) });
  }
  if (g.wanted) rows.push({ label: t('through.side.wanted'), value: speed(g.wanted) });
  if (g.unread) rows.push({ label: t('through.side.unread'), value: num(g.unread), tone: 'bad' });
  if (g.topics !== undefined) rows.push({ label: t('through.side.topicsRead'), value: num(g.topics) });
  return {
    icon: 'people',
    title: g.name,
    rows,
    links: [{ href: i.ways.group(g.name) }, ...alertWay(i, 'group.lag_seconds', 'group', g.name)],
    pin: i.answer.live ? { object: 'group', measure: 'group_delay', name: g.name } : undefined,
  };
}

/** The date a disk is full counts when it is within two months. */
export const soon = (d: DiskSeries, now: number) => fullSoon(d.fullAt, now);

export function diskSide(i: SideInput, d: DiskSeries, broker: number): Detail {
  const { words, answer } = i;
  const { t } = words;
  const first = d.cells.find((v) => v !== null);
  const full = soon(d, answer.to);
  const { over, old } = measured(answer, d.cells, words);
  const free = d.now === null || d.total === null ? null : t('through.side.freeOf', { free: bytes(d.total - d.now), total: bytes(d.total) });
  return {
    icon: 'disk',
    title: t('through.disk'),
    rows: [
      { label: t('through.side.free'), value: free === null ? t('through.unknown') : old === undefined ? free : t('through.disk.usedOn', { v: free, day: shortDate(old) }) },
      { label: t('through.side.taken', { period: over }), value: d.now === null || first === undefined || first === null ? t('through.unknown') : signed(d.now - first) },
      ...(full ? [{ label: d.fullDir ? t('through.disk.fullDir', { dir: d.fullDir }) : t('through.side.full'), value: fullDay(full, answer.to)!, tone: 'warn' as const }] : []),
    ],
    links: [{ name: t('through.side.growth'), href: i.ways.growth }, ...alertWay(i, 'broker.disk_ratio', 'broker', String(broker))],
    pin: answer.live ? { object: 'broker', measure: 'broker_disk_ratio', name: String(broker) } : undefined,
  };
}

/** What a line says now, over the same latest columns as the drawing. */
const latest = (a: Through, l: Rates | undefined) => recent(l, null, reach(a));

/** What stays known of a broker that does not answer. */
export function muteSide(i: SideInput, o: { since: number; leaders: number; outOfIsr: number | undefined; requests: boolean }): Detail {
  const { words, answer } = i;
  const { t, tn } = words;
  const measured = latest(answer, answer.flow.written) !== null;
  return {
    icon: 'broker',
    title: t('through.side.known'),
    rows: [
      { label: t('through.side.lastAnswer'), value: sinceClock(o.since, answer.to), tone: 'warn' },
      { label: t('through.side.isr'), value: o.outOfIsr === undefined ? t('through.unknown') : o.outOfIsr ? tn('through.side.replicas', o.outOfIsr) : t('through.side.noReplica'), ...(o.outOfIsr ? { tone: 'bad' as const } : {}) },
      { label: t('through.side.led'), value: num(o.leaders) },
      { label: t('through.side.flows'), value: t(measured ? 'through.side.estimated' : 'through.side.notCollected') },
      { label: t('through.requests'), value: t(o.requests ? 'through.side.measured' : 'through.side.notCollected') },
    ],
    links: [{ href: i.ways.history }, ...(i.ways.silent ? [{ href: i.ways.silent }] : [])],
  };
}

export interface PlaceSideWays {
  broker: (id: number) => string;
  machine: (name: string) => string;
  exchanges: string;
}

const added = (lists: ((number | null)[] | undefined)[]) =>
  (lists[0] ?? []).map((_, i) => {
    const v = lists.map((l) => l?.[i]).filter((x): x is number => typeof x === 'number');
    return v.length ? v.reduce((a, b) => a + b, 0) : null;
  });
const partOf = (a: number | null, b: number | null) => (a === null || !b ? null : a / b);

/** A broker of a machine or of a rack. */
export function brokerSide(i: SideInput, b: ThroughBroker, o: { scope: 'machine' | 'rack'; times?: number; gone: boolean; health?: string; ways: PlaceSideWays }): Detail {
  const { words, answer } = i;
  const { t } = words;
  const { speed } = said({ ...i, lost: o.gone });
  const all = answer.brokers ?? [];
  const part = o.gone || blind(all, i.gone, null, reach(i.answer)) ? null : partOf(latest(i.answer, b.written), latest(i.answer, added(all.map((x) => x.written))));
  const rows: Row[] = [];
  if (b.mute_since !== undefined) rows.push({ label: t('through.side.lastAnswer'), value: sinceClock(b.mute_since, answer.to), tone: 'warn' });
  rows.push({ label: t('through.side.writtenHere'), value: speed(b.written, { partial: b.partial }) });
  if (b.usual && latest(i.answer, b.usual) !== null) rows.push({ label: t('through.side.usual'), value: speed(b.usual) });
  rows.push({ label: t('through.side.readBare'), value: speed(answer.flow.read_unknown ? undefined : b.read, { partial: b.partial }) });
  if (part !== null) rows.push({ label: t(`through.side.partOf.${o.scope}`), value: share(part) });
  if (o.times !== undefined && o.times >= 2) rows.push({ label: t('through.side.neighbours'), value: t('through.side.times', { x: fold(Math.floor(o.times)) }), tone: 'warn' });
  if (b.top?.share !== undefined) rows.push({ label: t('through.side.firstTopic'), value: share(b.top.share) });
  const leaders = all.reduce((s, x) => s + x.leaders, 0);
  rows.push({ label: t('through.side.leaders'), value: t('through.side.ledOf', { led: num(b.leaders), of: num(leaders) }) });
  return {
    icon: 'broker',
    title: t('through.side.broker', { id: b.id }),
    rows,
    links: [
      { href: o.ways.broker(b.id), testid: 'through-open-broker' },
      ...(o.scope === 'machine' && o.health ? [{ href: o.health, more: i.words.t('ways.ofMachine'), testid: 'through-health' }] : []),
      ...alertWay(i, 'broker.bytes_in', 'broker', String(b.id)),
    ],
    pin: answer.live ? { object: 'broker', measure: 'broker_in', name: String(b.id) } : undefined,
  };
}

/** A machine of a rack that holds several; no rule nor measure of the dashboard is of a machine without an agent. */
export function machineSide(i: SideInput, name: string, ways: PlaceSideWays): Detail {
  const { t } = i.words;
  const all = i.answer.brokers ?? [];
  const mine = all.filter((b) => b.machine === name);
  // A machine whose brokers are all lost, in a rack that is not.
  const lost = i.lost || (mine.length > 0 && mine.every((b) => i.gone?.has(b.id)));
  const { speed } = said({ ...i, lost });
  const written = added(mine.map((b) => b.written));
  const part = lost || blind(all, i.gone, null, reach(i.answer)) ? null : partOf(latest(i.answer, written), latest(i.answer, added(all.map((b) => b.written))));
  const short = (way: 'written' | 'read') => ({ partial: mine.some((b) => lacks(b, way, i.gone, null, reach(i.answer))) });
  return {
    icon: 'host',
    title: name,
    rows: [
      { label: t('through.side.writtenHere'), value: speed(written, short('written')) },
      { label: t('through.side.readBare'), value: speed(i.answer.flow.read_unknown ? undefined : added(mine.map((b) => b.read)), short('read')) },
      ...(part === null ? [] : [{ label: t('through.side.partOf.rack'), value: share(part) }]),
      { label: t('through.side.leaders'), value: num(mine.reduce((s, b) => s + b.leaders, 0)) },
    ],
    links: [{ href: ways.machine(name), name }],
  };
}

/** The part of a rack among the racks, over the window; `clusterLeaders` counts those of the rack out of all of them. */
export function shareSide(i: SideInput, name: string, mineLeaders: number, ways: PlaceSideWays & { leaders: number }): Detail {
  const { words, answer } = i;
  const { t } = words;
  const own = answer.racks?.rows?.find((r) => r.name === name);
  const expected = answer.racks?.expected;
  const now = latest(i.answer, own?.share);
  const known = (own?.share ?? []).filter((v): v is number => v !== null);
  const rows: Row[] = [{ label: t(answer.live ? 'through.side.now' : 'through.side.then'), value: now === null ? t('through.unknown') : share(now), ...(now !== null && expected && now >= 2 * expected ? { tone: 'warn' as const } : {}) }];
  if (expected !== undefined) rows.push({ label: t('through.side.expected'), value: share(expected) });
  const usual = latest(i.answer, own?.usual);
  if (usual !== null) rows.push({ label: t('through.side.usual'), value: share(usual) });
  if (known.length) {
    const low = share(Math.min(...known)), high = share(Math.max(...known));
    rows.push({ label: t('through.side.over', { period: measured(answer, own!.share, words).over }), value: low === high ? t('through.side.always', { p: low }) : t('through.side.range', { low, high }) });
  }
  rows.push({ label: t('through.side.leaders'), value: t('through.side.ledOf', { led: num(mineLeaders), of: num(ways.leaders) }) });
  const busiest = [...(answer.brokers ?? [])].sort((p, q) => (latest(i.answer, q.written) ?? 0) - (latest(i.answer, p.written) ?? 0))[0];
  return {
    icon: 'rack',
    title: t('through.share'),
    rows,
    links: [{ href: ways.exchanges }, ...(busiest ? [{ href: ways.broker(busiest.id) }] : [])],
    // No rule is set on a rack: a pin, and no alert.
    pin: answer.live ? { object: 'rack', measure: 'rack_in', name } : undefined,
  };
}
