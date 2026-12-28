// The verdict, the figures, the pill and « what to do » of the alerts going on. Pure: the words are given, no Svelte, no DOM, no clock.
// A sentence names the object first, then what is wrong. Links are said by what they lead to: the screen gives the address.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { AlertCause, AlertSilence, AlertsNow, ChannelSetting, FollowedAlert } from '../../../lib/api/alerts';
import { objectOfAlert } from '../../../lib/alertKinds.ts';
import { channelLabel } from '../../../lib/alerts.ts';
import { shortDate, shortTime } from '../../../lib/format.ts';
import { when } from '../../../lib/groupSay.ts';
import type { t, tn } from '../../../lib/i18n';
import type { Etat } from '../../../lib/frame.svelte';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href'> & { testid: string };
export interface Advice { id: string; texte: string; /** The name of the object advised, said in bold. */ strong?: string; link?: 'channels' | 'health' | 'silences' }

interface Input {
  items: FollowedAlert[];
  summary: AlertsNow;
  silences: AlertSilence[];
  /** Null or empty: no channel is set. */
  channels: ChannelSetting[] | null;
  /** ms */
  now: number;
  words: Words;
}

const DAY = 86_400_000;
type Key = Parameters<typeof t>[0];
type Plural = Parameters<typeof tn>[0];

/** The hour, or the date past a day away: in a column or beside a name. */
export const atTime = (ms: number, now: number): string => (Math.abs(ms - now) > DAY ? shortDate(ms) : shortTime(ms));
/** The same in a sentence: the hour, after its day when it is not today. */
export const timeSaid = (ms: number, now: number): string => when(ms / 1000, now / 1000);

/** The one file system of a host an alert is about, named by its figure. */
export const diskNamed = (a: Pick<FollowedAlert, 'kind' | 'total' | 'measures'>): boolean => a.kind.startsWith('host_disk') && a.total <= 1 && !!a.measures?.[0]?.name;

/** Its name, or how many objects, or the name of its kind when it is about the cluster. */
export function objectSaid(a: Pick<FollowedAlert, 'kind' | 'object' | 'subject' | 'items' | 'total'> & { cluster?: string; measures?: FollowedAlert['measures'] }, { t, tn }: Words): string {
  const o = objectOfAlert(a);
  // A source that does not answer is about its cluster; its subject is the error.
  if (a.cluster && (a.kind === 'collection_failed' || a.kind === 'cluster_changed')) return a.cluster;
  // A disk is named by where it is, not by what happened to it.
  if (a.kind === 'log_dir_offline' && a.subject) return [t('anow.name.broker', { name: a.subject }), ...(a.items ?? [])].join(', ');
  if (diskNamed(a) && !o?.name) return a.measures![0].name;
  if (o?.name) return o.kind === 'broker' ? t('anow.name.broker', { name: o.name }) : o.name;
  if (o && o.kind !== 'cluster') return tn(`anow.objects.${o.kind}` as Plural, o.n);
  if (a.total > 1) return tn('anow.objects.cluster', a.total);
  return a.items?.[0] || a.subject || t(`alerts.kind.${a.kind}` as Key);
}

/** An alert inside a sentence: by its object, « l’alerte sur le broker 6 », or by what it says when it has none. */
function alertSaid(a: FollowedAlert, name: string, { t }: Words): string {
  if (name === t(`alerts.kind.${a.kind}` as Key)) return t('anow.todo.alertNamed', { name });
  const o = objectOfAlert(a);
  const broker = (o?.kind === 'broker' && !!o.name) || (a.kind === 'log_dir_offline' && !!a.subject);
  return t(broker ? 'anow.todo.alertOnBroker' : 'anow.todo.alertOn', { name });
}

/** An empty list says nothing is wrong only when it was judged: since when it was not, if a source is mute or the read failed. */
export function unjudged({ mute, failed, readAt, now }: { mute: { age_ms: number }[]; failed: boolean; readAt: number; now: number }, { t }: Words): string | undefined {
  if (mute.length) {
    if (mute.some((c) => c.age_ms < 0)) return t('anow.unjudged.never');
    return t('anow.unjudged', { time: timeSaid(now - Math.max(...mute.map((c) => c.age_ms)), now) });
  }
  return failed ? t('anow.unjudged', { time: timeSaid(readAt, now) }) : undefined;
}

/** The root in words, its object then what happened to it. */
function downSaid(c: AlertCause, words: Words): string {
  const { t } = words;
  const { kind, name, n } = c.object;
  if (name && c.kind === 'broker_mute') return t('anow.down.broker_mute', { name });
  if (name && (kind === 'broker' || kind === 'machine' || kind === 'rack')) return t(`anow.down.${kind}`, { name });
  if (kind === 'broker' && n > 1) return words.tn('anow.down.brokers', n);
  return t(`alerts.kind.${c.kind}` as Key);
}

function restart(c: AlertCause, words: Words): string {
  const { kind, name, n } = c.object;
  if (name && (kind === 'broker' || kind === 'machine' || kind === 'rack')) return words.t(`anow.todo.restart.${kind}`, { name });
  if (kind === 'broker' && n > 1) return words.tn('anow.todo.restart.brokers', n);
  return downSaid(c, words);
}

const troubled = (c: ChannelSetting) => !!(c.failing || c.failing_closed || c.capped);

export function topline({ items, summary: s, silences, channels, now, words }: Input): { verdict: Verdict; items: TopItem[]; etat: Etat; conseils: Advice[] } {
  const { t, tn } = words;
  const set = channels ?? [];
  const ill = set.filter((c) => c.failing || c.failing_closed);
  const first = items.find((a) => a.id === s.first);
  const cause = s.causes[0];
  const level = s.severe ? 'bad' : 'warn';

  // ── advice: a silence is always said first
  const conseils: Advice[] = [];
  const held = silences.filter((x) => x.until > now).sort((a, b) => a.until - b.until);
  // A silence with no object mutes everything: it is said before any other, to its latest end.
  const all = held.filter((x) => !x.object).at(-1);
  if (all && held.length > 1) {
    const why = all.reason ? ` (${all.reason})` : '';
    conseils.push({ id: 'silence', texte: tn('anow.silence.clusterMore', held.length - 1, { time: timeSaid(all.until, now), why }), link: 'silences' });
  } else if (held.length) {
    const [x] = held;
    const why = x.reason ? ` (${x.reason})` : '';
    const vars = { time: timeSaid(x.until, now), why };
    const texte = held.length > 1 ? t('anow.silence.many', { n: held.length, time: vars.time }) : x.object ? t('anow.silence.one', { ...vars, object: x.object }) : t('anow.silence.cluster', vars);
    conseils.push({ id: 'silence', texte, link: 'silences' });
  }

  if (!items.length && s.frozen) {
    const { at } = s.frozen;
    const nom = at === undefined ? t('anow.unjudged.never') : t('anow.unjudged', { time: timeSaid(at, now) });
    conseils.push({ id: 'frozen', texte: t('anow.todo.frozen'), link: 'health' });
    return { verdict: { niveau: 'bad', nom, texte: '' }, items: [], etat: { niveau: 'mute', texte: nom }, conseils };
  }
  if (!items.length) {
    const quiet = set.length > 0 && !set.some(troubled);
    conseils.push({ id: 'sendings', texte: t(quiet ? 'anow.todo.quiet' : ill.length ? 'anow.todo.channels' : 'anow.todo.nothing'), ...(ill.length ? { link: 'channels' as const } : {}) });
    return { verdict: { niveau: 'ok', nom: t('anow.empty'), texte: t('anow.empty.text') }, items: [], etat: { niveau: 'ok', texte: t('anow.pill.none') }, conseils };
  }

  // ── verdict
  const verdict = ((): Verdict => {
    if (s.frozen) {
      const { at, of } = s.frozen;
      return { niveau: 'bad', nom: at === undefined ? t('anow.frozen.never') : t('anow.frozen', { time: timeSaid(at, now) }), texte: t(at === undefined ? 'anow.frozen.unread' : `anow.frozen.${of}`) };
    }
    if (!s.open) {
      const texte = [s.waiting ? t('anow.idle.waiting', { n: s.waiting }) : '', s.closing ? tn('anow.idle.closing', s.closing) : ''].filter(Boolean).join(', ');
      return { niveau: 'note', nom: t('anow.idle'), texte };
    }
    if (!cause) return { niveau: level, nom: tn('anow.open', s.open), texte: s.severe ? t('anow.severeOf', { n: s.severe }) : t('anow.noneSevere') };
    const others = s.causes.length > 1 ? { bulle: tn('anow.causes', s.causes.length - 1) } : {};
    if (cause.end !== undefined) return { niveau: level, nom: tn('anow.open', s.open), texte: t('anow.closedCause', { what: downSaid(cause, words) }), ...others };
    return { niveau: level, nom: t('anow.since', { what: downSaid(cause, words), time: timeSaid(cause.at, now) }), texte: tn('anow.followers', cause.followers), ...others };
  })();

  // ── figures
  const tile = (id: string, valeur: string, libelle: string, niveau?: 'bad'): TopItem => ({ id, testid: `alerts-top-${id}`, valeur, libelle, ...(niveau ? { niveau } : {}) });
  const tiles: TopItem[] = [];
  if (s.open) tiles.push(tile('severe', t('anow.tile.severe', { n: s.severe }), tn('anow.tile.severe.of', s.open), s.severe ? 'bad' : undefined));
  if (s.untaken) {
    const named = first && !first.episode?.taken ? t('anow.tile.untaken.of', { name: objectSaid(first, words) }) : t('anow.tile.untaken.alone');
    tiles.push(tile('untaken', t('anow.tile.untaken', { n: s.untaken }), named, 'bad'));
  }
  if (s.silenced) {
    const hushed = items.filter((a) => a.silenced);
    tiles.push(tile('silenced', t('anow.tile.silenced', { n: s.silenced }), hushed.length === 1 ? objectSaid(hushed[0], words) : t('anow.tile.silenced.label')));
  }
  if (!set.length) tiles.push(tile('channel', t('anow.tile.noChannel'), t('anow.tile.noChannel.label'), 'bad'));
  else if (ill.length) {
    const missed = ill.reduce((n, c) => n + (c.failing?.not_reached ?? 0), 0);
    const closed = ill.reduce((n, c) => n + (c.failing_closed?.n ?? 0), 0);
    const name = ill.length > 1 ? t('anow.tile.channels', { n: ill.length }) : t('anow.tile.channel', { channel: channelLabel(ill[0].channel) });
    tiles.push(tile('channel', name, missed || !closed ? tn('anow.tile.missed', missed) : tn('anow.tile.missedClosed', closed), 'bad'));
  }

  const alerts = tn('anow.open', s.open);
  const etat: Etat = { niveau: s.open ? level : 'ok', texte: !s.open ? verdict.nom : s.untaken ? t('anow.pill.untaken', { alerts, n: s.untaken }) : alerts };

  // ── what to do
  const nobody = first && !first.episode?.taken && !first.silenced && !first.expected && first.episode ? objectSaid(first, words) : undefined;
  let relaunched: number | undefined;
  if (s.frozen) conseils.push({ id: 'frozen', texte: t('anow.todo.frozen'), link: 'health' });
  else {
    if (cause && cause.end === undefined) {
      relaunched = cause.episode;
      const who = items.find((a) => a.episode?.id === cause.episode)?.episode?.taken?.by;
      conseils.push({ id: 'cause', texte: who ? t('anow.todo.taken', { what: restart(cause, words), who }) : t('anow.todo.nobody', { what: restart(cause, words) }), ...(cause.object.name ? { strong: cause.object.name } : {}) });
    }
    if (first && nobody && first.episode?.id !== relaunched) conseils.push({ id: 'first', texte: t(relaunched === undefined ? 'anow.todo.start' : 'anow.todo.then', { alert: alertSaid(first, nobody, words) }), strong: nobody });
  }
  if (ill.length || !set.length) conseils.push({ id: 'channels', texte: t('anow.todo.channels'), link: 'channels' });
  return { verdict, items: tiles, etat, conseils };
}
