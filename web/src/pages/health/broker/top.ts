// The answer and the figures at the head of the Health tab of a broker: the first case that applies. Pure: the words are given, no Svelte,
// no DOM, no clock. A figure that is not known is a dash with its reason, never 0. The address each figure leads to is that of the component.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { ObjectLevel } from '../../../lib/api/home.ts';
import { bytes, num, pct, rate, shortDate } from '../../../lib/format.ts';
import { about as over, DASH, endedAt, when } from '../../../lib/groupSay.ts';
import type { t, tn } from '../../../lib/i18n';
import type { Lu } from '../address.ts';
import { served } from '../served.ts';
import type { Disk, Facts } from './facts.ts';
import { fullDay } from '../../../lib/fullDay.ts';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

interface Input {
  facts: Facts;
  /** The limit from which a disk of the cluster is over, 0 to 1. */
  objective: number;
  /** The level of the broker, and its cause in words. */
  level: ObjectLevel | undefined;
  cause: string | null;
  words: Words;
  /** The line lacks room: fewer words, same facts. */
  short?: boolean;
}

const ratio = (v: number) => pct(v * 100);
/** Against its neighbours, `times` what they do: « +12 % », « −7 % », and « ≈ 0 % » under one, never « −< 1 % ». */
export const gapSaid = (times: number): string => (Math.abs(times - 1) < 0.01 ? `≈ ${ratio(0)}` : `${times >= 1 ? '+' : '−'}${ratio(Math.abs(times - 1))}`);

/** `lu` is what the verdict is about: what the screen chooses when the address names nothing. */
export function topline({ facts, objective, level, cause, words, short = false }: Input): { verdict: Verdict; items: TopItem[]; lu: Lu | null } {
  const { t, tn } = words;
  // A state may last for days: the hour of another day is said with its day.
  const clock = (ms: number) => when(ms / 1000, facts.now / 1000);
  const about = (estimated: boolean) => (estimated ? '≈ ' : '');
  const perSecond = (v: number) => t('mhealth.perSecond', { v: bytes(v) });
  // Over the severe limit first, then the disk with the soonest date, else the fullest one.
  const worst = facts.disks
    .filter((d) => d.level === 'warn' || d.level === 'bad')
    .sort((a, b) => Number(b.level === 'bad') - Number(a.level === 'bad') || (a.fullAt ?? Infinity) - (b.fullAt ?? Infinity) || b.used! - a.used!)[0] as Disk | undefined;

  const answer = (): { verdict: Verdict; lu: Lu | null } => {
    const say = (niveau: Verdict['niveau'], nom: string, texte: string, lu: Lu | null = null) => ({ verdict: { niveau, nom, texte }, lu });
    const { lost, stale, isr, mute, uneven } = facts;
    if (lost?.fenced) return say('bad', lost.since === null ? t('hbroker.fenced') : t('hbroker.fencedSince', { time: clock(lost.since) }), short ? '' : t('hbroker.fencedWhat'), { band: 'leaders' });
    if (lost) return say('bad', lost.since === null ? t('hbroker.lost') : t('hbroker.lostSince', { time: clock(lost.since) }), t(short ? 'hbroker.lostShort' : 'hbroker.lostWhat'), { band: 'leaders' });
    if (stale) return say('warn', t('hbroker.staleSince', { time: clock(stale.since) }), stale.values === null ? '' : t('hbroker.staleWhat', { when: endedAt(stale.values / 1000, facts.now / 1000) }));
    if (worst) {
      const p = ratio(worst.used!);
      const limit = ratio(objective);
      const since = worst.overFrom !== null ? t('mhealth.overAtLeast', { p: limit, day: shortDate(worst.overFrom) }) : worst.overBefore ? t('mhealth.overBefore', { p: limit }) : worst.overSince === null ? '' : t('mhealth.overSince', { p: limit, day: shortDate(worst.overSince) });
      const where = worst.name === null ? '' : t('hbroker.onDisk', { disk: worst.name });
      const nom = worst.fullAt === null ? t('hbroker.diskAt', { p }) : t('hbroker.fullFrom', { day: fullDay(worst.fullAt)! });
      return say(worst.level!, nom, (short ? p : t('mhealth.used', { p })) + (where || since), worst.dir ? { disk: worst.dir } : { band: 'disk' });
    }
    if (isr.now > 0) return say('bad', isr.since !== null ? t('hbroker.behindSince', { time: clock(isr.since) }) : isr.longer ? t('hbroker.behindOver', { n: isr.longer }) : t('hbroker.behind'), tn('hbroker.outOfIsr', isr.now), { band: 'replication' });
    if (mute) return say('warn', mute.since === null ? t('mhealth.band.muteHole') : t('mhealth.muteSince', { time: clock(mute.since) }), t('hbroker.muteWhat'));
    if (facts.empty) return say('ok', t('brep.empty'), t('hbroker.emptyWhat'));
    if (isr.back) return say('ok', t('mhealth.fineSince', { time: clock(isr.back.to) }), tn('hbroker.wasBehind', isr.back.max, { min: Math.max(1, Math.floor((isr.back.to - isr.back.from) / 60_000)) }), { band: 'replication' });
    if (uneven) {
      const { measure } = uneven;
      const times = String(Math.floor(uneven.times));
      if (measure === 'bytes_in' || measure === 'bytes_out') {
        const share = measure === 'bytes_in' && facts.share !== null ? t(short ? 'hbroker.shareShort' : 'hbroker.share', { p: ratio(facts.share) }) : t(`mhealth.uneven.${measure}`, { times });
        return say('warn', t('hbroker.tooMuch', { id: facts.id }), share, { band: 'kafka' });
      }
      const lu: Lu = { band: measure === 'leaders' ? 'leaders' : measure === 'disk' ? 'disk' : measure === 'cpu' || measure === 'ram' ? 'cpu' : 'replication' };
      const words = t(`mhealth.uneven.${measure}`, { times });
      // Where the line lacks room the sentence goes under the level: two short lines rather than one long title.
      return short ? say('warn', t('mhealth.level.warn'), words, lu) : say('warn', words, t('mhealth.nothing'), lu);
    }
    if (facts.none) return say('mute', t(short ? 'hbroker.partShort' : 'hbroker.part'), t('mhealth.noAgentDeclared'));
    return say('ok', t('mhealth.nothing'), t('mhealth.nothingWhat'));
  };

  const tile = (testid: string, id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    id, testid, libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, bulle: more.bulle ?? t('mhealth.unmeasured'), niveau: undefined } : {}),
  });

  const { written, read, isr } = facts;
  const writes = facts.lost
    ? tile('broker-health-written', 'written', t('hbroker.nothingNow'), facts.lost.since === null ? t('hbroker.noTraffic') : t('hbroker.noTrafficSince', { time: clock(facts.lost.since) }))
    : tile('broker-health-written', 'written', written ? about(written.estimated) + perSecond(written.value) : null,
        !written ? t('mhealth.writtenNone') : !read ? t('mhealth.writtenNoRead') : t('mhealth.written', { read: about(read.estimated) + perSecond(read.value) }));
  const times = written?.times;
  const high = !!written?.uneven;
  const gap = tile('broker-health-gap', 'gap',
    times === undefined ? null : high ? `${Math.floor(times)} ×` : gapSaid(times),
    t(high ? (short ? 'hbroker.neighboursShort' : 'hbroker.neighboursWrite') : short ? 'hbroker.againstShort' : 'hbroker.against'),
    { niveau: high ? 'warn' : undefined, bulle: written && !facts.compared ? t('hbroker.tooFew') : undefined });
  const lag = tile('broker-led-lag', 'led-lag', facts.ledLag === null ? null : num(facts.ledLag), t(short ? 'hbroker.ledLagShort' : 'hbroker.ledLag'), { testid: 'broker-led-lag', bulle: facts.ledLag === null ? undefined : t('hbroker.ledLagTip') });
  const deleted = tile('broker-deleted', 'deleted', facts.deleted === null ? null : t('inside.perSecond', { n: rate(facts.deleted) }), t(short ? 'hbroker.deletedShort' : 'broker.deleted'), { testid: 'broker-deleted', bulle: facts.deleted === null ? undefined : t('hbroker.deletedTip') });
  const period = isr.hours === null ? null : t('mhealth.isrOver', { d: over(isr.hours * 3600) });
  const out = tile('broker-health-isr', 'isr', tn('mhealth.replicas', isr.now),
    isr.back && !facts.lost ? t('hbroker.isrMost', { n: isr.back.max }) : period !== null && !isr.now ? period : t('hbroker.isr'),
    { niveau: isr.now ? 'bad' : undefined });

  return { ...served(answer(), level, cause, t, short), items: [writes, ...(facts.lost ? [] : [gap]), lag, deleted, out] };
}
