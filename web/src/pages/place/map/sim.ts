// A stop played on the map: its verdict and its figures, from the exposure the server computes. Nothing moves.
import type { Verdict } from '../../../components/frame/Indicators.svelte';
import type { Exposure } from '../../../lib/api/home.ts';
import { canStop, quorumOf } from '../board/loss.ts';
import { count } from '../../../lib/groupSay.ts';
import type { TopItem, Words } from './top.ts';

/** The topics of an exposure that lose reads or writes with it; « 100+ » when the list the server cuts holds only such. Null: none. */
export function topicsHit(e: Pick<Exposure, 'topics' | 'topics_total' | 'topics_lost'>): { n: number; text: string } | null {
  if (e.topics_lost !== undefined) return e.topics_lost ? { n: e.topics_lost, text: count(e.topics_lost) } : null;
  const listed = e.topics ?? [];
  const n = listed.filter((t) => t.offline_added || t.under_min_isr_added).length;
  return n ? { n, text: `${count(n)}${n === listed.length && e.topics_total > n ? '+' : ''}` } : null;
}

/** What the verdict says is gone: « Without broker 3 », « Without rack a », « Without host-1 ». */
export function simSubject(e: Pick<Exposure, 'scope' | 'name'>, t: Words['t']): string {
  if (e.scope === 'broker') return t('pb.tile.name', { id: e.name });
  if (e.scope !== 'rack') return e.name;
  return t(e.name.startsWith('rack') ? 'pb.sim.theNamed' : 'pb.sim.theRack', { name: e.name });
}

export function simTop(e: Exposure, name: string, { t, tn }: Words, past = false, unread = 0): { verdict: Verdict; items: TopItem[] } {
  const readOnly = e.under_min_isr_added;
  const said = (): Pick<Verdict, 'niveau' | 'nom'> => {
    if (e.offline_added) return { niveau: 'bad', nom: tn('pb.sim.offline', e.offline_added, { name, n: count(e.offline_added) }) };
    if (readOnly) return { niveau: 'bad', nom: tn('pb.sim.readOnly', readOnly, { name, n: count(readOnly) }) };
    if (quorumOf(e.quorum) === 'lost') return { niveau: 'bad', nom: t('pb.sim.quorumLost', { name }) };
    if (canStop(e, unread) === 'unknown') return { niveau: 'mute', nom: t('pb.sim.unknown', { name }) };
    if (e.offline_before) return { niveau: 'warn', nom: tn('pb.sim.noMore', e.offline_before, { name, n: count(e.offline_before) }) };
    return past ? { niveau: 'note', nom: t('pb.sim.safeThen', { name }) } : { niveau: 'ok', nom: t('pb.sim.safe', { name }) };
  };
  const item = (id: string, key: string, n: number, niveau?: 'warn' | 'bad'): TopItem => ({ id, testid: `sim-${id}`, valeur: tn(key, n, { n: `${e.topics_unread ? '≥ ' : ''}${count(n)}` }), libelle: t(`pb.sim.${id}`), niveau: n ? niveau : undefined });
  const fewer = Math.max(0, e.under_replicated - e.offline_added - readOnly);
  return {
    verdict: { ...said(), texte: t(past ? 'pb.sim.stillThen' : 'pb.sim.still') },
    items: [
      item('leaders', 'pb.leaders', e.leaders_moved),
      item('offline', 'pb.partitions', e.offline_added, 'bad'),
      item('readOnly', 'pb.partitions', readOnly, 'bad'),
      item('fewer', 'pb.partitions', fewer, 'warn'),
    ],
  };
}
