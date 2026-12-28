import assert from 'node:assert/strict';
import { test } from 'node:test';
import { activityUndo, activityZoom, alertsUndo, alertsZoom, consumerGroupUndo, consumerGroupZoom, eventsUndo, eventsZoom, flowZoom, groupsUndo, groupsZoom, heldFilters, journalUndo, journalZoom, movesZoom, notesUndo, notesZoom, placePath, pressOn, replicasUndo, replicasZoom, securityUndo, securityZoom, teamsUndo, teamsZoom, topicPartsUndo, topicPartsZoom, topicReadersUndo, topicReadersZoom, topicsUndo, topicsZoom, widened } from '../src/lib/zoomOn.ts';
import type { GroupModel } from '../src/lib/groupModel.ts';

const q = (s: string) => new URLSearchParams(s);

test('a first click chooses, a second one filters when the view can', () => {
  assert.equal(pressOn('topic:a', null, 'topic=a'), 'choose');
  assert.equal(pressOn('topic:a', 'topic:b', 'topic=a'), 'choose');
  assert.equal(pressOn('topic:a', 'topic:a', 'topic=a'), 'filter');
  assert.equal(pressOn('group:g', 'group:g', null), 'none');
});

test('where the view has nothing to narrow, the second click opens the page of the thing', () => {
  assert.equal(pressOn('topic:a', null, null, '/c/k/t/a'), 'choose');
  assert.equal(pressOn('topic:a', 'topic:a', 'topic=a', '/c/k/t/a'), 'filter');
  assert.equal(pressOn('topic:a', 'topic:a', null, '/c/k/t/a'), 'open');
});

test('the flow keeps its view and its settings', () => {
  assert.equal(flowZoom(q('view=physical&q=x&lu=broker:3'), { kind: 'broker', name: '3' }), 'view=physical&q=x&lu=broker%3A3&broker=3');
  assert.equal(flowZoom(q('family=f&lu=topic:t'), { kind: 'topic', name: 't' }), 'family=f&lu=topic%3At&topic=t&level=topics');
  assert.equal(flowZoom(q('view=physical'), { kind: 'group', name: 'g' }), 'view=physical&lu=group%3Ag&group=g');
  assert.equal(flowZoom(q('family=f'), { kind: 'family', name: 'f' }), null);
  assert.equal(flowZoom(q(''), { kind: 'broker', name: '3' }), null);
  // End to end, a family adds to the names already posed; elsewhere it takes their place.
  assert.equal(flowZoom(q('view=path&group=g'), { kind: 'family', name: 'f' }), 'view=path&group=g&lu=family%3Af&family=f');
  assert.equal(flowZoom(q('group=g'), { kind: 'family', name: 'f' }), 'lu=family%3Af&family=f');
});

test('the consumer groups filter on what their drawing draws, never on one group', () => {
  assert.equal(groupsZoom(q('tab=groups&by=host&lu=host:h'), 'host:h'), 'tab=groups&by=host&lu=host%3Ah&host=h');
  assert.equal(groupsZoom(q('tab=groups'), 'group:g'), null);
  assert.equal(groupsZoom(q('tab=groups'), 'fold:late'), null);
  assert.equal(groupsUndo(q('tab=groups&team=a&host=h')), 'tab=groups&team=a');
  assert.equal(groupsUndo(q('tab=groups')), null);
  // The rack or the machine that a link named goes with its brokers.
  assert.equal(groupsZoom(q('tab=groups&by=broker&broker=1,2&on=rack:r1&lu=broker:1'), 'broker:1'), 'tab=groups&by=broker&broker=1&lu=broker%3A1');
  assert.equal(groupsZoom(q('tab=groups&broker=1,2&on=rack:r1&lu=host:h'), 'host:h'), 'tab=groups&broker=1%2C2&on=rack%3Ar1&lu=host%3Ah&host=h');
  assert.equal(groupsUndo(q('tab=groups&broker=1,2&on=rack:r1')), 'tab=groups');
});

test('a rack, a machine and a broker open in the physical menu, unless they are in view', () => {
  assert.equal(placePath(null, { kind: 'rack', name: 'a 1' }), '/rack/a%201');
  assert.equal(placePath({ kind: 'machine', name: 'm' }, { kind: 'machine', name: 'm' }), null);
  assert.equal(placePath({ kind: 'rack', name: 'a' }, { kind: 'broker', name: '1' }), '/b/1');
  assert.equal(placePath({ kind: 'broker', name: '1' }, { kind: 'broker', name: '1' }), null);
  assert.equal(placePath(null, { kind: 'partition', name: 't/1' }), null);
});

test('the partitions of a topic narrow to a broker, its consumers to a group', () => {
  assert.equal(topicPartsZoom(q('tab=partitions&lu=broker:3'), 'broker:3'), 'tab=partitions&lu=broker%3A3&broker=3');
  assert.equal(topicPartsZoom(q('tab=partitions&broker=3'), 'broker:3'), null);
  assert.equal(topicPartsZoom(q('tab=partitions'), 'partition:1'), null);
  assert.equal(topicPartsUndo(q('tab=partitions&broker=3&lu=broker:3')), 'tab=partitions');
  assert.equal(topicReadersZoom(q('tab=consumers&q=a&only=late'), 'group:g'), 'tab=consumers&lu=group%3Ag&group=g');
  assert.equal(topicReadersZoom(q('tab=consumers&group=g'), 'group:g'), null);
  assert.equal(topicReadersUndo(q('tab=consumers&group=g&lu=group:g')), 'tab=consumers');
  assert.equal(topicReadersUndo(q('tab=consumers')), null);
});

test('the replicas of a broker show a family or a topic alone, one at a time back', () => {
  const q = new URLSearchParams('tab=replicas&as=table&q=ord');
  assert.equal(replicasZoom(q, 'family:orders'), 'tab=replicas&as=table&q=ord&lu=family%3Aorders&family=orders');
  assert.equal(replicasZoom(new URLSearchParams('lu=topic:a&topic=a'), 'topic:a'), null);
  for (const lu of ['partition:a/1', 'broker:4']) assert.equal(replicasZoom(q, lu), null);
  assert.equal(replicasUndo(new URLSearchParams('family=orders&lu=topic:a&topic=a')), 'family=orders');
  assert.equal(replicasUndo(q), null);
});

test('the ACLs are narrowed to the account or the resource chosen, and widened back', () => {
  assert.equal(securityZoom(q('open=p%3AUser%3Aa'), 'p:User:a'), 'open=p%3AUser%3Aa&account=User%3Aa');
  assert.equal(securityZoom(q('account=User%3Aa'), 'p:User:a'), null);
  assert.equal(securityZoom(q(''), 'r:topic:prefixed:orders.'), 'open=r%3Atopic%3Aprefixed%3Aorders.&type=topic&exact=prefixed%3Aorders.');
  assert.equal(securityZoom(q('tab=users'), 'p:User:a'), null);
  assert.equal(securityZoom(q(''), 'who'), null);
  assert.equal(securityUndo(q('principal=a&type=topic&name=t&open=x')), 'principal=a');
  assert.equal(securityUndo(q('type=topic&exact=literal%3At&open=x')), '');
  assert.equal(securityUndo(q('principal=a&account=User%3Ab')), 'principal=a');
  assert.equal(securityUndo(q('q=x')), null);
});

test('a tab of a consumer group keeps one topic or machine alone, never a partition', () => {
  const model = {
    crowd: false,
    rows: [{ topic: 'a', partition: 0 }],
    topics: [{ name: 'a', family: null }, { name: 'b', family: null }],
    machines: [{ host: 'h', rows: [{}] }],
    members: [],
  } as unknown as GroupModel;
  assert.equal(consumerGroupZoom(q('view=topics&lu=topic:a'), 'topic:a', model), 'view=topics&lu=topic%3Aa&q=a');
  assert.equal(consumerGroupZoom(q('lu=topic:a&q=a'), 'topic:a', model), null);
  assert.equal(consumerGroupZoom(q(''), 'partition:a/0', model), null);
  assert.equal(consumerGroupZoom(q(''), 'host:h', model), null);
  assert.equal(consumerGroupZoom(q(''), 'topic:a', null), null);
  assert.equal(consumerGroupUndo(q('view=topics&lu=topic:a&q=a')), 'view=topics');
  assert.equal(consumerGroupUndo(q('view=topics')), null);
});

test('a second click shows a receiving broker of a reassignment alone, and only one that the drawing can show so', () => {
  const q = new URLSearchParams('job=4&lu=broker:12');
  assert.equal(movesZoom(q, 'broker:12', [12, 13]), 'job=4&lu=broker%3A12&broker=12');
  assert.equal(movesZoom(q, 'broker:7', [12, 13]), null);
  assert.equal(movesZoom(q, 'machine:kc-1', [12]), null);
  assert.equal(movesZoom(new URLSearchParams('job=4&broker=12&lu=broker:12'), 'broker:12', [12]), null);
  assert.equal(widened(new URLSearchParams('job=4&broker=12&lu=broker:12'), ['broker']), 'job=4');
});

test('the topics filter on a family, never on one topic, and not from the table', () => {
  assert.equal(topicsZoom(q('tab=topics&lu=family:a'), 'family:a'), 'tab=topics&lu=family%3Aa&family=a');
  assert.equal(topicsZoom(q('tab=topics'), 'topic:a.b'), null);
  assert.equal(topicsZoom(q('tab=topics&as=table'), 'family:a'), null);
  assert.equal(topicsZoom(q('tab=topics&family=a'), 'family:a'), null);
  assert.equal(topicsUndo(q('tab=topics&family=a&lu=family:a')), 'tab=topics');
});

test('a team opens its bands on a second click, from the drawing alone', () => {
  assert.equal(teamsZoom(q('tab=teams&lu=team:-'), 'team:-'), 'tab=teams&lu=team%3A-&team=-');
  assert.equal(teamsZoom(q('tab=teams'), 'topic:t'), null);
  assert.equal(teamsZoom(q('tab=teams&as=table'), 'team:a'), null);
  assert.equal(teamsZoom(q('tab=teams&by=object'), 'team:a'), null);
  assert.equal(teamsZoom(q('tab=teams&team=a'), 'team:a'), null);
  assert.equal(teamsUndo(q('tab=teams&team=a&lu=team:a')), 'tab=teams');
  assert.equal(teamsUndo(q('tab=teams&by=object&team=a')), null);
  assert.equal(teamsUndo(q('tab=teams&give=topic:t&team=a')), null);
});

test('a link of a figure keeps the filters of the list, and nothing else of the address', () => {
  assert.deepEqual(heldFilters(q('tab=topics&broker=3&q=a&as=table&lu=topic:t&min_lag='), ['q', 'broker', 'group', 'min_lag']), { q: 'a', broker: '3' });
});

test('the notes filter on a shelf, never on a note nor on its object', () => {
  assert.equal(notesZoom(q('tab=notes&by=subject&lu=about:team:a'), 'about:team:a'), 'tab=notes&by=subject&lu=about%3Ateam%3Aa&about=team%3Aa');
  assert.equal(notesZoom(q('tab=notes&by=keyword'), 'kw:-'), 'tab=notes&by=keyword&lu=kw%3A-&kw=-');
  assert.equal(notesZoom(q('tab=notes&kw=x'), 'kw:x'), null);
  assert.equal(notesZoom(q('tab=notes'), 'topic:t'), null);
  assert.equal(notesUndo(q('tab=notes&about=general&lu=about:general')), 'tab=notes');
});

test('a rack on the flow by broker is narrowed to its brokers, once', () => {
  const rack = { kind: 'rack', name: 'r1' };
  assert.equal(flowZoom(q('view=physical&lu=rack:r1'), rack, [10, 2]), 'view=physical&lu=rack%3Ar1&broker=2%2C10');
  assert.equal(flowZoom(q('view=physical&broker=2,10'), rack, [2, 10]), null);
  assert.equal(flowZoom(q('view=physical'), rack, []), null);
  assert.equal(flowZoom(q(''), rack, [2]), null);
});

test('a topic in the flow of a consumer group keeps the group, and the other way round', () => {
  const read = (s: string | null) => [...q(s ?? '').keys()].join(' ');
  assert.equal(read(flowZoom(q('group=g&lu=topic:t'), { kind: 'topic', name: 't' })), 'group lu topic level');
  assert.equal(read(flowZoom(q('topic=t&level=topics&lu=group:g'), { kind: 'group', name: 'g' })), 'topic level lu group');
});

test('the events, the alerts and the journal narrow on the object of what is chosen, which stays chosen', () => {
  assert.equal(eventsZoom(q('sel=alert%3A1'), { kind: 'broker', name: '3' }), 'sel=alert%3A1&subject=3&of=broker');
  assert.equal(eventsZoom(q('subject=3'), { kind: 'broker', name: '3' }), null);
  assert.equal(eventsUndo(q('subject=3&of=broker&kind=topics')), 'kind=topics');
  assert.equal(eventsUndo(q('kind=topics')), null);
  assert.equal(alertsZoom(q('a=4'), 'topic:t'), 'a=4&on=topic%3At');
  assert.equal(alertsZoom(q('on=topic%3At'), 'topic:t'), null);
  assert.equal(alertsUndo(q('view=history&on=topic%3At')), 'view=history');
  assert.equal(journalZoom(q('by=actor'), 'actor', 'ann'), 'by=actor&actor=ann');
  assert.equal(journalZoom(q(''), 'actor', 'ann'), 'actor=ann&by=actor');
  assert.equal(journalZoom(q(''), 'object', 't'), 'object=t');
  assert.equal(journalUndo(q('actor=ann&object=t')), 'actor=ann');
  assert.equal(journalUndo(q('by=actor')), null);
});

test('the Activity opens a family on a second click, and gives it back with the search made within it', () => {
  assert.equal(activityZoom(q('tab=summary&q=or&lu=family%3Apay'), 'family:pay'), 'tab=summary&family=pay');
  assert.equal(activityZoom(q('tab=summary&family=pay'), 'family:pay'), null);
  assert.equal(activityZoom(q('tab=summary'), 'topic:orders'), null);
  assert.equal(activityUndo(q('tab=summary&family=pay&q=x&lu=topic:t')), 'tab=summary');
  assert.equal(activityUndo(q('tab=summary&q=x')), null);
});
