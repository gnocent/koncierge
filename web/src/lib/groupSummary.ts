// v34 C3a.10: the six figures of the band of the summary of a group (lag, lag in time, read, produced, members, partitions without a reader), each with its
// series when the flow of the page carries one. Pure: it reads what the page of the group has already loaded (the detail of the group and its flow), asks
// nothing, and an unknown figure stays unknown (« — », no series), never a zero made up.
import type { Indicateur } from '../components/frame/Indicators.svelte';
import type { Flow, FlowNode, GroupDetail } from './api';
import { sumSeries, type Serie } from './flowSummary';
import { duration, num, rate, shortCount } from './format';
import { t, tn } from './i18n';
import { lagSeconds, lagShown, readRef, type ReadRef } from './lagtime';
import { balanceFigures } from './topology';

export interface GroupSummaryFigures {
  /** Messages behind; undefined when the group does not tell it. `beyond`: the commits stand past the end (the lag is 0 and is said so). */
  lag?: number;
  beyond: boolean;
  lagSerie?: Serie;
  /** The lag in seconds with the rate it is converted at; undefined when no rate is known. */
  delay?: { secs: number; ref: ReadRef; /** The time exceeds the retention: the lag is told in messages. */ beyondRetention?: boolean };
  delaySerie?: Serie;
  read?: { rate: number; serie?: Serie };
  produced?: { rate: number; serie?: Serie };
  /** Undefined for a group that assigns its partitions itself (no member to count). */
  members?: number;
  /** Partitions of the positions held by no member; undefined when it cannot be told (a manual, share or streams group, or a page of positions that is not the whole). */
  orphans?: number;
  /** The verdict of the balance between the members; undefined when it has no object (share, manual or empty group): `on` is the page's own `balanceOn`. */
  balance?: { code: 'balanced' | 'unbalanced' | 'idle' | 'unmeasured'; members: number; idle: number };
}

/** The curve of one node of the flow, with its columns; none when the response carries none. */
function curveOf(flow: Flow, curves: Record<string, { cells?: (number | null)[] }> | undefined, node: FlowNode | undefined): Serie | undefined {
  const cells = node ? curves?.[node.id]?.cells : undefined;
  if (!cells || cells.length < 2 || flow.series_from === undefined || flow.series_step === undefined) return undefined;
  return { from: flow.series_from, step: flow.series_step, cells };
}

/** The mean of the non-null cells of a curve: the mean read rate of the period, what a delay is converted at when the group has no usual. */
function meanOf(s: Serie | undefined): number | undefined {
  const known = (s?.cells ?? []).filter((c): c is number => c !== null);
  return known.length ? known.reduce((a, b) => a + b, 0) / known.length : undefined;
}

export function groupFigures(group: GroupDetail, flow: Flow | null, name: string, beyond: boolean, balanceOn = false): GroupSummaryFigures {
  const summary = group.summary;
  const share = summary.type === 'share';
  const manual = summary.coordination === 'manual';
  const lag = share && summary.lag_unreadable ? undefined : (summary.lag ?? group.topics?.reduce((n, s) => n + s.lag, 0));
  const node = flow?.groups?.find((g) => g.name === name);
  const readSerie = flow && node ? curveOf(flow, flow.read_series, node) : undefined;
  const lagSerie = flow && node ? curveOf(flow, flow.lag_series, node) : undefined;
  const topics = flow?.topics ?? [];
  const producedSerie = flow ? sumSeries(topics, flow.produced_series, flow.series_from, flow.series_step) : undefined;

  const ref = readRef({ usual: summary.usual, period: meanOf(readSerie) });
  const secs = lag !== undefined && ref ? lagSeconds(lag, ref.rate) : null;
  const delaySerie = lagSerie && ref ? { ...lagSerie, cells: lagSerie.cells.map((c) => (c === null ? null : lagSeconds(c, ref.rate))) } : undefined;

  const positions = group.positions ?? [];
  const whole = positions.length >= group.positions_total;
  const countable = !manual && summary.type !== 'share' && summary.type !== 'streams' && whole;

  const bf = balanceOn ? balanceFigures(group.balance) : undefined;
  const balance = bf ? { code: bf.unbalanced ? ('unbalanced' as const) : bf.idle > 0 ? ('idle' as const) : !bf.measured ? ('unmeasured' as const) : ('balanced' as const), members: bf.members, idle: bf.idle } : undefined;

  return {
    lag,
    beyond,
    lagSerie,
    delay: secs !== null && ref ? { secs, ref, beyondRetention: lag !== undefined && lagShown(lag, secs, summary.retention_left?.retention_ms).kind === 'messages' } : undefined,
    delaySerie,
    read: node ? { rate: node.rate, serie: readSerie } : undefined,
    produced: flow && topics.length ? { rate: topics.reduce((n, x) => n + x.rate, 0), serie: producedSerie } : undefined,
    members: manual ? undefined : (group.group.members ?? []).length,
    orphans: countable ? positions.filter((p) => !p.member).length : undefined,
    balance,
  };
}

/** The six tiles; `href(key)` is where each is told (the Retard pane, the Membres pane...). Identifiers: `group-summary-<key>`, as the list of the groups has `summary-<key>`. */
export function groupIndicators(f: GroupSummaryFigures, href: (key: string) => string): Indicateur[] {
  const unknown = t('group.sum.unknown');
  const lagValue = f.lag === undefined ? '—' : f.lag === 0 && f.beyond ? t('gravity.beyondEnd') : num(f.lag);
  const delayValue = f.delay ? (f.delay.beyondRetention && f.lag !== undefined ? t('group.sum.delayBeyond', { n: shortCount(f.lag) }) : f.delay.secs < 1 ? t('group.sum.delayNone') : duration(f.delay.secs * 1000)) : '—';
  const members = f.members;
  const tile = (key: string, p: Omit<Indicateur, 'id' | 'href' | 'testid'>): Indicateur => ({ id: key, href: href(key), testid: `group-summary-${key}`, ...p });
  const bal = f.balance;
  // A tile of the band is about 130 px wide at 1280 px: the value is a figure or a word of a few letters, and the detail carries the verdict when it is long.
  const verdict = !bal ? undefined : bal.code === 'balanced' ? { v: t('group.sum.balance.balanced'), d: tn('group.sum.balance.members', bal.members) } : bal.code === 'unbalanced' ? { v: '—', d: t('group.sum.balance.unbalanced') } : bal.code === 'idle' ? { v: num(bal.idle), d: tn('group.sum.balance.idle', bal.idle) } : { v: '—', d: t('group.sum.balance.unmeasured') };
  const tiles = [
    tile('lag', { valeur: lagValue, libelle: t('group.sum.lag'), serie: f.lagSerie, niveau: f.lag ? 'warn' : undefined, picto: 'messages', bulle: f.lag === undefined ? unknown : `${t('group.sum.lag')} : ${t('group.sum.lagTip')}` }),
    tile('delay', {
      valeur: delayValue,
      libelle: t('group.sum.delay'),
      detail: f.delay?.beyondRetention ? t('group.sum.delayBeyondDetail') : f.delay ? t(f.delay.ref.source === 'usual' ? 'group.sum.delayUsual' : 'group.sum.delayMean') : undefined,
      serie: f.delaySerie,
      picto: 'hourglass',
      bulle: f.delay ? t('group.sum.delayTip') : t('group.sum.delayUnknown'),
    }),
    tile('read', { valeur: f.read ? rate(f.read.rate) : '—', libelle: t('group.sum.read'), serie: f.read?.serie, picto: 'messages', bulle: f.read ? `${t('group.sum.read')} : ${t('group.sum.readTip')}` : unknown }),
    tile('produced', { valeur: f.produced ? rate(f.produced.rate) : '—', libelle: t('group.sum.produced'), serie: f.produced?.serie, picto: 'messages', bulle: f.produced ? `${t('group.sum.produced')} : ${t('group.sum.producedTip')}` : unknown }),
    tile('members', { valeur: members === undefined ? '—' : num(members), libelle: t('group.sum.members'), niveau: members === 0 ? 'warn' : undefined, picto: 'people', bulle: members === undefined ? t('group.sum.membersManual') : t('group.sum.membersTip') }),
    tile('orphans', { valeur: f.orphans === undefined ? '—' : num(f.orphans), libelle: t('group.sum.orphans'), niveau: f.orphans ? 'warn' : undefined, picto: 'caution', bulle: f.orphans === undefined ? t('group.sum.orphansUnknown') : t('group.orphansHelp') }),
  ];
  if (bal && verdict) {
    const at = tiles.findIndex((x) => x.id === 'members') + 1;
    tiles.splice(at, 0, tile('balance', { valeur: verdict.v, detail: verdict.d, libelle: t('group.sum.balance'), niveau: bal.code === 'balanced' ? 'ok' : 'warn', picto: 'people', bulle: t('group.sum.balanceTip') }));
  }
  return tiles;
}
