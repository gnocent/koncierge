// v34 D1 z2: the state of the Topics list and of a topic, and what to do about it, as pure functions (no clock, no format, no store).
// The text comes through `say` (the page gives `t` or `tn`), so the keys below are the ones the i18n domain file must hold.
import type { Etat, Niveau } from '../frame.svelte';
import type { TopicRow } from '../api/topics';
import { worstLevel } from '../level.ts';

/** Says a key; `n` is given when the key has a one / other form (`tn`). */
export type Say = (key: string, params?: Record<string, string | number>, n?: number) => string;

type Advice = NonNullable<Etat['conseils']>[number];

/** What a list holds, in the words of its state: the names, never the rows. */
export interface ListFacts {
  total: number;
  /** In trouble: offline, under min ISR or under-replicated partitions. */
  faulty: string[];
  /** Written to but read by no group (a technical topic never counts, nor one nothing was ever written to). */
  unread: string[];
  /** How many topics are in trouble / unread when the names are only the first ones of a longer list. */
  faultyN?: number;
  unreadN?: number;
  /** The source does not answer: the figures shown are the last known ones. */
  mute: boolean;
  /** The worst level served among the rows (`levelOf`): what colours the list; absent, `ok`. */
  worst?: Niveau;
  /** The worst level served among the rows with under-replicated, under-min-ISR or offline partitions (the tile « under-replicated »): none, `ok`; a row without a level, `mute`. */
  underWorst?: Niveau;
}


export const isFaulty = (r: Pick<TopicRow, 'offline' | 'under_min_isr' | 'under_replicated'>): boolean => r.offline > 0 || r.under_min_isr > 0 || r.under_replicated > 0;
export const isUnread = (r: Pick<TopicRow, 'internal' | 'readers' | 'never_written'>): boolean => !r.internal && !r.never_written && !(r.readers && r.readers > 0);

/** The facts of a list of rows; `mute` is whether the source is silent. */
export function listFacts(rows: Pick<TopicRow, 'level' | 'name' | 'internal' | 'offline' | 'under_min_isr' | 'under_replicated' | 'readers' | 'never_written'>[], mute = false): ListFacts {
  return { total: rows.length, faulty: rows.filter(isFaulty).map((r) => r.name), unread: rows.filter(isUnread).map((r) => r.name), mute, worst: worstLevel(rows), underWorst: worstLevel(rows.filter(isFaulty)) };
}

const FIRST = 3;
const names = (l: string[], n = l.length) => l.slice(0, FIRST).join(', ') + (n > FIRST ? ` +${n - FIRST}` : '');

/** The state of the list and its advice: a silent source first (the rest is then stale), then topics in trouble, then topics nobody reads. */
export function listState(f: ListFacts, say: Say): Etat {
  const conseils: Advice[] = [];
  const faulty = f.faultyN ?? f.faulty.length;
  const unread = f.unreadN ?? f.unread.length;
  if (f.mute) conseils.push({ texte: say('donnees.topics.advice.mute'), texteTestid: 'topics-advice-mute' });
  if (faulty) conseils.push({ texte: say('donnees.topics.advice.faulty', { names: names(f.faulty, faulty), n: faulty }, faulty), texteTestid: 'topics-advice-faulty' });
  if (unread) conseils.push({ texte: say('donnees.topics.advice.unread', { names: names(f.unread, unread), n: unread }, unread), texteTestid: 'topics-advice-unread' });
  if (!conseils.length) conseils.push({ texte: say('donnees.topics.advice.none'), texteTestid: 'topics-advice-none' });
  // The colour is the level the server served (an unread topic is advice, not a level); the words say why.
  const niveau: Niveau = f.mute ? 'mute' : (f.worst ?? 'ok');
  const texte = f.mute ? say('donnees.topics.state.mute') : faulty ? say('donnees.topics.state.faulty', { n: faulty }, faulty) : unread ? say('donnees.topics.state.unread', { n: unread }, unread) : say('donnees.topics.state.ok');
  return { niveau, texte, conseils };
}

/** The identifiers of the three v33 banners, which the advice keeps. */
const BANNER = { tour: { testid: 'topic-tour' }, leaderless: { testid: 'topic-leaderless' }, future: { testid: 'topic-future' } };

/** What a topic says of itself. Texts that need a format (a time) arrive formatted. */
export interface TopicFacts {
  /** A past date is shown: the live banners (tour, leaderless, future) do not apply. */
  past: boolean;
  /** The source is silent: since when, formatted; `''` when the age is unknown. */
  mute?: { since: string };
  /** First reading of the timestamps in progress. */
  tour?: { read: number; total: number; eta: string };
  /** Partitions without a leader, with when the newest timestamp was read (formatted) if known. */
  leaderless: { id: number; readAt?: string }[];
  /** Partitions that hold a message dated in the future. */
  future: number[];
  /** The level served for the topic (`levelOf`): the one colour of the pill, in the list and on the page. */
  level?: Niveau;
}

/** The state of a topic and its advice; the three v33 banners keep their `data-testid`. */
export function topicState(f: TopicFacts, say: Say): Etat {
  const conseils: Advice[] = [];
  if (f.mute) conseils.push({ texte: say('topic.advice.mute', { since: f.mute.since }), texteTestid: 'topic-mute' });
  if (!f.past) {
    if (f.tour) conseils.push({ texte: say('topic.tour', { read: f.tour.read, total: f.tour.total, eta: f.tour.eta }, f.tour.read), texteTestid: BANNER.tour.testid });
    if (f.leaderless.length) {
      const read = f.leaderless[0].readAt ? say('topic.leaderless.read', { h: f.leaderless[0].readAt }) : '';
      conseils.push({ texte: say('topic.leaderless', { p: f.leaderless.map((x) => x.id).join(', '), read }, f.leaderless.length), texteTestid: BANNER.leaderless.testid });
    }
    if (f.future.length) conseils.push({ texte: say('topic.advice.future', { p: f.future.join(', ') }, f.future.length), texteTestid: BANNER.future.testid });
  }
  const niveau: Niveau = f.mute ? 'mute' : (f.level ?? 'mute');
  const texte = say(`topic.state.${niveau}`);
  if (!conseils.length) conseils.push({ texte: say('topic.advice.none'), texteTestid: 'topic-advice-none' });
  return { niveau, texte, conseils };
}
