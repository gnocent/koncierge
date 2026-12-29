// The answers of GET /clusters/{id}/writes that the specs and the unit tests of the writes put in the place of the route, one for each cause, on
// the twelve brokers of the preset small (dc-a 1 to 4, dc-b 5 to 8, dc-c 9 to 12). The figures of `slow` are those the server gives of the
// simulated cluster `writes`, rounded: replaying its eight days would take minutes of every run.
import type { WriteAdvice, WriteBroker, WriteStep, Writes } from '../src/lib/api/writes.ts';

export const CASES = ['calm', 'slow', 'unnamed', 'queue', 'queueFull', 'queueUnknown', 'leader', 'response', 'responseFree', 'throttled', 'small', 'high', 'young', 'quiet', 'silent', 'none', 'common'] as const;
export type Case = (typeof CASES)[number];

/** The broker that the cases of a single broker are about. */
export const ONE = 3;
const RACKS = ['dc-a', 'dc-b', 'dc-c'];
const SINCE = 160 * 60_000;

const round = (n: number) => Math.round(n * 100) / 100;

function broker(id: number, steps: Partial<Record<WriteStep, number>> = {}, more: Partial<WriteBroker> = {}): WriteBroker {
  const s = { queue: 0.1, leader: 0.2, copies: 0.9, response: 0.1, ...steps };
  const step = (Object.keys(s) as WriteStep[]).reduce((a, b) => (s[b] > s[a] ? b : a));
  const others = Array.from({ length: 12 }, (_, i) => i + 1).filter((o) => o !== id);
  return {
    id, rack: RACKS[Math.floor((id - 1) / 4)], state: 'ok', mean_ms: round(s.queue + s.leader + s.copies + s.response), usual_ms: 1.3, p99_ms: 6, steps: s, step,
    lots: 48, partitions_read: 72, messages_per_lot: 3.1, bytes_per_lot: 7600, queue_size: 0, queue_max: 500, handlers: 8, handlers_busy: 0.03, networks: 3, network_busy: 0.02,
    cpu: 0.05, throttle_ms: 0, acks_all: true, fetchers: 1, led: 13, followers: others.slice(0, 7).map((o, i) => ({ broker: o, partitions: 7 - i })), ...more,
  };
}

/** The answer of a case at a date (ms). */
export function writesCase(kind: Case, at = Date.now()): Writes {
  const since = at - SINCE;
  const ids = Array.from({ length: 12 }, (_, i) => i + 1);
  const answer = (state: Writes['state'], brokers: WriteBroker[], more: Partial<Writes> = {}): Writes => {
    const seen = brokers.filter((b) => b.mean_ms !== undefined);
    const lots = seen.reduce((x, b) => x + (b.lots ?? 0), 0);
    const mean = seen.length ? { mean_ms: round(seen.reduce((x, b) => x + b.mean_ms! * (b.lots ?? 0), 0) / lots), lots, messages_per_lot: 3.1, bytes_per_lot: 7600 } : {};
    return { at, live: true, limit_ms: 20, state, usual_ms: 1.3, busiest: { broker: ONE, pool: 'handlers', busy: 0.28 }, ...mean, ...more, brokers };
  };
  /** One broker is slow at a step; the others are as usual. */
  const one = (steps: Partial<Record<WriteStep, number>>, advice: WriteAdvice, more: Partial<WriteBroker> = {}) => {
    const b = broker(ONE, steps, { state: 'slow', since, p99_ms: 110, advice, ...more });
    return answer('slow', ids.map((id) => (id === ONE ? b : broker(id))), { since, cause: { broker: ONE, step: b.step, waiting: [ONE] } });
  };
  switch (kind) {
    case 'slow': {
      const waiting = [1, 2, 3, 4, 6, 7, 8, 9];
      const wait = (id: number): WriteBroker => {
        const followers = [{ broker: 5, partitions: 10 }, { broker: 6, partitions: 5 }, { broker: 10, partitions: 3 }, { broker: 9, partitions: 3 }, { broker: 11, partitions: 1 }].filter((f) => f.broker !== id);
        // Broker 2 waits as well, but for few of its batches: it stays under the limit.
        if (id === 2) return broker(id, { copies: 8.6 }, { waits_for: 5, followers });
        return broker(id, { copies: 30 + 3 * id }, { state: 'slow', since, p99_ms: 110, waits_for: 5, followers, advice: { code: 'follower', broker: 5, times: 2.1, leader_ms: 25, others_ms: 0.4 } });
      };
      const lame = broker(5, { leader: 25 }, { state: 'slow', since, p99_ms: 58, advice: { code: 'leader_disk', broker: 5 } });
      return answer('slow', ids.map((id) => (id === 5 ? lame : waiting.includes(id) ? wait(id) : broker(id))), { since, cause: { broker: 5, step: 'copies', waiting } });
    }
    case 'unnamed': {
      const advice: WriteAdvice = { code: 'fetchers', key: 'num.replica.fetchers', value: 2 };
      return answer('slow', ids.map((id) => broker(id, { copies: 28 + id }, { state: 'slow', since, p99_ms: 110, advice })), { since, cause: { step: 'copies', waiting: ids } });
    }
    case 'queue':
      return one({ queue: 41, leader: 3, copies: 1.4 }, { code: 'handlers', broker: ONE, key: 'num.io.threads', value: 16 }, { queue_size: 210, handlers_busy: 0.97, cpu: 0.38 });
    case 'queueFull':
      return one({ queue: 38, leader: 6, copies: 2 }, { code: 'relieve', broker: ONE, times: 4 }, { queue_size: 190, handlers_busy: 0.98, cpu: 0.97 });
    case 'queueUnknown':
      return one({ queue: 41, leader: 3, copies: 1.4 }, { code: 'check_cpu', broker: ONE }, { queue_size: 210, handlers_busy: 0.97, cpu: undefined });
    case 'leader':
      return one({ queue: 1.2, leader: 33, copies: 0 }, { code: 'leader_disk', broker: ONE }, { acks_all: false, handlers_busy: 0.29 });
    case 'response':
      return one({ response: 29 }, { code: 'networks', broker: ONE, key: 'num.network.threads', value: 6 }, { network_busy: 0.96 });
    case 'responseFree': // a long response with free network threads and a processor at 20 %: a neighbour takes the machine, which is not read
      return one({ response: 45 }, { code: 'check_cpu', broker: ONE, machine: true }, { network_busy: 0.01, cpu: 0.2 });
    case 'throttled':
      return answer('ok', ids.map((id) => (id === ONE ? broker(id, {}, { throttle_ms: 240, advice: { code: 'quota', broker: ONE } }) : broker(id))));
    case 'small':
      return answer('ok', ids.map((id) => (id === ONE ? broker(id, { queue: 1.1, leader: 0.8, copies: 2 }, { lots: 9200, messages_per_lot: 1, bytes_per_lot: 760, handlers_busy: 0.54, network_busy: 0.39, cpu: 0.55 }) : broker(id))));
    case 'high': // slow since always: its habit is as long
      return answer('high', ids.map((id) => broker(id, { copies: 39 }, { state: 'high', usual_ms: 38, p99_ms: 90, advice: { code: 'fetchers', key: 'num.replica.fetchers', value: 2 } })), { usual_ms: 38 });
    case 'young': // the first week: no habit yet
      return answer('high', ids.map((id) => (id === ONE ? broker(id, { leader: 33 }, { state: 'high', usual_ms: undefined, p99_ms: 80, advice: { code: 'leader_disk', broker: ONE } }) : broker(id, {}, { usual_ms: undefined }))), { usual_ms: undefined });
    case 'quiet':
      return answer('quiet', ids.map((id) => broker(id, {}, { state: 'quiet', lots: 0.2 })));
    case 'silent':
      return answer('ok', ids.map((id) => (id === ONE ? { id, rack: 'dc-a', state: 'silent', led: 13 } : id === 7 ? { id, rack: 'dc-b', state: 'empty' } : broker(id))));
    case 'common': {
      // Seen on real brokers: broker 3 is fast itself (its copies are common to the two that wait, and its disk answers), it carries no advice.
      const wait = (id: number) => broker(id, { copies: 41 }, { state: 'slow', since, p99_ms: 90, waits_for: ONE, advice: { code: 'follower', broker: ONE } });
      return answer('slow', ids.map((id) => (id === 1 || id === 2 ? wait(id) : id === ONE ? broker(id, { leader: 0.5 }, { advice: undefined }) : broker(id))), { since, cause: { broker: ONE, step: 'copies', waiting: [1, 2] } });
    }
    case 'none':
      return { at, live: true, limit_ms: 20, state: 'unknown', brokers: ids.map((id) => ({ id, rack: RACKS[Math.floor((id - 1) / 4)], state: 'unknown' })) };
    default:
      return answer('ok', ids.map((id) => broker(id)));
  }
}
