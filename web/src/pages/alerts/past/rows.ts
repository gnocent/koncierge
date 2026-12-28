// The episode chosen in the history and what its detail says of it. Pure: the words are given, no Svelte, no DOM, no clock.
import type { AlertEpisode, AlertsPast } from '../../../lib/api/alerts';
import { channelLabel } from '../../../lib/alerts.ts';
import { measureSaid } from '../../../lib/alertMeasure.ts';
import { objectOfAlert } from '../../../lib/alertKinds.ts';
import { atTime, diskNamed, timeSaid, type Words } from '../now/top.ts';
import { kindName, objectName } from './lanes.ts';

/** With none chosen: the cause of the moment, else the gravest, one still open first. */
export function defaultEpisode(episodes: AlertEpisode[], summary?: AlertsPast): AlertEpisode | undefined {
  const cause = episodes.find((e) => e.id === summary?.cause?.episode);
  const rank = (e: AlertEpisode) => (e.severity === 'severe' ? 2 : 0) + (e.closed ? 0 : 1);
  return cause ?? [...episodes].sort((a, b) => rank(b) - rank(a) || b.opened - a.opened)[0];
}

/** The object of an episode in words; the kind of the alert when it bears on the cluster. */
export const nameOf = (e: AlertEpisode, words: Words): string => ((objectOfAlert(e)?.kind ?? 'cluster') !== 'cluster' || (e.kind === 'log_dir_offline' && e.subject) || diskNamed(e) ? objectName(e, words) : kindName(e, words));

export function measureOf(e: AlertEpisode, now: number, words: Words): string {
  const said = measureSaid({ kind: e.kind, total: e.total, measures: e.measures }, nameOf(e, words), now, words);
  const text = said.measured ? said.text : kindName(e, words);
  return e.at_worst ? `${text}, ${words.t('apast.worst')}` : text;
}

/** How it ended, at the date the period is judged at. */
export function issueOf(e: AlertEpisode, now: number, past: boolean, { t }: Words): string {
  if (!e.closed) return t(past ? 'apast.issue.openAt' : 'apast.sign.open');
  const how = e.closed_by === 'rule_cut' ? t('al.out.cut') : e.closed_by === 'end_unknown' ? t('al.out.unknownEnd') : e.resolved_alone ? t('apast.alone') : t('apast.issue.closed', { time: timeSaid(e.closed, now) });
  return e.seen.length ? how : `${how}, ${t('apast.unseen')}`;
}

/** What it follows: the object of its cause, or only « at the same moment ». */
export function followsSaid(e: AlertEpisode, episodes: AlertEpisode[], words: Words): string {
  if (!e.follows) return '–';
  if (e.follows.how === 'time') return words.t('apast.sign.time');
  const cause = episodes.find((x) => x.id === e.follows!.episode);
  return cause ? nameOf(cause, words) : words.t('apast.sign.established');
}

export interface Fact {
  label: string;
  value: string;
  tone?: 'bad';
  /** Wraps instead of being cut. */
  whole?: boolean;
}

/** How a date and a length are written, in the zone and the language of the person. */
export interface Stamp {
  at: (ms: number) => string;
  for: (ms: number) => string;
}

/** Both dates of an episode and how long it lasted, or has lasted at the date judged. */
export const lasted = (e: AlertEpisode, now: number, stamp: Stamp, { t }: Words): string =>
  `${stamp.at(e.opened)} → ${e.closed ? stamp.at(e.closed) : t('al.band.open')} (${stamp.for((e.closed || now) - e.opened)})`;

export const seenBy = (e: AlertEpisode, { t }: Words): string => e.seen.map((s) => s.user).join(', ') || t('apast.unseen');

/** A cause says what it brought; any other episode says its own course. */
export function factsOf(e: AlertEpisode, episodes: AlertEpisode[], now: number, past: boolean, words: Words, stamp: Stamp = { at: (ms) => atTime(ms, now), for: () => '' }): Fact[] {
  const { t } = words;
  const fact = (label: Parameters<typeof t>[0], value: string, tone?: 'bad'): Fact => ({ label: t(label), value, ...(tone ? { tone } : {}) });
  const told = e.deliveries.filter((d) => d.first > 0).map((d) => channelLabel(d.channel));
  const sent = fact('apast.fact.sent', told.join(', ') || t('apast.fact.notSent'));
  const taken = fact('apast.fact.taken', e.taken ? `${e.taken.by}, ${atTime(e.taken.at, now)}` : '–');
  const opened = { ...fact('apast.fact.opened', lasted(e, now, stamp, words)), whole: true };
  const seen = { ...fact('apast.fact.seen', seenBy(e, words)), whole: true };
  const followers = episodes.filter((x) => x.follows?.episode === e.id);
  if (followers.length) {
    const all = [e, ...followers];
    const groups = followers.filter((x) => x.object?.kind === 'group').length;
    const open = all.filter((x) => !x.closed).length;
    return [
      fact('apast.fact.first', atTime(Math.min(...all.map((x) => x.opened)), now)),
      fact('apast.fact.on', String(all.length - groups)),
      fact('apast.fact.groups', String(groups)),
      sent,
      taken,
      opened,
      seen,
      fact(past ? 'apast.fact.openAt' : 'apast.fact.open', t('apast.fact.of', { n: open, of: all.length }), open ? 'bad' : undefined),
    ];
  }
  return [
    { ...fact('apast.fact.measure', measureOf(e, now, words)), whole: true },
    opened,
    { ...fact('apast.fact.issue', issueOf(e, now, past, words), e.closed ? undefined : 'bad'), whole: true },
    sent,
    taken,
    seen,
    ...(e.follows ? [fact('apast.fact.follows', followsSaid(e, episodes, words))] : []),
  ];
}

export interface Line {
  /** The episode the line stands for: the latest of those it adds up. */
  e: AlertEpisode;
  name: string;
  measure: string;
  times: number;
  follows: string;
}

/** The lines of the table: the episodes of one object, one kind and one way of ending are one line, with how many times. */
export function tableLines(episodes: AlertEpisode[], all: AlertEpisode[], now: number, words: Words): Line[] {
  const by = new Map<string, Line>();
  for (const e of [...episodes].sort((a, b) => b.opened - a.opened)) {
    const name = nameOf(e, words);
    const key = [name, kindName(e, words), e.follows?.how, !e.closed, e.resolved_alone, e.taken?.by].join('|');
    const line = by.get(key);
    if (line) line.times++;
    else by.set(key, { e, name, measure: measureOf(e, now, words), times: 1, follows: followsSaid(e, all, words) });
  }
  return [...by.values()];
}

export type LineSort = 'object' | 'measure' | 'severity' | 'times' | 'opened' | 'issue' | 'taken' | 'follows';

/** By default the open ones first, then the gravest, then the latest. */
export function sortLines(lines: Line[], sort: LineSort, down: boolean): Line[] {
  const rank = (l: Line) => (l.e.severity === 'severe' ? 2 : l.e.severity === 'warn' ? 1 : 0);
  const key: Record<LineSort, (l: Line) => string | number> = {
    object: (l) => l.name,
    measure: (l) => l.measure,
    severity: rank,
    times: (l) => l.times,
    opened: (l) => l.e.opened,
    issue: (l) => (l.e.closed ? l.e.closed : Number.MAX_SAFE_INTEGER),
    taken: (l) => l.e.taken?.by ?? '',
    follows: (l) => l.follows,
  };
  const of = key[sort];
  return [...lines].sort((a, b) => {
    const [x, y] = [of(a), of(b)];
    const c = typeof x === 'number' && typeof y === 'number' ? x - y : String(x).localeCompare(String(y));
    return (down ? -c : c) || rank(b) - rank(a) || b.e.opened - a.e.opened;
  });
}
