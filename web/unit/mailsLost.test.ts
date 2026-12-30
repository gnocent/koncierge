// The messages given up that no alert keeps (approval, event), on the screen of the mails: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { failureOf } from '../src/pages/mails/failure.ts';
import { lanes } from '../src/pages/mails/lanes.ts';
import { countsOf, cut, itemsOf, linesByGenre, linesByRecipient, pageState, totalOf, unsent } from '../src/pages/mails/read.ts';
import { topline } from '../src/pages/mails/top.ts';
import { alert, channel, lostMessage, outgoing, words } from './mailsData.ts';

const span = '7d' as const;
const only = (n: number, o: Parameters<typeof outgoing>[0] = {}) =>
  outgoing({
    channels: [channel('mail', { sent: 5, state: 'given_up', lost: n, failing: { since: 5, reason: 'refused', max: 30, message: { cluster: 'c1', kind: 'approval', title: 'request 1' } } })],
    messages: Array.from({ length: n }, (_, k) => lostMessage(k + 1)),
    total: { sent: 5, waiting: 0, failed: n, unsure: 0 },
    ...o,
  });

test('none: no lost line, no lost count', () => {
  const data = outgoing({ channels: [channel('mail', { sent: 3 })], alerts: [alert(1)] });
  assert.deepEqual(linesByRecipient(data).map((l) => l.lost), [0]);
  assert.deepEqual(linesByGenre(data).map((l) => l.genre), ['alert']);
  assert.equal(countsOf(linesByRecipient(data)[0], () => false).late.n, 0);
});

test('one: a message given up is an item that never sent, on its recipient and on its genre, and the channel counts it', () => {
  const data = only(1);
  assert.deepEqual(itemsOf(data).map((i) => [i.genre, i.state, i.sent]), [['approval', 'lost', 0]]);
  const [line] = linesByRecipient(data);
  assert.equal(line.lost, 1);
  assert.equal(line.state, 'given_up');
  assert.equal(countsOf(line, () => false).late.n, 1);
  const genre = linesByGenre(data);
  assert.deepEqual(genre.map((l) => [l.genre, l.lost, l.sent, l.state]), [['approval', 1, 0, 'given_up']]);
  assert.ok(unsent(genre[0]));
  assert.equal(totalOf(data).failed, 1);
  assert.equal(pageState(only(1, { channels: [], total: undefined })), 'full');
});

test('an alert given up and a message given up add up on the channel', () => {
  const data = only(1, { channels: [channel('mail', { state: 'given_up', lost: 1, undelivered: { waiting: 0, given_up: 2 }, failing: { since: 5, reason: 'refused', max: 30 } })] });
  assert.equal(linesByRecipient(data)[0].lost, 3);
});

test('200 listed, beyond them the counts are floors', () => {
  const data = only(200, { messages_partial: true, channels: [channel('mail', { state: 'given_up', lost: 201, failing: { since: 5, reason: 'refused', max: 30 } })] });
  assert.equal(itemsOf(data).length, 200);
  const line = linesByRecipient(data)[0];
  assert.equal(line.lost, 201);
  assert.equal(countsOf(line, (c) => cut(data, 'to', c)).lost.text, '≥ 201');
  assert.ok(cut(data, 'genre', 'sent'));
  const geo = lanes({ lines: [line], by: 'to', width: 1300, height: 400, from: 0, to: 100, offset: () => 0 });
  assert.equal(geo.rows[0].mails.length, 200);
});

test('a long title is kept whole, to be wrapped by the card', () => {
  const title = 'Approval: delete the topic ' + 'orders.created.v0-legacy-'.repeat(8);
  const data = only(1, { messages: [lostMessage(1, { title })] });
  assert.equal(itemsOf(data)[0].subject, title);
});

test('the way of a channel that only lost a message names the message and has no try left', () => {
  const data = only(1);
  const f = failureOf(data, linesByRecipient(data)[0]);
  assert.deepEqual(f?.message, { cluster: 'c1', kind: 'approval', title: 'request 1' });
  assert.equal(f?.givenUp, true);
  assert.equal(f?.tries, undefined);
});

test('the verdict counts the messages given up as not arrived', () => {
  const top = topline(only(2), span, 0, words);
  assert.equal(top.verdict?.niveau, 'bad');
  assert.match(top.verdict?.nom ?? '', /^2 pas arrivés/);
  assert.ok(top.items.some((i) => i.id === 'given-up' && i.valeur === '2'));
});
