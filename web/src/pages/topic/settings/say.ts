// What a setting of a topic is said to be and to do, in the boxes, the table and the detail. The code of the server (`effect`) gives
// the sentence of the four settings it judges; the six it never judges have one from their value. Pure: the words are given.
import type { ConfigLink } from '../../../lib/api/topics';
import { readableText } from '../../../lib/configReadable.ts';
import { count, DASH, span } from '../../../lib/groupSay.ts';
import { HARMLESS, type Setting, type SettingsFacts } from './facts.ts';
import type { Words } from './top.ts';

export interface Said {
  /** Empty when there is nothing to say: not judged, or a setting without a sentence. */
  says: string;
  why: string;
  /** What the sentence takes for granted. */
  hint?: string;
}

/** A value as one says it: never a raw count of milliseconds, never -1. A secret is not written. */
export function valueSay(v: Pick<ConfigLink, 'value' | 'readable'> & { sensitive?: boolean }, key: string, words: Words): string {
  if (v.sensitive) return '••••••••';
  // The limit « par partition » is said by the drawing around, not by each value.
  return readableText(v.readable, key.endsWith('.throttled.replicas') ? key : '') || v.value || words.t('tset.say.empty');
}

export const originSay = (s: Setting, words: Words): string => words.t(`tset.origin.${s.origin}` as Parameters<Words['t']>[0]);

/** Where the value comes from, against the default. */
export function fromSay(s: Setting, words: Words): string {
  if (!s.mine) return words.t(s.origin === 'brokers' ? 'tset.from.brokers' : s.origin === 'unknown' ? 'tset.origin.unknown' : 'tset.from.kafka');
  return s.same || !s.default ? words.t(s.same ? 'tset.from.same' : 'tset.from.set') : words.t('tset.from.default', { v: valueSay(s.default, s.key, words) });
}

export function settingSay(s: Setting, facts: SettingsFacts, words: Words): Said {
  // What the server says bites comes first.
  const waiting = s.level ? null : pendingSay(s.key, facts, words);
  if (waiting) return waiting;
  if (s.key === 'min.insync.replicas' && facts.refusing) {
    return { says: words.t('tset.say.refusing'), why: words.tn('tset.say.refusingWhy', facts.minIsr!, { rf: facts.replication! }) };
  }
  if (s.key === 'min.insync.replicas' && facts.unreachable) {
    return { says: words.t('tset.say.minUnheld'), why: words.tn('tset.say.refusingWhy', facts.minIsr!, { rf: facts.replication! }) };
  }
  if (s.effect) return effectSay(s, facts, words);
  return HARMLESS.includes(s.key) ? harmlessSay(s, facts, words) : { says: '', why: '' };
}

/** The two boxes of the retention while the measures cannot say which limit erases. */
function pendingSay(key: string, { state, soon }: SettingsFacts, { t }: Words): Said | null {
  if (key !== 'retention.ms' && key !== 'retention.bytes') return null;
  const size = key === 'retention.bytes';
  if (state === 'unread') return { says: t('tset.say.unread'), why: '' };
  if (state === 'empty') return { says: t('tset.say.nothingKept'), why: '' };
  if (state === 'not_yet' && !size) return { says: t('tset.say.nothingYet'), why: '' };
  if (state === 'no_rate' && size) return { says: t('tset.say.reached'), why: t('tset.say.noRate') };
  if (soon && size) return { says: t('tset.say.soon'), why: t('tset.top.soonIn', { d: span(soon.inMs / 1000) }) };
  return null;
}

function effectSay(s: Setting, facts: SettingsFacts, { t, tn }: Words): Said {
  const e = s.effect!;
  const p = e.params ?? {};
  const lasts = (ms: number | undefined | null) => (ms === undefined || ms === null ? DASH : span(ms / 1000));
  switch (e.code) {
    case 'unlimited':
      return { says: t('tset.say.unlimited'), why: t(facts.erase ? 'tset.say.timeOnly' : 'tset.say.compactedNotErased') };
    case 'size_first': {
      const n = p.partitions ?? 0;
      // « before the time set » only when some lose time.
      const before = !e.ok && facts.setMs !== null && facts.setMs > 0;
      const says = n === 1 && p.partition !== undefined
        ? t(before ? 'tset.say.oneBefore' : 'tset.say.oneReaches', { p: p.partition, d: lasts(facts.setMs) })
        : tn(before ? 'tset.say.manyBefore' : 'tset.say.manyReach', n, { d: lasts(facts.setMs) });
      return { says, why: t(n > 1 ? 'tset.say.theyKeep' : 'tset.say.itKeeps', { d: lasts(p.kept_ms) }) };
    }
    case 'not_reached':
      return { says: t('tset.say.notReached'), why: p.fill === undefined ? '' : t('tset.say.fill', { pct: count(100 * p.fill) }) };
    case 'not_applied':
      return { says: t('tset.say.notApplied'), why: t('tset.say.compactedNotErased') };
    case 'forever':
      return { says: t('tset.say.forever'), why: '' };
    case 'reader_at_end':
      return { says: t('tset.say.readerAtEnd'), why: t('tset.say.readerBehind', { group: p.group ?? DASH, d: lasts(p.behind_ms) }) };
    case 'kept': {
      const of = p.of ?? 0;
      const kept = p.kept ?? 0;
      return { says: kept === of ? tn('tset.say.allKeep', of) : tn('tset.say.someKeep', kept, { total: count(of) }), why: '' };
    }
    case 'none_may_stop':
      return { says: t('tset.say.noneMayStop'), why: tn('tset.say.allCopies', p.replicas ?? 0) };
    case 'one_copy':
      return { says: t('tset.say.oneCopy'), why: t('tset.say.oneCopyWhy') };
    case 'may_stop':
      return { says: tn('tset.say.mayStop', p.brokers ?? 0), why: t('tset.say.writesGoOn'), hint: t('tset.say.mayStopHint') };
    case 'never_stale':
      return { says: t('tset.say.neverStale'), why: '' };
    case 'stale_leader':
      return { says: t('tset.say.staleLeader'), why: '' };
  }
}

function harmlessSay(s: Setting, facts: SettingsFacts, { t }: Words): Said {
  switch (s.key) {
    case 'cleanup.policy':
      return { says: t(!facts.compact ? 'tset.say.oldestErased' : s.value.includes('delete') ? 'tset.say.compactErased' : 'tset.say.lastByKey'), why: '' };
    case 'segment.bytes': {
      const written = facts.partitions.flatMap((p) => (p.write_bytes ? [p.write_bytes] : [])).sort((a, b) => a - b);
      const median = written[written.length >> 1];
      const bytes = Number(s.value);
      return { says: median && bytes > 0 ? t('tset.say.segmentFilled', { d: span(bytes / median) }) : t('tset.say.segments'), why: t('tset.say.bySegment') };
    }
    case 'segment.ms':
      return { says: t('tset.say.segmentTime'), why: '' };
    case 'max.message.bytes':
      return { says: t('tset.say.tooBig'), why: '' };
    case 'compression.type':
      return { says: t(s.value === 'producer' ? 'tset.say.asSent' : 'tset.say.recompressed'), why: '' };
    case 'message.timestamp.type':
      return { says: t(s.value === 'LogAppendTime' ? 'tset.say.datedByBroker' : 'tset.say.datedByProducer'), why: '' };
    default:
      return { says: '', why: '' };
  }
}
