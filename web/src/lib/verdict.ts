// The verdict of a group (v16): the server gives one word and its proofs, each a code with its values; the page writes
// the sentence in its language, and counts the delays itself from the dates the values carry (the English text of the
// API is for whoever reads it as text).
import type { GroupRow, Position, VerdictName, VerdictProof } from './api';
import type { ObjectLevel } from './api/home';
import { rateWords } from './flow';
import { duration, num, shortTime, sinceClock } from './format';
import { colouredBy, kindKey, wordKey } from './groupFacts';
import { t, tn, type Key } from './i18n';
import { lagCause } from './shareGroup';

/** From the worst to the best: the order of the blocks, and of the sort of the list. */
export const VERDICTS: VerdictName[] = ['retention', 'stuck', 'stopped', 'hot_partition', 'slow', 'unsettled', 'healthy', 'idle', 'unknown'];

export type Tone = 'bad' | 'warn' | 'ok' | 'idle' | 'unk';

export { groupTone } from './level';

export const verdictWord = (name: VerdictName): string => t(`verdict.${name}` as Key);

/** The word of a verdict as a filter: it holds the groups that lost messages and those that did not (kindKey). */
export const verdictKind = (name: VerdictName): string => t(kindKey(name) as Key);

/** The word of the state of one consumer group, which has not always lost messages yet (wordKey); what colours it, when it is healthy but coloured. */
export const verdictSaid = (name: VerdictName, g: Parameters<typeof wordKey>[1] & { level?: ObjectLevel }): string => {
  const kind = colouredBy(name, g.level);
  return kind ? t(`alerts.kind.${kind}` as Key) : t(wordKey(name, g));
};

const count = (v: unknown): number => (typeof v === 'number' ? v : 0);
const text = (v: unknown): string => (v === undefined || v === null ? '' : String(v));

/** The topic, and how many others the proof stands for. */
const on = (topic: unknown, topics: unknown): string => (count(topics) > 1 ? tn('verdict.p.moreTopics', count(topics) - 1, { topic: text(topic) }) : text(topic));

/**
 * The sentence of a proof. `now` is the instant the delays are counted to: the present, or the date a past view shows.
 * A code this page does not know says the English text of the API.
 */
export function proofText(p: VerdictProof, now: number): string {
  const v = p.values ?? {};
  const since = (ms: unknown) => (count(ms) > 0 ? t('verdict.p.since', { at: sinceClock(count(ms), now) }) : '');
  const waiting = tn('verdict.p.waiting', count(v.lag));
  switch (p.code) {
    case 'retention_lost': {
      // How many were erased is told only when the start of every log was read.
      const erased = count(v.lost) > 0 ? ` ${tn('verdict.p.erased', count(v.lost))}` : '';
      return `${t('verdict.p.retentionLost', { topic: on(v.topic, v.topics) })}${erased}`;
    }
    case 'retention_close':
      return t('verdict.p.retentionClose', {
        topic: on(v.topic, v.topics),
        age: duration(count(v.age_ms)),
        left: duration(count(v.remaining_ms)),
        retention: duration(count(v.retention_ms)),
      });
    case 'retention_deadline':
      return t('verdict.p.retentionDeadline', {
        topic: text(v.topic),
        p: num(count(v.partition)),
        time: shortTime(count(v.at)),
        left: duration(Math.max(count(v.at) - now, 0)),
      });
    case 'retention_near':
      return t('verdict.p.retentionNear', {
        topic: on(v.topic, v.topics),
        age: duration(count(v.age_ms)),
        retention: duration(count(v.retention_ms)),
      });
    case 'frozen_partitions': {
      const what = v.unit === 'topics' ? tn('flow.topicCount', count(v.stalled)) : tn('unit.partitions', count(v.stalled));
      return t('verdict.p.frozen', { since: since(v.since), what, of: num(count(v.of)), waiting });
    }
    case 'members_present':
      return tn('verdict.p.members', count(v.members));
    case 'no_member':
      return t('verdict.p.noMember', { waiting, last: count(v.last_advance) > 0 ? t('verdict.p.lastAdvance', { d: duration(now - count(v.last_advance)) }) : '' });
    case 'manual_inactive':
      return t('verdict.p.manualInactive', { since: since(v.last_advance), waiting });
    case 'hot_partition':
      return t('verdict.p.hot', { p: text(v.partition), topic: text(v.topic), share: num(count(v.share)), lag: num(count(v.lag)), total: num(count(v.total)), partitions: num(count(v.partitions)) });
    case 'lag_growing': {
      const read = typeof v.read === 'number' ? rateWords(v.read) : '';
      const produced = typeof v.produced === 'number' ? rateWords(v.produced) : '';
      const rates = read && produced ? t('verdict.p.ratesBoth', { read, produced }) : read ? t('verdict.p.ratesRead', { read }) : produced ? t('verdict.p.ratesProduced', { produced }) : '';
      return t('verdict.p.growing', { topic: on(v.topic, v.topics), since: since(v.since), rates });
    }
    case 'oldest_unread': {
      const age = duration(count(v.age_ms));
      const head = t('verdict.p.oldest', { topic: on(v.topic, v.topics), age: v.open ? t('group.behindOpen', { d: age }) : age, waiting });
      const rates = typeof v.read === 'number' && typeof v.produced === 'number' ? { read: rateWords(v.read), produced: rateWords(v.produced) } : undefined;
      if (typeof v.eta_ms === 'number') {
        const eta = duration(v.eta_ms);
        return `${head} ${rates ? t('verdict.p.oldestShrinkingBase', { eta, ...rates }) : t('verdict.p.oldestShrinking', { eta })}`;
      }
      if (!v.steady) return head;
      return `${head} ${rates ? t('verdict.p.oldestSteadyBase', rates) : t('verdict.p.oldestSteady')}`;
    }
    case 'rebalancing_often': {
      const longest = count(v.longest_ms) > 0 ? `, ${t('group.rebalances.longest', { d: duration(count(v.longest_ms)) })}` : '';
      return tn('verdict.p.rebalancingOften', count(v.count), { longest });
    }
    case 'member_lagging': {
      const unread = count(v.unread) > 0 ? ` ${tn('verdict.p.unread', count(v.unread))}` : '';
      return `${tn('verdict.p.memberLagging', count(v.members), { since: since(v.since) })}${unread}`;
    }
    case 'up_to_date':
      return t('verdict.p.upToDate');
    case 'catching_up':
      if (typeof v.eta_ms !== 'number') return t('verdict.p.catching', { waiting });
      // The base of the figure, when the server says it: what is read and what is produced, of the topic that takes the longest.
      return typeof v.read === 'number' && typeof v.produced === 'number'
        ? t('verdict.p.catchingBase', { waiting, eta: duration(v.eta_ms), read: rateWords(v.read), produced: rateWords(v.produced) })
        : t('verdict.p.catchingEta', { waiting, eta: duration(v.eta_ms) });
    case 'keeping_pace':
      return typeof v.read === 'number' && typeof v.produced === 'number'
        ? t('verdict.p.keepingPaceBase', { waiting, read: rateWords(v.read), produced: rateWords(v.produced) })
        : t('verdict.p.keepingPace', { waiting });
    case 'no_position':
      return t('verdict.p.noPosition');
    case 'position_unread':
      return t('verdict.p.positionUnread');
    case 'no_member_no_lag':
      return t('verdict.p.noMemberNoLag');
    case 'not_judged':
      return t('verdict.p.notJudged', { waiting });
    case 'no_advance_seen':
      return t('verdict.p.noAdvance', { waiting });
    case 'indiscernible':
      return t('verdict.p.indiscernible', { since: since(v.last_advance), waiting });
    case 'rebalancing':
      return t('verdict.p.rebalancing', { state: text(v.state), waiting });
    case 'not_described':
      return t('verdict.p.notDescribed', { waiting });
    case 'lag_unreadable':
      return t('verdict.p.lagUnreadable', { cause: lagCause(text(v.cause)) });
    case 'lag_not_falling':
      return t('verdict.p.notFalling', { waiting: tn('verdict.p.waiting', count(v.lag)), members: tn('verdict.p.membersConnected', count(v.members)) });
    case 'positions_unknown':
      return t('verdict.p.positionsUnknown');
    case 'beyond_end':
      return tn('verdict.p.beyondEnd', count(v.partitions));
    default:
      return p.text;
  }
}

/**
 * Where what the verdict says of the advances was read, when the data tells it: the stream of __consumer_offsets or the
 * captures. Nothing when it does not (the members, the lag and the rates come from the captures anyway).
 */
export function verdictSource(g: Pick<GroupRow, 'verdict' | 'active_source'>): 'stream' | 'captures' | undefined {
  for (const p of g.verdict?.proofs ?? []) {
    const source = p.values?.source;
    if (source === 'stream' || source === 'captures') return source;
    if (p.code === 'frozen_partitions') return p.values?.unit === 'topics' ? 'captures' : 'stream';
  }
  return g.active_source;
}

/**
 * The last advance of a group, ms: the one a group that assigns its partitions itself carries, else the date its verdict
 * gives (the freeze, the last advance of a group nobody reads). A group in good order has none in a list.
 */
export function lastAdvanceOf(g: Pick<GroupRow, 'verdict' | 'last_advance'>): number | undefined {
  if (g.last_advance) return g.last_advance;
  for (const p of g.verdict?.proofs ?? []) {
    const at = p.code === 'frozen_partitions' ? p.values?.since : p.values?.last_advance;
    if (typeof at === 'number' && at > 0) return at;
  }
  return undefined;
}

/** The positions of the page that the stream saw advance: whether a column of last advances has something to say. */
export const hasAdvances = (positions: Position[]): boolean => positions.some((p) => p.last_advance !== undefined);
