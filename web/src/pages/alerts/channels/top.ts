// What the screen of the channels says: the state of each channel, the verdict, the five figures, the pill and the one thing to do.
// Pure: the words and the formats of the dates are given.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { t, tn } from '../../../lib/i18n';
import { GRAVITIES, RANK, type Channel, type Screen } from './read.ts';
import type { EventSeverity } from '../../../lib/api/alerts';

export interface Words {
  t: typeof t;
  tn: typeof tn;
  /** The hour and the date of a time in ms. */
  hour: (ms: number) => string;
  day: (ms: number) => string;
}
export type TopItem = Omit<Indicateur, 'href'>;

export const nameOf = (c: { team?: string; setting: { kind: string } }, { t }: Pick<Words, 't'>): string => c.team ?? t(c.setting.kind === 'webhook' ? 'chan.name.webhook' : 'chan.name.mail');
/** The name of a channel of which only the identifier is known (`mail`, `webhook`, `team:sales:mail`). */
export function namedOf(id: string, words: Pick<Words, 't'>): string {
  const m = /^(?:team:(.+):)?(webhook|mail)$/.exec(id);
  return m ? nameOf({ team: m[1], setting: { kind: m[2] } }, words) : id;
}

const sameDay = (a: number, b: number) => new Date(a).toDateString() === new Date(b).toDateString();

export interface Said {
  head: string;
  /** What goes with it, each on its own: what waits and what is given up are never added. */
  more: string[];
}

/** When a channel that failed sends again: « reparti à 20:44 », the day instead of the hour when it is not today. */
export function backWords(c: Channel, f: Screen, { t, hour, day }: Words): string {
  const at = c.last ?? f.at;
  return sameDay(at, f.at) ? t('chan.state.restarted', { at: hour(at) }) : t('chan.state.restartedOn', { at: day(at) });
}

/** The foot of who receives: a channel that sends again says its last send there, what it gave up is said at its head. */
export function receivedWords(c: Channel, f: Screen, words: Words): { text: string; warn: boolean } {
  const kind = c.kind === 'restarted' ? 'sent' : c.kind;
  return { text: stateWords({ ...c, kind }, f, words).head, warn: c.tone === 'warn' && c.kind !== 'restarted' };
}

/** What is said of a channel; `clusters`: those the caller operates, when they are not the whole fleet. */
export function stateWords(c: Channel, f: Screen, words: Words): Said {
  const { t, tn, hour, day } = words;
  const today = (at: number) => sameDay(at, f.at);
  const said = (head: string, more: string[] = []): Said => ({ head, more });
  const scope = f.out?.scope;
  // A common channel also serves the clusters the caller does not see.
  const some = c.tone === 'ok' && !c.team && scope && !scope.all ? [tn('chan.clusters', scope.clusters)] : [];
  const failing = c.out?.failing;
  switch (c.kind) {
    case 'unread':
      return said(t('chan.state.unread'));
    case 'failing':
    case 'given_up': {
      const more = [c.waiting ? tn('chan.waiting', c.waiting) : '', c.givenUp ? tn('chan.givenUp', c.givenUp) : '', c.lost ? tn('chan.lost', c.lost) : ''];
      if (c.kind === 'failing' && failing?.tries !== undefined) {
        const vars = { tries: failing.tries, max: failing.max ?? failing.tries };
        more.push(failing.next ? t('chan.state.retry', { ...vars, at: hour(failing.next) }) : t('chan.state.tries', vars));
      }
      return said(t('chan.state.down'), more.filter(Boolean));
    }
    case 'restarted': {
      const back = backWords(c, f, words);
      // Only messages given up: no alert is, so « 0 given up » would be false. Both: each is said, apart.
      if (!c.givenUp && c.lost) return said(tn('chan.lost', c.lost), [back]);
      return said(c.givenUp === undefined ? t('chan.state.unread') : tn('chan.givenUp', c.givenUp), [back, ...(c.lost ? [tn('chan.lost', c.lost)] : [])]);
    }
    case 'mail_refused':
      return said(tn('chan.refused', c.refused ?? 1));
    case 'trial_refused':
      return said(t(c.setting.kind === 'mail' ? 'chan.state.trialRelay' : 'chan.state.trial', { d: day(c.out?.last_trial?.at ?? f.at) }));
    case 'unsure':
      return said(tn('chan.unsure', c.unsure ?? 1));
    case 'sending':
      return said(t('chan.state.sending'));
    case 'idle':
      return said(t('chan.state.idle'));
    case 'tried':
      return said(t('chan.state.tried', { d: day(c.out?.last_trial?.at ?? f.at) }), some);
    case 'sent': {
      const at = c.last ?? f.at;
      return said(today(at) ? t('chan.state.sent', { at: hour(at) }) : t('chan.state.sentOn', { at: day(at) }), some);
    }
  }
}

const since = (at: number, f: Screen, { hour, day }: Words) => (sameDay(at, f.at) ? hour(at) : day(at));
const down = (f: Screen) => f.channels.filter((c) => c.tone === 'bad');
const amber = (f: Screen) => f.channels.filter((c) => c.tone === 'warn');
const reserved = (f: Screen) => f.out?.scope?.clusters === 0;

export function verdict(f: Screen, words: Words): Verdict {
  const { t, tn } = words;
  const said = (niveau: Verdict['niveau'], nom: string, texte: string): Verdict => ({ niveau, nom, texte });
  if (!f.channels.length) return said('warn', t('chan.top.nobody'), t('chan.top.nobody.text'));
  if (reserved(f)) return said('note', t('chan.top.reserved'), t('chan.top.reserved.text'));
  if (!f.out) return said('mute', t('chan.top.unread'), t('chan.top.unread.text'));
  const bad = down(f);
  const relay = f.out.relay;
  const why = (reason: string, at: number) => t('chan.top.since', { why: t(`al.reason.${reason}` as Parameters<typeof t>[0]), at: since(at, f, words) });
  const relayed = () => said(bad.length ? 'bad' : 'warn', t('chan.top.relay'), why(relay!.reason, relay!.since));
  // A channel down that the relay does not explain is said first.
  if (relay && bad.every((c) => relay.channels.includes(c.id))) return relayed();
  if (bad.length) {
    const c = bad[0];
    const name = c.team ? t('chan.top.down', { name: c.team }) : t(c.setting.kind === 'webhook' ? 'chan.top.downWebhook' : 'chan.top.downMail');
    const failing = c.out?.failing;
    return said('bad', bad.length === 1 ? name : tn('chan.top.broken', bad.length), failing ? why(failing.reason, failing.since) : '');
  }
  const look = amber(f);
  if (look.length === 1) return said('warn', stateWords(look[0], f, words).head, nameOf(look[0], words));
  if (look.length) return said('warn', tn('chan.top.look', look.length), look.map((c) => nameOf(c, words)).join(', '));
  if (f.stale !== undefined) return said('mute', t('chan.top.stale', { at: since(f.stale, f, words) }), t('chan.top.stale.text'));
  if (!f.channels.some((c) => c.sent)) return said('note', t('chan.top.none'), t('chan.top.none.text'));
  const quiet = f.channels.filter((c) => !c.sent).length;
  const scope = f.out.scope;
  return said('ok', scope && !scope.all ? tn('chan.top.okSome', scope.clusters) : t('chan.top.ok'), quiet ? tn('chan.top.quiet', quiet) : t('chan.top.ok.text'));
}

/** The pill of state of the page. */
export function pill(f: Screen, words: Words): { level: Verdict['niveau']; words: string } {
  const v = verdict(f, words);
  const bad = down(f).length;
  return { level: v.niveau, words: v.niveau === 'bad' && bad && v.nom !== words.t('chan.top.relay') ? words.tn('chan.top.broken', bad) : v.nom };
}

/** From a threshold crossed to the message, at worst, ms; null when the server does not say it. */
export const worstDelay = (f: Screen): number | null => (f.delay ? f.delay.hold_ms + f.delay.watch_ms + f.delay.send_ms : null);

/** What a cap does to the worst delay; empty when no channel has one. */
export const capNote = (f: Screen, { t }: Words): string => (f.channels.some((c) => c.setting.max_per_hour > 0) ? t('chan.foot.capped') : '');

/** The box of a gravity: its count, the word of it, and where what is not of this cluster rang. */
export function rungSaid(f: Screen, g: EventSeverity, { t, tn }: Words): { count: number | null; label: string; where: string } {
  const n = f.rung?.[g];
  if (!n) return { count: null, label: t('chan.d.notRead'), where: '' };
  const where = n.here === undefined || !n.n ? '' : n.here ? t('chan.draw.here', { n: n.here }) : t('chan.draw.elsewhere');
  return { count: n.n, label: tn('chan.draw.alerts', n.n), where };
}

/** « 2 min 35 ». */
export function minutes(ms: number): string {
  const s = Math.round(ms / 1000);
  if (s < 60) return `${s} s`;
  return `${Math.floor(s / 60)} min${s % 60 ? ` ${s % 60}` : ''}`;
}

/** `short`: the words of a narrow line, where the long ones would be cut. */
export function figures(f: Screen, words: Words, short = false): TopItem[] {
  const { t, tn } = words;
  const item = (id: string, valeur: string, libelle: string, more: Partial<TopItem> = {}): TopItem => ({ id, testid: `channels-top-${id}`, valeur, libelle, ...more });
  const unknown = (id: string, libelle: string, why = t('chan.fig.unread')) => item(id, '–', libelle, { indisponible: true, bulle: why });
  const lag = worstDelay(f);
  const worst = t(short ? 'chan.fig.lag.short' : 'chan.fig.lag');
  const tip = [short ? t('chan.fig.lag') : '', f.delay?.rule ? t('chan.foot.rule', { name: f.delay.rule, d: minutes(f.delay.hold_ms) }) : '', capNote(f, words)].filter(Boolean).join(' · ');
  const lagItem = () => (lag === null ? unknown('lag', worst, t('chan.fig.unmeasured')) : item('lag', minutes(lag), worst, tip ? { bulle: tip } : {}));
  const bare = f.bare?.length ? [item('bare', tn('chan.fig.teams', f.bare.length), tn('chan.fig.bare', f.bare.length))] : [];

  if (!f.channels.length) {
    const open = GRAVITIES.reduce((s, g) => s + f.open[g].length, 0);
    return [
      item('open', tn('chan.fig.alerts', open), t(short ? 'chan.fig.open.short' : 'chan.fig.open'), open ? { niveau: 'warn' } : {}),
      ...bare,
      ...(f.publicUrl ? [] : [item('url', t('chan.fig.noUrl'), t(short ? 'chan.fig.noUrl.short' : 'chan.fig.noUrl.label'))]),
    ];
  }

  const bad = down(f);
  // Each alert once, whatever the number of channels it waits on.
  const waiting = f.out?.total?.alerts_waiting ?? 0;
  const lost = bad.reduce((s, c) => s + (c.givenUp ?? 0), 0);
  // The messages given up are no alerts: they get a figure of their own only when no alert is late.
  const messages = bad.reduce((s, c) => s + (c.lost ?? 0), 0);
  const late = waiting
    ? [item('late', tn('chan.fig.alerts', waiting), lost ? tn(short ? 'chan.fig.waitingAnd.short' : 'chan.fig.waitingAnd', lost) : t(short ? 'chan.fig.waiting.short' : 'chan.fig.waiting'), { niveau: 'bad' })]
    : lost
      ? [item('late', tn('chan.fig.alerts', lost), t('chan.fig.givenUp'), { niveau: 'bad' })]
      : messages
        ? [item('late', tn('chan.fig.messages', messages), t('chan.fig.givenUp'), { niveau: 'bad' })]
        : [];
  const read = !!f.out && !reserved(f);
  const sent = f.out?.total?.sent ?? f.channels.reduce((s, c) => s + c.sent, 0);
  const period = f.countedSince === undefined ? t('chan.fig.sent') : t('chan.fig.sentSince', { at: since(f.countedSince, f, words) });
  const up = f.channels.filter((c) => c.tone !== 'bad' && proven(c)).length;
  const never = f.channels.filter(untried).length;
  const upLabel = never ? tn('chan.fig.upNever', never) : t('chan.fig.up');
  return [
    ...late,
    read ? item('up', t('chan.fig.of', { n: up, total: f.channels.length }), upLabel) : unknown('up', t('chan.fig.up')),
    read ? item('sent', tn('chan.fig.messages', sent), period) : unknown('sent', period),
    ...bare,
    lagItem(),
  ];
}

export interface Todo {
  text: string;
  /** Set apart on the screen. */
  name?: string;
  link?: { to: 'team' | 'teams' | 'settings' | 'mails' | 'now'; team?: string };
}

/** A channel that works for sure: something left by it, or it answered a trial. */
const proven = (c: Channel) => c.sent > 0 || !!c.out?.last_trial?.ok;
/** Read, and nothing says whether it works. */
const untried = (c: Channel) => !!c.out && c.tone !== 'bad' && !c.sent && !c.out.last_trial;

/** The kinds of the common channels that did send and hear everything that waits on a failing team channel. */
function commonHeard(c: Channel, f: Screen): Set<string> {
  const none = new Set<string>();
  if (!c.team) return none;
  const late = f.out?.alerts?.filter((a) => a.channel === c.id && a.error).map((a) => RANK[a.severity as keyof typeof RANK]) ?? [];
  const ranks = late.length ? late : GRAVITIES.filter((g) => c.alerts?.[g]).map((g) => RANK[g]);
  if (!ranks.length) return none;
  const least = Math.max(...ranks);
  return new Set(f.channels.filter((o) => !o.team && o.tone !== 'bad' && o.sent > 0 && RANK[o.setting.min_severity] >= least).map((o) => o.setting.kind));
}

/** The first case that applies; null when nothing was read. */
export function todo(f: Screen, words: Words): Todo | null {
  const { t, tn } = words;
  if (!f.channels.length) return { text: t('chan.todo.first'), link: { to: 'now' } };
  if (!f.out || reserved(f)) return null;
  const own = (c: Channel): Todo['link'] => (c.team ? { to: 'team', team: c.team } : { to: 'settings' });
  const relay = f.out.relay;
  const c = down(f).find((x) => !relay?.channels.includes(x.id));
  if (relay && !c) return { text: t('chan.todo.relay', { at: since(relay.since, f, words) }), link: { to: 'settings' } };
  if (c) {
    const failing = c.out?.failing;
    const name = nameOf(c, words);
    const at = since(failing?.since ?? f.at, f, words);
    const what =
      failing?.reason === 'smtp' && c.setting.kind === 'mail'
        ? c.team ? t('chan.todo.smtp', { name }) : t('chan.todo.smtpCommon')
        : c.setting.kind === 'webhook'
          ? c.team ? t('chan.todo.webhook', { name, at }) : t('chan.todo.webhookCommon', { at })
          : c.team ? t('chan.todo.mail', { name, at }) : t('chan.todo.mailCommon', { at });
    const count = c.waiting ? tn('chan.todo.waiting', c.waiting) : c.givenUp ? tn('chan.todo.givenUp', c.givenUp) : c.lost ? tn('chan.todo.lost', c.lost) : '';
    const heard = commonHeard(c, f);
    const only = heard.size > 1 ? 'chan.todo.onlyCommon' : heard.has('mail') ? 'chan.todo.onlyMail' : 'chan.todo.onlyWebhook';
    const alone = heard.size ? tn(only, c.waiting || c.givenUp || 2) : '';
    return { text: [what, count, alone].filter(Boolean).join(' '), name: c.team, link: own(c) };
  }
  const look = amber(f)[0];
  if (look) {
    const name = nameOf(look, words);
    if (look.kind === 'restarted') return { text: t('chan.todo.restarted', { name }), name, link: own(look) };
    if (look.kind === 'trial_refused') return { text: t('chan.todo.trial', { name }), name };
    return { text: t(look.kind === 'unsure' ? 'chan.todo.unsure' : 'chan.todo.refused', { name }), name, link: { to: 'mails' } };
  }
  const never = f.channels.find(untried);
  if (never) return { text: t('chan.todo.try', { name: nameOf(never, words) }), name: never.team };
  if (f.bare?.length) {
    const name = f.bare.map((x) => x.name).join(', ');
    return { text: t('chan.todo.bare', { name }), name, link: { to: 'teams' } };
  }
  return f.stale === undefined ? { text: t('chan.todo.none') } : null;
}

/** A reminder, in ms. */
export const every = (ms: number, { t }: Words): string => (ms === 0 ? t('chan.draw.none') : ms < 3_600_000 ? `${ms / 60_000} min` : `${ms / 3_600_000} h`);

/** The state of a channel in a word where all is well or down, the hour being said beside it. */
export function stateShort(c: Channel, f: Screen, words: Words): string {
  if (c.tone === 'bad') return words.t('chan.state.broken');
  const said = stateWords(c, f, words);
  if (c.tone !== 'ok') return [said.head, ...said.more].join(' · ');
  return [words.t('chan.draw.up'), ...said.more].join(' · ');
}
