// The answer and the figures at the head of the History tab of a broker: the first case that applies. Pure: the words are given, no
// Svelte, no DOM, no clock. A figure that is not known is a dash with its reason, never 0. Instants in milliseconds.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { BrokerChange, BrokerChanges } from '../../../lib/api/health';
import { bytes } from '../../../lib/format.ts';
import { about, count, DASH, date, endedAt, hour, when as since } from '../../../lib/groupSay.ts';
import { changeSay, percent, type Words } from './pills.ts';

export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

/** A series over the period: its first and last known values, and its highest. */
export interface Ends { was: number | null; now: number | null; most: number | null }

/** The server tells the newest first; the screen reads in time. */
export const oldestFirst = (changes: readonly BrokerChange[]): BrokerChange[] => [...changes].sort((a, b) => a.from - b.from);

/** The broker is absent, at the date of the screen: since its last stop without a return, else since it was last read. */
export function lostOf(broker: { lost: boolean; fenced?: boolean; stale_since?: number }, changes: readonly BrokerChange[]): TopInput['lost'] {
  if (!broker.lost || broker.fenced) return null;
  return { since: oldestFirst(changes).reverse().find((c) => c.kind === 'stop' && c.to === undefined)?.from ?? broker.stale_since ?? null };
}

export interface TopInput {
  /** Null when the changes could not be read. */
  changes: BrokerChanges | null;
  from: number;
  to: number;
  /** The first capture kept of the cluster, ms: nothing is said of what comes before. */
  began?: number;
  /** The broker is absent; `since` when it is known. */
  lost: { since: number | null } | null;
  written: number | null;
  read: number | null;
  estimated: boolean;
  leaders: Ends;
  replicas: Ends;
  isr: Ends;
  /** The share of the fullest directory, 0 to 1. */
  disk: Ends;
  /** The size of that directory in bytes, and its name when the broker has several. */
  size: number | null;
  dir: string | null;
  limits: { warn: number; bad: number };
  words: Words;
  /** The changes or the series on screen are those of an older reading, made then. */
  stale?: number | null;
  /** A reading failed with nothing kept from before: a calm period is not said. */
  unread?: boolean;
}

const DAY = 86_400_000;

export function topline(i: TopInput): { verdict: Verdict; items: TopItem[] } {
  const { t, tn } = i.words;
  const { changes, lost, to } = i;
  const from = Math.min(to, Math.max(i.from, i.began ?? 0));
  const period = about((to - from) / 1000);
  const long = to - from > 1.5 * DAY;
  // A change may have begun before the period, and a broker be lost for days: the hour of another day is said with its day.
  const when = (ms: number) => (long ? t('bpast.top.on', { date: date(ms / 1000) }) : endedAt(ms / 1000, to / 1000));
  const clock = (ms: number) => since(ms / 1000, to / 1000);
  const list = oldestFirst(changes?.changes ?? []);
  const last = list.at(-1);
  // What the reading does not reach is not calm.
  const stale = i.stale ?? null;
  const whole = stale === null && !i.unread && !!changes && !changes.partial && changes.pending_from === undefined && !(changes.reach_from !== undefined && changes.reach_from > from);

  const verdict = ((): Verdict => {
    if (lost) return { niveau: 'bad', nom: lost.since === null ? t('bpast.top.lost') : t('bpast.top.lostSince', { time: long ? date(lost.since / 1000) : clock(lost.since) }), texte: t('bpast.top.notBack') };
    const full = [...list].reverse().find((c) => c.kind === 'disk');
    if (full) {
      return { niveau: 'warn', nom: t('bpast.top.disk', { p: percent(full.limit ?? i.limits.warn) }), texte: t(list.every((c) => c.kind === 'disk') && whole ? 'bpast.top.diskOnly' : 'bpast.top.diskAt', { when: when(full.from) }) };
    }
    if (!changes) return { niveau: 'mute', nom: t('bpast.top.unread'), texte: '' };
    if (last) {
      const n = changes.total;
      const counted = changes.partial ? t('bpast.top.atLeast', { n: count(n) }) : count(n);
      return { niveau: 'mute', nom: tn('bpast.top.changes', n, { count: counted, d: period }), texte: t(n > 1 ? 'bpast.top.latest' : 'bpast.top.only', { when: last.before ? t(long ? 'bpast.top.beforeOn' : 'bpast.top.beforeAt', { date: date(last.from / 1000), time: clock(last.from) }) : when(last.from), what: changeSay(last, i.words).words }) };
    }
    if (!whole) return { niveau: 'mute', nom: t('bpast.top.noneSeen'), texte: stale === null ? t('bpast.top.partial') : t('bpast.top.readAt', { time: hour(stale / 1000) }) };
    return { niveau: 'ok', nom: t('bpast.top.calm'), texte: t('bpast.top.calmWhy', { d: period }) };
  })();

  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    id, testid: `broker-past-${id}`, libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, bulle: t('bpast.top.notMeasured'), niveau: undefined } : {}),
  });
  const speed = (v: number) => `${i.estimated ? '≈ ' : ''}${bytes(v)}/s`;
  const signed = (v: number, say: (n: number) => string) => `${v > 0 ? '+' : '−'}${say(Math.abs(v))}`;

  const written = lost
    ? tile('written', t('bpast.top.nothing'), lost.since === null ? t('bpast.top.nothingAny') : t('bpast.top.nothingSince', { time: clock(lost.since) }))
    : tile('written', i.written === null ? null : speed(i.written), i.written === null ? t('bpast.top.writtenNone') : i.read === null ? t('bpast.top.writtenNoRead') : t('bpast.top.written', { read: speed(i.read) }));

  const leadersSay = (n: number) => tn('bpast.top.leaders', n, { n: count(n) });
  const stops = list.filter((c) => c.kind === 'stop');
  const led = stops.at(-1)?.led?.count ?? i.leaders.was;
  const { was, now } = i.leaders;
  const leaders = lost
    ? tile('leaders', leadersSay(0), led === null || led === undefined ? t('bpast.top.leadersLabel') : t('bpast.top.leadersInstead', { n: count(led) }))
    : tile('leaders', now === null ? null : leadersSay(now), now === null || was === null ? t('bpast.top.leadersLabel')
      : now < was ? t('bpast.top.leadersWas', { n: count(was) })
      // Back is said only when their return is known: a period may begin during a stop.
      : stops.at(-1)?.led_at !== undefined ? t('bpast.top.leadersBack')
      : stops.at(-1)?.led && now < stops.at(-1)!.led!.count ? t('bpast.top.leadersInstead', { n: count(stops.at(-1)!.led!.count) })
      : now === was ? t('bpast.top.leadersSame') : t('bpast.top.leadersWas', { n: count(was) }));

  const grown = changes?.window.replicas_delta ?? (i.replicas.now === null || i.replicas.was === null ? null : i.replicas.now - i.replicas.was);
  const moved = list.some((c) => c.kind === 'moved');
  const replicas = tile(
    'replicas',
    i.replicas.now === null ? null : tn('bpast.top.replicas', i.replicas.now, { n: count(i.replicas.now) }),
    grown ? t('bpast.top.moved', { v: signed(grown, count), d: period }) : whole && !moved ? t('bpast.top.unmoved', { d: period }) : t('bpast.top.hosted'),
  );

  const most = changes?.window.isr_max ?? i.isr.most;
  const behind = i.isr.now;
  const out = tile(
    'out',
    behind === null ? null : tn('bpast.top.replicas', behind, { n: count(behind) }),
    lost || behind === null ? t('bpast.top.out') : most !== null && most > behind ? t('bpast.top.outMost', { n: count(most) }) : behind === 0 && whole ? t('bpast.top.outNone', { d: period }) : t('bpast.top.out'),
    { niveau: behind ? (lost ? 'bad' : 'warn') : undefined },
  );

  const v = i.disk.now;
  const delta = changes?.window.disk_delta ?? (v === null || i.disk.was === null || i.size === null ? null : (v - i.disk.was) * i.size);
  const disk = tile(
    'disk',
    v === null ? null : percent(v),
    delta !== null && i.size !== null && Math.abs(delta) > i.size * 0.01 ? t('bpast.top.diskMore', { v: signed(delta, bytes) }) : i.dir ? t('bpast.top.diskDir', { dir: i.dir }) : t('bpast.top.diskOwn'),
    { niveau: v === null ? undefined : v >= i.limits.bad ? 'bad' : v >= i.limits.warn ? 'warn' : undefined },
  );

  return { verdict, items: [written, leaders, replicas, out, disk] };
}

export type ReadTimes = Record<string, number>;

/** When each value shown was read; `stale` is the oldest of those kept after a failed reading, null when none is. */
export function readTimes(results: Record<string, PromiseSettledResult<unknown>>, kept: object | null, before: ReadTimes, now: number): { times: ReadTimes; stale: number | null } {
  const times: ReadTimes = {};
  const old: number[] = [];
  for (const [name, r] of Object.entries(results)) {
    if (r.status === 'fulfilled') times[name] = now;
    else if ((kept as Record<string, unknown> | null)?.[name] != null) old.push((times[name] = before[name]));
  }
  return { times, stale: old.length ? Math.min(...old) : null };
}

/** A reading cut off after a first one leaves what was read then: it is as old as that. */
export const staleOf = (stale: number | null, failed: boolean, readAt: number): number | null => stale ?? (failed ? readAt : null);

type Values<R> = { [K in keyof R]: R[K] extends PromiseSettledResult<infer V> ? V | null : never };

/** Every reading of the tab, put over what was kept: none can be left out of the age of the screen, and `unread` names those that failed with nothing to show. */
export function keepRead<R extends Record<string, PromiseSettledResult<unknown>>>(results: R, kept: object | null, before: ReadTimes, now: number): { values: Values<R>; times: ReadTimes; stale: number | null; unread: (keyof R & string)[] } {
  const old = (kept ?? {}) as Record<string, unknown>;
  const values = Object.fromEntries(Object.entries(results).map(([name, r]) => [name, r.status === 'fulfilled' ? r.value : (old[name] ?? null)])) as Values<R>;
  const unread = Object.keys(results).filter((name) => results[name].status === 'rejected' && old[name] == null);
  return { values, ...readTimes(results, kept, before, now), unread };
}
