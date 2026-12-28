// What the right column says of the choice: a consumer group, the partitions that stand out, or what the topic keeps. Pure: the words
// and the addresses are given. A figure that is not known is a dash.
import { bytes, duration, num } from '../../../lib/format.ts';
import { DASH, kilo, list, part, per } from '../../../lib/groupSay.ts';
import type { t } from '../../../lib/i18n';
import { halted, type partitions, type Reader } from './facts.ts';

type T = typeof t;
type Row = { label: string; value: string; tone?: 'bad' };
export type Choice = { kind: 'group'; group: string } | { kind: 'partition'; id: number } | { kind: 'kept' };

/** The one the address names; else the stopped reader, the latest, the hot partitions, what is kept. */
export function chosen(lu: string | null, all: Reader[], parts: ReturnType<typeof partitions>): Choice {
  const [kind, ...rest] = (lu ?? '').split(':');
  const key = rest.join(':');
  if (kind === 'group' && all.some((r) => r.group === key)) return { kind: 'group', group: key };
  if (kind === 'partition' && parts.rows.some((r) => String(r.partition) === key)) return { kind: 'partition', id: Number(key) };
  if (kind === 'kept') return { kind: 'kept' };
  const g = all.find(halted) ?? all.find((r) => r.late);
  if (g) return { kind: 'group', group: g.group };
  return parts.hot.length ? { kind: 'partition', id: parts.hot[0].partition } : { kind: 'kept' };
}

export function groupRows(r: Reader, o: { worst: number | null; over: string; produced?: number; catchup?: { state?: string; net_rate?: number; since?: number }; advanced?: string; lostSince?: string; t: T }): Row[] {
  const { t } = o;
  const count = (v: number | null) => (v === null ? DASH : num(v));
  // Reckoned from the age of the oldest position, not observed: the loss may be later.
  const losing: Row[] = o.lostSince === undefined ? [] : [{ label: t('tlive.side.losingSince'), value: t('tlive.side.atEarliest', { time: o.lostSince }), tone: 'bad' }];
  if (r.stopped)
    return [
      { label: t('tlive.side.lastRead'), value: o.advanced ?? DASH, tone: 'bad' },
      { label: t('tlive.side.unread'), value: count(r.lag), tone: 'bad' },
      { label: t('tlive.side.erased'), value: count(r.lost), ...(r.lost ? { tone: 'bad' as const } : {}) },
      ...losing,
      { label: t('tlive.side.readable'), value: r.lag === null || r.lost === null ? DASH : num(Math.max(0, r.lag - r.lost)) },
      { label: t('tlive.side.members'), value: r.members ? num(r.members) : t('tlive.side.noMember') },
    ];
  const msg = (v: number) => t('tlive.top.msg', { rate: per(v) });
  const short = r.late && r.rate !== null && o.produced !== undefined && r.rate < o.produced;
  const never = o.catchup?.state === 'never' && r.late ? o.catchup : undefined;
  const age = r.age === null ? null : r.late && r.ageFloor ? t('tlive.flow.atLeast', { v: duration(r.age) }) : duration(r.age);
  // The series ends at its last column: the delay of now may be past it, and is then the worst.
  const nowWorst = r.late && r.age !== null && r.age / 1000 >= (o.worst ?? 0);
  return [
    { label: t('tlive.side.lag'), value: age === null ? t('tlive.lag.unknown') : r.late ? age : t('tlive.lag.upToDate'), ...(r.late ? { tone: 'bad' as const } : {}) },
    { label: t('tlive.side.worst', { span: o.over }), value: nowWorst ? age! : o.worst === null ? DASH : o.worst < 60 ? t('tlive.lag.none') : duration(o.worst * 1000) },
    { label: t('tlive.side.reads'), value: r.rate === null ? t('tlive.top.rateUnknown') : msg(r.rate), ...(short ? { tone: 'bad' as const } : {}) },
    { label: t('tlive.side.made'), value: o.produced === undefined ? DASH : msg(o.produced) },
    ...(never?.net_rate !== undefined ? [{ label: t('tlive.side.falling'), value: msg(Math.abs(never.net_rate)), tone: 'bad' as const }] : []),
    { label: t('tlive.side.notRead'), value: count(r.lag), ...(r.late ? { tone: 'bad' as const } : {}) },
    ...losing,
    { label: t('tlive.side.members'), value: r.members === null ? DASH : num(r.members) },
  ];
}

export function partitionRows(id: number, parts: ReturnType<typeof partitions>, t: T): { title: string; rows: Row[] } {
  const hot = parts.hot.some((p) => p.partition === id);
  const mine = hot ? parts.hot : parts.rows.filter((p) => p.partition === id);
  const others = parts.rows.filter((p) => !mine.includes(p) && p.now !== null);
  const msg = (v: number | null | undefined) => (v === null || v === undefined ? DASH : t('tlive.top.msg', { rate: per(v) }));
  return {
    title: list(mine.map((p) => `p${p.partition}`)),
    rows: [
      { label: t(mine.length > 1 ? 'tlive.side.each' : 'tlive.side.writes'), value: msg(mine[0]?.now) },
      { label: t('tlive.side.another'), value: msg(others[Math.floor(others.length / 2)]?.now) },
      ...(hot && parts.share !== null
        ? [
            { label: t('tlive.side.share'), value: part(parts.share, 1) },
            { label: t('tlive.side.fair'), value: part(mine.length, parts.rows.length) },
          ]
        : []),
    ],
  };
}

export function keptRows(o: { messages?: number; held: number | null; copies: number; change: string; policy?: string; team?: string; last?: string | null; t: T }): Row[] {
  const { t } = o;
  return [
    { label: t('tlive.side.messages'), value: o.messages === undefined ? DASH : `≈ ${kilo(o.messages)}` },
    { label: t('tlive.side.perCopy'), value: o.held === null ? DASH : bytes(o.held) },
    { label: t('tlive.side.copies'), value: num(o.copies) },
    { label: t('tlive.side.change'), value: o.change },
    { label: t('tlive.side.last'), value: o.last ?? DASH },
    { label: t('tlive.side.cleanup'), value: o.policy ?? DASH },
    { label: t('tlive.side.team'), value: o.team ?? DASH },
  ];
}
