// What the screens keep saying after the former pages were removed: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { ClusterMap } from '../src/lib/api/home.ts';
import type { Distribution, TopicDetail } from '../src/lib/api/topics.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { partsFacts, logOf, LOST_GROUP } = await import('../src/pages/topic/parts/facts.ts');
const { boardAxes } = await import('../src/pages/place/board/axes.ts');
const { pairOf, toneOf } = await import('../src/pages/place/board/tiles.ts');
const { firstFull } = await import('../src/pages/place/board/placeTop.ts');
const { notifiedPart } = await import('../src/pages/events/notified.ts');
const { unmeasuredKey, worstSaid } = await import('../src/pages/alerts/rules/unmeasured.ts');
const { factsOf } = await import('../src/pages/messages/read/facts.ts');
const { externalName } = await import('../src/pages/connector/flow/top.ts');

test('a broker the map does not have is lost, in a group of its own, after the others', () => {
  for (const racks of [['a', 'b'], ['']]) {
    const map = { racks: racks.map((name, r) => ({ name, machines: [{ name: `h${r}`, brokers: [{ id: r + 2, host: `h${r}`, lost: false }] }] })) } as unknown as ClusterMap;
    const topic = { partitions: [{ id: 0, leader: 2, replicas: [2, 1], isr: [2] }], summary: {} } as unknown as TopicDetail;
    const facts = partsFacts(topic, map, { axes: [] } as unknown as Distribution);
    assert.deepEqual(facts.racks.map((r) => r.name), [...racks, LOST_GROUP]);
    assert.deepEqual(facts.racks.at(-1)!.brokers.map((b) => [b.id, b.lost]), [[1, true]]);
  }
});

test('without an agent, write and load are shut with their reason; a lost broker does not count', () => {
  const lost = { id: 1, lost: true, cells: { leaders: { value: 9, uneven: true, times: 3 } } } as never;
  const axes = boardAxes(['write', 'load', 'leaders'], [lost], null, false);
  assert.deepEqual(axes.filter((a) => a.off).map((a) => a.value).sort(), ['load', 'write']);
  assert.ok(axes.filter((a) => a.off).every((a) => a.why));
  assert.equal(axes.find((a) => a.value === 'leaders')!.tag, undefined);
});

test('replication and requests not measured are never 0', () => {
  assert.deepEqual(pairOf(1, undefined, null), [null, null]);
});

test('the tone of a broker: none when lost, red out of the ISR, none for a CPU not known', () => {
  const b = (lost: boolean, out: number) => ({ lost, map: { out_of_isr: out }, cells: {} }) as never;
  assert.equal(toneOf(b(true, 3), 'load', 0.9), '');
  assert.equal(toneOf(b(false, 1), 'load', null), 'bad');
  assert.equal(toneOf(b(false, 0), 'load', null), '');
});

test('a log: unknown when not read, empty when it starts where it ends, its open transaction said', () => {
  assert.deepEqual(logOf({ leader: 1 }), { unread: true, empty: false, openTxn: undefined });
  assert.equal(logOf({ leader: 1, start: 4, end: 4 }).empty, true);
  assert.equal(logOf({ leader: 1, start: 0, end: 4, open_txn_offset: 2 }).openTxn, 2);
});

test('never more notified than the line counts', () => {
  assert.deepEqual([notifiedPart(2, 5), notifiedPart(5, 5), notifiedPart(7, 5), notifiedPart(undefined, 5)], [2, undefined, undefined, undefined]);
});

test('a threshold not measured says why, the restarts without sending to the agents', () => {
  assert.equal(unmeasuredKey('broker_restarts', 0), 'rules.thr.noMeasureWhy.journal');
  assert.equal(unmeasuredKey('broker_restarts', 2), 'rules.thr.measured.journal');
  assert.equal(unmeasuredKey('produce_failures', 0), 'rules.thr.noMeasureWhy');
  assert.equal(unmeasuredKey('file_descriptors', 2), 'rules.thr.measured');
});

test('the first disk of a rack to be full: within 60 days, named, nothing without a pace', () => {
  const DAY = 86_400_000;
  const b = (id: number, value: number) => ({ id, lost: false, disk: '', cells: { disk: { value } } }) as never;
  const two = [b(1, 0.2), b(2, 0.8)];
  const disk = (name: string, days: number) => ({ scope: 'broker', name, full_on: days * DAY });
  // The one that is full first, which is not always the fullest today.
  assert.equal(firstFull(two, [disk('1', 2), disk('2', 10)], 0)?.id, 1);
  assert.equal(firstFull(two, [disk('2', 90)], 0), undefined);
  assert.equal(firstFull(two, [], 0), undefined);
  assert.equal(firstFull([{ ...b(1, 0.2), lost: true }, b(2, 0.8)], [disk('1', 2), disk('2', 10)], 0)?.id, 2);
});

test('a field whose type changes is said with how often', () => {
  const structure = { fields: [{ path: ['a'], genre: 'text' }, { path: ['a'], genre: 'object' }], shapes: [[0], [1]], changes: [], odd: { messages: 0, median: 0 } };
  const m = (shape: number) => ({ shape, partition: 0, offset: 0, timestamp: 0, key: { text: '' }, value: { format: 'json' } });
  const facts = factsOf({ items: [m(0), m(1), m(0)], structure, scanned: 3 } as never);
  assert.deepEqual(facts.retyped, [{ field: 'a', types: [{ genre: 'text', n: 2 }, { genre: 'object', n: 1 }] }]);
});

test('a system of no known family keeps the name of its class', () => {
  assert.equal(externalName('com.splunk.kafka.connect.SplunkSinkConnector'), 'Splunk');
  assert.equal(externalName(undefined), '');
});

test('« the worst » is said unless it is a 0 that crosses nothing', () => {
  assert.equal(worstSaid({ value: 0 }, 'calm'), false);
  assert.equal(worstSaid({ value: 0 }, 'crossed'), true);
  assert.equal(worstSaid({ value: 3 }, 'calm'), true);
  assert.equal(worstSaid(undefined, 'crossed'), false);
});
