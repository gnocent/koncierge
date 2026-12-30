// What the page of a rack or of a machine says first (verdict, figures), its advice and the topics a stop would touch.
// Pure: the words are given. A count that is not known is a dash or is left unsaid, never 0.
import { fullFirst } from '../../../lib/diskFull.ts';
import { fullDay } from '../../../lib/fullDay.ts';
import { oldRates } from '../map/top.ts';
import type { Verdict } from '../../../components/frame/Indicators.svelte';
import type { Counts, DomainExposure, Exposure, Issue, LotMeasureId, Scope } from '../../../lib/api/home.ts';
import { bytes, pct, written } from '../../../lib/format.ts';
import { count, DASH, list, when } from '../../../lib/groupSay.ts';
import type { AdviceTarget } from '../../../lib/objectAdvice.ts';
import { canStop, staleIn } from './loss.ts';
import { atLeast, floorOf, type TopItem, type Words } from '../map/top.ts';
import { diskTone } from '../../../lib/limits.ts';
import { diskSpace, oddOf, total, type BrokerFact, type Facts, type MachineFact, type RackFact } from './facts.ts';

export type PlaceKind = Scope & ('rack' | 'machine');

export interface PlaceInput {
  facts: Facts;
  kind: PlaceKind;
  name: string;
  counts: Counts;
  /** What a stop of the place would do; undefined while not read. */
  loss?: DomainExposure;
  /** The titles of the problems of the whole cluster, as on the map (TopInput). */
  quorum?: string;
  incomplete?: string;
  /** The rates were not read again: the hour of those shown, as on the map. */
  ratesOld?: { at: number | null };
  /** The present of the view (ms), as on the map. */
  now?: number;
  words: Words;
  /** The level the server serves of the place (its pill): the verdict is never graver. Undefined while not served. */
  state?: 'ok' | 'warn' | 'bad' | 'mute';
}

/** The measures that may name a place or a broker, the first that stands out first. */
const NAMED: LotMeasureId[] = ['bytes_in', 'bytes_out', 'leaders', 'disk'];

export const placeOf = (facts: Facts, kind: PlaceKind, name: string): MachineFact | RackFact | undefined =>
  (kind === 'rack' ? facts.racks : facts.machines).find((p) => p.name === name);

const sum = (brokers: BrokerFact[], of: 'leaders' | 'replicas' | 'out_of_isr') => brokers.reduce((a, b) => a + b.map[of], 0);
const percent = (v: number) => pct(v * 100);

/** Why nothing says the place may be stopped: some of its brokers are not read; null when all are. */
export function unreadSaid(brokers: BrokerFact[], scope: Scope, tn: Words['tn']): string | null {
  const n = staleIn(brokers);
  return n ? tn(`pb.place.do.unread.${scope}`, n, { n: count(n) }) : null;
}

/** What the verdict and the advice both stand on. */
function situation(facts: Facts, place: MachineFact, loss?: DomainExposure) {
  const live = place.brokers.filter((b) => !b.lost);
  const gone = place.brokers.filter((b) => b.lost);
  const hurt = loss ? loss.offline_added || loss.under_min_isr_added : undefined;
  const loaded = NAMED.find((m) => place.cells[m]?.uneven);
  return {
    live,
    gone,
    off: !live.length,
    bare: !gone.length && place.brokers.every((b) => !b.map.replicas),
    late: live.filter((b) => b.map.out_of_isr > 0),
    full: live.filter((b) => b.disk).sort((a, b) => b.cells.disk!.value - a.cells.disk!.value),
    hurt,
    stop: loss && canStop(loss),
    before: loss?.offline_before ?? 0,
    loaded,
    odd: oddOf(live, NAMED),
    all: facts.brokers,
  };
}

/** The part of the cluster that the place has of a measure; null when not known. */
function shareOf(facts: Facts, brokers: BrokerFact[], measure: LotMeasureId): number | null {
  // No part of a sum that is short of a broker.
  if (floorOf(brokers, measure) || floorOf(facts.brokers, measure)) return null;
  const mine = total(brokers, measure);
  const all = total(facts.brokers.filter((b) => !b.lost), measure);
  return mine === null || !all ? null : mine / all;
}

function fullestDir(b: BrokerFact): string {
  const value = percent(b.cells.disk!.value);
  const dirs = (b.map.dirs ?? []).filter((d) => d.total > 0);
  if (dirs.length < 2) return value;
  const worst = dirs.sort((x, y) => y.used / y.total - x.used / x.total)[0];
  return `${worst.dir.split('/').filter(Boolean).at(-1) ?? worst.dir} ${value}`;
}

/** The first disk of a place to be full, and the day, within the horizon of the other pages; nothing without a known pace. */
export function firstFull(brokers: BrokerFact[], disks: { scope: string; name: string; full_on?: number }[], now = Date.now()): { id: number; day: string } | undefined {
  let first: { id: number; at: number } | undefined;
  for (const b of brokers) {
    const at = b.lost ? undefined : fullFirst(disks.find((d) => d.scope === 'broker' && d.name === String(b.id)));
    if (at !== undefined && (!first || at < first.at)) first = { id: b.id, at };
  }
  const day = first && fullDay(first.at, now);
  return day === undefined ? undefined : { id: first!.id, day };
}

/** Where the advice of an object leads from the map and from the page of a place. */
export function adviceHref(to: AdviceTarget, base: string, keep: (path: string, q?: Record<string, string>) => string): string | undefined {
  const e = encodeURIComponent;
  if (to.to === 'broker') return keep(`${base}/b/${to.broker}`, { tab: 'health' });
  if (to.to === 'replicas') return keep(`${base}/b/${to.broker}`, { tab: 'replicas' });
  if (to.to === 'topic') return keep(`${base}/t/${e(to.topic)}`);
  if (to.to === 'config') return to.topic ? keep(`${base}/t/${e(to.topic)}`, { tab: 'config' }) : undefined;
  if (to.to === 'group') return keep(`${base}/g/${e(to.group)}`);
  if (to.to === 'members') return keep(`${base}/g/${e(to.group)}`, { view: 'members' });
  if (to.to === 'connector') return keep(`${base}/connect/${e(to.connect)}/${e(to.connector)}`);
  return to.to === 'map' || to.to === 'brokers' ? keep(base) : undefined;
}

export function placeVerdict(input: PlaceInput): Verdict | null {
  let v = judged(input);
  if (!v) return null;
  if (input.state === 'warn' && v.niveau === 'bad') v = { ...v, niveau: 'warn' };
  const { facts, kind, name, ratesOld, words } = input;
  const n = placeOf(facts, kind, name)!.brokers.length;
  // The count of the cluster is not that of the place: only « not read » is said.
  return oldRates(v, ratesOld, 0, words.tn('pb.place.brokersOf', n, { n: count(n), total: count(facts.brokers.length) }), words);
}

function judged({ facts, kind, name, counts: c, loss, quorum, incomplete, now, words: { t, tn }, state }: PlaceInput): Verdict | null {
  const place = placeOf(facts, kind, name);
  if (!place) return null;
  const s = situation(facts, place, loss);
  const n = place.brokers.length;
  const of = { n: count(n), total: count(facts.brokers.length) };
  const where = tn('pb.place.brokersOf', n, of);
  const short = (v: number) => tn('pb.underReplicated', v, { n: count(v) });
  const since = s.gone[0]?.lot?.lost_since;
  const at = since === undefined ? undefined : when(since / 1000, (now ?? since) / 1000);

  if (s.off) {
    return {
      niveau: 'bad',
      nom: at ? t(`pb.place.offSince.${kind}`, { time: at }) : t(`pb.place.off.${kind}`),
      texte: c.under_replicated ? short(c.under_replicated) : t('pb.place.noneOnline'),
    };
  }
  // A problem of the whole cluster, as on the map.
  const lacking: Verdict | null = incomplete ? { niveau: 'warn', nom: incomplete, texte: where } : null;
  const lost: Verdict | null = quorum ? { niveau: 'bad', nom: quorum, texte: where } : null;
  if (s.bare) return lost ?? lacking ?? { niveau: 'ok', nom: t(`pb.place.bare.${kind}`), texte: tn('pb.place.nothingToLose', s.live.length, { n: count(s.live.length) }) };
  if (s.late.length) {
    const late = sum(s.late, 'out_of_isr');
    const on = tn('pb.place.onBrokers', s.late.length, { ids: list(s.late.map((b) => String(b.id))) });
    return {
      niveau: 'bad',
      nom: tn('pb.place.late', late, { n: count(late) }),
      texte: c.offline ? `${on} ; ${tn('pb.offline', c.offline, { n: count(c.offline) })}` : on,
    };
  }
  if (s.gone.length) {
    const missing = sum(s.gone, 'replicas');
    const what = tn('pb.place.missing', missing, { n: count(missing) });
    return {
      niveau: 'bad',
      nom: tn('pb.absent', s.gone.length, { ids: list(s.gone.map((b) => String(b.id))) }),
      texte: at ? t('pb.since', { time: at, what }) : what,
    };
  }
  if (lost) return lost;
  // A red disk before the reds that follow, an amber one after all of them.
  const fullest = (): Verdict => {
    const warn = Math.round(facts.objective * 100);
    const [b] = s.full;
    const others = s.live.filter((x) => x !== b);
    // « The others under 85 % » is only said when every one of them is measured.
    const rest = s.full.length > 1 ? tn('pb.place.otherFull', s.full.length - 1, { n: s.full.length - 1, warn })
      : others.length && others.every((x) => x.cells.disk) ? t('pb.place.othersUnder', { warn }) : '';
    return { niveau: b.disk || 'warn', nom: t(b.disk === 'bad' ? 'pb.nearlyFull' : 'pb.filling', { id: b.id }), texte: rest ? `${fullestDir(b)} ; ${rest}` : fullestDir(b) };
  };
  // What the server holds as good is not raised above it: the gap of a broker is then said by a green head, without colour.
  const calm = state === 'ok';
  if (!calm && s.full[0]?.disk === 'bad') return fullest();
  if (loss && s.hurt) {
    const gone = loss.offline_added || loss.under_min_isr_added;
    return { niveau: 'bad', nom: tn('pb.place.atStake', gone, { n: count(gone) }), texte: t(`pb.place.${loss.offline_added ? 'offlineIf' : 'readOnlyIf'}.${kind}`) };
  }
  if (s.stop === 'no') return { niveau: 'bad', nom: t(`pb.place.quorumIf.${kind}`), texte: where };
  const stop = s.stop === 'yes' && !incomplete && !s.before && !s.live.some((b) => b.stale) ? `, ${t(`pb.place.canStop.${kind}`)}` : '';
  /** What stands out on the place, and how a green head says it. */
  const apart = (): { v: Verdict; aside: string } | undefined => {
    const both = (v: Verdict) => ({ v, aside: `${v.nom}, ${v.texte}` });
    if (s.full.length) return both(fullest());
    if (s.loaded) {
      const m = s.loaded;
      const cell = place.cells[m]!;
      const part = shareOf(facts, s.live, m);
      const nom = (m === 'bytes_in' || m === 'bytes_out') && part !== null ? t(m === 'bytes_in' ? 'pb.place.ofClusterFlow' : 'pb.place.ofClusterRead', { p: percent(part) })
        : cell.times === undefined ? t(`pb.alone.${m}`)
        : t(`pb.times.${m}`, { x: written(cell.times, cell.times < 5 ? 1 : 0) });
      return { v: { niveau: 'warn', nom, texte: `${t('pb.place.for', { what: where })}${stop}` }, aside: nom };
    }
    if (s.odd) {
      const { broker, measure } = s.odd;
      const times = broker.cells[measure]!.times;
      const why = times === undefined ? t(`pb.place.more.${measure}`) : t(`pb.place.times.${measure}`, { x: written(times, times < 5 ? 1 : 0) });
      return both({ niveau: 'warn', nom: t(measure === 'leaders' || measure === 'disk' ? 'pb.holdsMore' : 'pb.tooMuch', { id: broker.id }), texte: why });
    }
  };
  const gap = apart();
  if (gap && !calm) return gap.v;
  if (lacking) return lacking;
  const stale = s.live.filter((b) => b.stale).length;
  if (stale) return { niveau: 'mute', nom: tn('pb.brokersUnread', stale, { n: count(stale) }), texte: where };
  if (s.stop === 'unknown') return { niveau: 'mute', nom: t('pb.place.stopUnknown'), texte: where };
  if (gap) return { niveau: 'ok', nom: stop ? t('pb.place.canStopSaid') : t('pb.state.ok'), texte: gap.aside };
  const part = shareOf(facts, s.live, 'bytes_in');
  // A floor gives no part, but is measured.
  if (total(s.live, 'bytes_in') === null) return { niveau: 'mute', nom: t('pb.unmeasured'), texte: where };
  if (!facts.compared.length) return { niveau: 'note', nom: t('pb.fewNeighbours'), texte: where };
  const texte = c.under_replicated || c.offline ? where : t('pb.nothingMissing', { online: where });
  // « Its fair part » is a comparison: said only when the place was compared with its peers.
  const nom = part === null ? t('pb.spread')
    : t(place.cells.bytes_in?.times === undefined ? 'pb.place.ofClusterFlow' : 'pb.place.fair', { p: percent(part) });
  return { niveau: 'ok', nom, texte };
}

/** The fullest disk of the brokers: its directory, its part taken and how many disks there are. */
function fullestDisk(brokers: BrokerFact[]) {
  const disks = brokers.flatMap((b) => {
    const dirs = (b.map.dirs ?? []).filter((d) => d.total > 0 && !d.offline);
    if (dirs.length) return dirs.map((d) => ({ dir: d.dir, size: d.total, v: d.used / d.total }));
    const size = b.map.disk_total;
    return size > 0 ? [{ dir: '', size, v: 1 - b.map.disk_usable / size }] : [];
  });
  const top = disks.sort((a, b) => b.v - a.v)[0];
  return top && { ...top, many: disks.length > 1 };
}

/** The head of the page: the verdict and five figures (three for a place that is off or holds nothing). */
export function placeTopline(input: PlaceInput): { verdict: Verdict; items: TopItem[] } | null {
  const { facts, kind, name, words: { t, tn } } = input;
  const place = placeOf(facts, kind, name);
  const verdict = placeVerdict(input);
  if (!place || !verdict) return null;
  const s = situation(facts, place, input.loss);
  const n = place.brokers.length;
  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    id, testid: `summary-${id}`, libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, bulle: t('pb.notMeasured'), niveau: undefined } : {}),
  });
  const rack = kind === 'rack' ? (place as RackFact) : undefined;
  const machines = rack ? tn('pb.machines', rack.machines.length, { n: count(rack.machines.length) }) : '';
  const brokers = tn('pb.brokers', n, { n: count(n) });
  const replicas = sum(place.brokers, 'replicas');
  const space = diskSpace(place.brokers);

  if (s.off) {
    const led = s.gone.map((b) => b.map.led_before);
    const moved = led.every((v) => v !== undefined) ? led.reduce<number>((a, v) => a + v!, 0) : null;
    return {
      verdict,
      items: [
        tile('brokers', tn('pb.place.brokersOf', 0, { n: '0', total: count(n) }), t('pb.place.online')),
        // Without the reading of before the departure, nothing is said of the leaders.
        ...(moved === null ? [] : [tile('leaders', tn('pb.leaders', moved, { n: count(moved) }), t('pb.place.movedAway'))]),
        tile('replicas', tn('pb.replicas', replicas, { n: count(replicas) }), t('pb.place.toCatchUp')),
      ],
    };
  }
  if (s.bare) {
    const free = s.live.every((b) => b.map.disk_total > 0) && space && !space.missing ? t('pb.place.free', { v: bytes(space.total - space.used) }) : null;
    return {
      verdict,
      items: [
        tile('brokers', brokers, rack ? machines : t('pb.rack', { name: place.rack })),
        tile('leaders', tn('pb.leaders', 0, { n: '0' }), tn('pb.replicas', 0, { n: '0' })),
        tile('storage', free, t('pb.place.onDisks')),
      ],
    };
  }
  const lead = s.live.find((b) => b.map.quorum_leader);
  const controller = lead ? t('pb.place.controller', { id: lead.id })
    : !rack && facts.brokers.some((b) => b.map.quorum_leader) ? t('pb.place.noController') : '';
  const leaders = sum(s.live, 'leaders');
  const allLeaders = sum(facts.brokers, 'leaders');
  const held = tn('pb.replicas', replicas, { n: count(replicas) });
  const rate = (measure: 'bytes_in' | 'bytes_out') => {
    const v = total(s.live, measure);
    return v === null ? null : atLeast(t('pb.rate', { v: bytes(v) }), floorOf(s.live, measure), t);
  };
  const unread = (measure: 'bytes_in' | 'bytes_out', label: string) => {
    const n = s.live.filter((b) => !b.cells[measure]).length;
    return n && n < s.live.length ? `${label}, ${tn('pb.brokersUnread', n, { n: count(n) })}` : label;
  };
  const last = () => {
    const floor = (v: number) => (space!.missing ? t('pb.atLeast', { v: bytes(v) }) : bytes(v));
    if (rack) return tile('storage', space && floor(space.used), space ? t('pb.ofDisk', { v: floor(space.total) }) : t('pb.disk'));
    const top = fullestDisk(s.live);
    if (!top) return tile('storage', null, t('pb.disk'));
    const dir = top.dir.split('/').filter(Boolean).at(-1);
    const label = top.many && dir ? t('pb.place.fullestDisk', { dir }) : t('pb.ofDisk', { v: bytes(top.size) });
    const tone = diskTone(top.v, facts.objective);
    return tile('storage', percent(top.v), label, tone ? { niveau: tone } : {});
  };
  return {
    verdict,
    items: [
      tile('brokers', s.gone.length ? tn('pb.place.brokersOf', s.live.length, { n: count(s.live.length), total: count(n) }) : brokers, [machines, controller].filter(Boolean).join(', ')),
      tile('leaders', tn('pb.leaders', leaders, { n: count(leaders) }), allLeaders ? t('pb.place.ofLeaders', { p: percent(leaders / allLeaders), replicas: held }) : held),
      tile('produced', rate('bytes_in'), unread('bytes_in', t('pb.produced'))),
      tile('read', rate('bytes_out'), unread('bytes_out', t('pb.read'))),
      last(),
    ],
  };
}

/** The problem of the place that asks for a gesture of its own, beside the advice: the leaders to elect, for who may. */
export function placeGestures(own: Issue[], canElect: boolean, { tn }: Words): { leaders?: string } {
  const moved = canElect ? own.find((i) => i.kind === 'leaders_not_preferred') : undefined;
  return moved ? { leaders: tn('issue.leaders_not_preferred', moved.counts.partitions ?? 0, { n: count(moved.counts.partitions ?? 0) }) } : {};
}

export interface Touched {
  /** What happens to the partitions counted: taken offline, under their minimum, or short of a copy. */
  what: 'offline' | 'readOnly' | 'short';
  rows: { name: string; hit: number; partitions: number }[];
  /** The topics hit, listed here or not. */
  total: number;
  /** `total` counts only what the server listed. */
  cut?: true;
  /** Those the list leaves out. */
  rest: number;
  /** The largest number of partitions of a row: the scale of the bars. */
  most: number;
}

/** The topics a stop would touch, those it hurts first; null when none. */
export function touched(e: Exposure, all: boolean): Touched | null {
  const hurt = e.offline_added > 0 || e.under_min_isr_added > 0;
  const served = e.topics ?? [];
  const hit = served
    .map((x) => ({ name: x.name, partitions: x.partitions, hit: hurt ? x.offline_added + x.under_min_isr_added : x.under_replicated }))
    .filter((x) => x.hit > 0)
    .sort((a, b) => b.hit - a.hit || b.partitions - a.partitions);
  if (!hit.length) return null;
  const rows = all ? hit : hit.slice(0, 5);
  const count = hurt ? (e.topics_lost ?? hit.length) : Math.max(e.topics_hit ?? e.topics_total, hit.length);
  const cut = hurt && e.topics_lost === undefined && e.topics_total > served.length && hit.length === served.length;
  return {
    what: e.offline_added > 0 ? 'offline' : hurt ? 'readOnly' : 'short',
    rows,
    total: count,
    ...(cut ? { cut: true as const } : {}),
    rest: count - rows.length,
    most: Math.max(...rows.map((r) => r.partitions), 1),
  };
}
