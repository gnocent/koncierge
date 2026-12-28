// « Que faire ? » of the History tab of a topic: the sentence that answers what is chosen; without a choice, only since when nothing is written. The
// advice of the topic is the server's (lib/objectAdvice.ts). Pure: the words are given.
import type { TopicDetail } from '../../../lib/api';
import { underReplicated } from '../../../lib/copies.ts';
import { endedAt, span, when } from '../../../lib/groupSay.ts';
import type { Change, PastFacts } from './facts.ts';
import { valueSay, type Words } from './top.ts';

export type Pick =
  | { kind: 'change'; change: Change }
  | { kind: 'partition'; id: number }
  | { kind: 'hole' }
  | { kind: 'messages' };

/** The sentences that rest on nothing measured: they are written in grey. */
export const unmeasuredAdvice = ({ t }: Words): string[] => [t('tpast.advice.unmeasured'), t('tpast.advice.readUnmeasured')];

export function advice({ pick, facts, topic, words }: { pick: Pick; facts: PastFacts; topic: TopicDetail; words: Words }): string | null {
  const { t } = words;
  const { summary } = topic;
  const reader = summary.state === 'late' ? summary.reader : undefined;

  // What is not measured is never « as usual », and nothing written is not either.
  const written = facts.sum === null ? t('tpast.advice.unmeasured') : facts.sum === 0 ? t('tpast.advice.silent') : null;

  if (pick.kind === 'hole') return t('tpast.advice.hole');
  if (pick.kind === 'partition') {
    const p = topic.partitions?.find((q) => q.id === pick.id);
    if (p && p.leader < 0) return t('tpast.advice.offline');
    if (p && underReplicated(p)) return t('tpast.advice.partitionShort');
    // The leader it had before the first move of the period.
    const first = facts.changes.flatMap((c) => (c.kind === 'leaders' ? c.moved : [])).find((m) => m.id === pick.id);
    return t(first && first.from === p?.leader ? 'tpast.advice.partitionBack' : 'tpast.advice.partition');
  }
  if (pick.kind === 'change') {
    const c = pick.change;
    switch (c.kind) {
      case 'config': {
        if (c.setting.startsWith('retention.')) {
          if (summary.at_risk && summary.reader) return t('tpast.advice.retentionRisk', { group: summary.reader.group });
          const kept = summary.retention_set_ms;
          return reader && kept && c.setting === 'retention.ms'
            ? t('tpast.advice.retentionLate', { group: reader.group, late: span(reader.age_s), kept: span(kept / 1000) })
            : t('tpast.advice.retention');
        }
        return facts.stopped === null || facts.stopped < c.at
          ? (written ?? t('tpast.advice.setting'))
          : t('tpast.advice.settingStopped', { v: valueSay(c.setting, c.from, words), time: when(facts.stopped, facts.to) });
      }
      case 'leaders': {
        if (c.until !== null) return c.broker === null ? t('tpast.advice.leadersBack', { when: endedAt(c.until, facts.to) }) : t('tpast.advice.brokerBack', { id: c.broker, when: endedAt(c.until, facts.to) });
        // The broker is back with its copies: only the leaders stay where they went.
        const open = c.spans.filter((s) => s.to === null);
        if (open.length && open.every((s) => s.left && (topic.partitions?.find((p) => p.id === s.id)?.leader ?? -1) >= 0)) return words.tn('tpast.advice.ledElsewhere', new Set(open.map((s) => s.id)).size);
        return c.broker === null ? t('tpast.advice.leadersOut') : t('tpast.advice.brokerOut', { id: c.broker });
      }
      case 'replicas':
        return t(topic.partitions?.some(underReplicated) ? 'tpast.advice.replicasShort' : 'tpast.advice.replicas');
      case 'partitions':
        return t('tpast.advice.partitions');
      case 'born':
        return t(summary.readers === 0 ? 'tpast.advice.bornUnread' : 'tpast.advice.born');
    }
  }
  return facts.stopped !== null ? t('tpast.advice.stopped', { time: when(facts.stopped, facts.to) }) : null;
}
