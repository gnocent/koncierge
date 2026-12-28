// The answer and the figures at the head of the Health tab of a host: the first case that applies. Pure: the words are given, no Svelte,
// no DOM, no clock. A figure that is not known is a dash with its reason, never 0. The address each figure leads to is that of the component.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { BrokerLot, LotMeasureId, ObjectLevel } from '../../../lib/api/home.ts';
import { LOAD_THRESHOLDS } from '../../../lib/brokerHealth.svelte.ts';
import { bytes, pct, shortDate, sinceClock } from '../../../lib/format.ts';
import { about as over, DASH, when } from '../../../lib/groupSay.ts';
import type { t, tn } from '../../../lib/i18n';
import { hostDisk, level as levelOf } from '../../../lib/limits.ts';
import type { Lu } from '../address.ts';
import { served } from '../served.ts';
import type { Disk, Facts } from './facts.ts';
import { fullDay } from '../../../lib/fullDay.ts';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

interface Input {
  facts: Facts;
  /** `/brokers/lot?by=machine`; null while not read. */
  lot: BrokerLot | null;
  /** The level of the machine, and its cause in words. */
  level: ObjectLevel | undefined;
  cause: string | null;
  words: Words;
  /** The line lacks room: fewer words, same facts. */
  short?: boolean;
}

const ratio = (v: number) => pct(v * 100);

/** `lu` is what the verdict is about: what the screen chooses when the address names nothing. */
export function topline({ facts, lot, level, cause, words, short = false }: Input): { verdict: Verdict; items: TopItem[]; lu: Lu | null } {
  const { t, tn } = words;
  const name = (d: Disk) => d.name ?? t('mhealth.disk.system');
  const limit = ratio(hostDisk.warn);
  const known = facts.disks.filter((d) => d.used !== null).sort((a, b) => b.used! - a.used!);
  const full = known.filter((d) => d.level !== 'ok');
  // Over the severe limit first, then the disk with the soonest date, else the fullest one.
  const worst = [...full].sort((a, b) => Number(b.level === 'bad') - Number(a.level === 'bad') || (a.fullAt ?? Infinity) - (b.fullAt ?? Infinity))[0];

  const answer = (): { verdict: Verdict; lu: Lu | null } => {
    const say = (niveau: Verdict['niveau'], nom: string, texte: string, lu: Lu | null = null) => ({ verdict: { niveau, nom, texte }, lu });
    if (facts.none) return say('mute', t(short ? 'mhealth.unknownShort' : 'mhealth.unknown'), t('mhealth.noAgentDeclared'));
    if (facts.mute) return say('warn', facts.mute.since === null ? t('mhealth.band.muteHole') : t('mhealth.muteSince', { time: when(facts.mute.since / 1000, facts.now / 1000) }), t('mhealth.muteWhat'));
    if (worst) {
      const since = worst.overFrom !== null ? t('mhealth.overAtLeast', { p: limit, day: shortDate(worst.overFrom) }) : worst.overBefore ? t('mhealth.overBefore', { p: limit }) : worst.overSince === null ? '' : t('mhealth.overSince', { p: limit, day: shortDate(worst.overSince) });
      const nom = worst.fullAt === null
        ? t('mhealth.diskAt', { disk: name(worst), p: ratio(worst.used!) })
        : t('mhealth.fullFrom', { disk: name(worst), day: fullDay(worst.fullAt)! });
      return say(worst.level!, nom, (short ? ratio(worst.used!) : t('mhealth.used', { p: ratio(worst.used!) })) + since, { disk: worst.item });
    }
    for (const what of ['cpu', 'mem'] as const) {
      const v = facts[what].now;
      if (v === null || levelOf(v, LOAD_THRESHOLDS) === 'ok') continue;
      return say(levelOf(v, LOAD_THRESHOLDS), t(`mhealth.hot.${what}`, { p: ratio(v) }), t('mhealth.hotWhat'), { band: 'cpu' });
    }
    if (facts.unread) return say('mute', t('mhealth.unread'), t('mhealth.unreadWhat'));
    if (facts.partial) return say('mute', t('mhealth.partial'), t('mhealth.unreadWhat'));
    // A load that is not measured is not a load that holds.
    if (facts.cpu.now === null || facts.mem.now === null) return say('mute', t(short ? 'mhealth.unknownShort' : 'mhealth.unknown'), t('mhealth.loadUnmeasured'));
    const hot = facts.hot;
    if (hot && hot.to !== null) return say('ok', t('mhealth.fineSince', { time: when(hot.to / 1000, facts.now / 1000) }), t(`mhealth.wasHot.${hot.what}`, { p: ratio(hot.peak) }), { band: 'cpu' });
    const group = lot?.by === 'machine' ? lot.groups?.find((g) => g.name === facts.host) : undefined;
    const uneven = (Object.entries(group?.cells ?? {}) as [LotMeasureId, { uneven: boolean; times?: number }][])
      .filter(([, c]) => c.uneven && c.times !== undefined)
      .sort((a, b) => b[1].times! - a[1].times!)[0];
    if (uneven) {
      const [id, c] = uneven;
      const times = String(Math.round(c.times!));
      return say('warn', t(`mhealth.uneven.${id}`, { times }), t('mhealth.nothing'), id === 'disk' ? null : { band: id === 'cpu' || id === 'ram' ? 'cpu' : 'kafka' });
    }
    return say('ok', t('mhealth.nothing'), t('mhealth.nothingWhat'));
  };

  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    id, testid: `machine-health-${id}`, libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, bulle: t('mhealth.unmeasured'), niveau: undefined } : {}),
  });
  const perSecond = (v: number) => t('mhealth.perSecond', { v: bytes(v) });
  const loadTone = (values: (number | null)[]): TopItem['niveau'] => {
    const all = values.filter((v): v is number => v !== null).map((v) => levelOf(v, LOAD_THRESHOLDS));
    return all.includes('bad') ? 'bad' : all.includes('warn') ? 'warn' : undefined;
  };

  const most = known[0];
  const disks = full.length
    ? tile('disks', tn('mhealth.disksOver', full.length, { total: facts.disks.length }), t('mhealth.above', { p: limit }), { niveau: worst.level! })
    : tile('disks', most ? ratio(most.used!) : null, most ? t(short ? 'mhealth.fullestShort' : 'mhealth.fullest', { disk: name(most) }) : t('mhealth.fullestNone'));
  const cpu = facts.cpu.now;
  const mem = facts.mem.now;
  const load = tile('load', cpu === null && mem === null ? null : t('mhealth.and', { a: cpu === null ? DASH : ratio(cpu), b: mem === null ? DASH : ratio(mem) }), t(short ? 'mhealth.cpuMemShort' : 'mhealth.cpuMem'), { niveau: loadTone([cpu, mem]) });
  const about = (ids: boolean, floor = false) => (floor ? '≥ ' : ids ? '≈ ' : '');
  const estimated = facts.brokers.some((b) => b.estimated);
  const { nowIn, nowOut } = facts;
  const writes = tile('written', nowIn === null ? null : about(estimated, facts.nowInPartial) + perSecond(nowIn),
    nowIn === null ? t('mhealth.writtenNone') : nowOut === null ? t('mhealth.writtenNoRead') : t('mhealth.written', { read: about(estimated, facts.nowOutPartial) + perSecond(nowOut) }));
  const top = facts.brokers[0];
  // No part of a sum that is a floor.
  const share = tile('share', top && nowIn && !facts.nowInPartial ? t('mhealth.brokerShare', { id: top.id, p: about(estimated) + ratio(top.nowIn! / nowIn) }) : null, t('mhealth.ofWrites'));
  const hours = facts.isr?.hours;
  const isr = tile('isr', facts.isr ? tn('mhealth.replicas', facts.isr.max) : null,
    t('mhealth.isrOver', { d: over((hours ?? 24) * 3600) }),
    { niveau: facts.isr?.max ? 'bad' : undefined,
      ...(facts.isrPeak ? { bulle: t(facts.isrPeak.back === null ? 'mhealth.isrPeakOn' : 'mhealth.isrPeakBack', { n: facts.isrPeak.max, at: sinceClock(facts.isrPeak.at, facts.now), back: facts.isrPeak.back === null ? '' : sinceClock(facts.isrPeak.back, facts.now) }) } : {}) });

  return { ...served(answer(), level, cause, t, short), items: [disks, load, writes, share, isr] };
}
