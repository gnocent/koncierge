// The verdict, the five figures, the counts of the axes, the family chosen and the advice of the Families screen. Pure: the words are
// given, no Svelte, no DOM, no clock. A figure that is not known is a dash, never 0.
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import { bytes } from '../../lib/format.ts';
import { count, DASH, part, per, span, when } from '../../lib/groupSay.ts';
import { RED_STATES as RED, type TopicStateCode as StateCode } from '../../lib/topicState.ts';
import { thenBytes } from '../../lib/volume.ts';
import type { Words } from '../topics/top.ts';

/** What is read here of a family of the list. */
export interface FamilyFact {
  name: string;
  /** Number of its topics. */
  topics: number;
  /** Among them, the technical ones. */
  technical?: number;
  partitions: number;
  bytes: number;
  /** msg/s; absent when no topic is measured. */
  rate?: number;
  rate_partial?: boolean;
  /** `rate` in bytes/s, an estimate, live only; `bytes_partial`: a floor. */
  bytes_rate?: number;
  bytes_partial?: boolean;
  read: number;
  read_partial?: boolean;
  offline: number;
  /** Its topics read late: a degraded replication is a worse state, and hides them in `topic_state`. */
  late?: number;
  /** The worst state of its topics, and how many are in each. */
  topic_state: StateCode;
  states?: Partial<Record<StateCode, number>>;
  /** Messages its consumer groups have not read. */
  lag?: number;
  /** Its consumer groups, those at fault first. */
  readers?: FamilyReader[];
  /** Counted on every reader: the living ones, the late ones, the worst age (s), a living one of unknown age. */
  live_readers?: number;
  late_readers?: number;
  oldest_age_s?: number;
  age_unknown?: boolean;
  /** Number of the teams that own its topics; 0: none. */
  teams?: number;
}

export interface FamilyReader {
  group: string;
  /** msg/s; absent when not measured. */
  rate?: number;
  /** Some of its topics are not measured: `rate` is a floor. */
  rate_partial?: boolean;
  /** Its rate in bytes/s, a floor when `bytes_partial`. */
  bytes_rate?: number;
  bytes_partial?: boolean;
  age_s?: number;
  stopped?: boolean;
}

export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

/** What is read of a family: null when no reading is measured, `floor` when the sum misses some. */
export function readOf(f: FamilyFact): { v: number | null; floor: boolean } {
  // The server says it of every reader, the named ones being six at most.
  const floor = !!f.read_partial;
  return { v: floor && !f.read ? null : f.read, floor };
}

const LATE: StateCode[] = ['late', 'abandoned'];
/** Below a hundredth over the period, a family does not grow. */
const GROWS = 0.01;

const sum = <T>(l: T[], of: (v: T) => number) => l.reduce((a, v) => a + of(v), 0);
const behind = (l: FamilyReader[]) => [...l].sort((a, b) => (b.age_s ?? 0) - (a.age_s ?? 0))[0];
const alive = (f: FamilyFact) => (f.readers ?? []).filter((r) => !r.stopped);
/** The worst age. A stopped reader is left out beside a living one, unless a topic is left to it alone: that is then what the family is
 *  behind on. The server counts the age on every living reader, the named ones being six at most. */
export const oldestOf = (f: FamilyFact) => {
  const live = alive(f);
  const worst = (l: FamilyReader[]) => Math.max(0, ...l.map((r) => r.age_s ?? 0));
  const of = f.oldest_age_s ?? worst(live.length ? live : (f.readers ?? []));
  const left = f.topic_state === 'abandoned' || !!f.states?.abandoned;
  return left ? Math.max(of, worst((f.readers ?? []).filter((r) => r.stopped))) : of;
};
const isLate = (f: FamilyFact) => LATE.includes(f.topic_state) || !!f.late;
/** In a crowd the tiles stay white: the red is left to the stream and the figure. */
export const isCrowd = (families: readonly unknown[]) => families.length > 12;
/** To be treated: its worst state says so, or some topic of it is late. */
export const redOf = (f: FamilyFact) => RED.includes(f.topic_state) || !!f.late;
/** The reader that makes the family late: the one the longest behind. */
const lateReader = (f: FamilyFact) => behind(alive(f));
const AMBER: StateCode[] = ['under_replicated', 'watch'];
/** A family of which some topic is not measured. */
const blindOf = (f: FamilyFact) => f.topic_state === 'unmeasured' || !!f.states?.unmeasured;
/** The surface of a family: the bytes, which are not kept in the past, else the partitions. */
const surface = (past: boolean) => (f: FamilyFact) => (past ? f.partitions : f.bytes);
const biggest = (l: FamilyFact[], of: (f: FamilyFact) => number) => l.reduce<FamilyFact | undefined>((a, f) => (a === undefined || of(f) > of(a) ? f : a), undefined);

/** The group that is the first late reader of more than half of the families. */
function commonCause(families: FamilyFact[]): string | undefined {
  const held = new Map<string, number>();
  for (const f of families) {
    const r = isLate(f) ? lateReader(f) : undefined;
    if (r) held.set(r.group, (held.get(r.group) ?? 0) + 1);
  }
  return [...held].find(([, n]) => n > families.length / 2)?.[0];
}

/** What the families gained together; no figure when one of them is not measured, or not read. */
export function growthOf(families: { grown?: number }[], total: number): number | undefined {
  if (!families.length || total > families.length || families.some((f) => f.grown === undefined)) return undefined;
  return families.reduce((a, f) => a + f.grown!, 0);
}

export interface Input {
  families: FamilyFact[];
  /** Distinct consumer groups that read them. */
  groups: number;
  /** The families the cluster has, more than those read. */
  total?: number;
  /** Bytes gained over 24 hours; undefined when not measured. */
  grown?: number;
  /** What it is measured over; a day when it is not said. */
  over?: string;
  stale?: number;
  /** The hour it is (s), for a reading of another day. */
  now?: number;
  past: boolean;
  narrow: boolean;
  words: Words;
}

export function topline({ families, groups, total, grown, over = '24 h', stale, now, past, narrow, words }: Input): { verdict: Verdict; items: TopItem[] } {
  const { t, tn } = words;
  const n = Math.max(total ?? 0, families.length);
  const of = surface(past);
  const top = biggest(families, of);
  const rate = sum(families, (f) => f.rate ?? 0);
  const produced = () => {
    if (families.length && families.every((f) => f.rate === undefined)) return null;
    const said = t('fboard.top.rate', { v: per(rate) });
    return families.some((f) => f.rate === undefined || f.rate_partial) ? t('fboard.top.atLeast', { v: said }) : said;
  };
  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    id, testid: `summary-${id}`, libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, bulle: t('fboard.top.unmeasured'), niveau: undefined } : {}),
  });

  const verdict = (): Verdict => {
    if (stale !== undefined) return { niveau: 'warn', nom: t('fboard.top.unreachable'), texte: t('fboard.top.since', { time: when(stale, now ?? stale) }) };
    if (!top) return { niveau: 'mute', nom: t('fboard.top.empty'), texte: '' };
    if (n === 1) return { niveau: 'mute', nom: t('fboard.top.alone', { family: top.name }), texte: tn('fboard.top.topics', top.topics, { n: count(top.topics) }) };
    const texte = rate && top.rate !== undefined ? tn('fboard.top.enters', n, { p: part(top.rate, rate), total: count(n) }) : tn('fboard.top.among', n, { total: count(n) });
    return { niveau: 'mute', nom: t(past ? 'fboard.top.partitions' : 'fboard.top.place', { family: top.name, p: part(of(top), sum(families, of)) }), texte };
  };

  const delta = grown === undefined ? null : t('fboard.top.grown', { v: `${grown >= 0 ? '+' : '−'}${bytes(Math.abs(grown))}`, d: over });
  const reads = families.map(readOf);
  const readWords = () => {
    if (reads.length && reads.every((r) => r.v === null)) return null;
    const total = sum(reads, (r) => r.v ?? 0);
    // A floor of 0 says nothing was measured, not that nothing is read.
    if (!total && reads.some((r) => r.floor)) return null;
    const said = t('fboard.top.rate', { v: per(total) });
    return reads.some((r) => r.floor) ? t('fboard.top.atLeast', { v: said }) : said;
  };
  const late = families.filter(redOf);
  const cause = commonCause(families);
  const why = !late.length ? 'fboard.top.late' : cause ? 'fboard.top.lateBy' : late.some((f) => !isLate(f)) ? 'fboard.top.lateOrDown' : 'fboard.top.late';
  const blind = families.filter(blindOf).length;
  const unknown = !late.length && !!blind && families.every((f) => f.topic_state === 'unmeasured');
  const orphans = families.filter((f) => f.teams === 0).length;
  // The busiest family has no room on the line: the bubble of what enters names it.
  const active = biggest(families.filter((f) => f.rate), (f) => f.rate!);
  const items = [
    tile('size', past ? null : bytes(sum(families, (f) => f.bytes)), past || delta === null ? t('fboard.top.size') : delta),
    tile('produced', produced(), t('fboard.top.in'), active ? { bulle: t('fboard.top.active', { family: active.name, v: thenBytes(t('fboard.top.rate', { v: per(active.rate!) }), active.bytes_rate, active.bytes_partial) }) } : {}),
    tile('read', readWords(), tn('fboard.top.out', groups, { n: count(groups) })),
    tile('late', late.length ? tn('fboard.top.families', late.length, { n: count(late.length) }) : unknown ? null : t('fboard.top.none'), !late.length && blind && !unknown ? tn('fboard.top.lateBlind', blind, { n: count(blind) }) : t(why, cause ? { group: cause } : {}), late.length ? { niveau: 'bad' } : {}),
    // Narrow, the name of the common cause takes the room of this one.
    ...(orphans && !(cause && narrow) ? [tile('orphans', tn('fboard.top.families', orphans, { n: count(orphans) }), t('fboard.top.noTeam'))] : []),
  ];
  return { verdict: verdict(), items };
}

/** What each axis names: the families that grow (`grown` in bytes by family, over the size it had), and those read late. */
export function axisCounts(families: FamilyFact[], grown: Record<string, number | undefined>): { growth: number; lag: number } {
  const grows = (f: FamilyFact) => {
    const g = grown[f.name] ?? 0;
    return g > 0 && f.bytes - g > 0 && g / (f.bytes - g) >= GROWS;
  };
  return { growth: families.filter(grows).length, lag: families.filter(isLate).length };
}

/** The family of the address; without it, one that is down, else the longest behind, else the biggest. */
export function choose(families: FamilyFact[], lu: string | null, past: boolean): FamilyFact | undefined {
  return families.find((f) => f.name === lu)
    ?? families.find((f) => f.offline)
    ?? families.filter(redOf).sort((a, b) => oldestOf(b) - oldestOf(a))[0]
    ?? biggest(families, surface(past));
}

export interface Advice {
  texte: string;
  /** What the sentence sends to: a family, or the health of Koncierge. */
  family?: string;
  health?: boolean;
}

/** None at a past date: there is nothing to do about it. */
/** `names` receives what the sentence cites beside the family it returns. */
export function advice({ families, chosen, stale, past, words, names = [] }: { families: FamilyFact[]; chosen: FamilyFact | undefined; stale?: number; past: boolean; words: Words; names?: string[] }): Advice | null {
  const { t, tn } = words;
  if (past) return null;
  if (stale !== undefined) return { texte: t('fboard.advice.unreachable'), health: true };
  const down = chosen?.offline ? chosen : families.find((f) => f.offline);
  if (down) return { texte: tn('fboard.advice.offline', down.offline, { family: down.name }), family: down.name };
  // The one chosen may be sound, or the only one the filter shows: the others are looked at too.
  const sick = chosen && redOf(chosen) ? chosen : choose(families.filter(redOf), null, past);
  if (sick) {
    // A living late one first; else the worst of all, a stopped one being what holds another topic.
    const live = lateReader(sick);
    const r = !isLate(sick) ? undefined : (live?.age_s ?? 0) >= 300 ? live : behind(sick.readers ?? []);
    const texte = r?.age_s && r.age_s >= 300 ? t(r.stopped ? 'fboard.advice.stopped' : 'fboard.advice.late', { family: sick.name, group: r.group, d: span(r.age_s) }) : t('fboard.advice.open', { family: sick.name });
    if (r?.group) names.push(r.group);
    return { texte, family: sick.name };
  }
  const watched = chosen && AMBER.includes(chosen.topic_state) ? chosen : families.find((f) => AMBER.includes(f.topic_state));
  if (watched) return { texte: t('fboard.advice.watch', { family: watched.name }), family: watched.name };
  const blind = families.filter(blindOf).length;
  if (blind) return { texte: tn('fboard.advice.blind', blind, { n: count(blind) }) };
  // One that no longer reads is not a trouble of the family, read by others: it is told before « nothing to do », as its count is beside it.
  const left = [...(chosen ? [chosen] : []), ...families.filter((f) => f !== chosen)].map((f) => ({ f, r: behind((f.readers ?? []).filter((r) => r.stopped && (r.age_s ?? 0) >= 300)) })).find((x) => x.r);
  if (left) {
    names.push(left.r!.group);
    return { texte: t('fboard.advice.left', { family: left.f.name, group: left.r!.group }), family: left.f.name };
  }
  const orphans = families.filter((f) => f.teams === 0).length;
  return { texte: orphans ? tn('fboard.advice.noTeam', orphans, { n: count(orphans) }) : t('fboard.advice.nothing') };
}

/** The state of the screen: green only when every topic of every family is read and measured. */
export function pillOf(families: FamilyFact[], stale: number | undefined, { t, tn }: Words): { niveau: 'ok' | 'warn' | 'bad' | 'mute'; texte: string } {
  if (stale !== undefined) return { niveau: 'warn', texte: t('fboard.pill.unreachable') };
  const bad = families.filter((f) => f.offline || redOf(f)).length;
  if (bad) return { niveau: 'bad', texte: tn('fboard.pill.act', bad, { n: count(bad) }) };
  const watched = families.filter((f) => AMBER.includes(f.topic_state)).length;
  if (watched) return { niveau: 'warn', texte: tn('fboard.pill.watch', watched, { n: count(watched) }) };
  const blind = sum(families, (f) => f.states?.unmeasured ?? (f.topic_state === 'unmeasured' ? f.topics : 0));
  return blind ? { niveau: 'mute', texte: tn('fboard.pill.blind', blind, { n: count(blind) }) } : { niveau: 'ok', texte: t('fboard.pill.sound') };
}
