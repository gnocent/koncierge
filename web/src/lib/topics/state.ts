// The state of a topic and what to do about it, and the topics without a reader for the band, as pure functions (no clock, no format, no store).
// The text comes through `say` (the page gives `t` or `tn`), so the keys below are the ones the i18n domain file must hold.
import type { Etat, Niveau } from '../frame.svelte';
import type { TopicRow } from '../api/topics';
import { stateKey, TOPIC_STATES, type TopicStateCode } from '../topicState.ts';

/** Says a key; `n` is given when the key has a one / other form (`tn`). */
export type Say = (key: string, params?: Record<string, string | number>, n?: number) => string;

type Advice = NonNullable<Etat['conseils']>[number];

/** The topics without a reader for the band, from the page asked with `readers=none` and any page of the list: none where the server does not know (no row says `no_reader`: groups not read), never a 0. */
export function bandUnread(none: { total: number; items?: TopicRow[] | null } | undefined, any: { items?: TopicRow[] | null } | undefined): { total: number; names: string[] } | undefined {
  if (!none || (!none.total && !(any?.items ?? []).some((r) => r.no_reader !== undefined))) return undefined;
  return { total: none.total, names: (none.items ?? []).slice(0, 2).map((r) => r.name) };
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
  /** The state served for the topic: its word and colour are those of the list, where `level` ignores what is read late. */
  state?: TopicStateCode;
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
  const served = f.mute ? undefined : f.state;
  const niveau: Niveau = f.mute ? 'mute' : served ? TOPIC_STATES[served].niveau : (f.level ?? 'mute');
  const texte = say(served ? stateKey(served) : `topic.state.${niveau}`);
  if (!conseils.length) conseils.push({ texte: say('topic.advice.none'), texteTestid: 'topic-advice-none' });
  return { niveau, texte, conseils };
}
