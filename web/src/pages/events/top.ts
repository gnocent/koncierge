// The verdict, the figures and the advice at the head of the Events screen: the first case that applies. Pure: the words are given, no
// Svelte, no DOM, no clock. The address each figure leads to is that of the component.
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { LanesAnswer } from '../../lib/api/chronicle';
import { about, count, list, span, stretch, when } from '../../lib/groupSay.ts';
import type { t, tn } from '../../lib/i18n';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };
/** `health`: the advice leads to the health of Koncierge. */
export interface Top { verdict: Verdict; items: TopItem[]; advice?: { texte: string; link?: 'health' } }

/** What the lane of the actions says in the place of its marks to who may not read the journal. */
export const gesturesWhy = (data: LanesAnswer, { t }: Words): string | undefined => (data.gestures ? undefined : t('evb.gestures.reserved'));

/** Why the period cannot be said calm: a hole in the collection, else a reading cut short. */
export function doubtOf(data: Pick<LanesAnswer, 'gaps' | 'partial'>, { t }: Words): { nom: string; texte: string } | undefined {
  const holes = data.gaps.filter((g) => !g.ongoing);
  if (holes.length) return { nom: t('evb.top.hole', { d: span(holes.reduce((s, g) => s + g.to - g.from, 0) / 1000) }), texte: t('evb.top.hole.why') };
  return data.partial ? { nom: t('evb.top.cut'), texte: t('evb.top.cut.why') } : undefined;
}

/** The pill. A source silent today is a hole of the period shown only: at a past date its own holes are those of `doubt`. */
export function pillOf({ silent, past, open, warned, doubt }: { silent: number; past: boolean; open: { severity: string }[]; warned: boolean; doubt?: { nom: string } }, { t, tn }: Words) {
  const mute = !past && silent > 0;
  const niveau = mute ? 'mute' : open.some((a) => a.severity === 'severe') ? 'bad' : open.length || warned ? 'warn' : doubt || past ? 'mute' : 'ok';
  const texte = mute ? t('events.state.mute') : open.length ? tn('evb.state.open', open.length) : (doubt?.nom ?? t('events.state.ok'));
  return { mute, niveau, texte } as const;
}

/** Null: nothing happened, the screen says so in the place of the drawing. At a past date nothing is advised and nothing is green. */
export function topline(data: LanesAnswer, words: Words, past = false, names: string[] = []): Top | null {
  const top = read(data, words, names);
  if (!top || !past) return top;
  const { niveau } = top.verdict;
  return { ...top, verdict: { ...top.verdict, niveau: niveau === 'ok' ? 'note' : niveau }, advice: undefined };
}

/** `names` receives the brokers and the machine the advice cites. */
function read(data: LanesAnswer, words: Words, names: string[]): Top | null {
  const { t, tn } = words;
  const { events, gaps, alerts, moment: m } = data;
  const now = data.to / 1000;
  const at = (ms: number) => when(ms / 1000, now);
  const period = about((data.to - data.from) / 1000);
  const tile = (id: string, valeur: string, libelle: string, more: Partial<TopItem> = {}): TopItem => ({ id, testid: `events-figure-${id}`, valeur, libelle, ...more });

  const blind = gaps.find((g) => g.ongoing);
  const doubt = doubtOf(data, words);
  if (!blind && !doubt && !events.total && !alerts.length) return null;
  const atLeast = (what: string) => (data.partial ? t('evb.tall.atLeast', { what }) : what);
  // A count of nothing that was not read whole is not a 0.
  const total = !events.total && doubt ? '–' : atLeast(count(events.total));

  const closed = gaps.filter((g) => !g.ongoing);
  const hole = closed.length
    ? [tile('gaps', span(closed.reduce((s, g) => s + g.to - g.from, 0) / 1000), closed.length > 1 ? t('evb.top.gap.times', { n: closed.length }) : t('evb.top.gap.between', { s: stretch(closed[0].from / 1000, closed[0].to / 1000, now) }), { niveau: 'mute' })]
    : [];

  if (blind) {
    const since = blind.since ?? blind.from;
    return {
      verdict: { niveau: 'bad', nom: t('evb.top.blind', { time: at(since) }), texte: t('evb.top.blind.why') },
      items: [tile('events', total, tn('evb.top.before', events.total)), tile('gaps', span((blind.to - since) / 1000), t('evb.top.gap'), { niveau: 'mute' })],
      advice: { texte: t('evb.todo.blind'), link: 'health' },
    };
  }

  if (m?.at === undefined) {
    const { expected = 0, warn = 0 } = events.severities;
    const items = [tile('events', total, tn('evb.top.events', events.total, { span: period }) + (events.objects ? tn('evb.top.onObjects', events.objects) : ''))];
    if (expected) items.push(tile('expected', atLeast(tn('evb.top.expected', expected)), t('evb.top.expected.why')));
    if (warn) {
      const first = events.told.find((x) => x.level === 'warn');
      items.push(tile('warn', atLeast(t('evb.top.warn', { n: count(warn) })), first ? t('evb.top.warn.first', { event: t(`event.${first.type}` as Parameters<Words['t']>[0]), subject: first.subject, time: at(first.ts) }) : '', { niveau: 'warn' }));
    }
    items.push(...hole);
    const found = atLeast(tn('evb.top.alerts', alerts.length, { span: period }));
    if (doubt) {
      // The hole is said first, and nothing is green.
      return { verdict: { niveau: alerts.length || warn ? 'warn' : 'mute', nom: doubt.nom, texte: alerts.length ? found : doubt.texte }, items, advice: { texte: t(alerts.length ? 'evb.todo.alerts' : 'evb.todo.doubt') } };
    }
    return alerts.length
      ? { verdict: { niveau: 'warn', nom: found, texte: t('evb.top.alerts.why') }, items, advice: { texte: t('evb.todo.alerts') } }
      : { verdict: { niveau: 'ok', nom: t('evb.top.calm'), texte: t('evb.top.calm.why', { span: period }) }, items, advice: { texte: t('evb.todo.calm') } };
  }

  const brokers = m.brokers ?? [];
  const many = Math.max(1, brokers.length);
  const name = alerts.find((a) => a.id === m.episodes?.[0])?.alert ?? '';
  const from = at(m.at);
  const down = m.end === undefined ? undefined : span((m.end - m.at) / 1000);

  let nom: string;
  let what: string;
  if (m.kind === 'brokers') {
    nom = many > 1
      ? tn(down ? 'evb.top.down.brokers' : 'evb.top.down.brokers.since', many, { d: down ?? '', time: from })
      : t(down ? 'evb.top.down.broker' : 'evb.top.down.broker.since', { broker: brokers[0], d: down ?? '', time: from });
    what = m.machine ? t('evb.todo.machine', { machine: m.machine }) : many > 1 ? t('evb.todo.brokers', { brokers: list(brokers.map(String)) }) : t('evb.todo.broker', { broker: brokers[0] });
  } else if (m.kind === 'disk') {
    nom = t('evb.top.disk', { broker: brokers[0] });
    what = t('evb.todo.disk', { dir: m.dir ?? '', broker: brokers[0] });
  } else if (m.kind === 'partitions') {
    nom = t('evb.top.partitions');
    what = t('evb.todo.partitions');
  } else {
    nom = t('evb.top.alert', { name });
    what = t('evb.todo.alert', { name });
  }
  if (m.kind === 'brokers') names.push(...(m.machine ? [m.machine] : many > 1 ? [`brokers ${list(brokers.map(String))}`] : [`broker ${brokers[0]}`]));
  if (m.kind === 'disk') names.push(`broker ${brokers[0]}`);
  const over = m.end === undefined ? '' : stretch(m.at / 1000, m.end / 1000, now);
  const texte = m.kind === 'brokers'
    ? m.end === undefined ? tn('evb.top.span.still', many) : tn('evb.top.span.back', many, { s: over })
    : m.end === undefined ? t('evb.top.span.since', { time: from }) : over;

  // What follows a stop counts the alerts it raised itself: `alerts` leaves them out, `still_open` does not.
  const followed = m.alerts + (m.episodes?.length ?? 0);
  const items = [tile('alerts', atLeast(tn('evb.top.followed', followed)), m.still_open ? tn('evb.top.open', m.still_open) : m.at_least ? '' : tn('evb.top.followed.closed', followed || 2), followed ? { niveau: 'bad' } : {})];
  if (m.partitions !== undefined) {
    const touched = tn('evb.top.touched', m.partitions);
    items.push(tile('partitions', m.at_least ? t('evb.tall.atLeast', { what: touched }) : touched, t('evb.top.touched.why')));
  }
  else if (data.partitions_from !== undefined && m.at < data.partitions_from) items.push(tile('partitions', '–', t('evb.top.touched.why'), { indisponible: true, bulle: t('evb.top.notKept') }));
  const offline = m.offline ? t('evb.top.offline', { n: count(m.offline) }) : '';
  if (offline) items.push(tile('offline', m.at_least ? t('evb.tall.atLeast', { what: offline }) : offline, m.offline_ms === undefined ? '' : t('evb.top.offline.for', { d: span(m.offline_ms / 1000) }), { niveau: 'bad' }));
  else if (m.groups?.length) items.push(tile('groups', tn('evb.top.groups', m.groups_total ?? m.groups.length), t('evb.top.groups.why')));
  items.push(...hole);

  // Said only when it was looked for and nothing was found.
  const advice = m.explained === 'none' ? t(data.gestures ? 'evb.todo.unexplained' : 'evb.todo.unexplained.reader', { what }) : `${what}.`;
  return { verdict: { niveau: m.level === 'severe' ? 'bad' : m.level === 'warn' ? 'warn' : 'note', nom, texte: doubt ? `${doubt.nom} ; ${texte}` : texte }, items, advice: { texte: advice } };
}
