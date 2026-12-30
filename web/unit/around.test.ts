import assert from 'node:assert/strict';
import { test } from 'node:test';
import { aboutAny } from '../src/lib/alertsOn.ts';
import { alertsOf, around, groupLines, heard, picked, targetOf, targetOfGesture, topicKnown, type Known, type Target } from '../src/lib/around.ts';

const keep = (path: string, extra: Record<string, string | undefined> = {}) => {
  const q = new URLSearchParams(extra as Record<string, string>).toString();
  return q ? `${path}?${q}` : path;
};
const of = (t: Target, here: string, known: Known = {}) => around(t, { base: '/c/k', keep, here, known });

test('the latest come first, three of them past four', () => {
  const lines = [1, 5, 3, 2, 4].map((n) => ({ name: `g${n}`, late: n * 60_000 }));
  assert.deepEqual(picked(lines).shown.map((l) => l.name), ['g5', 'g4', 'g3']);
  assert.equal(picked(lines).more, 2);
  assert.equal(picked(lines.slice(0, 4)).more, 0);
});

test('what was not read is not « none »', () => {
  const t = { kind: 'topic', name: 't' } as const;
  assert.equal(of(t, '/c/k/org').lists[0].way.count, undefined);
  assert.equal(of(t, '/c/k/org', { lines: [] }).lists[0].unread, false);
  assert.equal(of(t, '/c/k/org', { lines: [], unread: true }).lists[0].unread, true);
  assert.equal(of(t, '/c/k/org', { lines: [{ name: 'g' }] }).lists[0].lines[0].upToDate, false);
});

test('on the pages of a topic, neither itself nor its tabs', () => {
  const t = { kind: 'topic', name: 't' } as const;
  const list = of(t, '/c/k/org');
  assert.equal(list.self?.href, '/c/k/t/t');
  assert.deepEqual(list.cells.map((c) => c.key), ['flow', 'partitions', 'messages', 'alerts', 'events', 'access']);
  const page = of(t, '/c/k/t/t');
  assert.equal(page.self, undefined);
  assert.deepEqual(page.cells.map((c) => c.key), ['flow', 'alerts', 'events', 'access']);
});

test('the name of a thing under its kind opens that thing: a topic under « Topics », a consumer group under « Consumer groups »', () => {
  const group = of({ kind: 'group', name: 'g' }, '/c/k/org', { lines: [{ name: 'orders.v1', late: 60_000 }] });
  assert.equal(group.lists[0].lines[0].href, '/c/k/t/orders.v1');
  assert.match(group.lists[0].way.href!, /tab=topics&group=g/);
  const topic = of({ kind: 'topic', name: 't' }, '/c/k/org', { lines: [{ name: 'billing' }] });
  assert.equal(topic.lists[0].lines[0].href, '/c/k/g/billing');
});

test('a rack names its brokers and filters on all of them', () => {
  const r = of({ kind: 'rack', name: 'r1', ids: [1, 2, 3, 4, 5, 6, 7, 8, 9, 10] }, '/c/k');
  assert.equal(r.brokers?.length, 8);
  assert.equal(r.moreBrokers, 2);
  assert.match(r.lists[0].way.href!, /broker=1%2C2.*&on=rack%3Ar1&/);
  assert.deepEqual(r.cells.map((c) => c.key), ['flow', 'alerts']);
  assert.match(r.cells[0].href, /view=physical&broker=1%2C2%2C3%2C4%2C5%2C6%2C7%2C8%2C9%2C10&lu=rack%3Ar1$/);
  const m = of({ kind: 'machine', name: 'm1', ids: [2, 1] }, '/c/k');
  assert.match(m.cells[0].href, /view=physical&broker=1%2C2&on=host%3Am1$/);
  assert.match(m.lists[1].way.href!, /tab=groups&broker=2%2C1&on=host%3Am1$/);
});

test('a sink names its topics and its consumer group, a source only what it has', () => {
  const sink = of({ kind: 'connector', connect: 'main', name: 's', group: { name: 'connect-s', late: 3_600_000 }, topics: ['a', 'b', 'c', 'd', 'e'] }, '/c/k/connect');
  assert.equal(sink.self?.href, '/c/k/connect/main/s');
  assert.deepEqual(sink.lists[0].lines.map((l) => l.name), ['a', 'b', 'c']);
  assert.equal(sink.lists[0].more, 2);
  assert.match(sink.lists[0].way.href!, /tab=topics&group=connect-s/);
  assert.equal(sink.lists[1].lines[0].href, '/c/k/g/connect-s');
  assert.deepEqual(sink.cells.map((c) => c.key), ['flow', 'alerts', 'events']);
  assert.match(sink.cells[1].href, /on=connector%3Amain%2Fs/);
  const source = of({ kind: 'connector', connect: 'main', name: 'o', topics: ['a'] }, '/c/k/connect/main/o');
  assert.equal(source.self, undefined);
  assert.equal(source.lists[0].headless, true);
  assert.match(source.cells[0].href, /topic=a/);
  assert.deepEqual(of({ kind: 'connector', connect: 'main', name: 'o', topics: ['a', 'b'] }, '/c/k').cells.map((c) => c.key), ['alerts', 'events']);
});

test('an application is also the consumer group of its name', () => {
  const r = of({ kind: 'app', name: 'x', group: { name: 'x', lag: 0 } }, '/c/k/streams', { topics: 3 });
  assert.equal(r.self?.href, '/c/k/streams/x');
  assert.equal(r.lists[0].lines[0].upToDate, true);
  assert.equal(r.lists[1].way.count, 3);
  assert.deepEqual(r.cells.map((c) => c.key), ['flow', 'members', 'alerts', 'events']);
});

test('a subject leads to itself first, then speaks of its topic when it is known', () => {
  const r = of({ kind: 'topic', name: 't', subject: { name: 't-value' } }, '/c/k/schemas');
  assert.equal(r.subject?.href, '/c/k/schemas?subject=t-value&view=diff');
  assert.equal(r.self?.href, '/c/k/t/t');
  const alone = of({ kind: 'subject', name: 's' }, '/c/k/schemas');
  assert.equal(alone.subject?.href, '/c/k/schemas?subject=s&view=diff');
  assert.equal(alone.lists.length + alone.cells.length, 0);
  assert.equal(of({ kind: 'subject', name: 's', open: true }, '/c/k/schemas').subject, undefined);
});

test('a family filters its topics and those who read them, then its flow', () => {
  const r = of({ kind: 'family', name: 'a.b' }, '/c/k/org', { topics: 3, groups: 2, behind: 1 });
  assert.deepEqual(r.lists.map((l) => [l.way.href, l.way.count, l.behind]), [['/c/k/org?tab=topics&family=a.b&nature=all', 3, undefined], ['/c/k/org?tab=groups&topic_family=a.b', 2, 1]]);
  assert.deepEqual(r.cells.map((c) => [c.key, c.href]), [['flow', '/c/k/flow?family=a.b']]);
});

test('a count of consumer groups that was not all read is a floor, said so even at 0', () => {
  const groups = (known: Known) => of({ kind: 'broker', ids: [1] }, '/c/k/org', known).lists[1];
  assert.deepEqual([groups({ topics: 1, groups: 9, groupsPartial: true }).way.count, groups({ topics: 1, groups: 9, groupsPartial: true }).partial], [9, true]);
  assert.deepEqual([groups({ topics: 1, groups: 0, groupsPartial: true }).way.count, groups({ topics: 1, groups: 0, groupsPartial: true }).partial], [0, true]);
  assert.equal(groups({ topics: 1, groups: 9 }).partial, undefined);
});

test('a team leads to what it owns, its accounts, its notes and the channels; what nobody owns has neither of the two last', () => {
  const r = of({ kind: 'team', name: 'ops' }, '/c/k/org');
  assert.deepEqual(r.lists.map((l) => l.way.href), ['/c/k/org?tab=topics&team=ops&nature=all', '/c/k/org?tab=groups&team=ops']);
  assert.deepEqual(r.cells.map((c) => c.key), ['access', 'notes', 'alerts']);
  assert.deepEqual(of({ kind: 'team', name: '-' }, '/c/k/org').cells.map((c) => c.key), ['access']);
});

test('a lost machine is told on its rack and on its brokers', () => {
  const lost = { kind: 'machine_lost', subject: 'kafka-a', object: { kind: 'machine', name: 'kafka-a' }, items: ['orders'] };
  assert.ok(aboutAny(lost, alertsOf({ kind: 'rack', name: 'r1', ids: [1], hosts: ['kafka-a', 'kafka-b'] })));
  // A broker asks for itself alone: the server marks the loss of its machine or of its rack as about it.
  assert.deepEqual(alertsOf({ kind: 'broker', ids: [1] }), [{ kind: 'broker', name: '1' }]);
  assert.ok(aboutAny({ ...lost, about: ['broker:1'] }, alertsOf({ kind: 'broker', ids: [1] })));
  assert.equal(alertsOf({ kind: 'machine', name: 'kafka-a', ids: [1], hosts: ['kafka-a'] }).length, 2);
});

test('an alert that is ending is still counted, as the screen of the alerts shows it', () => {
  const late = { kind: 'growing_lag', object: { kind: 'group' }, items: ['billing'] };
  assert.equal(heard([late, { ...late, gone: true }] as (typeof late)[], [{ kind: 'group', name: 'billing' }]), 2);
});

test('the topics of a consumer group are those of its list: assigned without a position too, of unknown delay', () => {
  const read = { topic: 'a', lag: 5, health: 'ok', behind: { age: 1000 } };
  const g = (readings: unknown, topics?: string[]) => ({ readings, summary: { topics } }) as Parameters<typeof groupLines>[0];
  assert.deepEqual(groupLines(g([read], ['a', 'b'])), [{ name: 'a', late: 1000, lag: 5, health: 'ok' }, { name: 'b' }]);
  assert.deepEqual(groupLines(g(null, ['b'])), [{ name: 'b' }]);
  assert.equal(groupLines(g(null)), undefined);
});

test('a topic of which no consumer group is read is said unread when the server says so, and only then', async () => {
  const t = { kind: 'topic', name: 't' } as const;
  const said = async (state: string) => of(t, '/c/k/schemas', await topicKnown([], async () => state)).lists[0].unread;
  assert.equal(await said('no_reader'), true);
  assert.equal(await said('unmeasured'), false);
});

test('a delay of a few seconds that only grows is not said up to date', async () => {
  const t = { kind: 'topic', name: 't' } as const;
  const line = async (r: object) => of(t, '/c/k/schemas', await topicKnown([{ group: 'g', lag: 9, ...r }], async () => '')).lists[0].lines[0];
  const growing = await line({ health: 'warn', behind: { age: 46_000 } });
  assert.deepEqual([growing.tone, growing.upToDate], ['warn', false]);
  assert.equal((await line({ health: 'ok', behind: { age: 46_000 } })).upToDate, true);
  assert.equal((await line({ health: 'warn', behind: { age: 400_000 } })).tone, 'bad');
  assert.equal((await line({ behind: { age: 90_000 } })).tone, 'warn');
});

test('the object of an event or of a gesture has a box, unless it was taken away or is of another kind', () => {
  assert.deepEqual(targetOf('broker', '3'), { kind: 'broker', ids: [3] });
  assert.equal(targetOf('connector', 'c'), undefined);
  assert.equal(targetOf('topic', undefined), undefined);
  assert.deepEqual(targetOfGesture('action.topic.config', 'k/orders', 'k'), { kind: 'topic', name: 'orders' });
  assert.deepEqual(targetOfGesture('action.failed.group.reset', 'g', 'k'), { kind: 'group', name: 'g' });
  assert.equal(targetOfGesture('action.topic.delete', 'orders', 'k'), undefined);
  assert.equal(targetOfGesture('topic_deleted', 'orders', 'k'), undefined);
  assert.equal(targetOfGesture('action.acl.create', 'orders', 'k'), undefined);
  assert.equal(targetOfGesture('action.topic.config', 'a,b', 'k'), undefined);
  // The deletion failed: the topic is still there. The creation failed: it never was.
  assert.deepEqual(targetOfGesture('action.failed.topic.delete', 'k/orders', 'k'), { kind: 'topic', name: 'orders' });
  assert.equal(targetOfGesture('action.failed.topic.create', 'k/orders', 'k'), undefined);
  // The target of a cleaning is a topic, that of a member taken out names its consumer group first.
  assert.deepEqual(targetOfGesture('action.offsets.clean', 'k/orders', 'k'), { kind: 'topic', name: 'orders' });
  assert.deepEqual(targetOfGesture('action.group.remove_member', 'k/billing/billing-1', 'k'), { kind: 'group', name: 'billing' });
  assert.equal(targetOfGesture('action.offsets.align', 'k/orders', 'k'), undefined);
});

test('a machine of more consumer groups than the lines read: the true count, and a list at the filters of the lines', () => {
  const lines = Array.from({ length: 50 }, (_, i) => ({ name: `g${i}` }));
  const list = of({ kind: 'host', name: 'm' }, '/c/k/org', { lines, total: 300, filters: { q: 'pay', team: 'a' } }).lists[0];
  assert.equal(list.way.count, 300);
  assert.equal(list.more, 297);
  assert.equal(list.way.href, '/c/k/org?tab=groups&q=pay&team=a&host=m');
});

test('the alerts of a sink are also those of its consumer group', () => {
  const sink = { kind: 'connector', connect: 'main', name: 's3', group: { name: 'connect-s3' }, topics: ['a'] } as const;
  assert.deepEqual(alertsOf(sink as unknown as Target), [{ kind: 'connector', name: 'main/s3' }, { kind: 'group', name: 'connect-s3' }]);
});

test('a delay that the server has not judged is said by its age, not « up to date »', () => {
  const line = (l: Known['lines']) => of({ kind: 'topic', name: 't' }, '/c/k/org', { lines: l }).lists[0].lines[0];
  assert.equal(line([{ name: 'g', late: 12_000, lag: 40 }]).upToDate, false);
  assert.equal(line([{ name: 'g', late: 12_000, lag: 40, health: 'ok' }]).upToDate, true);
  assert.equal(line([{ name: 'g', lag: 0 }]).upToDate, true);
});

test('messages that this account may not read have no way to them', () => {
  const cells = (known: Known) => of({ kind: 'topic', name: 't' }, '/c/k/org', known).cells.map((c) => c.key);
  assert.ok(cells({}).includes('messages'));
  assert.ok(!cells({ closed: true }).includes('messages'));
});

test('the flow of a consumer group chooses it, and a share group has neither delays nor members to lead to', () => {
  const t = { kind: 'group', name: 'g' } as const;
  assert.match(of(t, '/c/k/org').cells[0].href, /flow\?group=g&lu=group%3Ag$/);
  assert.deepEqual(of(t, '/c/k/g/g', { share: true }).cells.map((c) => c.key), ['flow', 'alerts', 'events', 'access']);
});

test('a broker of an alert of the writes leads to its Health by the choice Write, and keeps Replicas', () => {
  const w = of({ kind: 'broker', ids: [5], write: { copies: true } }, '/c/k/org');
  assert.match(w.cells.find((c) => c.key === 'health')!.href, /tab=health&by=write$/);
  assert.ok(w.cells.some((c) => c.key === 'replicas'));
  assert.doesNotMatch(of({ kind: 'broker', ids: [5] }, '/c/k/org').cells.find((c) => c.key === 'health')!.href, /by=write/);
});
