// Unit tests of the lines of the mails: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { atLeast, cut, itemsOf, lineName, linesByGenre, linesByRecipient, pageState, totalOf, chosenLine, countsOf, kindOf, type Line } from '../src/pages/mails/read.ts';
import { topline } from '../src/pages/mails/top.ts';
import { alert, channel, mail, outgoing, words } from './mailsData.ts';

const data = outgoing({
  channels: [channel('mail', { sent: 9 }), channel('team:pay', { team: 'pay', state: 'failing', sent: 2, waiting: 3 }), channel('quiet')],
  alerts: [alert(1, { sent: 4 }), alert(2, { channel: 'team:pay', sent: 0, error: 'timeout' }), alert(3, { sent: 0 })],
  mails: [mail(1), mail(2, { state: 'failed', template: 'incident' }), mail(3, { state: 'unknown', channels: [] })],
});

test('only what left is sent: not a mail refused or unsure, nor an alert late or kept by the cap', () => {
  assert.deepEqual(itemsOf(data).map((i) => [i.state, i.sent]), [['sent', 4], ['late', 0], ['held', 0], ['sent', 1], ['refused', 0], ['unsure', 0]]);
});

test('by recipient: the failing first; a configured channel that sent nothing and a mail with no channel keep their line', () => {
  const lines = linesByRecipient(data);
  assert.deepEqual(lines.map((l) => l.key), ['team:pay', '', 'mail', 'quiet']);
  assert.equal(lines[0].tone, 'bad');
  assert.equal(lines[1].tone, 'warn');
  assert.equal(lines[2].refused, 1);
  assert.deepEqual([lineName(lines[0], words), lineName(lines[2], words), lineName(lines[1], words)], ['pay', 'Canal des alertes', '—']);
});

test('by genre: every item on one line, once', () => {
  const lines = linesByGenre(data);
  assert.deepEqual(lines.map((l) => l.genre), ['alert', 'incident', 'free']);
  assert.equal(lines.reduce((s, l) => s + l.items.length, 0), 6);
  assert.equal(lines[0].sent, 4);
});

test('reserved, empty, full', () => {
  assert.equal(pageState(outgoing({ reserved: true })), 'reserved');
  assert.equal(pageState(outgoing({ channels: [channel('mail')] })), 'empty');
  assert.equal(pageState(data), 'full');
});

test('the answer of the route today, without alerts, state nor total', () => {
  const data = outgoing({ total: undefined, alerts: undefined, channels: [{ id: 'mail', kind: 'mail', sent: 5, held: 0, days: [] }], mails: [mail(1), mail(2, { state: 'failed', channels: null as unknown as string[] })] });
  assert.deepEqual(totalOf(data), { sent: 5, waiting: 0, failed: 1, unsure: 0 });
  const [first] = linesByRecipient(data).filter((l) => l.key === 'mail');
  assert.equal(first.sent, 5);
  assert.equal(first.waiting, 0);
  const { verdict, items } = topline(data, '7d', 0, words);
  assert.equal(verdict?.niveau, 'bad');
  assert.equal(items.find((i) => i.id === 'alerts')?.valeur, '4');
});

test('mails cut at the last 200: the refused and unsure of a recipient are floors, 0 included', () => {
  const short = outgoing({ mails_partial: true });
  assert.deepEqual(['sent', 'waiting', 'refused', 'unsure', 'held'].map((c) => cut(short, 'to', c as 'sent')), [false, false, true, true, false]);
  assert.equal(cut(short, 'genre', 'sent'), true);
  assert.equal(cut(outgoing({}), 'to', 'refused'), false);
  assert.equal(atLeast(0, true), '≥ 0');
});

test('the global channels say their kind in their name: the row keeps the whole name', () => {
  const channel = (id: string, team?: string) => ({ key: id, channel: { id, kind: 'mail', team } }) as unknown as Line;
  assert.equal(kindOf(channel('mail')), undefined);
  assert.equal(kindOf(channel('webhook')), undefined);
  assert.equal(kindOf(channel('team:x:mail', 'x')), 'mail');
  assert.equal(kindOf({ key: 'alert', genre: 'alert' } as unknown as Line), undefined);
});

test('the failing recipient is picked at the start, never over what the reader picked', () => {
  const lines = [{ key: 'a' }, { key: 'b' }] as Line[];
  const at = (o: Partial<Parameters<typeof chosenLine>[1]>) => chosenLine(lines, { by: 'to', ...o }, false, lines[0])?.key;
  assert.equal(at({}), 'a');
  assert.equal(at({ channel: 'b' }), 'b');
  assert.equal(at({ id: 3 }), undefined);
  assert.equal(at({ by: 'genre' }), undefined);
  assert.equal(chosenLine(lines, { by: 'to' }, true, lines[0]), undefined);
  assert.equal(chosenLine(lines, { by: 'to' }, false, undefined), undefined);
});

test('the counts of a row of a cut list are floors, on the drawing as in the table', () => {
  const line = { waiting: 0, refused: 2, unsure: 1, held: 3, sent: 200, lost: 0 } as Line;
  const all = countsOf(line, () => true);
  assert.deepEqual([all.late.text, all.unsure.text, all.held.text, all.sent.text], ['≥ 2', '≥ 1', '≥ 3', '≥ 200']);
  assert.deepEqual([countsOf(line, () => false).sent.text, countsOf(line, (c) => c === 'refused').late.text], ['200', '≥ 2']);
});

test('a mail without a channel served, the lists cut: every count of its line is a floor', () => {
  const data = outgoing({ channels: [channel('mail', { sent: 9 })], mails: [mail(3, { channels: [] })], mails_partial: true });
  const lines = linesByRecipient(data);
  const of = (key: string) => countsOf(lines.find((l) => l.key === key)!, () => false);
  assert.match(of('').sent.text, /^≥ /);
  assert.match(of('').held.text, /^≥ /);
  assert.match(of('').waiting.text, /^≥ /);
  assert.doesNotMatch(of('mail').sent.text, /≥/);
});
