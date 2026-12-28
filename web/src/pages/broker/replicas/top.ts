// The answer and the figures at the head of the tab Replicas of a broker: the first case that applies. Pure: the words and the formats are
// given, no Svelte, no DOM, no clock. A figure that is not known is a dash with its reason, never 0.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { BrokerReplicas, BrokerWrite, ReplicaSummary, ReplicaTopic } from '../../../lib/api/home';
import type { t, tn } from '../../../lib/i18n';
import type { Address } from './address';
import { partialOf, sumSaid, wholeBytes } from './facts.ts';

export interface Words {
  t: typeof t;
  tn: typeof tn;
  num: (n: number) => string;
  bytes: (n: number) => string;
  pct: (n: number) => string;
  time: (ms: number, withDate?: boolean) => string;
}
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

const item = (id: string, valeur: string, libelle: string, more: Partial<TopItem> = {}): TopItem => ({ id, testid: `broker-replicas-${id}`, valeur, libelle, ...more });

/** The span a growth was measured over, from the two dates: the oldest capture may be far closer than the comparison asked for. */
export function overOf(at: number, then: number, words: Pick<Words, 't'>): string {
  const min = Math.round((at - then) / 60_000);
  const near = (ref: number) => Math.abs(min - ref) <= ref * 0.02;
  if (near(60)) return words.t('brep.top.inHour');
  if (near(1440)) return words.t('brep.top.in24h');
  if (near(10_080)) return words.t('brep.top.inWeek');
  if (min < 60) return words.t('brep.top.inMinutes', { n: min });
  if (min < 2880) return words.t('brep.top.inHours', { n: Math.round(min / 60) });
  return words.t('brep.top.inDays', { n: Math.round(min / 1440) });
}

/** What these topics weighed at the date compared to and weigh now, both deduced alike; null when one of them is not measured. */
export function comparedOf(topics: ReplicaTopic[]): { before: number; now: number } | null {
  let before = 0;
  let now = 0;
  for (const t of topics) {
    if (t.bytes_before === undefined || t.bytes_now === undefined) return null;
    before += t.bytes_before;
    now += t.bytes_now;
  }
  return topics.length ? { before, now } : null;
}

/** Of when the values drawn are: a silent broker keeps the hour of its own, whatever a reading does after; those of a broker gone are from before it left. */
export function valuesAtOf(state: BrokerReplicas['state'], failed: boolean, read: number, heard?: number): number | undefined {
  return state === 'mute' || state === 'isolated' ? heard : failed && state !== 'lost' ? read : undefined;
}

/** The writes against the date compared to, `unit` saying a rate; empty when one of the two is not measured. */
export function writesSaid(w: BrokerWrite, unit: (n: number) => string, words: Pick<Words, 't' | 'time'>): string {
  if (w.unknown || w.then_missing || w.traffic === 'not_kept' || w.traffic_then === 'not_kept' || w.total_before === undefined || w.then === undefined) return '';
  const delta = w.total_before ? Math.round(((w.total - w.total_before) / w.total_before) * 100) : null;
  return words.t('brep.top.writes', { now: unit(w.total), at: words.time(w.at, true), before: unit(w.total_before), when: words.time(w.then, true), delta: delta === null ? '' : `(${delta >= 0 ? '+' : '−'}${Math.abs(delta)} %)` }).trim();
}

function verdictOf(data: BrokerReplicas, s: ReplicaSummary, w: Words, valuesAt?: number): Verdict {
  const { t, tn } = w;
  const said = (niveau: Verdict['niveau'], nom: string, texte = ''): Verdict => ({ niveau, nom, texte });
  if (data.state === 'lost') {
    const name = data.since === undefined ? t('brep.top.lost') : t('brep.top.lostSince', { time: w.time(data.since) });
    return said('bad', name, data.before_missing ? t('brep.top.beforeMissing') : data.summary.replicas ? t('brep.top.lostWhy') : '');
  }
  // A broker that is silent or isolated is not judged on what it holds: the figures are old.
  if (data.state === 'mute' || data.state === 'isolated') {
    const mute = data.state === 'mute';
    const name = data.since === undefined ? t(mute ? 'brep.top.mute' : 'brep.top.isolated') : t(mute ? 'brep.top.muteSince' : 'brep.top.isolatedSince', { time: w.time(data.since) });
    const why = valuesAt === undefined ? (mute ? '' : t('brep.top.isolatedWhy')) : t('brep.draw.valuesAt', { time: w.time(valuesAt) });
    return said(mute ? 'mute' : 'bad', name, why);
  }
  // Under `dir` the answer is about that directory; the late copies of the others are said after.
  const elsewhere = Math.max(0, (data.whole?.late ?? 0) - (s.late ?? 0));
  const other = elsewhere ? tn('brep.top.lateOtherDir', elsewhere, { n: w.num(elsewhere) }) : '';
  if (s.late) {
    const parts: string[] = [];
    // With an undated copy, the oldest date may not be the first one to leave.
    if (s.late_since !== undefined && !s.late_undated) parts.push(t('brep.top.lateSince', { time: w.time(s.late_since) }));
    if (s.late_source !== undefined) parts.push(tn('brep.top.lateFrom', s.late, { id: s.late_source }));
    if (other) parts.push(other);
    return said('bad', tn('brep.top.late', s.late, { n: w.num(s.late) }), parts.join(', '));
  }
  if (s.heavy) {
    const { topic, share, partition, partition_share } = s.heavy;
    const why = t('brep.top.heavyWhy', { topic, partition, p: w.pct(partition_share * 100) });
    return said('warn', t('brep.top.heavy', { p: w.pct(share * 100) }), other ? `${why}, ${other}` : why);
  }
  if (other) return said('warn', t('brep.top.upToDateDir'), other);
  const apart = data.topics?.some((tp) => tp.replicas.some((r) => r.apart?.includes('size')));
  return said('ok', t(data.whole ? 'brep.top.upToDateDir' : 'brep.top.upToDate'), apart === false ? t('brep.top.upToDateWhy') : '');
}

/** `s` is the summary of the lines on view: that of the server without a search. */
export function topline({ data, s, cmp, words, valuesAt, lines, failedAt, writes }: { data: BrokerReplicas; s: ReplicaSummary; cmp: Address['cmp']; words: Words; valuesAt?: number; lines?: ReplicaTopic[]; failedAt?: number; writes?: string }): { verdict: Verdict; items: TopItem[] } {
  const { t, tn, num, bytes } = words;
  const filtered = s !== data.summary;
  const items = [
    filtered
      ? item('total', t('brep.top.filtered', { n: num(s.replicas), total: num(data.summary.replicas) }), t('brep.top.filteredWhy'))
      : item('total', tn('brep.top.replicas', s.replicas, { n: num(s.replicas) }), tn('brep.top.ofTopics', s.topics, { n: num(s.topics) })),
  ];
  // The sentence of a comparison, under the figure at the head.
  const both = cmp && !filtered && !data.then_missing && data.state !== 'lost' ? comparedOf(data.topics ?? []) : null;
  if (both) {
    const about = (n: number) => `≈ ${bytes(n)}`;
    items[0].bulle = t('brep.top.compared', { now: about(both.now), before: about(both.before), when: words.time(data.then, true), delta: signed(both.now - both.before, bytes) });
  }
  // The writes of the whole broker: a search has none.
  if (writes && !filtered) items[0].bulle = [items[0].bulle, writes].filter(Boolean).join(' · ');
  if (s.leaders !== undefined) {
    const copies = s.copies ?? 0;
    let why = tn('brep.top.andCopies', copies, { n: num(copies) });
    if (data.state === 'lost') {
      // Of a broker gone, a leader is taken over only where another one leads the partition today.
      const orphans = (lines ?? data.topics ?? []).flatMap((x) => x.replicas).filter((r) => r.role === 'leader' && r.leader === undefined).length;
      why = !orphans ? t('brep.top.takenOver') : t('brep.top.takenOverSome', { taken: num(Math.max(0, s.leaders - orphans)), orphans: num(orphans) });
    }
    items.push(item('leaders', tn('brep.top.leaders', s.leaders, { n: num(s.leaders) }), why));
  }
  // The copies out of the ISR are said by the answer; the figure here says that there is none, or what is moving.
  const moving = s.moving ? tn('brep.top.moving', s.moving, { n: num(s.moving) }) : t('brep.top.moving.none');
  if (data.state !== 'lost' && s.late === 0 && !data.whole?.late) items.push(item('out-of-isr', t('brep.top.noLate'), moving));
  else if (s.moving) items.push(item('moving', moving, ''));
  if (s.bytes === undefined) items.push(item('size', '—', t('brep.top.sizeUnknown'), { indisponible: s.replicas > 0, bulle: t('brep.top.sizeUnknown') }));
  else {
    // The part of the disk is that of everything the broker holds: a search does not have one.
    const why = filtered || !data.disk || wholeBytes(s) === undefined ? t('brep.top.onDisk') : t('brep.top.ofDisk', { p: words.pct((s.bytes / data.disk.total) * 100) });
    items.push(item('size', `${s.bytes_unknown ? '≥ ' : ''}${data.estimated ? '≈ ' : ''}${bytes(s.bytes)}`, why));
  }
  if (s.growth !== undefined) {
    const partial = partialOf((lines ?? data.topics ?? []).flatMap((x) => x.replicas), 'growth');
    const said = sumSaid(s.growth, partial, 'growth', (n) => signed(n, bytes));
    items.push(said === undefined ? item('growth', '—', t('brep.draw.unmeasured'), { indisponible: true }) : item('growth', said, overOf(data.at, data.then, words)));
  }
  // A broker that holds nothing has no figure to give, only its answer.
  if (!data.summary.replicas) items.length = 0;
  // A reading that failed since: what is drawn is not judged.
  const silent = data.state === 'mute' || data.state === 'isolated' || data.state === 'lost';
  let verdict: Verdict = failedAt === undefined || silent ? verdictOf(data, s, words, valuesAt) : { niveau: 'mute', nom: t('brep.top.unread', { time: words.time(failedAt, true) }), texte: t('brep.top.unreadWhy') };
  if (failedAt !== undefined && silent) verdict = { ...verdict, texte: [verdict.texte, t('brep.top.unreadWhy')].filter(Boolean).join(', ') };
  return { verdict, items };
}

export const signed = (n: number, bytes: (n: number) => string): string => `${n < 0 ? '−' : n > 0 ? '+' : ''}${bytes(Math.abs(n))}`;
