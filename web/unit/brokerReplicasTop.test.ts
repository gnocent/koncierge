// The head of the tab Replicas of a broker: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { BrokerReplicas, ReplicaSummary } from '../src/lib/api/home';
import { adviceOf, giveBody } from '../src/pages/broker/replicas/detail.ts';
import { exportRows, partialOf, sumSaid, wholeBytes } from '../src/pages/broker/replicas/facts.ts';
import { tableLines } from '../src/pages/broker/replicas/table.ts';
import { topline, valuesAtOf, writesSaid, type Words } from '../src/pages/broker/replicas/top.ts';

const said = (key: string, a?: unknown, b?: unknown) => `${key} ${JSON.stringify(typeof a === 'number' ? b : (a ?? {}))}`;
const words = { t: said, tn: said, num: String, bytes: (n: number) => `${n}B`, pct: (n: number) => `${n}%`, time: String } as unknown as Words;
const sums: ReplicaSummary = { replicas: 4, topics: 2, leaders: 1, copies: 3, late: 0, moving: 0, bytes: 50, bytes_unknown: 0, growth: -3, stays: 4, closed: 0, offline: 0, closed_now: 0, offline_now: 0 };
const read = (s: Partial<ReplicaSummary>, more: Partial<BrokerReplicas> = {}) => {
  const summary = { ...sums, ...s };
  return topline({ data: { at: 1, live: true, state: 'up', then: 0, estimated: false, disk: { total: 200, used_ratio: 0.5 }, summary, topics: [], ...more }, s: summary, cmp: null, words });
};

test('all up to date: five figures, the growth signed', () => {
  const { verdict, items } = read({});
  assert.equal(verdict.niveau, 'ok');
  assert.deepEqual(items.map((i) => i.id), ['total', 'leaders', 'out-of-isr', 'size', 'growth']);
  assert.match(items[3].libelle, /ofDisk .*25%/);
  assert.equal(items[4].valeur, '−3B');
});

test('copies out of the ISR come first; an undated one leaves the date out', () => {
  const heavy = { topic: 'a', share: 0.9, partition: 0, partition_share: 0.3 };
  const { verdict } = read({ late: 2, late_since: 7, late_source: 9, heavy });
  assert.equal(verdict.niveau, 'bad');
  assert.match(verdict.texte, /lateSince.*lateFrom/);
  assert.doesNotMatch(read({ late: 2, late_since: 7, late_undated: 1 }).verdict.texte, /lateSince/);
  assert.equal(read({ heavy }).verdict.niveau, 'warn');
});

test('what is not known is not zero', () => {
  const { items } = read({ bytes: undefined, growth: undefined, leaders: undefined, late: undefined });
  assert.deepEqual(items.map((i) => [i.id, i.valeur]).slice(1), [['size', '—']]);
});

test('a broker that is gone', () => {
  const { verdict, items } = read({}, { state: 'lost', since: 5 });
  assert.match(verdict.nom, /lostSince/);
  assert.ok(!items.some((i) => i.id === 'out-of-isr'));
});

test('of a broker gone, only the leaders led elsewhere are taken over', () => {
  const row = (id: number, leader?: number) => ({ id, role: 'leader', leader, others: [], left: leader === undefined ? 0 : 2 });
  const topics = [{ topic: 'a', family: 'a', replicas: [row(0, 2), row(1)] }] as BrokerReplicas['topics'];
  assert.match(read({ leaders: 2 }, { state: 'lost', topics }).items[1].libelle, /takenOverSome .*"taken":"1","orphans":"1"/);
});

test('a silent or isolated broker has its own answer', () => {
  assert.equal(read({ late: 2 }, { state: 'mute', since: 5 }).verdict.niveau, 'mute');
  assert.match(read({ late: 2 }, { state: 'isolated', since: 5 }).verdict.nom, /isolatedSince/);
});

test('a broker gone that holds nothing is still said gone, with no figure', () => {
  const none = { replicas: 0, topics: 0, leaders: 0, copies: 0, bytes: 0, growth: 0 };
  const { verdict, items } = read(none, { state: 'lost', since: 5 });
  assert.match(verdict.nom, /lostSince/);
  assert.equal(verdict.texte, '');
  assert.deepEqual(items, []);
});

test('the exported lines carry the part of their topic and say an estimate', () => {
  const row = (id: number, size?: number) => ({ id, size, others: [], left: 1 });
  const topics = [{ topic: 'a', family: 'a', replicas: [row(0, 10), row(1, 15)] }, { topic: 'b', family: 'b', replicas: [row(0)] }];
  const rows = exportRows(topics, { estimated: true, summary: { ...sums, bytes: 100 } });
  assert.deepEqual(rows.map((r) => [r.share_percent, r.estimated]), [[25, true], [25, true], [undefined, true]]);
  // A part of a total that is not whole is not a part.
  assert.equal(exportRows(topics, { estimated: false, summary: { ...sums, bytes_unknown: 1 } })[0].share_percent, undefined);
});

test('the writes compared are said with their rise; nothing when one end is not measured', () => {
  const words = { t: (k: string, v?: Record<string, unknown>) => `${k}|${Object.values(v ?? {}).join('|')}`, time: () => 'then' } as never;
  const w = { at: 2, total: 9, total_before: 6, then: 1, traffic_then: undefined };
  // The hour of the measure, never « today ».
  assert.equal(writesSaid(w as never, String, words), 'brep.top.writes|9|then|6|then|(+50 %)');
  // A partition led without a rate at one of the two dates: the drop would be a hole of the collection.
  assert.equal(writesSaid({ ...w, unknown: 2 } as never, String, words), '');
  assert.equal(writesSaid({ ...w, traffic_then: 'not_kept' } as never, String, words), '');
  assert.equal(writesSaid({ ...w, total_before: undefined } as never, String, words), '');
});

test('a silent broker keeps the hour of its own values when a reading fails after', () => {
  assert.equal(valuesAtOf('mute', true, 500, 200), 200);
  assert.equal(valuesAtOf('isolated', true, 500, 200), 200);
  assert.equal(valuesAtOf('up', true, 500, 200), 500);
  assert.equal(valuesAtOf('up', false, 500, 200), undefined);
  for (const state of ['mute', 'isolated'] as const) {
    const summary = { ...sums };
    const data = { at: 500, live: true, state, since: 200, then: 0, estimated: false, summary, topics: [] };
    const { verdict } = topline({ data, s: summary, cmp: null, words, valuesAt: 200, failedAt: 500 });
    assert.match(verdict.nom, state === 'mute' ? /muteSince/ : /isolatedSince/);
    assert.match(verdict.texte, /valuesAt .*200.*unreadWhy/);
    assert.equal(verdict.niveau, state === 'mute' ? 'mute' : 'bad');
  }
});

test('a silent, isolated or lost broker is not offered to receive everything', () => {
  const brokers = [{ id: 1, replicas: 3 }, { id: 7, replicas: 0 }, { id: 8, replicas: 0, lost: true }];
  assert.deepEqual(giveBody({ state: 'up', brokers } as never, 7), { kind: 'placement.rebalance', avoid: [1] });
  for (const state of ['mute', 'isolated', 'lost']) assert.equal(giveBody({ state, brokers } as never, 7), null);
  assert.deepEqual(adviceOf({ state: 'mute', summary: { replicas: 0 }, brokers } as never, false, 7).say, []);
});

test('no part of the disk is said while a size is missing', () => {
  assert.equal(wholeBytes({ ...sums, bytes: 60, bytes_unknown: 1 }), undefined);
  assert.equal(wholeBytes({ ...sums, bytes: 60 }), 60);
  assert.match(read({ bytes_unknown: 1 }).items[3].libelle, /onDisk/);
});

test('a partial sum is a floor, and a partial growth is not a figure, the same everywhere', () => {
  const row = (id: number, more = {}) => ({ id, role: 'leader' as const, others: [], left: 1, size: 12, growth: 4, rate: 2, ...more });
  const rows = [row(0), row(1, { size: undefined, growth: undefined })];
  assert.equal(partialOf(rows, 'size'), true);
  assert.equal(partialOf(rows, 'growth'), true);
  assert.equal(partialOf(rows, 'produced'), false);
  assert.equal(partialOf([row(0), row(1, { growth: undefined, change: 'arrived' })], 'growth'), false);
  assert.equal(partialOf([row(0), row(1, { role: 'follower', rate: undefined })], 'produced'), false);
  assert.equal(sumSaid(12, true, 'size', String), '≥ 12');
  assert.equal(sumSaid(0, true, 'size', String), undefined);
  assert.equal(sumSaid(4, true, 'growth', String), undefined);
  assert.equal(sumSaid(4, false, 'growth', String), '4');
  const [line] = tableLines([{ topic: 'a', family: 'a', replicas: rows }], { sort: 'name', down: false, open: new Set<string>(), families: false });
  assert.deepEqual(line.partial, { size: true, growth: true, produced: false });
  const { items } = read({ growth: 4 }, { topics: [{ topic: 'a', family: 'a', replicas: rows }] });
  assert.equal(items.find((i) => i.id === 'growth')!.valeur, '—');
});
