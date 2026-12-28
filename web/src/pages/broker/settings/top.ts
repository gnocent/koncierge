// The answer and the figures at the head of the tab Settings of a broker. Pure: the words and the formats are given, no Svelte, no
// DOM. A setting that was not read, or not compared, never makes the broker « set like the others ».
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { BrokerSetting, BrokerSettings, ConfigGaps } from '../../../lib/api/home';
import type { t, tn } from '../../../lib/i18n';

import { othersOf, releaseOf, whoDiffers } from './peers.ts';

export interface Words {
  t: typeof t;
  tn: typeof tn;
  num: (n: number) => string;
  clock: (ms: number) => string;
  date: (ms: number) => string;
}
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

export interface Input {
  id: number;
  /** Absent: not read (yet, or the reading failed). */
  settings?: BrokerSettings;
  gaps?: ConfigGaps;
  failed: boolean;
  /** The hour of the reading that stands, when the server no longer answers: nothing is judged on it. */
  stale?: string;
  /** The brokers of the map: one that was not compared is said. */
  onMap?: number[];
  words: Words;
}

/** The settings that set the broker apart, the ones that wait for a restart first. */
export const apartOf = (s: BrokerSettings): BrokerSetting[] =>
  s.settings.filter((x) => x.state === 'waiting' || x.state === 'apart').sort((a, b) => Number(b.state === 'waiting') - Number(a.state === 'waiting') || a.key.localeCompare(b.key));

/** The brokers of the map that were not compared: their settings were not read. */
export const unreadOf = (gaps: ConfigGaps | undefined, onMap: number[] = []): number[] => onMap.filter((b) => !gaps?.compared?.includes(b));

/** What may be said of the comparison: only one made over every broker says « nothing » and « every broker », and none under an old reading. */
export function compareSaid({ id, gaps, onMap, unsure, stale }: { id: number; gaps?: ConfigGaps; onMap?: number[]; unsure?: string[]; stale?: boolean }) {
  const mine = !!gaps?.compared?.includes(id);
  const compared = mine && gaps!.brokers > 1 && !!gaps!.tracked && !unsure?.length;
  const unread = unreadOf(gaps, onMap).length;
  const whole = compared && !unread;
  return {
    compared,
    whole,
    unread,
    alone: mine && gaps!.brokers === 1 && !unread,
    tag: whole && !stale ? ('bset.axis.none' as const) : ('—' as const),
    kept: unread ? ('bset.kept.titleRead' as const) : ('bset.kept.title' as const),
  };
}

/** The sign of a broker in the drawing « compared broker by broker »; none under an old reading. */
export const tickOf = (b: { compared: boolean }, differs: boolean, stale: boolean): '' | '—' | '≠' | '✓' => (stale ? '' : !b.compared ? '—' : differs ? '≠' : '✓');

/** How the others stand on one setting: does one of them hold the same value as this broker, is there a majority. */
function stands(x: BrokerSetting, id: number): { shared: boolean; tie: boolean } {
  const held = x.held ?? [];
  const most = Math.max(0, ...held.map((h) => h.brokers.length));
  return {
    shared: held.some((h) => h.brokers.includes(id) && h.brokers.length > 1),
    tie: held.filter((h) => h.brokers.length === most).length > 1,
  };
}

const item = (id: string, valeur: string, libelle: string, more: Partial<TopItem> = {}): TopItem => ({ id, testid: `broker-settings-${id}`, valeur, libelle, ...more });

function verdictOf({ id, settings: s, gaps, onMap, words: w }: Input, apart: BrokerSetting[]): Verdict {
  const { t, tn } = w;
  const said = (niveau: Verdict['niveau'], nom: string, texte: string): Verdict => ({ niveau, nom, texte });
  const others = (gaps?.brokers ?? 0) - 1;
  if (apart.length === 1 && apart[0].state === 'waiting') {
    const since = apart[0].waits_since;
    return said('warn', t('bset.top.waiting'), since === undefined ? t('bset.top.waitingRestart') : t('bset.top.waitingSince', { date: w.date(since) }));
  }
  if (apart.length) {
    const where = apart.map((x) => stands(x, id));
    const why = where.every((x) => x.tie) ? 'bset.top.noMajority' : where.some((x) => x.shared) ? 'bset.top.almostAll' : 'bset.top.others';
    return said('warn', tn('bset.top.apart', apart.length, { n: w.num(apart.length) }), t(why));
  }
  if (!s!.live && s!.unsure?.length) {
    const n = s!.unsure.length;
    return said('note', t('bset.top.partial'), tn('bset.top.unsure', n, { n: w.num(n) }));
  }
  // A comparison over no setting at all says nothing.
  if (!gaps?.compared?.includes(id) || !gaps.tracked) return said('mute', t('bset.top.notCompared'), t('bset.top.notComparedWhy'));
  const missing = unreadOf(gaps, onMap).length;
  const unread = missing ? tn('bset.top.brokerUnread', missing, { n: w.num(missing) }) : '';
  const and = (texte: string) => (unread ? `${texte} ; ${unread}` : texte);
  if (gaps.brokers < 2) return unread ? said('mute', t('bset.top.notCompared'), unread) : said('note', t('bset.top.alone'), t('bset.top.aloneWhy'));
  // This broker is with the majority; others may not be, and then it is not « set like the others ».
  const differ = [...othersOf(gaps, id).values()].flat();
  const release = [...releaseOf(gaps, id).values()].flat();
  if (release.length) return said('note', t('bset.top.release'), and(whoDiffers([...differ, ...release], w)));
  if (differ.length) return said('note', t('bset.top.majority'), and(whoDiffers(differ, w)));
  const texte = !s!.live ? 'bset.top.samePast' : s!.counts.masked ? 'bset.top.sameReadable' : 'bset.top.sameAll';
  return said(unread ? 'note' : 'ok', tn('bset.top.same', others, { n: w.num(others) }), and(t(texte)));
}

/** Null while nothing is read. */
export function topline(i: Input): { verdict: Verdict; items: TopItem[] } | null {
  const { settings: s, words: w } = i;
  const { t, tn } = w;
  if (!s) return i.failed ? { verdict: { niveau: 'mute', nom: t('bset.top.unread'), texte: t('bset.top.noAnswer') }, items: [] } : null;
  const refused = (at: number) => t('bset.top.refused', { right: s.right ?? 'DescribeConfigs', time: w.clock(at) });
  if (s.read_at === undefined) {
    const f = s.failed;
    const texte = !s.live ? t('bset.top.nothingKept') : !f ? t('bset.top.notYet') : f.reason === 'denied' ? refused(f.at) : t('bset.top.unreachable', { time: w.clock(f.at) });
    const items =
      f?.reason === 'denied'
        ? [item('read', t('bset.top.never'), t('bset.top.neverRead'), { bulle: texte }), item('account', 'Koncierge', t('bset.top.account'))]
        : [item('read', '—', t('bset.top.lastRead'), { indisponible: true, bulle: texte })];
    return { verdict: { niveau: 'mute', nom: t('bset.top.unread'), texte }, items };
  }
  const apart = apartOf(s);
  const n = s.counts;
  const items: TopItem[] = [];
  const waiting = n.waiting ?? 0;
  if (waiting && apart.length > 1) items.push(item('waiting', w.num(waiting), tn('bset.top.waits', waiting), { niveau: 'warn' }));
  const others = othersOf(i.gaps, i.id).size > 0;
  // « the same » is only said of a broker that was compared to others.
  const compared = !!i.gaps && i.gaps.brokers > 1 && !!i.gaps.compared?.includes(i.id);
  const set = !compared ? (s.live ? 'bset.top.setOnly' : 'bset.top.keptOnly') : others ? 'bset.top.setMajority' : s.live ? 'bset.top.set' : 'bset.top.kept';
  items.push(item('same', w.num(n.same ?? 0), t(set)));
  // At a date only the settings kept are known: those left at their default are not all there.
  if (s.complete) items.push(item('default', w.num(n.default ?? 0), t('bset.top.default')));
  if (n.masked) items.push(item('masked', w.num(n.masked), t('bset.top.masked')));
  const late = s.failed ? { niveau: 'warn' as const, bulle: s.failed.reason === 'denied' ? refused(s.failed.at) : t('bset.top.unreachable', { time: w.clock(s.failed.at) }) } : {};
  items.push(item('read', w.clock(s.read_at), t('bset.top.lastRead'), late));
  if (i.stale === undefined) return { verdict: verdictOf(i, apart), items };
  return { verdict: { niveau: 'mute', nom: t('bset.top.stale', { time: i.stale }), texte: t('bset.top.staleWhy') }, items: items.map((x) => ({ ...x, niveau: undefined })) };
}
