// The verdict and the figures at the head of the Clean-up screen. Pure: the words are given, no Svelte, no DOM, no clock. What is not
// known holds the object and is said; nothing is called safe to delete.
import type { Indicateur, Verdict } from '../../components/frame/Indicators.svelte';
import type { CleanupReport } from '../../lib/api/cleanup';
import { bytes } from '../../lib/format.ts';
import { count, hour, when } from '../../lib/groupSay.ts';
import type { Words } from '../topics/top.ts';
import { items as itemsOf } from './gates.ts';

export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

/** The reading shown when it is not the one asked: the last one failed, or it was judged at another delay (days). */
export interface Old {
  failed?: boolean;
  judged?: number;
}

export function topline(r: CleanupReport, words: Words, old: Old = {}): { verdict: Verdict; items: TopItem[] } {
  const { t, tn } = words;
  const ctx = r.context;
  const read = Date.parse(ctx.collected_at) / 1000;
  const ready = r.totals.candidates;
  const unsized = r.candidates.filter((c) => c.kind === 'topic' && c.bytes === undefined).length;
  const tile = (id: string, valeur: string, libelle: string, more: Partial<TopItem> = {}): TopItem => ({ id, testid: `menage-tile-${id}`, valeur, libelle, ...more });

  const verdict = (): Verdict => {
    if (ctx.too_short) {
      return { niveau: 'mute', nom: ctx.judgeable_from === undefined ? t('cls.top.tooShort') : t('cls.top.tooShort.until', { date: when(ctx.judgeable_from / 1000, read) }), texte: '' };
    }
    if (!ready) {
      if (ctx.groups_incomplete) return { niveau: 'warn', nom: t('cls.top.incomplete'), texte: t('cls.top.incomplete.why') };
      return r.held_total ? { niveau: 'mute', nom: t('cls.top.noneReady'), texte: '' } : { niveau: 'ok', nom: t('cls.top.nothing'), texte: '' };
    }
    // No size is given back, or none was read: nothing is said rather than « 0 ».
    const given = r.totals.bytes > 0 ? (r.totals.topic_partitions ? tn('cls.top.given.parts', r.totals.topic_partitions, { v: bytes(r.totals.bytes), total: bytes(ctx.cluster_bytes), p: count(r.totals.topic_partitions) }) : t('cls.top.given', { v: bytes(r.totals.bytes), total: bytes(ctx.cluster_bytes) })) : r.totals.topic_partitions ? tn('cls.top.givenParts', r.totals.topic_partitions, { p: count(r.totals.topic_partitions), total: bytes(ctx.cluster_bytes) }) : '';
    return { niveau: 'mute', nom: tn('cls.top.ready', ready), texte: [given, unsized ? tn('cls.top.unsized', unsized) : ''].filter(Boolean).join(', ') };
  };

  const heldBytes = r.families.reduce((n, f) => n + f.bytes - f.ready_bytes, 0);
  // Only the listed ones: past them the count is a floor.
  const unknown = itemsOf(r).filter((i) => i.stop?.state === 'unknown').length;
  const cut = r.held_total > r.held.length;
  const items = [
    ...(r.held_total ? [tile('held', tn('cls.top.objects', r.held_total, { n: count(r.held_total) }), tn('cls.top.held', r.held_total, { v: bytes(heldBytes) }))] : []),
    ...(unknown ? [tile('unknown', cut ? t('cls.top.atLeast', { n: count(unknown) }) : count(unknown), tn('cls.top.unknown', unknown), { niveau: 'warn' as const })] : []),
    tile('kept', tn('cls.top.topics', r.kept_total, { n: count(r.kept_total) }), tn('cls.top.kept', r.kept_total)),
    ...(ctx.observed_days === undefined ? [] : [tile('observed', tn('cls.top.days', ctx.observed_days), t('cls.top.read', { time: hour(read) }))]),
  ];
  const v = verdict();
  // An old reading is never green, and says the delay it was judged at.
  if ((old.failed || old.judged !== undefined) && v.niveau === 'ok') v.niveau = 'mute';
  if (old.judged !== undefined) v.texte = [v.texte, tn('cls.top.judged', old.judged)].filter(Boolean).join(', ');
  return { verdict: v, items };
}
