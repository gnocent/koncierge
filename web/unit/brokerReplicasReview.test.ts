// What a cold reading of the tab Replicas of a broker found: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { BrokerReplicas, ReplicaSummary, ReplicaTopic } from '../src/lib/api/home';
import { adviceOf } from '../src/pages/broker/replicas/detail.ts';
import { comparedOf, topline, type Words } from '../src/pages/broker/replicas/top.ts';

const said = (key: string, a?: unknown, b?: unknown) => `${key} ${JSON.stringify(typeof a === 'number' ? b : (a ?? {}))}`;
const words = { t: said, tn: said, num: String, bytes: (n: number) => `${n}B`, pct: (n: number) => `${n}%`, time: String } as unknown as Words;
const sums: ReplicaSummary = { replicas: 4, topics: 1, leaders: 1, copies: 3, late: 0, moving: 0, bytes: 50, bytes_unknown: 0, growth: 3, stays: 4, closed: 0, offline: 0, closed_now: 0, offline_now: 0 };
const data = (more: Partial<BrokerReplicas> = {}): BrokerReplicas => ({ at: 100 * 3_600_000, live: true, state: 'up', then: 76 * 3_600_000, estimated: false, summary: sums, topics: [], ...more });
const keys = (d: BrokerReplicas) => adviceOf(d, false, 1).say.map((s) => s.key);

test('a healthy directory does not say that the broker can stop: the whole broker is judged', () => {
  assert.deepEqual(keys(data({ whole: { ...sums, closed: 2 } })), ['brep.side.wouldStop.closed']);
  const late = keys(data({ whole: { ...sums, late: 2, closed: 1, offline: 1, keep: [3] } }));
  assert.deepEqual(late, ['brep.side.lateElsewhere', 'brep.side.alsoStop.offline', 'brep.side.alsoStop.closed', 'brep.side.keepOne']);
  assert.deepEqual(keys(data({ whole: { ...sums, min_unread: 1 } })), []);
  assert.deepEqual(keys(data({ summary: { ...sums, replicas: 0 }, whole: sums })), []);
});

test('the growth says the span it was measured over', () => {
  const growth = (then: number) => topline({ data: data({ then }), s: sums, cmp: 'week', words }).items.find((i) => i.id === 'growth')!.libelle;
  assert.match(growth(94 * 3_600_000), /inHours .*"n":6/);
  assert.match(growth((100 - 168) * 3_600_000), /inWeek/);
  assert.match(growth(99 * 3_600_000), /inHour /);
  assert.match(growth(76 * 3_600_000), /in24h/);
});

test('a comparison says the total now, before and when; the share of a topic moved', () => {
  const topics = [
    { topic: 'a', bytes_before: 10, bytes_now: 30, replicas: [] },
    { topic: 'b', bytes_before: 30, bytes_now: 10, replicas: [] },
  ] as unknown as ReplicaTopic[];
  assert.deepEqual(comparedOf(topics), { before: 40, now: 40 });
  assert.equal(comparedOf([...topics, { topic: 'c', replicas: [] }]), null);
  const total = (cmp: 'day' | null) => topline({ data: data({ topics }), s: sums, cmp, words }).items[0];
  assert.match(total('day').bulle ?? '', /compared .*40B.*40B/);
  assert.equal(total(null).bulle, undefined);
});
