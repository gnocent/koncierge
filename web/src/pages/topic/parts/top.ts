// The answer and the figures at the head of the Partitions tab of a topic: the first case that applies. Pure: the words are given, no
// Svelte, no DOM, no clock. A figure that is not known is a dash with its reason, never 0.
import { num } from '../../../lib/format';
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { TopicDetail } from '../../../lib/api/topics';
import { bytes, times } from '../../../lib/format.ts';
import { count, DASH, hour, kilo, list, part, per, when } from '../../../lib/groupSay.ts';
import type { t, tn } from '../../../lib/i18n';
import { overShare, type PartsBroker, type PartsFacts, type PartsPartition, type WeightKey } from './facts.ts';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

interface Input {
  facts: PartsFacts;
  topic: TopicDetail;
  /** When the cluster was last read (s), if it cannot be reached. */
  stale?: number;
  /** The hour it is (s), for a reading of another day. */
  now?: number;
  words: Words;
}

const sum = (l: (number | null | undefined)[]) => l.reduce<number | null>((a, v) => (v === null || v === undefined ? a : (a ?? 0) + v), null);

/** « p0, p4 et p8 », or past `most` how many they are. */
export function named(l: PartsPartition[], words: Words, most = 3): string {
  return l.length > most ? words.tn('tparts.top.partitions', l.length) : list(l.map((p) => p.id).sort((a, b) => a - b).map((id) => `p${id}`));
}

export function brokersSaid(ids: number[], words: Words): string {
  if (ids.length === 1) return words.t('tparts.top.broker', { id: ids[0] });
  return ids.length > 3 ? words.tn('tparts.top.brokers', ids.length) : words.t('tparts.top.brokerList', { ids: list(ids.map(String)) });
}

/** The weight of a partition as its square says it: one read late is never « up to date ». */
export function weightSaid(v: number | null, weight: WeightKey, late: boolean, words: Words): string {
  if (v === null) return words.t('tparts.top.notMeasured');
  if (weight === 'size') return bytes(v);
  if (weight === 'lag') return v < 100 && !late ? words.t('tparts.draw.upToDate') : words.t('tparts.draw.unread', { n: kilo(v) });
  return words.t('tparts.top.rate', { v: per(v) });
}

/** What the bubble of a square says, its number first, offline or not. */
export function cellBubble(c: { p: PartsPartition; value: number | null; broken: boolean }, weight: WeightKey, words: Words): string {
  const { t } = words;
  const { p } = c;
  return [
    p.off ? t('tparts.grid.offline', { p: p.id }) : t('tparts.grid.cell', { p: p.id, id: p.leader, value: weightSaid(c.value, weight, !!p.late, words) }),
    p.off ? (p.last.length ? p.last.map((id) => t('tparts.grid.last', { id })).join(', ') : t('tparts.grid.loss')) : p.behind.length ? t('tparts.grid.behind', { ids: list(p.behind.map(String)) }) : '',
    p.away ? t('tparts.draw.role.away', { id: p.preferred! }) : '',
    c.broken ? t('tparts.grid.broken') : '',
  ]
    .filter(Boolean)
    .join(', ');
}

/** What the bubble of a broker says: what it holds, against the equal share of a broker and of its rack, and whether it is lost. */
export function brokerBubble(facts: PartsFacts, b: PartsBroker, words: Words): string {
  const { t, tn } = words;
  const { share } = facts;
  const inRack = facts.racks.find((r) => r.name === b.rack)?.brokers.reduce((n, x) => n + x.copies.length, 0);
  return [
    t('tparts.draw.broker', { id: b.id, leads: tn('tparts.draw.leads', b.leads.length), copies: tn('tparts.draw.copies', b.copies.length) }),
    b.lost ? (b.host ? t('tparts.draw.lostOn', { host: b.host }) : t('tparts.draw.lost')) : b.host ? t('tparts.draw.machine', { host: b.host }) : '',
    facts.heavyBrokers.includes(b.id) ? t('tparts.draw.timesShare', { times: num(Math.round(overShare(facts, b) * 10) / 10) }) : '',
    share.copies !== null && share.leaders !== null ? t('tparts.draw.fair', { held: tn('tparts.draw.copies', share.copies), led: tn('tparts.draw.leads', share.leaders) }) : '',
    share.rack !== null && b.rack && inRack !== undefined ? t('tparts.draw.fairRack', { rack: b.rack, held: tn('tparts.draw.copies', inRack), share: count(share.rack) }) : '',
  ]
    .filter(Boolean)
    .join(', ');
}

/** The block of an axis: off only when there is nothing to draw, else what stands out or how far from even it is. */
export function axisSaid(facts: PartsFacts, key: WeightKey, past: boolean, words: Words): { off: boolean; why?: string; tag?: string } {
  const { t } = words;
  const a = facts.axes[key];
  if (!a.has) return { off: true, why: past && key !== 'size' ? t('tparts.draw.past') : t('tparts.top.notMeasured') };
  if (a.note === 'nothing_to_spread' && key !== 'lag') return { off: true, why: t('tparts.draw.nothing') };
  if (a.note === 'one_carries_all') return { off: false, tag: t('tparts.draw.carriesAll') };
  const n = key === 'lag' ? (facts.late?.length ?? 0) : facts.heavy[key].length;
  if (n) return { off: false, tag: t('tparts.draw.count', { n, total: facts.partitions.length }) };
  return { off: false, tag: a.skew === null ? undefined : times(a.skew) };
}

/** The part of an axis that these partitions carry: never « 100 % » while something is left to the others. */
export function shareOf(facts: PartsFacts, l: PartsPartition[], key: 'size' | 'produced' | 'lag', words: Words): string {
  const all = sum(facts.partitions.map((p) => p.weight[key]));
  const of = sum(l.map((p) => p.weight[key]));
  if (!all || of === null) return DASH;
  return (100 * of) / all > 99 && of < all ? words.t('tparts.top.almostAll') : part(of, all);
}

export function topline({ facts, topic, stale, now, words }: Input): { verdict: Verdict; items: TopItem[] } {
  const { t, tn } = words;
  const { partitions, off, behind, moving, away, one } = facts;
  const n = partitions.length;
  const lateCopies = behind.reduce((a, p) => a + p.behind.length, 0);
  /** The axis the verdict speaks of: what is written when something stands out there, else what is kept. */
  const axis = facts.heavy.produced.length ? 'produced' : 'size';
  const heavy = facts.heavy[axis];
  const first = heavy[0];

  const verdict = ((): Verdict => {
    if (stale !== undefined) return { niveau: 'warn', nom: t('tparts.top.unreachable'), texte: t('tparts.top.lastRead', { time: when(stale, now ?? stale) }) };
    if (off.length) return { niveau: 'bad', nom: tn('tparts.top.offline', off.length), texte: t('tparts.top.offlineWhy') };
    if (lateCopies) {
      const ids = facts.brokers.filter((b) => b.behind.length).map((b) => b.id);
      return { niveau: 'bad', nom: tn('tparts.top.lateCopies', lateCopies), texte: t(lateCopies > 1 && ids.length === 1 ? 'tparts.top.allOn' : 'tparts.top.on', { brokers: brokersSaid(ids, words) }) };
    }
    if (heavy.length) return { niveau: 'warn', nom: t('tparts.top.heavy', { names: named(heavy, words), share: shareOf(facts, heavy, axis, words) }), texte: tn(axis === 'size' ? 'tparts.top.ofSize' : 'tparts.top.ofRate', n) };
    if (facts.late?.length) {
      const share = shareOf(facts, facts.late, 'lag', words);
      return { niveau: facts.late.some((p) => p.late!.level === 'bad') ? 'bad' : 'warn', nom: t('tparts.top.lag', { names: named(facts.late, words) }), texte: facts.partitions.length > 1 && facts.late.length === facts.partitions.length ? t('tparts.top.ofLagAll') : share === DASH ? '' : t('tparts.top.ofLag', { share }) };
    }
    // Nothing green while a rebalance or a return of leaders is offered, or a share is uneven.
    if (facts.broken.length) return { niveau: 'warn', nom: t('tparts.top.broken'), texte: named(facts.broken, words) };
    if (one.length) return { niveau: 'warn', nom: tn('tparts.top.inOneRack', one.length), texte: '' };
    if (facts.unbalanced) return { niveau: 'warn', nom: t('tparts.top.unbalanced'), texte: t('tparts.top.unbalancedWhy') };
    if (away.length) return { niveau: 'warn', nom: tn('tparts.top.away', away.length), texte: '' };
    if (facts.skewed) return { niveau: 'warn', nom: t('tparts.top.uneven'), texte: '' };
    if (moving.length) return { niveau: 'mute', nom: tn('tparts.top.moving', moving.length), texte: t('tparts.top.movingWhy') };
    // Green only says what was measured.
    if (facts.unmeasured === n && n > 0) return { niveau: 'mute', nom: t('tparts.top.unmeasured'), texte: '' };
    if (facts.unmeasured) return { niveau: 'mute', nom: tn('tparts.top.partial', facts.unmeasured), texte: t('tparts.top.partialWhy') };
    if (n === 1) return { niveau: 'ok', nom: t('tparts.top.single'), texte: t('tparts.top.singleWhy') };
    return { niveau: 'ok', nom: t('tparts.top.even'), texte: t('tparts.top.evenWhy') };
  })();

  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    id, testid: `topic-parts-${id}`, libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, bulle: t('tparts.top.notMeasured'), niveau: undefined } : {}),
  });

  // Every replica: what the topic holds on the disks.
  const disk = sum(partitions.map((p) => p.size));
  const rate = topic.summary.rate ?? sum(partitions.map((p) => p.rate));
  const placed = n - away.length - off.length;
  const items = [
    tile('disk', disk === null ? null : bytes(disk), t('tparts.top.disk')),
    tile('rate', rate === null ? null : t('tparts.top.rate', { v: per(rate) }), t('tparts.top.produced')),
    tile('copies', t('tparts.top.of', { n: count(facts.copies - lateCopies), total: count(facts.copies) }), t('tparts.top.copies'), lateCopies ? { niveau: 'bad' } : {}),
    tile('leaders', t('tparts.top.of', { n: count(placed), total: count(n) }), t('tparts.top.leaders'), placed < n ? { niveau: 'warn' } : {}),
  ];
  const median = facts.median[axis];
  const weight = first?.weight[axis];
  // A median of zero gives no « × ».
  if (n > 1 && first && median && weight) items.push(tile('skew', times(weight / median), t('tparts.top.skew', { id: first.id }), { niveau: 'warn' }));
  else if (!first && one.length) items.push(tile('one-rack', t('tparts.top.of', { n: count(one.length), total: count(n) }), t('tparts.top.oneRack'), { niveau: 'bad' }));
  return { verdict, items };
}
