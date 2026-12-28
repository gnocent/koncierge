import assert from 'node:assert/strict';
import { test } from 'node:test';
import { eventCriteres, exchangeCriteres, groupCriteres, notesCriteres, onCriteres, securityCriteres, topicCriteres } from '../src/lib/criteres.ts';

const q = (s: string) => new URLSearchParams(s);
const said = (c: { key: string; name: string; params: string[] }[]) => c.map((x) => `${x.key}|${x.name}|${x.params.join('+')}`);

test('the topics and the groups read their objects from the address', () => {
  assert.deepEqual(said(topicCriteres(q('broker=1&family=a.b&team=-'))), ['onBroker.one|1|broker', 'ofFamily|a.b|family', 'noTeam||team']);
  assert.deepEqual(said(groupCriteres(q('broker=1,2&topic=orders'))), ['onBroker.other|1, 2|broker', 'reading|orders|topic']);
  assert.deepEqual(topicCriteres(q('q=abc&broker=x')), []);
  // What the server would refuse is left out of the request: the title does not say it either.
  assert.deepEqual(groupCriteres(q('coordinator=x&net=abc&broker=1;2')), []);
  assert.deepEqual(said(groupCriteres(q('coordinator=7&net=10.20.2.0/24'))), ['inNet|10.20.2.0/24|net', 'coordinatedBy|7|coordinator']);
});

test('the brokers of a rack or of a machine are told by its name, the list in the bubble', () => {
  assert.deepEqual(topicCriteres(q('broker=1,2&on=rack%3Apar1-a')), [{ params: ['broker', 'on'], kind: 'rack', key: 'onRack', name: 'par1-a', brokers: '1, 2' }]);
  assert.deepEqual(said(groupCriteres(q('broker=1,2&on=host%3Akafka-1'))), ['onMachine|kafka-1|broker+on']);
  // The name alone reduces nothing, and an unknown one says the brokers.
  assert.deepEqual(topicCriteres(q('on=rack%3Apar1-a')), []);
  assert.deepEqual(said(topicCriteres(q('broker=1,2&on=shelf%3Ax'))), ['onBroker.other|1, 2|broker']);
});

test('the exchanges say what they are reduced to; its cross takes the choice too', () => {
  assert.deepEqual(said(exchangeCriteres(q('by=exchanges&lu=family%3Aa.b&family=a.b'))), ['exchangesOfFamily|a.b|family+lu']);
  assert.deepEqual(said(exchangeCriteres(q('by=exchanges&group=g'))), ['exchangesOfGroup|g|group+lu']);
  assert.deepEqual(exchangeCriteres(q('by=exchanges&lu=family%3Aa.b')), []);
});

test('the alerts say their first object, none without one', () => {
  assert.deepEqual(said(onCriteres([{ kind: 'topic', name: 'a' }, { kind: 'group', name: 'b' }], ['on'])), ['onTopic|a|on']);
  assert.deepEqual(onCriteres(undefined, ['on']), []);
  assert.equal(onCriteres([{ kind: 'topic', name: 'a' }, { kind: 'group', name: 'b' }], ['on'])[0].more, 'groups');
  assert.equal(onCriteres([{ kind: 'host', name: 'm' }, { kind: 'broker', name: '1' }], ['on'])[0].more, 'brokers');
  assert.equal(onCriteres([{ kind: 'broker', name: '1' }], ['on'])[0].more, undefined);
  // Several of the same kind are all named, none taken for what goes with the first.
  assert.deepEqual(onCriteres([{ kind: 'broker', name: '1' }, { kind: 'broker', name: '2' }], ['on']), [{ params: ['on'], kind: 'broker', key: 'onBroker.other', name: '1, 2' }]);
});

test('the events: the object and what it is, or the name alone', () => {
  assert.deepEqual(said(eventCriteres(q('subject=3&of=broker'))), ['onBroker.one|3|subject+of']);
  assert.deepEqual(said(eventCriteres(q('subject=connect/x&of=connector'))), ['onConnector|connect/x|subject+of']);
  assert.deepEqual(said(eventCriteres(q('subject=old'))), ['|old|subject+of']);
  assert.deepEqual(eventCriteres(q('of=broker')), []);
});

test('the security: a resource to the letter, and the team in every tab', () => {
  assert.deepEqual(said(securityCriteres(q('type=topic&name=t&match=resource'), 'acls')), ['onTopic|t|name+type+match']);
  assert.deepEqual(said(securityCriteres(q('type=group&name=g&match=resource'), 'acls')), ['onGroup|g|name+type+match']);
  assert.deepEqual(said(securityCriteres(q('type=cluster&name=k&match=resource'), 'acls')), ['onResource|cluster k|name+type+match']);
  assert.deepEqual(securityCriteres(q('type=topic&name=t'), 'acls'), []);
  assert.deepEqual(said(securityCriteres(q('tab=users&team=-'), 'users')), ['noTeam||team']);
  assert.deepEqual(said(securityCriteres(q('team=sales'), 'acls')), ['ofTeam|sales|team']);
  assert.deepEqual(said(securityCriteres(q('tab=quotas&team=sales'), 'quotas')), ['ofTeam|sales|team']);
});

test('the notes: a team, an object, the cluster, the general ones, nothing', () => {
  assert.deepEqual(said(notesCriteres('team:sales')), ['onTeam|sales|about']);
  assert.deepEqual(said(notesCriteres('team:-')), ['noTeam||about']);
  assert.deepEqual(said(notesCriteres('topic:orders')), ['onTopic|orders|about']);
  assert.deepEqual(said(notesCriteres('cluster:banc')), ['onCluster|banc|about']);
  assert.deepEqual(said(notesCriteres('general')), ['generalNotes||about']);
  assert.deepEqual(notesCriteres(''), []);
  assert.deepEqual(notesCriteres('nope:x'), []);
});
