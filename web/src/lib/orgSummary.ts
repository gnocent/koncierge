// The band of six blocks of the lists of families and topics (v28): what the cluster is made of, what it produces and reads, how
// big it is, and what to look at first. `orgFigures` reads them (nothing here is worked out on the server: the counts of the
// problems, the families, the lists of topics and the rates of the cluster are already served); `orgBlocks` words them, so that a
// change of language rewords the band without a new reading.
import type { SummaryBlock } from '../components/SummaryBand.svelte';
import { api, type Counts, type Family, type TopicRow } from './api';
import { clusterRates, type ClusterRates } from './clusterRates';
import { producedWords, readWords } from './flow';
import { bytes, num } from './format';
import { t, tn } from './i18n';
import { bytesPerSecond } from './volume';

/** What the band reads. `at` is the date of the view: the size in bytes is of the present, a past date gives partitions. */
export interface OrgFigures {
  /** Absent before the first reading of the cluster. */
  counts?: Counts;
  rates: ClusterRates;
  families: Family[];
  /** How many families the cluster has (the page may hold fewer). */
  familiesTotal: number;
  /** More families than a page holds: what is added up leaves the others out. */
  partialFamilies: boolean;
  /** Topics only: those no group reads (their total, and two of them), the biggest. */
  unread?: { total: number; names: string[] };
  biggest?: TopicRow;
}

const PAGE = 1000;
// The lists are read by pages of 100 and no other size: the band takes what it needs (the first topic, two names and a total) from one.
const PAGE_OF_LIST = 100;

export async function orgFigures(cluster: string, view: 'families' | 'topics', at: number | undefined, signal: AbortSignal): Promise<OrgFigures> {
  const [issues, rates, page, unread, biggest] = await Promise.all([
    api.issues(cluster, at, signal),
    clusterRates(cluster, at, signal),
    api.families(cluster, { limit: PAGE, offset: 0, at }, signal),
    view === 'topics' ? api.topics(cluster, { limit: PAGE_OF_LIST, offset: 0, readers: 'none', nature: 'all', sort: 'name', at }, signal) : undefined,
    view === 'topics' ? api.topics(cluster, { limit: PAGE_OF_LIST, offset: 0, nature: 'all', sort: at === undefined ? 'bytes' : 'partitions', desc: true, at }, signal) : undefined,
  ]);
  const families = page.items ?? [];
  return {
    counts: issues.reading === false ? undefined : issues.counts,
    rates,
    families,
    familiesTotal: page.total,
    partialFamilies: page.total > families.length,
    unread: unread && { total: unread.total, names: (unread.items ?? []).slice(0, 2).map((r) => r.name) },
    biggest: biggest?.items?.[0],
  };
}

const NAMED = 3;

/** The names of a list, the first ones, then how many others. */
const named = (names: string[], total: number, shown: number) => {
  const list = names.slice(0, shown);
  return total > list.length ? `${list.join(', ')} ${tn('org.band.others', total - list.length)}` : list.join(', ');
};

export function orgBlocks(view: 'families' | 'topics', f: OrgFigures, at: number | undefined): SummaryBlock[] {
  const { counts, rates, families } = f;
  const live = at === undefined;
  const cut = f.partialFamilies ? `\n${t('org.band.partial', { n: num(families.length) })}` : '';
  const noCounts = t('org.band.noReading');

  const produced: SummaryBlock = {
    key: 'produced',
    picto: 'messages',
    label: t('org.band.produced'),
    // A rate says its gesture where it is written (the audit of rates.spec): « produits », « lus ».
    value: producedWords(rates.produced),
    // The bytes are an estimate of the present: the mean size of a message is not read at a past date.
    sub: live && rates.bytes !== undefined ? `${rates.bytesPartial ? '≥' : '≈'} ${bytesPerSecond(rates.bytes)} ${t('org.band.bytesWord')}` : undefined,
    tip: t('org.band.producedTip') + (rates.partial ? `\n${t('org.band.partial', { n: num(PAGE) })}` : ''),
  };
  const read: SummaryBlock = {
    key: 'read',
    picto: 'people',
    label: t('org.band.read'),
    value: readWords(rates.read),
    tip: t('org.band.readTip') + (rates.partial ? `\n${t('org.band.partial', { n: num(PAGE) })}` : ''),
  };

  if (view === 'families') {
    const active = families.reduce<Family | undefined>((a, x) => (!a || x.rate > a.rate ? x : a), undefined);
    const share = active && rates.produced > 0 ? Math.round((active.rate / rates.produced) * 100) : undefined;
    const sizeOf = (x: Family) => (live ? x.bytes : x.partitions);
    const big = families.reduce<Family | undefined>((a, x) => (!a || sizeOf(x) > sizeOf(a) ? x : a), undefined);
    const single = families.filter((x) => x.topics === 1).sort((a, b) => b.bytes - a.bytes || a.name.localeCompare(b.name));
    return [
      {
        key: 'families',
        picto: 'folder',
        label: t('org.families'),
        value: tn('org.band.families', f.familiesTotal),
        sub: counts ? `· ${tn('flow.topicCount', counts.topics)}` : undefined,
        detail: counts ? tn('unit.partitions', counts.partitions) : undefined,
        tip: counts ? undefined : noCounts,
      },
      {
        key: 'active',
        picto: 'messages',
        label: t('org.band.active'),
        value: active && active.rate > 0 ? active.name : undefined,
        sub: active && active.rate > 0 ? `· ${producedWords(active.rate)}` : undefined,
        detail: share === undefined ? undefined : t('org.band.share', { n: num(share) }),
        tip: active && active.rate > 0 ? t('org.band.activeTip') : t('org.band.noRate'),
      },
      produced,
      read,
      {
        key: 'size',
        picto: 'cylinder',
        label: t('col.size'),
        value: !big ? undefined : live ? bytes(families.reduce((n, x) => n + x.bytes, 0)) : tn('unit.partitions', families.reduce((n, x) => n + x.partitions, 0)),
        sub: live ? t('org.band.sizeNote') : undefined,
        detail: big ? t('org.band.biggestFamily', { name: big.name, size: live ? bytes(big.bytes) : tn('unit.partitions', big.partitions) }) : undefined,
        tip: (live ? t('org.band.sizeTip') : t('org.band.sizeDated')) + cut,
      },
      {
        key: 'single',
        picto: 'folder',
        label: t('org.band.single'),
        value: num(single.length),
        detail: single.length ? named(single.map((x) => x.name), single.length, NAMED) : undefined,
        tip: t('org.band.singleTip') + cut,
      },
    ];
  }

  const big = f.biggest;
  const unread = f.unread;
  return [
    {
      key: 'topics',
      picto: 'cylinder',
      label: t('org.topics'),
      value: counts ? tn('flow.topicCount', counts.topics) : undefined,
      sub: counts ? `· ${tn('unit.partitions', counts.partitions)}` : undefined,
      detail: tn('org.band.families', f.familiesTotal),
      tip: counts ? undefined : noCounts,
    },
    produced,
    read,
    {
      key: 'size',
      picto: 'cylinder',
      label: t('col.size'),
      value: !big ? undefined : live ? bytes(families.reduce((n, x) => n + x.bytes, 0)) : counts ? tn('unit.partitions', counts.partitions) : undefined,
      sub: live ? t('org.band.sizeNote') : undefined,
      detail: big ? t('org.band.biggestTopic', { name: big.name, size: live ? bytes(big.bytes) : tn('unit.partitions', big.partitions) }) : undefined,
      tip: (live ? t('org.band.sizeTip') : t('org.band.sizeDated')) + cut,
    },
    {
      key: 'unread',
      picto: 'people',
      label: t('org.band.unread'),
      value: unread ? tn('flow.topicCount', unread.total) : undefined,
      detail: unread?.total ? named(unread.names, unread.total, 2) : undefined,
      tip: t('org.band.unreadTip'),
    },
    {
      key: 'under',
      picto: 'caution',
      label: t('org.band.under'),
      value: counts ? num(counts.under_replicated) : undefined,
      detail: counts ? t('org.band.underDetail', { min: num(counts.under_min_isr), off: num(counts.offline) }) : undefined,
      tip: counts ? t('org.band.underTip') : noCounts,
    },
  ];
}
