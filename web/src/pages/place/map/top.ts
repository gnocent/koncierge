// The verdict and the five figures of the map of a cluster. Pure: the words are given. A figure that is not known is a
// dash, never 0; the verdict names the measure by which a broker stands out, and says when nothing could be compared.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { ClusterMap, Counts, LotMeasureId } from '../../../lib/api/home.ts';
import { bytes, pct, written } from '../../../lib/format.ts';
import { count, DASH, hour, list, when } from '../../../lib/groupSay.ts';
import { topicsOf } from '../../../lib/technical.ts';
import { lineFits } from '../../../lib/topFit.ts';
import { diskSpace, oddOf, total, type BrokerFact, type Facts } from '../board/facts.ts';

export interface Words {
  t: (key: string, vars?: Record<string, string | number>) => string;
  tn: (key: string, n: number, vars?: Record<string, string | number>) => string;
}

export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

export interface TopInput {
  facts: Facts;
  counts: Counts;
  /** Among `counts.topics`, the technical ones. */
  technical?: number;
  /** Among `counts.groups`, those that nobody reads. */
  groupsStopped?: number;
  /** Messages a second written to the cluster; null when not known. */
  messages: number | null;
  narrow: boolean;
  unit?: 'bytes' | 'msgs';
  messagesRead?: number | null;
  /** The messages a second of the whole cluster, said where no broker has a rate. */
  clusterRates?: ClusterMap['rates'];
  /** Brokers present whose messages a second are not measured, written and read. */
  messagesMissing?: number;
  messagesReadMissing?: number;
  /** The title of a severe problem that no broker says: the controller quorum, or an address that answers for another cluster. */
  quorum?: string;
  /** The title of the problem of a reading that lacks topics or partitions: the counts below do not have them. */
  incomplete?: string;
  /** A problem of the disks is severe for the server, such as full in three days: as serious here as on the fleet. */
  disksSevere?: boolean;
  /** The last reading of the rates failed: when those kept were read (ms), null when none is. */
  ratesOld?: { at: number | null };
  /** The present of the view (ms): a broker lost on another day is said with it. */
  now?: number;
  words: Words;
  /** Every rack and machine is served good: what stands out on a broker is said without colour. */
  calm?: boolean;
}

/** Rates that were not read again give neither a green nor an advice: their hour is said, amber at most. */
export function oldRates(v: Verdict, old: TopInput['ratesOld'], under: number, online: string, { t, tn }: Words): Verdict {
  if (!old || v.niveau === 'bad') return v;
  // A known problem keeps its name, and so its advice: only the hour of the rates is added.
  if (v.niveau === 'warn') return { ...v, texte: `${old.at === null ? t('pb.ratesNotRead') : t('pb.ratesOf', { time: hour(old.at / 1000) })} ; ${v.texte}` };
  return {
    niveau: 'warn',
    nom: under ? tn('pb.underReplicated', under, { n: count(under) }) : t('pb.ratesNotRead'),
    texte: old.at === null ? online : `${t('pb.ratesOf', { time: hour(old.at / 1000) })} ; ${online}`,
  };
}

const LABELS: Record<string, string> = {
  'summary-topics': 'pb.label.topics', 'summary-groups': 'pb.groups', 'summary-produced': 'pb.produced', 'summary-read': 'pb.read',
  'summary-storage': 'pb.disk', 'summary-brokers': 'pb.label.brokers', 'summary-leaders': 'pb.label.leaders', 'summary-replicas': 'pb.label.replicas',
};

/** The head while the map drawn is not yet that of the date asked: nothing of it is said under this date. */
export function pending({ items }: { items: TopItem[] }, t: Words['t']): { verdict: Verdict; items: TopItem[]; about?: number } {
  return {
    verdict: { niveau: 'mute', nom: t('pb.reading'), texte: '' },
    items: items.map(({ id, testid }) => ({ id, testid, libelle: t(LABELS[testid]), valeur: DASH, indisponible: true, bulle: t('pb.reading') })),
  };
}

/** The measures that may name a broker, the first that stands out first. */
const NAMED: LotMeasureId[] = ['bytes_in', 'bytes_out', 'leaders', 'disk'];

/** The brokers present whose figure of a measure was not read: a sum without them is a floor. */
export const unreadOf = (brokers: BrokerFact[], measure: LotMeasureId) => brokers.filter((b) => !b.lost && !b.cells[measure]).length;
export const atLeast = (said: string, missing: number, t: Words['t']) => (missing ? t('pb.atLeast', { v: said }) : said);
/** Those that make a sum a floor: not read, or read in part (messages of unknown size left out). */
export const floorOf = (brokers: BrokerFact[], measure: LotMeasureId) => brokers.filter((b) => !b.lost && (!b.cells[measure] || b.cells[measure]!.partial)).length;

/** Written before the rate of a broker that is read in part. */
export const floorSign = (b: Pick<BrokerFact, 'cells'>, measure: LotMeasureId) => (b.cells[measure]?.partial ? '≥ ' : '');
/** What the bubble of the processor of a broker says: its own, then that of its machine, each under its name (the two differ: a machine
 *  holds several brokers); or that the value is its machine's. */
export function cpuSaid(b: Pick<BrokerFact, 'id' | 'machine' | 'cells'>, t: Words['t']): string | undefined {
  const c = b.cells.cpu;
  if (!c) return undefined;
  if (c.of_machine) return t('pb.cpu.ofMachine');
  const own = t('pb.cpu.own', { id: b.id, p: pct(c.value * 100) });
  return c.machine === undefined ? own : `${own}\n${t('pb.cpu.machine', { name: b.machine, p: pct(c.machine * 100) })}`;
}
/** The part of what the brokers take that one takes; none of a sum that is a floor. */
export function shareIn(brokers: BrokerFact[], b: BrokerFact): number | null {
  const all = total(brokers.filter((x) => !x.lost), 'bytes_in');
  return floorOf(brokers, 'bytes_in') || !all || !b.cells.bytes_in ? null : b.cells.bytes_in.value / all;
}

/** A sum over brokers, whether it is a floor, and how many of them are not read; null when none is. */
export function rateOf(brokers: BrokerFact[], measure: LotMeasureId): { v: number; floor: boolean; unread: number } | null {
  const v = total(brokers, measure);
  return v === null ? null : { v, floor: floorOf(brokers, measure) > 0, unread: unreadOf(brokers, measure) };
}

/** « See the problem on the map », read on the map: the problem itself, or what the broker holds more than the others; `back` is
 *  the address of the map. Nothing more can be said of another cause. */
export function readOnMap<C extends { texte: string; href?: string }>(advice: C[], back: string, cause: string | undefined, say: { issue?: { href: string; name: string }; replicas: string; generic: string; words: { issue: string; uneven: string } }): (C & { voir?: { name: string; icon: 'bell' } })[] {
  return advice.flatMap((c) => {
    if (c.href !== back) return [c];
    if (say.issue) return [{ ...c, texte: c.texte === say.generic ? say.words.issue : c.texte, href: say.issue.href, voir: { name: say.issue.name, icon: 'bell' as const } }];
    return cause === 'uneven' ? [{ ...c, texte: say.words.uneven, href: say.replicas }] : [];
  });
}

/** What the disks of brokers take and hold: floors, and no part, when a disk is not measured. */
export function diskSaid(brokers: BrokerFact[], t: Words['t']): { used: string; total: string; share: number | null } | null {
  const space = diskSpace(brokers);
  if (!space) return null;
  const floor = (v: number) => atLeast(bytes(v), space.missing ?? 0, t);
  return { used: floor(space.used), total: floor(space.total), share: space.missing ? null : space.used / space.total };
}

/** Whether the gestures that move or elect are offered: to who may, and while the quorum holds. */
export const gesturesOpen = (may: boolean, quorum: unknown) => may && !quorum;

/** What the list of the problems holds, said under an object shown in its place: what cries, else the rest; then the operations. Nothing of a map of another date. */
export function elsewhereOf(items: readonly { severity: string }[], operations: number, behind: boolean): { key: 'severe' | 'warn' | 'info' | 'ops'; n: number }[] {
  if (behind) return [];
  const of = (key: 'severe' | 'warn' | 'info') => ({ key, n: items.filter((i) => i.severity === key).length });
  const cries = [of('severe'), of('warn')].filter((x) => x.n);
  const rest = cries.length ? cries : [of('info')].filter((x) => x.n);
  return operations ? [...rest, { key: 'ops', n: operations }] : rest;
}

/** Whether the server calls the disks severe: too full, or full too soon. */
export const severeDisks = (items: readonly { kind: string; severity: string }[]) =>
  items.some((i) => i.severity === 'severe' && ['disk_full', 'disk_saturation', 'host_disk_full', 'host_disk_saturation'].includes(i.kind));

/** The problems no broker says: a lost quorum or another cluster answering, and a reading that lacks topics or partitions. */
export function wholeCluster<I extends { kind: string; severity: string }>(items: readonly I[]): { quorum?: I; incomplete?: I } {
  return {
    quorum: items.find((i) => (i.kind === 'controller_lost' || i.kind === 'cluster_changed') && i.severity === 'severe'),
    incomplete: items.find((i) => i.kind === 'reading_incomplete'),
  };
}

export function topline({ facts, counts: c, technical, groupsStopped, clusterRates, messages, narrow, unit, messagesRead = null, messagesMissing = 0, messagesReadMissing = 0, quorum, incomplete, disksSevere = false, ratesOld, now, words, calm }: TopInput): { verdict: Verdict; items: TopItem[]; about?: number } {
  const { t, tn } = words;
  const live = facts.brokers.filter((b) => !b.lost);
  const gone = facts.brokers.filter((b) => b.lost);
  const full = live.filter((b) => b.disk).sort((a, b) => b.cells.disk!.value - a.cells.disk!.value);
  const manyFull = full.length > live.length / 2;
  /** The level of most disks nearly full: the verdict and the figure of the storage say the same. */
  const fullLevel: 'bad' | 'warn' = disksSevere || full.some((b) => b.disk === 'bad') ? 'bad' : 'warn';
  const online = tn('pb.online', live.length, { n: count(live.length) });
  // No part of a sum that is a floor.
  const share = (b: BrokerFact, m: LotMeasureId) => (floorOf(live, m) ? null : pct((b.cells[m]!.value / total(live, m)!) * 100));

  // The broker the verdict is about: the one the drawing frames loudly.
  let about: number | undefined;
  const fullest = (): Verdict => {
      const b = full[0];
      const value = pct(b.cells.disk!.value * 100);
      const dirs = b.map.dirs ?? [];
      const worst = dirs.length > 1 ? [...dirs].filter((d) => d.total > 0).sort((x, y) => y.used / y.total - x.used / x.total)[0] : undefined;
      const at = worst ? t('pb.dirAt', { dir: worst.dir.split('/').filter(Boolean).at(-1) ?? worst.dir, p: value }) : value;
      about = b.id;
      return { niveau: b.disk || 'warn', nom: t(b.disk === 'bad' ? 'pb.nearlyFull' : 'pb.filling', { id: b.id }), texte: `${at} ; ${online}` };
  };
  const verdict = (): Verdict => {
    if (c.offline) return { niveau: 'bad', nom: tn('pb.offline', c.offline, { n: count(c.offline) }), texte: t('pb.offlineWhy', { online }) };
    if (gone.length) {
      const since = gone[0].lot?.lost_since;
      const missing = c.under_replicated ? tn('pb.underReplicated', c.under_replicated, { n: count(c.under_replicated) }) : online;
      return {
        niveau: 'bad',
        nom: tn('pb.absent', gone.length, { ids: list(gone.map((b) => String(b.id))) }),
        texte: since === undefined ? missing : t('pb.since', { time: when(since / 1000, (now ?? since) / 1000), what: missing }),
      };
    }
    // The brokers may all answer while the quorum is lost (no change of metadata goes through), or be those of another cluster.
    if (quorum) return { niveau: 'bad', nom: quorum, texte: online };
    if (manyFull) {
      // What to do is that of the fullest.
      about = full[0].id;
      return { niveau: fullLevel, nom: tn('pb.manyFull', full.length, { n: full.length, total: live.length }), texte: online };
    }
    if (c.under_min_isr) return { niveau: 'bad', nom: tn('pb.underIsr', c.under_min_isr, { n: count(c.under_min_isr) }), texte: online };
    /** The broker that stands out, or the fullest disk. */
    const apart = (): Verdict | undefined => {
      if (full[0]?.disk === 'bad') return fullest();
      const odd = oddOf(live, NAMED);
      if (odd) {
        const { broker: b, measure: m } = odd;
        const times = b.cells[m]!.times;
        const p = m === 'bytes_in' || m === 'bytes_out' ? share(b, m) : null;
        const why = p !== null ? t(m === 'bytes_in' ? 'pb.ofFlow' : 'pb.ofRead', { p })
          : (m === 'bytes_in' || m === 'bytes_out') && times === undefined ? ''
          // A median of 0 gives no « times ».
          : times === undefined ? t(`pb.alone.${m}`)
          : t(`pb.times.${m}`, { x: written(times, times < 5 ? 1 : 0) });
        about = b.id;
        return { niveau: 'warn', nom: t(m === 'leaders' || m === 'disk' ? 'pb.holdsMore' : 'pb.tooMuch', { id: b.id }), texte: why ? `${why} ; ${online}` : online };
      }
      if (full.length) return fullest();
    };
    const gap = apart();
    if (gap && !calm) return gap;
    if (gap) about = undefined;
    // What was read to be wrong or not read comes before what cannot be compared.
    if (c.under_replicated) return { niveau: 'warn', nom: tn('pb.underReplicated', c.under_replicated, { n: count(c.under_replicated) }), texte: online };
    // Nothing is known to be missing only when the reading is whole.
    if (incomplete) return { niveau: 'warn', nom: incomplete, texte: online };
    const stale = live.filter((b) => b.stale).length;
    if (stale) return { niveau: 'mute', nom: tn('pb.brokersUnread', stale, { n: count(stale) }), texte: online };
    if (gap) return { niveau: 'ok', nom: t('pb.state.ok'), texte: `${gap.nom}, ${gap.texte}` };
    // Nothing read of the load: the balance is not known, not good.
    if (total(live, 'bytes_in') === null) return { niveau: 'mute', nom: t('pb.unmeasured'), texte: online };
    if (!facts.compared.length) return { niveau: 'note', nom: t('pb.fewNeighbours'), texte: online };
    if (!facts.compared.includes('bytes_in')) return { niveau: 'mute', nom: t('pb.unmeasured'), texte: online };
    return { niveau: 'ok', nom: t('pb.spread'), texte: t('pb.nothingMissing', { online }) };
  };

  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    id, testid: `summary-${id}`, libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, bulle: t('pb.notMeasured'), niveau: undefined } : {}),
  });
  const rate = (v: number | null) => (v === null ? null : t('pb.rate', { v: bytes(v) }));
  const fresh = c.partitions - c.under_replicated;
  // A reading that lacks topics or partitions counts floors, and says nothing of all of them.
  const counted = (said: string) => atLeast(said, incomplete ? 1 : 0, t);
  const first = c.under_min_isr
    ? tile('topics', counted(tn('pb.partitions', c.under_min_isr, { n: count(c.under_min_isr) })), t('pb.belowMin'), { niveau: 'bad' })
    : c.under_replicated
      ? tile('topics', counted(t('pb.upToDate', { n: count(fresh) })), counted(tn('pb.outOf', c.partitions, { n: count(c.partitions) })))
      : tile('topics', counted(tn('pb.topics', topicsOf(c.topics, technical).n, { n: count(topicsOf(c.topics, technical).n) })), incomplete ? counted(tn('pb.partitions', c.partitions, { n: count(c.partitions) })) : tn(narrow ? 'pb.allFreshShort' : 'pb.allFresh', c.partitions, { n: count(c.partitions) }), { bulle: topicsOf(c.topics, technical, tn, count).tip });
  const space = diskSpace(facts.brokers);
  const [missingIn, missingOut] = [unreadOf(live, 'bytes_in'), unreadOf(live, 'bytes_out')];
  const [floorIn, floorOut] = [floorOf(live, 'bytes_in'), floorOf(live, 'bytes_out')];
  const readMissing = unit === 'msgs' ? messagesReadMissing : missingOut;
  const readFloor = unit === 'msgs' ? messagesReadMissing : floorOut;
  const floor = (v: string | null, missing: number) => (v === null ? null : atLeast(v, missing, t));
  const unread = (label: string, missing: number) => (missing && missing < live.length ? `${label}, ${tn('pb.brokersUnread', missing, { n: count(missing) })}` : label);
  const msgs = (v: number | null) => (v === null ? null : t('pb.msgRate', { v: count(v) }));
  const bytesIn = rate(total(live, 'bytes_in'));
  // Without an agent no broker says what is read of it, nor for its first minutes what is written: the messages of the cluster are known.
  // Nothing yet of a side that is not measured whole is a dash, not « at least 0 ».
  const ofAll = (v: number | undefined, partial?: boolean) => (v === undefined || (partial && !v) ? null : floor(msgs(v), partial ? 1 : 0));
  const writtenByAll = ofAll(clusterRates?.produce, clusterRates?.produce_partial);
  const readByAll = ofAll(clusterRates?.read, clusterRates?.read_partial);
  const items = [
    first,
    tile('groups', count(c.groups), groupsStopped ? tn('pb.groupsStopped', groupsStopped, { n: count(groupsStopped) }) : t('pb.groups')),
    unit === 'msgs'
      ? tile('produced', floor(msgs(messages), messagesMissing) ?? writtenByAll, unread(bytesIn === null ? t('pb.produced') : t('pb.producedBytes', { v: floor(bytesIn, floorIn)! }), messagesMissing))
      : tile('produced', floor(bytesIn, floorIn) ?? writtenByAll, unread(messages === null || (bytesIn === null && writtenByAll !== null) ? t('pb.produced') : t('pb.producedMsgs', { v: floor(count(messages), messagesMissing)! }), missingIn)),
    tile('read', floor(unit === 'msgs' ? msgs(messagesRead) : rate(total(live, 'bytes_out')), readFloor) ?? readByAll, unread(t('pb.read'), readMissing)),
    tile('storage', space && floor(bytes(space.used), space.missing ?? 0), space ? unread(t('pb.ofDisk', { v: floor(bytes(space.total), space.missing ?? 0)! }), space.missing ?? 0) : t('pb.disk'), manyFull ? { niveau: fullLevel } : {}),
  ];
  const judged = verdict();
  const said = oldRates(judged, ratesOld, c.under_replicated, online, words);
  return { verdict: said, items, about: said.nom === judged.nom ? about : undefined };
}

/** The head with the short words when the long ones do not hold in `width` (0: not measured yet). */
export function fitted(input: Omit<TopInput, 'narrow'>, width: number) {
  const long = topline({ ...input, narrow: false });
  return !width || lineFits(long.verdict, long.items, width) ? long : topline({ ...input, narrow: true });
}
