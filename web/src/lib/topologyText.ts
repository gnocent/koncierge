// The words of the topology of the consumers (v31, lot B3): the leader, the coordinator, the share of the load between the members and the
// delays of a member, from the figures of topology.ts.
import type { Coordinator, LeaderReason } from './api';
import { duration, num, timeOfDay } from './format';
import { rateWords } from './flow';
import { t, tn, type Key } from './i18n';
import { prefs } from './prefs.svelte';
import { assignParts, type BalanceFigures, type HostReading, type LeaderView } from './topology';

/** A factor of the fair share: 1,5 (two decimals at most). */
export const factorWords = (x: number): string => x.toLocaleString(prefs.lang === 'fr' ? 'fr-FR' : 'en-GB', { maximumFractionDigits: 2 });

/** « broker 7 · rack dc2 · kfk-par1-b07:9093 », what the box of the coordinator says. */
export function coordinatorWords(c: Pick<Coordinator, 'id' | 'rack' | 'host'>): string {
  return [t('group.roles.broker', { id: c.id }), c.rack ? t('group.roles.rack', { rack: c.rack }) : '', c.host ?? ''].filter(Boolean).join(' · ');
}

/** The time an assignment took: 0,4 s, 14 s. */
export function assignWords(ms: number): string {
  const p = assignParts(ms);
  if (p.unit === 'ms') return `${num(p.value)} ms`;
  return `${p.value.toLocaleString(prefs.lang === 'fr' ? 'fr-FR' : 'en-GB')} s`;
}

/** Why a classic group has no leader to name. */
export const leaderReasonWords = (r: LeaderReason): string => t(`group.roles.leader.reason.${r}` as Key);

/** The member that leads, on its machine: « orders-enricher-1 sur 10.20.3.14 ». */
export const leaderWho = (l: { member: string; client_id?: string; host?: string }): string => (l.host ? t('group.roles.leader.on', { who: l.client_id || l.member, host: l.host }) : l.client_id || l.member);

/** What the Leader box says under the name: the time of the assignment, or why it is not told. */
export function leaderNote(v: LeaderView, assignor?: string): string | undefined {
  switch (v.kind) {
    case 'member': {
      const l = v.leader;
      if (l.assign_ms === undefined) return l.from === 'event' && l.at ? t('group.roles.leader.fromEvent', { at: timeOfDay(l.at) }) : undefined;
      const when = l.at ? timeOfDay(l.at) : undefined;
      return t(when ? 'group.roles.assign' : 'group.roles.assignNoDate', { d: assignWords(l.assign_ms), at: when ?? '' });
    }
    case 'consumer':
      return `${t('group.roles.leader.none', { assignor: assignor ? t('group.roles.leader.assignor', { a: assignor }) : '' })} ${t('group.roles.leader.noDuration')}`;
    case 'unknown':
      return leaderReasonWords(v.reason);
    default:
      return undefined;
  }
}

/** The sentences of the banner of the balance: what is wrong, why, and what would make it even. Empty when the group is balanced. */
export function balanceSentences(f: BalanceFigures, who: (id: string) => string, topic?: string): { head?: string; cause?: string; even?: string; idle?: string } {
  const out: { head?: string; cause?: string; even?: string; idle?: string } = {};
  if (f.unbalanced && f.worst) {
    const w = f.worst;
    out.head = t('group.balance.unbalanced', {
      member: who(w.id),
      parts: t('group.balance.of', { parts: tn('unit.partitions', w.partitions), total: num(f.partitions) }),
      rate: w.rate !== undefined ? rateWords(w.rate) : '—',
      x: factorWords(w.x ?? f.worstX ?? 0),
      fair: f.fairRate !== undefined ? rateWords(f.fairRate) : '—',
    });
    const best = factorWords(f.bestX ?? 1);
    if (f.cause === 'partitions') {
      // The rates of a topic that the partitions share almost equally (within 10 %, the condition of the options of an even share) are equal for
      // the sentence: the best split is the exact one.
      out.cause = f.bestApprox && !f.even
        ? t('group.balance.cause.partitionsApprox', { total: num(f.partitions), members: num(f.members), best })
        : t('group.balance.cause.partitions', { total: num(f.partitions), members: num(f.members) });
      if (f.even && (f.even.partitions > 0 || f.even.members.length)) {
        const options = [f.even.partitions > 0 ? (topic ? t('group.balance.even.partitionsOn', { n: num(f.even.partitions), topic }) : t('group.balance.even.partitions', { n: num(f.even.partitions) })) : '', f.even.members.length ? t('group.balance.even.members', { list: f.even.members.join(t('group.balance.or')) }) : ''].filter(Boolean);
        out.even = t('group.balance.even', { options: options.join(t('group.balance.or')) });
      }
    } else if (f.cause === 'assignment') {
      out.cause = t('group.balance.cause.assignment', { best: f.bestApprox ? t('group.balance.about', { n: best }) : best });
    }
  }
  if (f.idle > 0) out.idle = tn('group.balance.idle', f.idle, { m: num(f.members), p: num(f.partitions) });
  return out;
}

/** The cell of the table: « équilibrée », « déséquilibrée · ×1,5 », « 6 membres sans partition »… */
export function balanceCellWords(c: { code: string; x?: number; idle?: number }): string {
  switch (c.code) {
    case 'balanced':
      return t('group.balance.state.balanced');
    case 'unbalanced':
      // More members than partitions leave some with nothing: that is said too, it is what explains the share.
      return [t('group.balance.state.unbalanced'), c.x !== undefined ? `×${factorWords(c.x)}` : '', c.idle ? tn('group.balance.idleCell', c.idle) : ''].filter(Boolean).join(' · ');
    case 'idle':
      return tn('group.balance.idleCell', c.idle ?? 0);
    case 'unmeasured':
      return t('group.balance.state.unmeasured');
    default:
      return '—';
  }
}

/** What a machine reads of what is produced for its partitions, or why that is not told. */
export function hostReadingWords(r: HostReading): string {
  if (r.kind === 'known') return t('topo.panel.readOf', { read: rateWords(r.read), produced: rateWords(r.produced) });
  return t(r.kind === 'past' ? 'topo.panel.readPast' : 'topo.panel.readUnmeasured');
}

/** A delay of a member: seconds up to two minutes (90 s, not « 1 min »), the usual length beyond. */
export const delayWords = (ms: number): string => (ms < 120_000 ? `${Math.round(ms / 1000)} s` : duration(ms));

/** The delays of a member in two short words: « session 45 s », « rééquilibrage 30 min ». */
export const sessionWords = (ms: number): string => t('group.member.session', { d: delayWords(ms) });
export const rebalanceWords = (ms: number): string => t('group.member.rebalance', { d: delayWords(ms) });

/** The bubble of a delay: what it is, and when it is long what it costs. */
export const sessionTip = (ms: number, high: boolean): string => t(high ? 'group.member.session.tip' : 'group.member.session.plain', { d: delayWords(ms), ms: num(ms) });
export const rebalanceTip = (ms: number, high: boolean): string => t(high ? 'group.member.rebalance.tip' : 'group.member.rebalance.plain', { d: delayWords(ms), ms: num(ms) });
