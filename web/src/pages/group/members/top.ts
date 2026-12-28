// The answer and the figures at the head of the Members tab: the first case that applies. Pure: the words are given, no Svelte, no DOM,
// no clock. A figure that is not known is a dash with its reason, never 0. The address each figure leads to is that of the component.
import type { Indicateur, Verdict } from '../../../components/frame/Indicators.svelte';
import type { GroupDetail } from '../../../lib/api/groups';
import { KEEPS, keepsUp, type RebalanceEvent } from '../../../lib/groupFacts.ts';
import type { GroupModel, Member } from '../../../lib/groupModel.ts';
import { between, count, DASH, hour, list, part, per, when } from '../../../lib/groupSay.ts';
import type { t, tn } from '../../../lib/i18n';
import { lagTone } from '../../../lib/level.ts';
import type { MemberShare } from '../../../lib/memberShare.ts';
import { arrived, type Work } from './work.ts';

export interface Words { t: typeof t; tn: typeof tn }
export type TopItem = Omit<Indicateur, 'href' | 'testid'> & { testid: string };

const NAMED_OVER = 2;

const sum = (l: (number | null)[]) => (l.includes(null) ? null : (l as number[]).reduce((a, v) => a + v, 0));

export function topline({ model, work, group, share, events, narrow, wide, words, volume }: { /** What members read of what is produced for them, in bytes, in words. */ volume?: (parts: { of: Member; read: number | null; produced: number | null }[]) => string | undefined; model: GroupModel; work: Work; group: GroupDetail; share: MemberShare; events: RebalanceEvent[]; narrow: boolean; /** The drawing is wider than 1131 px: the fair share is said « égale ». */ wide: boolean; words: Words }): { verdict: Verdict; items: TopItem[] } {
  const { t, tn } = words;
  const { members, total, now } = model;
  const n = members.length;
  const tone = lagTone(group.summary, total.behind);
  const shares = new Map(share.members.map((m) => [m.id, m]));
  const unshared = group.balance?.state === 'unmeasured' || share.verdict.code === 'notMeasured';
  const orphans = work.orphans.length;
  const produced = (m: Member) => shares.get(m.id)?.produced ?? null;
  const read = (m: Member) => shares.get(m.id)?.read ?? null;
  const pct = (v: number) => part(v, 1);

  const tile = (id: string, valeur: string | null, libelle: string, more: Partial<TopItem> = {}): TopItem => ({
    id, testid: `group-members-${id}`, libelle,
    valeur: valeur ?? DASH,
    ...more,
    ...(valeur === null ? { indisponible: true, bulle: t('gmembersTab.top.unmeasured'), niveau: undefined } : {}),
  });
  const rate = (v: number | null, most: number | null = v) => (v === null ? null : t('gmembersTab.top.rate', { v: per(v, most) }));

  const readsOf = (l: Member[], label: string): TopItem => {
    const r = sum(l.map(read)), p = sum(l.map(produced));
    return tile('reads', r === null || p === null ? null : t(l.length === 1 ? 'gmembersTab.top.readOne' : 'gmembersTab.top.reads', { read: per(r, p), produced: per(p) }), label, { bulle: volume?.(l.map((m) => ({ of: m, read: read(m), produced: produced(m) }))), ...(keepsUp(r, p) ? {} : { niveau: tone }) });
  };
  // A large consumer group: the members that do not keep up and the machine they share, or those that hold nothing.
  if (model.crowd && n && work.epoch === null && work.slow.length < n) {
    const fair = tile('fair', rate(share.fair.produced), t('gmembersTab.top.fairEach'));
    if (work.slow.length) {
      const k = work.slow.length;
      const hosts = [...new Set(work.slow.map((m) => m.host))];
      const held = [...new Set(members.map((m) => m.partitions))];
      const reads = readsOf(work.slow, k === 1 ? t('gmembersTab.top.producedForIt') : t('gmembersTab.top.theirs', { n: k }));
      return {
        verdict: { niveau: tone, nom: tn('gmembersTab.top.late', k, { total: count(n) }), texte: hosts.length === 1 ? t(k > 1 ? 'gmembersTab.top.allOn' : 'gmembersTab.top.on', { host: hosts[0] }) : tn('gmembersTab.top.onSeveral', hosts.length) },
        items: [
          reads,
          ...(held.length === 1
            ? [tile('held', tn('gmembersTab.held', held[0]), t(work.uneven ? 'gmembersTab.top.each' : 'gmembersTab.top.notShareEach'))]
            : work.uneven ? [] : [tile('held', tn('gmembersTab.top.heldRange', Math.max(...held), { a: count(Math.min(...held)), b: count(Math.max(...held)) }), t('gmembersTab.top.notShareEach'))]),
          fair,
        ],
      };
    }
    const idle = members.filter((m) => !m.partitions);
    if (idle.length) {
      const busy = members.filter((m) => m.partitions);
      const empty = model.machines.filter((m) => !m.partitions).length;
      return {
        verdict: { niveau: 'warn', nom: tn('gmembersTab.top.without', idle.length, { total: count(n) }), texte: t('gmembersTab.top.nobodyLate') },
        items: [
          tile('readers', busy.length > 3 ? tn('gmembersTab.top.members', busy.length) : list(busy.map((m) => m.label)), tn('gmembersTab.top.readAll', busy.length)),
          ...(empty ? [tile('empty', tn('gmembersTab.top.machinesOf', empty, { total: model.machines.length }), t('gmembersTab.top.readNothing'))] : []),
          fair,
        ],
      };
    }
  }

  if (!n) {
    // Of a group whose coordinator is lost, Kafka tells no member: that is not "no member".
    if (group.coord_lost) return { verdict: { niveau: 'mute', nom: t('gmembersTab.top.unknown'), texte: t('gmembersTab.top.coordLost') }, items: [] };
    const advances = model.rows.map((r) => r.lastAdvance).filter((v): v is number => v !== null);
    const lag = total.lag ?? group.summary.lag ?? null;
    const lost = total.lost ?? group.summary.lost ?? null;
    return {
      verdict: { niveau: 'bad', nom: t('gmembersTab.top.noMember'), texte: advances.length ? t('gmembersTab.top.since', { time: when(Math.max(...advances), now) }) : t('gmembersTab.top.nobody') },
      items: [
        tile('partitions', tn('gmembersTab.top.partitions', total.partitions), t('gmembersTab.top.noReader'), { niveau: 'bad' }),
        tile('unread', lag === null ? null : count(lag - (lost ?? 0)), lost ? t('gmembersTab.top.readable', { n: count(lag) }) : t('gmembersTab.top.unread'), { niveau: 'bad' }),
        ...(lost ? [tile('erased', count(lost), t('gmembersTab.top.erased'), { niveau: 'bad' })] : []),
        tile('produced', rate(total.produced), t('gmembersTab.top.producedUnread')),
      ],
    };
  }

  // A date long past: who was there is known, not what each one read.
  if (!model.rows.length && !group.positions_total && (group.readings ?? []).length) {
    return {
      verdict: { niveau: 'mute', nom: t('gmembersTab.top.shareGone'), texte: t('gmembersTab.gone') },
      items: [tile('members', tn('gmembersTab.top.present', n), tn('gmembersTab.top.onMachines', model.machines.length))],
    };
  }

  const most = <T>(l: T[], of: (v: T) => number | null) => Math.max(0, ...l.map((v) => of(v) ?? 0));

  const brokers = (brief = false): TopItem[] => {
    if (work.heavy) return [tile('brokers', t('gmembersTab.top.heavy', { n: work.heavy.partitions, total: total.partitions }), t('gmembersTab.top.heavyWhat', { id: work.heavy.id }))];
    if (!model.brokers.length) return [];
    const served = Math.max(...model.brokers.map((b) => b.partitions));
    return [tile('brokers', tn('gmembersTab.top.brokers', model.brokers.length), served > 1 ? tn(narrow ? 'gmembersTab.top.atMost' : 'gmembersTab.top.atMostEach', served) : t(brief ? 'gmembersTab.top.oneEachShort' : 'gmembersTab.top.oneEach'))];
  };
  const load = (): TopItem => {
    const all = members.map(produced);
    const known = all.every((v) => v !== null) && share.fair.produced !== null;
    const top = most(members, produced);
    let said: string | null = null;
    if (known) {
      const l = all as number[];
      const [a, b] = [per(Math.min(...l), top), per(Math.max(...l), top)];
      said = a !== b && !(Number.isInteger(Math.min(...l)) && Math.max(...l) - Math.min(...l) === 1) ? t('gmembersTab.top.from', { a, b }) : between(l, (v) => per(v, top));
    }
    return tile('load', said, t(wide ? 'gmembersTab.top.loadEven' : 'gmembersTab.top.load', { v: known ? per(share.fair.produced, top) : DASH }));
  };
  const machines = () => tile('machines', tn('gmembersTab.top.machines', model.machines.length), model.machines.length > 1 ? t('gmembersTab.top.carry') : tn('gmembersTab.top.carryAll', n));


  const converges = work.moves.length > 0 || share.members.some((m) => m.behindEpoch);
  // A converged group that is late or uneven says so: only a calm one says its epoch.
  if (work.epoch !== null && (converges || (!work.slow.length && !work.uneven && !orphans))) {
    const ok = share.members.filter((m) => !m.behindEpoch).length;
    const at = tn('gmembersTab.top.atEpoch', ok, { total: count(n), epoch: work.epoch });
    const mv = work.moves[0];
    const since = mv ? arrived(mv.to, events) : null;
    const rest = converges ? t('gmembersTab.top.assigning') : t('gmembersTab.top.assigned');
    const lag = mv?.row.lag ?? null;
    // Where the drawing is not wide, the figures say the same in fewer words, so that none is cut.
    const brief = !wide;
    const items: TopItem[] = [];
    if (mv) items.push(tile('waiting', t('gmembersTab.top.partitionNoReader', { p: mv.row.partition }), lag === null ? t('gmembersTab.top.waitingUnknown') : lag ? tn('gmembersTab.top.waiting', lag) : t(brief ? 'gmembersTab.top.nothingWaitingShort' : 'gmembersTab.top.nothingWaiting'), { niveau: 'warn' }));
    if (mv && since !== null) items.push(tile('since', t('gmembersTab.top.since', { time: when(since, now) }), t(brief ? 'gmembersTab.top.arrivedShort' : 'gmembersTab.top.arrived', { member: mv.to.label })));
    items.push(tile('produced', rate(total.produced), work.idle ? t(brief ? 'gmembersTab.top.nothingToReadShort' : 'gmembersTab.top.nothingToRead') : t('gmembersTab.top.produced')), ...brokers(brief));
    return {
      verdict: {
        niveau: ok < n || orphans ? 'warn' : 'ok',
        ...(mv?.from ? { nom: narrow ? t('gmembersTab.top.blocksShort', { from: mv.from.label, p: mv.row.partition }) : t('gmembersTab.top.blocks', { from: mv.from.label, to: mv.to.label }), texte: at } : { nom: at, texte: orphans ? tn('gmembersTab.top.orphans', orphans) : rest }),
        bulle: t('gmembersTab.top.epochHelp'),
      },
      items,
    };
  }

  if (work.slow.length === n && n > 1) {
    const each = members.map((m) => {
      const r = read(m), p = produced(m);
      return r === null || !p ? null : r / p;
    });
    return {
      // Each reads its share and all are late: it is of some topic, or of what was left behind before.
      verdict: { niveau: tone, nom: t(each.every((v) => v !== null && v >= KEEPS) ? 'gmembersTab.top.allLate' : 'gmembersTab.top.noneKeeps'), texte: each.includes(null) ? t('gmembersTab.top.shareUnknown') : t('gmembersTab.top.eachReads', { p: between(each, pct) }) },
      items: [readsOf(members, t('gmembersTab.top.readsAll')), load(), machines(), ...brokers()],
    };
  }

  if (work.slow.length) {
    const k = work.slow.length;
    const label = k === 1 ? t('gmembersTab.top.readsOne', { member: work.slow[0].label }) : k === 2 ? t('gmembersTab.top.readsTwo') : t('gmembersTab.top.readsSome', { n: k });
    const busiest = members.every((m) => produced(m) !== null) ? [...members].sort((a, b) => produced(b)! - produced(a)!)[0] : null;
    return {
      verdict: { niveau: tone, nom: tn('gmembersTab.top.late', k, { total: count(n) }), texte: work.uneven ? t('gmembersTab.top.andUneven') : t(unshared ? 'gmembersTab.top.unshared' : 'gmembersTab.top.notShare') },
      items: [
        readsOf(work.slow, label),
        // The busiest that is itself late does not keep up: nothing to say of it.
        ...(busiest && !work.slow.includes(busiest) ? [tile('busiest', t('gmembersTab.top.keepsUp', { member: busiest.label }), t('gmembersTab.top.busiest', { v: per(produced(busiest)) }))] : []),
        load(), ...brokers(),
      ],
    };
  }

  if (orphans) {
    return {
      verdict: { niveau: 'warn', nom: tn('gmembersTab.top.orphans', orphans), texte: share.members.some((m) => m.late === null) ? '' : t('gmembersTab.top.nobodyLate') },
      items: [tile('orphans', tn('gmembersTab.top.partitions', orphans), t('gmembersTab.top.noReader'), { niveau: 'warn' }), load(), machines(), ...brokers()].slice(0, 4),
    };
  }

  if (work.uneven) {
    const fair = share.fair.produced;
    const over = work.over;
    let nom = t('gmembersTab.top.uneven');
    if (over.length && fair) {
      const who = over.length > NAMED_OVER ? tn('gmembersTab.top.members', over.length) : list(over.map((m) => m.label));
      const more = between(over.map((m) => Math.round((100 * (produced(m)! - fair)) / fair)), count);
      nom = tn(narrow || model.crowd ? 'gmembersTab.top.aboveShort' : 'gmembersTab.top.above', over.length, { who, more });
    }
    // Hundreds of names would say nothing: a large group keeps the drawing for that.
    const hot = model.crowd ? [] : work.hot;
    return {
      verdict: { niveau: 'note', nom, texte: t('gmembersTab.top.nobodyLate'), ...(share.idle.count ? { bulle: tn('group.balance.idle', share.idle.count, { m: count(n), p: count(total.partitions) }) } : {}) },
      items: [
        // A large group says the spread of the work, and what each one holds.
        ...(model.crowd ? [load(), ...(new Set(members.map((m) => m.partitions)).size === 1 ? [tile('held', tn('gmembersTab.held', members[0].partitions), t('gmembersTab.top.each'))] : [])] : []),
        ...(hot.length ? [tile('hot', list(hot.map((r) => `p${r.partition}`)), tn('gmembersTab.top.hot', hot.length, { v: per(hot[0].produced) }))] : []),
        ...brokers(),
      ],
    };
  }

  const r = work.restless;
  const idle = share.idle.count > 0 && !work.slow.length;
  return {
    verdict: r
      ? { niveau: 'warn', nom: tn('gmembersTab.top.rebalanced', r.n, { h: r.hours }), texte: t(unshared ? 'gmembersTab.top.unshared' : 'gmembersTab.top.butNear') }
      : unshared
      ? { niveau: 'mute', nom: t('gmembersTab.top.unsharedName'), texte: '' }
      : { niveau: 'ok', nom: t('gmembersTab.top.shared'), texte: idle ? tn('gmembersTab.top.idle', share.idle.count) : t('gmembersTab.top.near'), ...(idle ? { bulle: tn('group.balance.idle', share.idle.count, { m: count(n), p: count(total.partitions) }) } : {}) },
    items: [
      ...(r?.member ? [tile('restless', r.member.label, tn('gmembersTab.top.leftBack', r.left), { niveau: 'warn' })] : []),
      load(), machines(), ...brokers(),
    ],
  };
}
