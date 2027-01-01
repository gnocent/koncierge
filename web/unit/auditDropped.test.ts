// What a channel removed took with it: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { droppedSaid, type DroppedWords } from '../src/lib/auditDropped.ts';

const catalogue: Record<string, string> = {
  'audit.d.alertDropped.one': '{n} notification perdue avec le canal {channel} : {list}',
  'audit.d.alertDropped.other': '{n} notifications perdues avec le canal {channel} : {list}',
  'audit.d.alertDroppedMore': 'et {n} de plus',
};
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const names: Record<string, string> = { 'approval:topic.delete': 'Supprimer un topic', 'event:topic_deleted': 'Topic supprimé', 'digest:broker_lost': 'Broker perdu', 'reminder:group_late': 'Consumer group en retard' };
const words: DroppedWords = {
  t,
  tn: (key, n, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }),
  name: (phase, kind) => names[`${phase}:${kind}`] ?? kind,
  channel: (id) => (id === 'webhook' ? 'Webhook des alertes' : id),
  num: String,
};

test('an approval says its gesture, an event its type, a digest its alert', () => {
  const said = droppedSaid(
    { channel: 'webhook', n: 3, messages: [{ phase: 'approval', kind: 'topic.delete', subject: 'orders' }, { phase: 'event', kind: 'topic_deleted', items: ['a'] }, { phase: 'digest', kind: 'broker_lost', subject: '5' }] },
    words,
  );
  assert.equal(said, '3 notifications perdues avec le canal Webhook des alertes : Supprimer un topic orders · Topic supprimé (a) · Broker perdu 5');
});

test('three objects at most by message, and « de plus » without a comma', () => {
  const said = droppedSaid({ channel: 'webhook', n: 25, more: 5, messages: [{ phase: 'reminder', kind: 'group_late', items: ['a', 'b', 'c', 'd', 'e'] }] }, words);
  assert.equal(said, '25 notifications perdues avec le canal Webhook des alertes : Consumer group en retard (a, b, c…) et 5 de plus');
});

test('one notification is said in the singular', () => {
  assert.match(droppedSaid({ channel: 'webhook', n: 1, messages: [{ phase: 'event', kind: 'topic_deleted' }] }, words), /^1 notification perdue avec/);
});
