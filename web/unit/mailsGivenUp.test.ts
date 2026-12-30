// Unit tests of the alerts given up and of the names of a message given up: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { itemName, messageTitle } from '../src/pages/mails/failure.ts';
import { itemsOf, linesByGenre, linesByRecipient } from '../src/pages/mails/read.ts';
import { alert, channel, lostMessage, outgoing } from './mailsData.ts';

const say = (k: string, v?: Record<string, string>) => (k.startsWith('approval.kind.') ? 'Supprimer un topic' : `${k} : ${v?.what}`);

test('an approval whose result is unknown says so, a failed one keeps « failed »', () => {
  const m = { kind: 'approval', title: 'Approved by bob, and it failed' };
  const approval = { state: 'failed', kind: 'topic.delete', target: 'orders' };
  assert.equal(messageTitle({ ...m, approval: { ...approval, unknown: true } }, say), 'mlb.approval.unknown : supprimer un topic, orders');
  assert.equal(messageTitle({ ...m, approval }, say), 'mlb.approval.failed : supprimer un topic, orders');
});

test('by genre, an alert given up is lost and one that waits is waiting; the line follows', () => {
  const waiting = outgoing({ alerts: [alert(1, { sent: 0, error: 'timeout' }), alert(2, { sent: 0, error: 'timeout', given_up: true })] });
  const [line] = linesByGenre(waiting);
  assert.deepEqual([line.waiting, line.lost, line.state], [1, 1, 'failing']);
  const [only] = linesByGenre(outgoing({ alerts: [alert(2, { sent: 0, error: 'timeout', given_up: true })] }));
  assert.deepEqual([only.waiting, only.lost, only.state], [0, 1, 'given_up']);
  // The drawing does not change: the item is still late.
  assert.equal(itemsOf(waiting)[1].state, 'late');
});

test('for a channel the list does not know, the alerts given up count as lost; a channel listed keeps the server counts', () => {
  const alerts = [alert(1, { channel: 'gone', sent: 0, error: 'smtp', given_up: true }), alert(2, { channel: 'gone', sent: 0, error: 'smtp' })];
  const [gone] = linesByRecipient(outgoing({ alerts }));
  assert.deepEqual([gone.waiting, gone.lost], [1, 1]);
  const [known] = linesByRecipient(outgoing({ channels: [channel('gone', { waiting: 5, undelivered: { waiting: 5, given_up: 2 } })], alerts }));
  assert.deepEqual([known.waiting, known.lost], [5, 2]);
});

test('a message given up has one name, whoever reads it', () => {
  const [item] = itemsOf(outgoing({ messages: [lostMessage(1, { approval: { id: 1, state: 'refused', kind: 'topic.delete', target: 'orders' } })] }));
  assert.equal(itemName(item, say), 'mlb.approval.refused : supprimer un topic, orders');
  const [plain] = itemsOf(outgoing({ alerts: [alert(1)] }));
  assert.equal(itemName(plain, say), 'alert 1');
});
