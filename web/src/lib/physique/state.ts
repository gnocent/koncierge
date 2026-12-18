// v34 P z2: the state of the screens of the physical domain, and what to do about it, as pure functions (no clock, no format, no store).
// The text comes through `say` (the page gives `t` or `tn`); the keys below, prefix `phys.`, are the ones `lib/i18n/physique.ts` must hold.
// Where a v33 banner is replaced by a piece of advice, the advice keeps its `data-testid` (the broker and versions ones); the others are new.
import type { Etat, Niveau } from '../frame.svelte';
import type { ObjectLevel } from '../api/home';
import { levelOf } from '../level';

/** Says a key; `n` is given when the key has a one / other form (`tn`). */
export type Say = (key: string, params?: Record<string, string | number>, n?: number) => string;

type Advice = NonNullable<Etat['conseils']>[number];

const FIRST = 3;
/** The first ids of a list, then « +n ». */
const ids = (l: (string | number)[]): string => l.slice(0, FIRST).join(', ') + (l.length > FIRST ? ` +${l.length - FIRST}` : '');

/** What the home of a cluster says of itself. Ages arrive formatted. */
export interface HomeFacts {
  /** A past date is shown: no live advice applies (a reading cannot be old, a broker cannot be silent). */
  past: boolean;
  /** Nothing collected yet. */
  empty: boolean;
  /** The first reading is in progress (the issues known so far are early ones). */
  first: boolean;
  /** Problems of the list: in trouble (offline, under min ISR) and those to watch. */
  bad: number;
  warn: number;
  /** The reading is older than expected: its age, formatted. */
  stale?: { age: string };
  /** Brokers that do not answer, and how many the cluster has. */
  mute: number[];
  brokers: number;
  /** The agents of the cluster do not all answer (the cell `agents` of the health of Koncierge is late or partial). */
  agents?: boolean;
}

/** The state of the home: the verdict of the list of issues, the age of the reading, the brokers that do not answer. */
export function homeState(f: HomeFacts, say: Say): Etat {
  if (f.empty) return { niveau: 'mute', texte: say('phys.home.state.mute'), conseils: [{ texte: say('phys.home.advice.empty'), texteTestid: 'phys-home-empty' }] };
  const conseils: Advice[] = [];
  if (f.first) conseils.push({ texte: say('phys.home.advice.first'), texteTestid: 'phys-home-first' });
  const live = !f.past;
  const silent = live && f.brokers > 0 && f.mute.length >= f.brokers;
  if (live && f.stale) conseils.push({ texte: say('phys.home.advice.stale', { age: f.stale.age }), texteTestid: 'phys-home-stale' });
  if (live && f.mute.length) conseils.push({ texte: say('phys.home.advice.mute', { ids: ids(f.mute), n: f.mute.length }, f.mute.length), texteTestid: 'phys-home-mute' });
  if (live && f.agents) conseils.push({ texte: say('phys.home.advice.agents'), texteTestid: 'phys-home-agents' });
  if (f.bad) conseils.push({ texte: say('phys.home.advice.bad', { n: f.bad }, f.bad), texteTestid: 'phys-home-bad' });
  if (f.warn) conseils.push({ texte: say('phys.home.advice.warn', { n: f.warn }, f.warn), texteTestid: 'phys-home-warn' });
  if (!conseils.length) conseils.push({ texte: say('phys.home.advice.none'), texteTestid: 'phys-home-none' });
  const niveau: Niveau = silent ? 'mute' : f.bad ? 'bad' : f.warn || f.first || (live && (f.mute.length > 0 || f.stale || f.agents)) ? 'warn' : 'ok';
  return { niveau, texte: say(`phys.home.state.${niveau}`), conseils };
}

/** What a broker says of itself. */
export interface BrokerFacts {
  /** A past date is shown: the live advice (mute, stale) does not apply. */
  past: boolean;
  /** Fenced (isolé) from the cluster, or lost. */
  fenced: boolean;
  lost: boolean;
  /** The values are those of an older reading: when it stopped answering, formatted. */
  stale?: { at: string };
  /** The broker does not answer: since when and for how long, formatted. */
  mute?: { since: string; age?: string; values?: string };
  /** The level the server served for the broker: the pill reads it, the facts above only give the advice. */
  level?: ObjectLevel;
}

/** The banners of the v33 that the advice of a broker replaces: their `data-testid` stay (a lost broker has a new one). */
const BROKER_BANNER = { fenced: { testid: 'broker-fenced' }, lost: { testid: 'broker-lost' }, stale: { testid: 'broker-stale' }, mute: { testid: 'broker-mute-banner' } };

/** The state of a broker; its banners of the v33 keep their `data-testid` (`broker-fenced`, `broker-stale`, `broker-mute-banner`; a lost broker has `broker-lost`). */
export function brokerState(f: BrokerFacts, say: Say): Etat {
  const conseils: Advice[] = [];
  if (f.fenced) conseils.push({ texte: say('phys.broker.advice.fenced'), texteTestid: BROKER_BANNER.fenced.testid });
  else if (f.lost) conseils.push({ texte: say('phys.broker.advice.lost'), texteTestid: BROKER_BANNER.lost.testid });
  const live = !f.past && !f.lost;
  if (live && f.stale) conseils.push({ texte: say('phys.broker.advice.stale', { at: f.stale.at }), texteTestid: BROKER_BANNER.stale.testid });
  if (live && f.mute) conseils.push({ texte: say('phys.broker.advice.mute', { since: f.mute.since, age: f.mute.age ?? '', values: f.mute.values ?? '' }), texteTestid: BROKER_BANNER.mute.testid });
  if (!conseils.length) conseils.push({ texte: say('phys.broker.advice.none'), texteTestid: 'phys-broker-none' });
  const niveau: Niveau = levelOf({ level: f.level }).niveau;
  // The words: the isolated and the lost keep theirs, the stale values theirs; a level from another cause (a disk, a problem) uses the words of a place.
  const key = f.fenced ? 'phys.broker.state.fenced' : f.lost ? 'phys.broker.state.lost' : niveau === 'ok' || niveau === 'mute' || (niveau === 'warn' && live && f.stale) ? `phys.broker.state.${niveau}` : `phys.place.state.${niveau}`;
  return { niveau, texte: say(key), conseils };
}

/** What the reassignments say of themselves. */
export interface MovesFacts {
  /** Jobs running or paused. */
  running: number;
  /** Of them, paused. */
  paused: number;
  /** A cap on the rate or on the concurrency is set (formatted), on at least one running job. */
  capped?: string;
  /** Running jobs that move nothing for a while (their estimate says they stalled). */
  stalled: number;
  /** The cluster does not answer: the progress shown is the last one known. */
  mute: boolean;
}

/** The state of the reassignments: a silent source first, then a job that does not move, then caps left in place, then what is paused or running. */
export function movesState(f: MovesFacts, say: Say): Etat {
  const conseils: Advice[] = [];
  if (f.mute) conseils.push({ texte: say('phys.moves.advice.mute'), texteTestid: 'phys-moves-mute' });
  if (f.stalled) conseils.push({ texte: say('phys.moves.advice.stalled', { n: f.stalled }, f.stalled), texteTestid: 'phys-moves-stalled' });
  if (f.capped) conseils.push({ texte: say('phys.moves.advice.capped', { cap: f.capped }), texteTestid: 'phys-moves-capped' });
  if (f.paused) conseils.push({ texte: say('phys.moves.advice.paused', { n: f.paused }, f.paused), texteTestid: 'phys-moves-paused' });
  if (!conseils.length) conseils.push(f.running ? { texte: say('phys.moves.advice.running', { n: f.running }, f.running), texteTestid: 'phys-moves-running' } : { texte: say('phys.moves.advice.none'), texteTestid: 'phys-moves-none' });
  const niveau: Niveau = f.mute ? 'mute' : f.stalled ? 'bad' : f.capped || f.paused ? 'warn' : 'ok';
  const texte = f.running ? say(`phys.moves.state.${niveau}`, { n: f.running }, f.running) : say('phys.moves.state.idle');
  return { niveau, texte, conseils };
}

/** What the versions say of themselves. */
export interface VersionsFacts {
  /** Distinct versions among the brokers read. */
  versions: number;
  /** Since when the versions are mixed, formatted (empty when not known). */
  mixedSince?: string;
  /** Brokers that could not be read (partial reading). */
  unread: number;
  /** The reading is older than expected: the time of the last one and its age, formatted. */
  stale?: { at: string; age: string };
  /** Nothing is read at all. */
  unreadable: boolean;
  /** When the cluster last answered, formatted (the reading is then unreadable « since »). */
  lastContact?: string;
  /** The history before the period is incomplete. */
  partial?: boolean;
}

/** The banners of the v33 that the advice of the versions replaces: their `data-testid` stay. */
const VERSIONS_BANNER = { unreadable: { testid: 'versions-unreadable' }, stale: { testid: 'versions-stale' }, partial: { testid: 'versions-partial' } };

/** The state of the versions; the v33 `versions-unreadable`, `versions-stale` and `versions-partial` keep their `data-testid` on their advice. */
export function versionsState(f: VersionsFacts, say: Say): Etat {
  if (f.unreadable) {
    const texte = f.lastContact ? say('phys.versions.advice.unreadable.last', { at: f.lastContact }) : say('phys.versions.advice.unreadable');
    return { niveau: 'mute', texte: say('phys.versions.state.mute'), conseils: [{ texte, texteTestid: VERSIONS_BANNER.unreadable.testid }] };
  }
  const conseils: Advice[] = [];
  if (f.stale) conseils.push({ texte: say('phys.versions.advice.stale', { at: f.stale.at, age: f.stale.age }), texteTestid: VERSIONS_BANNER.stale.testid });
  if (f.unread) conseils.push({ texte: say('phys.versions.advice.partial', { n: f.unread }, f.unread), texteTestid: VERSIONS_BANNER.partial.testid });
  if (f.partial) conseils.push({ texte: say('phys.versions.advice.history'), ...(f.unread ? {} : { texteTestid: VERSIONS_BANNER.partial.testid }) });
  if (f.versions > 1) conseils.push({ texte: say('phys.versions.advice.mixed', { n: f.versions, since: f.mixedSince ?? '' }), texteTestid: 'phys-versions-mixed' });
  if (!conseils.length) conseils.push({ texte: say('phys.versions.advice.none'), texteTestid: 'phys-versions-none' });
  const niveau: Niveau = f.stale ? 'mute' : f.unread || f.partial || f.versions > 1 ? 'warn' : 'ok';
  return { niveau, texte: say(`phys.versions.state.${niveau}`), conseils };
}

/** What the gaps between brokers say of themselves. */
export interface SpreadFacts {
  /** Brokers whose figure is not known (lost, or no agent). */
  offline: number[];
  /** Brokers whose figure is partial: the average is then « at least ». */
  partial: number;
  /** No broker has a figure for this measure. */
  none: boolean;
}

/** The state of the gaps: no figure at all, then a partial average, then brokers missing from it. */
export function spreadState(f: SpreadFacts, say: Say): Etat {
  if (f.none) return { niveau: 'mute', texte: say('phys.spread.state.mute'), conseils: [{ texte: say('phys.spread.advice.nofigure'), texteTestid: 'phys-spread-nofigure' }] };
  const conseils: Advice[] = [];
  if (f.partial) conseils.push({ texte: say('phys.spread.advice.partial', { n: f.partial }, f.partial), texteTestid: 'phys-spread-partial' });
  if (f.offline.length) conseils.push({ texte: say('phys.spread.advice.offline', { ids: ids(f.offline), n: f.offline.length }, f.offline.length), texteTestid: 'phys-spread-offline' });
  if (!conseils.length) conseils.push({ texte: say('phys.spread.advice.ok'), texteTestid: 'phys-spread-ok' });
  const niveau: Niveau = f.partial || f.offline.length ? 'warn' : 'ok';
  return { niveau, texte: say(`phys.spread.state.${niveau}`), conseils };
}
