// The six blocks of the overview (components/SummaryBand.svelte): the brokers, the topics, the consumers, what is
// produced, what is read and the storage. `loadOverview` reads what the map does not hold; `overviewBlocks` writes the
// blocks from the map and from that, so that a block whose data is missing says "—" and why, and invents nothing.
import { api, type ClusterFeature, type ClusterMap, type GroupCounts } from './api';
import { clusterRates, type ClusterRates } from './clusterRates';
import { bytes, fullRate, num, pct } from './format';
import { t, tn } from './i18n';
import { eachBroker } from './reading.svelte';
import { count } from './groupSay';
import { topicsOf } from './technical';
import type { SummaryBlock } from '../components/SummaryBand.svelte';
import { bytesPerSecond } from './volume';

/** The widths of the maquette: the blocks do not all hold as much. */
export const OVERVIEW_WIDTHS = '.95fr 1.12fr 1.15fr 1.05fr 1.05fr 1.2fr';

export interface OverviewData {
  groups?: { total: number; counts: GroupCounts };
  rates?: ClusterRates;
  /** Null: the features were not read (a date in the past, or no answer); undefined: the summary did not answer. */
  features?: ClusterFeature[] | null;
  /** The leader of the quorum of the metadata, dedicated controllers included; undefined when it was not read (ZooKeeper, no answer). */
  controller?: number;
}

/** What the map does not hold, each part read apart: a failure of one leaves the others. */
export async function loadOverview(cluster: string, at: number | undefined, signal: AbortSignal): Promise<OverviewData> {
  const none = <T>(p: Promise<T>) => p.catch(() => undefined);
  // One read of the families (the rates carry their number), one of the summary (features and quorum): the page does not read them again.
  const [groups, rates, features] = await Promise.all([
    none(api.groups(cluster, { limit: 1, offset: 0, at }, signal)),
    none(clusterRates(cluster, at, signal)),
    none(api.features(cluster, at, signal)),
  ]);
  return {
    groups: groups?.counts ? { total: groups.total, counts: groups.counts } : undefined,
    rates,
    features: features ? features.features : undefined,
    controller: features?.quorum?.leader_id,
  };
}

/** The version of Kafka guessed from the name of the level of metadata.version ("4.4-IV2" is a 4.4). */
export const kafkaVersion = (features: ClusterFeature[] | null | undefined) => /^(\d+\.\d+)/.exec(features?.find((f) => f.name === 'metadata.version')?.level_name ?? '')?.[1];

export function overviewBlocks(map: ClusterMap | null, data: OverviewData | null): SummaryBlock[] {
  const brokers: { id: number; lost: boolean; leader: boolean; used: number | null; total: number }[] = [];
  if (map)
    eachBroker(map, (b) => brokers.push({ id: b.id, lost: b.lost, leader: b.quorum_leader, used: b.disk_total > 0 ? b.disk_total - b.disk_usable : null, total: b.disk_total }));
  const waiting = t('ov.tip.waiting');

  // Brokers: those that answer, the others by name, the controller and the version of Kafka.
  const offline = brokers.filter((b) => b.lost).map((b) => b.id);
  // The leader of the quorum, read in the summary: it may be a dedicated controller that the map does not hold. Else the broker the map marks.
  const controller = data?.controller ?? brokers.find((b) => b.leader)?.id;
  const version = kafkaVersion(data?.features);
  const brokersBlock: SummaryBlock = {
    key: 'brokers',
    picto: 'broker',
    label: t('ov.brokers'),
    value: map ? t('ov.online', { n: num(brokers.length - offline.length) }) : undefined,
    detail: map
      ? [offline.length ? tn('ov.offline', offline.length, { list: offline.join(', ') }) : '', controller !== undefined ? t('ov.controller', { id: controller }) : '', version ? t('ov.kafka', { v: version }) : ''].filter(Boolean).join(' · ')
      : undefined,
    // What the detail may lack, said: the controller and the version come from the summary of the cluster, read live under KRaft.
    tip: map ? [controller === undefined ? t('ov.tip.noController') : '', version ? '' : t('ov.tip.noVersion')].filter(Boolean).join('\n') || undefined : waiting,
  };

  const topicsBlock: SummaryBlock = {
    key: 'topics',
    picto: 'cylinder',
    label: t('ov.topics'),
    value: map ? tn('ov.topics.n', topicsOf(map.counts.topics, map.technical).n) : undefined,
    // The partitions go in the detail, not after the value: two texts side by side are both cut in a narrow block.
    detail: map ? [tn('ov.partitions', map.counts.partitions), data?.rates ? tn('ov.families', data.rates.total) : ''].filter(Boolean).join(' · ') : undefined,
    tip: map ? topicsOf(map.counts.topics, map.technical, tn, count).tip : waiting,
  };

  const g = data?.groups;
  const groupsBlock: SummaryBlock = {
    key: 'groups',
    picto: 'people',
    label: t('ov.groups'),
    value: g ? tn('ov.groups.n', g.total) : undefined,
    detail: g ? [tn('ov.active', g.counts.activity.active), tn('ov.stopped', g.counts.verdict.stopped), t('ov.slow', { n: num(g.counts.verdict.slow) })].join(' · ') : undefined,
    tip: g ? undefined : waiting,
  };

  const r = data?.rates;
  const partial = r?.partial ? t('ov.partial') : undefined;
  const producedBlock: SummaryBlock = {
    key: 'produced',
    picto: 'net-in',
    label: t('ov.produced'),
    value: r ? t('ov.rate', { n: fullRate(r.produced) }) : undefined,
    detail: r ? (partial ?? (r.bytes !== undefined ? `${r.bytesPartial ? '≥' : '≈'} ${bytesPerSecond(r.bytes)}` : undefined)) : undefined,
    tip: r ? t('ov.tip.produced') : waiting,
  };
  const readBlock: SummaryBlock = {
    key: 'read',
    picto: 'net-out',
    label: t('ov.read'),
    value: r ? t('ov.rate', { n: fullRate(r.read) }) : undefined,
    detail: partial,
    tip: r ? t('ov.tip.read') : waiting,
  };

  // Storage: the disks of the brokers that tell theirs, and the fullest.
  const disks = brokers.filter((b) => b.used !== null);
  const used = disks.reduce((n, b) => n + (b.used ?? 0), 0);
  const total = disks.reduce((n, b) => n + b.total, 0);
  const fullest = disks.reduce<(typeof disks)[number] | null>((m, b) => (!m || (b.used ?? 0) / b.total > (m.used ?? 0) / m.total ? b : m), null);
  const storageBlock: SummaryBlock = {
    key: 'storage',
    picto: 'disk',
    label: t('ov.storage'),
    value: disks.length ? bytes(used) : undefined,
    sub: disks.length ? t('ov.storage.of', { total: bytes(total) }) : undefined,
    detail: fullest ? t('ov.storage.detail', { pct: pct((used / total) * 100), id: fullest.id, full: pct(((fullest.used ?? 0) / fullest.total) * 100) }) : undefined,
    tip: disks.length ? t('ov.tip.storage') : t('ov.tip.noDisk'),
  };

  return [brokersBlock, topicsBlock, groupsBlock, producedBlock, readBlock, storageBlock];
}
