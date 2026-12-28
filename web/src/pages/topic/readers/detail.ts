// What the right column says of the reader chosen, or of a topic nobody reads. A figure not known is a dash. Pure: the words are given.
import { bytes, num } from '../../../lib/format.ts';
import { count, DASH, per, span, when } from '../../../lib/groupSay.ts';
import { membersOf, type Facts, type Reader } from './facts.ts';
import { keptSay, leftSay, stateSay, trendSay, type Words } from './say.ts';
import type { ReaderRow } from './table.ts';

export interface Row { label: string; value: string; tone?: 'bad' | 'warn'; title?: string }

/** `at`: the date of the view, s; `past`: the view is at a date. */
export function readerDetail(g: Reader, { at, past = false, endless, bySize = false, words }: { at: number; past?: boolean; endless: boolean; bySize?: boolean; words: Words }): { rows: Row[]; lostFrom?: string } {
  const { t, tn } = words;
  const { from } = g;
  const behind = g.kind === 'late' || g.kind === 'stopped';
  const tone = behind && g.tone !== 'ok' && g.tone !== 'mute' ? { tone: g.tone } : {};
  const { lost } = g;
  const c = from.catchup;
  const where = (): string => {
    if (g.kind === 'ok') return past ? when(at, Date.now() / 1000) : t('tread.now');
    if (!g.age) return DASH;
    const time = when(at - g.age, at);
    return g.atLeast ? t('tread.side.before', { time }) : time;
  };
  const gap = from.gap_ms === undefined ? DASH : from.gap_ms < 1000 ? t('tread.table.same') : span(from.gap_ms / 1000);
  const falling = g.kind === 'late' && (c?.state === 'never' || c?.state === 'stopped');
  const caught = g.kind === 'late' && c?.state === 'eta' && c.eta_ms !== undefined ? t('tread.side.around', { time: when(at + c.eta_ms / 1000, at) }) : null;
  const members = from.coordination === 'manual' ? t('tread.members.manual') : membersOf(from) === null ? t('tread.members.unread') : !from.members ? t('tread.members.none') : from.hosts ? t('tread.side.membersOn', { n: num(from.members), machines: tn('tread.machines', from.hosts) }) : num(from.members);
  return {
    rows: [
      { label: t('tread.side.at'), value: where(), ...tone },
      { label: t('tread.col.lag'), value: count(from.lag), ...tone },
      ...(lost ? [{ label: t('tread.side.erased'), value: num(lost), tone: 'bad' as const }, ...(from.lag === undefined ? [] : [{ label: t('tread.side.readable'), value: num(Math.max(0, from.lag - lost)) }])] : []),
      ...(falling && c.net_rate !== undefined ? [{ label: t('tread.side.falling'), value: `${per(c.net_rate)} msg/s`, tone: 'bad' as const }] : []),
      ...(falling && c.since !== undefined ? [{ label: t('tread.side.since'), value: when(c.since / 1000, at) }] : []),
      ...(falling && c.net_rate === undefined ? [{ label: t('tread.side.catch'), value: t('tread.side.never'), tone: 'bad' as const }] : []),
      ...(caught ? [{ label: t('tread.side.catch'), value: caught }] : []),
      { label: t('tread.col.gap'), value: gap },
      { label: t('tread.col.left'), value: leftSay(g, endless, words, bySize), ...(from.retention_left?.lost ? { tone: 'bad' as const } : {}), ...(from.retention_left?.bytes_too ? { title: t('tread.left.bytes') } : {}) },
      { label: t('tread.side.kafka'), value: from.state },
      { label: t('tread.col.members'), value: members },
      { label: t('tread.side.team'), value: from.team ?? t('tread.side.noTeam') },
      ...(from.other_topics ? [{ label: t('tread.side.also'), value: tn('tread.side.otherTopics', from.other_topics) }] : []),
    ],
    ...(from.retention_left?.lost_from === undefined ? {} : { lostFrom: when(from.retention_left.lost_from / 1000, at) }),
  };
}

export function keptDetail({ messages, copy, copies, partitions, policy, team, words: { t } }: { messages?: number; copy?: number; copies: number; partitions: number; policy?: string; team?: string; words: Words }): Row[] {
  const cleanup = !policy ? DASH : policy === 'compact' ? t('tread.side.compacted') : policy === 'delete' ? t('tread.side.deleted') : t('tread.side.both');
  return [
    { label: t('tread.side.messages'), value: messages === undefined ? DASH : keptSay(messages) },
    { label: t('tread.side.perCopy'), value: copy === undefined ? DASH : bytes(copy) },
    { label: t('tread.side.copies'), value: num(copies) },
    { label: t('tread.side.partitions'), value: num(partitions) },
    { label: t('tread.side.cleanup'), value: cleanup },
    { label: t('tread.side.team'), value: team ?? t('tread.side.noTeam') },
  ];
}

/** The rows of the export: the columns of the table, each unit in its name; what is not known is null. */
export function exportRows(rows: ReaderRow[], facts: Facts, words: Words) {
  return rows.map((r) => {
    const { g } = r;
    const trend = trendSay(g, facts.at, words).text;
    const left = g.from.type === 'share' ? undefined : g.from.retention_left;
    return {
      consumer_group: g.group,
      team: g.from.team ?? null,
      state: stateSay(g, facts.at, words),
      kafka_state: g.from.state,
      members: r.members,
      read_messages_per_second: r.rate,
      read_percent_of_produced: r.share === null ? null : Math.round(1000 * r.share) / 10,
      unread_messages: g.from.lag ?? null,
      oldest_unread_seconds: g.age === null ? null : Math.round(g.age),
      oldest_unread_is_least: g.atLeast,
      between_partitions_seconds: g.from.gap_ms === undefined ? null : Math.round(g.from.gap_ms / 1000),
      trend: trend === DASH ? null : trend,
      lost_messages: g.from.lost_messages ?? (g.lost || null),
      seconds_before_loss: left?.ms === undefined ? null : Math.round(left.ms / 1000),
      seconds_before_loss_is_at_most: left?.ms === undefined ? null : !!left.open || facts.limit?.by === 'size',
      size_may_erase_earlier: left?.ms === undefined ? null : !!left.bytes_too || facts.limit?.by === 'size',
    };
  });
}
