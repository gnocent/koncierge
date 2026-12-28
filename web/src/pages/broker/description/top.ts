// The answer, the figures at the head of the tab Description of a broker, and what sets it apart. Pure: the words and the formats are
// given, no Svelte, no DOM, no clock. A figure that is not known is a dash with its reason, never 0.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { BrokerFlow, FlowDisk, FlowTotal } from '../../../lib/api/brokerFlow';
import type { BrokerDetail, LotCell } from '../../../lib/api/home';
import type { t, tn } from '../../../lib/i18n';

export interface Words {
  t: typeof t;
  tn: typeof tn;
  num: (n: number) => string;
  bytes: (n: number) => string;
  /** Of a percentage from 0 to 100. */
  pct: (n: number) => string;
  /** « 12:39 », « hier 12:39 ». */
  since: (ms: number) => string;
}
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

export interface TopInput {
  flow: BrokerFlow;
  broker: BrokerDetail;
  /** The other brokers of the cluster. */
  peers: number;
  /** The release line, « 4.0 »; absent: not read. */
  version?: string;
  /** The counts of the tab Settings; absent: not read. */
  settings?: { apart: number; waiting: number };
  narrow?: boolean;
  words: Words;
}

const item = (id: string, valeur: string, libelle: string, more: Partial<TopItem> = {}): TopItem => ({ id, testid: `broker-description-${id}`, valeur, libelle, ...more });
/** A dash under its name; why, in the bubble: the reason under the figure would be cut. */
const unknown = (id: string, name: string, reason: string): TopItem => item(id, '—', name, { indisponible: true, bulle: `${name} : ${reason}` });

/** The fullest of the disks that are read and answer. */
export function fullestOf(disks: FlowDisk[] = []): (FlowDisk & { total: number; used: number; ratio: number }) | undefined {
  return disks
    .flatMap((d) => (!d.offline && d.total && d.used !== undefined ? [{ ...d, total: d.total, used: d.used, ratio: d.used / d.total }] : []))
    .sort((a, b) => b.ratio - a.ratio)[0];
}

/** How many topics it holds; undefined when neither its replicas nor its lines say it. */
function topicsOf(flow: BrokerFlow, broker: BrokerDetail): number | undefined {
  if (broker.items) return new Set(broker.items.map((r) => r.topic)).size;
  return flow.by === 'topic' ? flow.rows.length + (flow.others?.count ?? 0) : undefined;
}

const ODD = { domain: 'bdesc.top.oddDomain', address: 'bdesc.top.oddAddress', port: 'bdesc.top.oddPort', listeners: 'bdesc.top.oddListeners' } as const;

function encryption({ identity }: BrokerDetail, { t }: Words): TopItem {
  const l = identity?.listeners ?? [];
  // What its network has unlike its peers goes before its ports, and the whole of it is in the bubble.
  const odd = identity?.odd ?? [];
  const apart = odd.length ? { said: t(ODD[odd[0]]), more: { testid: 'broker-identity-odd', bulle: odd.map((k) => t(`identity.tile.${k}`)).join(', ') } } : undefined;
  const read = identity && identity.source !== 'collected' && l.length > 0 && l.every((x) => x.protocol);
  if (!read) return item('listeners', t('bdesc.top.unread'), apart?.said ?? t('bdesc.top.listeners'), { niveau: 'mute', testid: 'broker-identity-unread', ...apart?.more });
  const secure = l.filter((x) => x.protocol!.includes('SSL')).length;
  const name = t(!secure ? 'bdesc.top.clear' : secure === l.length ? 'bdesc.top.encrypted' : 'bdesc.top.partly');
  const inner = l.find((x) => x.name === identity.inter);
  const ports = (list: typeof l) => [...new Set(list.map((x) => x.port))].join(', ');
  const outer = l.filter((x) => x !== inner);
  const said = apart ? apart.said
    : inner && outer.length ? t('bdesc.top.clientsBrokers', { clients: ports(outer), brokers: inner.port }) : t('bdesc.top.ports', { ports: ports(l) });
  return item('listeners', name, said, { niveau: 'mute', ...apart?.more });
}

/** Of when the rates of a mute broker are; what its agent still measures is of now, and estimates nothing. */
function muteSaid(since: number | undefined, { rates_at, rates }: BrokerFlow, { t, since: said }: Words): string {
  if (!since) return t('bdesc.top.muteUnknown');
  if (!rates_at) return t('bdesc.top.muteWhy', { time: said(since) });
  return rates === 'not_kept' ? t('bdesc.top.muteSince', { time: said(since) }) : t('bdesc.top.muteRates', { time: said(since), rates: said(rates_at) });
}

export function topline({ flow, broker, peers, version, settings, narrow = false, words }: TopInput): { verdict: Verdict; items: TopItem[] } {
  const { t, tn, num, bytes, pct } = words;
  const mute = broker.stale_since !== undefined && !broker.lost;
  const count = topicsOf(flow, broker);
  const holds = [count === undefined ? '' : tn('bdesc.top.topics', count), tn('bdesc.top.partitions', broker.replicas)].filter(Boolean).join(', ');
  const roles = [tn('bdesc.top.leads', broker.leaders), tn('bdesc.top.copies', broker.followers)].join(', ');
  // The controller has set it aside and it still runs: not the words of a stopped one.
  const verdict: Verdict = broker.fenced ? { niveau: 'bad', nom: t('hbroker.fenced'), texte: t('hbroker.fencedWhat') }
    : broker.lost ? { niveau: 'bad', nom: broker.stale_since === undefined ? t('hbroker.lost') : t('hbroker.lostSince', { time: words.since(broker.stale_since) }), texte: t('hbroker.lostWhat') }
    : mute ? { niveau: 'warn', nom: t('bdesc.top.mute'), texte: muteSaid(broker.stale_since, flow, words) }
    : !broker.replicas ? { niveau: 'note', nom: t('bdesc.top.nothing'), texte: peers ? tn('bdesc.top.nothingWhy', peers) : t('bdesc.top.nothingAlone') }
    : { niveau: 'note', nom: holds, texte: roles };

  const items: TopItem[] = [];
  if (mute || broker.lost) items.push(item('topics', count === undefined ? tn('bdesc.top.partitions', broker.replicas) : tn('bdesc.top.topics', count), roles));
  const floor = (v: string) => (narrow ? `≥ ${v}` : t('bdesc.atLeast', { v }));
  const rate = (x: FlowTotal) => {
    const v = `${x.estimated ? '≈ ' : ''}${bytes(x.bytes)}/s`;
    return x.partial ? floor(v) : v;
  };
  const { produced: w, read: r } = flow;
  if (!broker.replicas) items.push(item('traffic', '0', t('bdesc.top.nil')));
  else if (!broker.lost) {
    // The bubble says whether a rate is measured or reckoned, and from what: « ≈ » alone does not.
    const how = [w && t(w.estimated ? 'broker.tip.estimated' : 'broker.tip.exact'), r?.estimated && t('broker.tip.estimatedRead')].filter(Boolean).join(' ');
    if (w) items.push(item('traffic', rate(w), r ? t('bdesc.top.written', { read: rate(r) }) : t('bdesc.top.writtenOnly'), { bulle: how }));
    else if (r) items.push(item('traffic', rate(r), t('bdesc.top.readOnly'), { bulle: how }));
    else items.push(unknown('traffic', t('bdesc.top.traffic'), t(flow.rates === 'not_kept' ? 'bdesc.top.notKept' : 'bdesc.top.unmeasured')));
    const first = flow.rows[0];
    const on = flow.by === 'family' && first ? t('bdesc.top.onName', { name: first.name }) : t(narrow ? 'bdesc.top.oneTopicShort' : 'bdesc.top.oneTopic');
    // A line left incomplete has no share: its own rate, as a floor.
    if (first?.share === undefined && first?.partial && first.bytes !== undefined) items.push(item('share', floor(`≈ ${bytes(first.bytes)}/s`), on));
    else if (first?.share === undefined) items.push(unknown('share', on, t(flow.rates === 'not_kept' ? 'bdesc.top.notKept' : 'bdesc.top.unmeasured')));
    else items.push(item('share', pct(first.share), on, flow.shares_partial ? { bulle: t('bdesc.top.sharesPartial') } : {}));
  }
  const disk = fullestOf(flow.disks);
  if (disk) items.push(item('disk', pct(disk.ratio * 100), t('bdesc.top.diskTaken', { total: bytes(disk.total) }), disk.level ? { niveau: disk.level } : {}));
  else if (!broker.lost) items.push(unknown('disk', t('bdesc.top.disk'), t('bdesc.top.unread')));
  if (broker.lost) return { verdict, items };

  const apart = settings ? settings.apart + settings.waiting : 0;
  const alike = !settings ? t('bdesc.top.settingsUnread') : apart ? tn('bdesc.top.apart', apart)
    : !peers ? t('bdesc.top.alone') : narrow ? t('bdesc.top.alikeShort') : tn('bdesc.top.alike', peers);
  items.push(version ? item('version', `Kafka ${version} ↗`, alike) : unknown('version', t('bdesc.top.version'), t('bdesc.top.unread')));
  if (!mute) items.push(encryption(broker, words));
  return { verdict, items };
}

export interface Apart { value: string; text: string; niveau?: 'warn' | 'bad' }

/** What sets the broker apart, at the right of its name: the first rule that applies. The screen does not judge the unevenness again. */
export function apartOf({ flow, broker, cell, stateTimes, words }: Pick<TopInput, 'flow' | 'broker' | 'words'> & { cell?: Pick<LotCell, 'times' | 'uneven'>; stateTimes?: number }): Apart | null {
  const { t, num, pct } = words;
  if (broker.lost) return null;
  if (broker.stale_since !== undefined) return { value: words.since(broker.stale_since), text: t('bdesc.apart.lastAnswer'), niveau: 'warn' };
  if (!broker.replicas) return null;
  const disk = fullestOf(flow.disks);
  if (disk?.level) return { value: pct(disk.ratio * 100), text: t((flow.disks?.length ?? 0) > 1 ? 'bdesc.apart.fullestDisk' : 'bdesc.apart.disk'), niveau: disk.level };
  const times = stateTimes ?? cell?.times;
  if (cell?.uneven && times !== undefined) return { value: t('bdesc.apart.times', { n: num(Math.floor(times)) }), text: t('bdesc.apart.peers'), niveau: 'warn' };
  const top = broker.largest_topics?.[0];
  if (flow.by === 'family' && top) return { value: pct(top.share), text: t('bdesc.apart.topicDisk') };
  if (cell?.times === undefined) return null;
  return { value: t('bdesc.apart.times', { n: num(Math.round(cell.times * 10) / 10) }), text: t('bdesc.apart.peers') };
}
