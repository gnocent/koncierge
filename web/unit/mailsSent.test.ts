// Unit tests of the words of a mail that left: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { channelName, clustersOf, failureText, outcomeOf } from '../src/pages/mails/sent.ts';
import type { MessageSent } from '../src/lib/api';

const sent = (o: Partial<MessageSent>): MessageSent => ({ id: 1, author: 'a', state: 'sent', at: 1000, subject: 's', text: '', pieces: [], channels: [], recipients: [], clusters: ['banc'], about: [], audit: 0, ...o });
const words = (key: string, v: Record<string, string> = {}) => `${key}|${Object.values(v).join(',')}`;

test('a failure is told in the words of the screen of the send: the class of the cause, the recipients that changed, the refused address; never the raw word', () => {
  assert.deepEqual(failureText({ reason: 'tls' }, words), 'compose.result.failed|al.reason.tls|');
  assert.deepEqual(failureText({ reason: 'zzz' }, words), 'compose.result.failed|al.reason.other|');
  assert.deepEqual(failureText({}, words), 'compose.result.failed|al.reason.other|');
  assert.deepEqual(failureText({ reason: 'changed' }, words), 'compose.result.changed|');
  assert.deepEqual(failureText({ refused: { code: 550, address: 'x@y' } }, words), 'compose.result.failed.title| compose.result.refused|x@y');
});

test('a channel is named by its team in the recipients, else by the channel itself; the alerts and the free mail have their own words', () => {
  const rec = [{ channel: 'team:ops:mail', team: 'Operations' }];
  assert.deepEqual(channelName('mail', rec, words), 'compose.to.alerts|');
  assert.deepEqual(channelName('team:ops:mail', rec, words), 'compose.to.team|Operations');
  assert.deepEqual(channelName('team:zz:mail', rec, words), 'compose.to.team|zz');
  assert.deepEqual(channelName('', rec, words), '—');
});

test('what a send came to: the failure in its words, the unknown fate with its advice, else the name of the state', () => {
  assert.deepEqual(outcomeOf(sent({ state: 'failed', reason: 'tls' }), words), 'compose.result.failed|al.reason.tls|');
  assert.deepEqual(outcomeOf(sent({ state: 'unknown' }), words), 'compose.result.unknown.title| compose.result.unknown|');
  assert.deepEqual(outcomeOf(sent({ state: 'sent' }), words), 'compose.state.sent|');
});

test('the shortcuts of a send go to the clusters its photos named, once each, and to no other address', () => {
  assert.deepEqual(clustersOf({ clusters: ['demo', 'a b', 'demo', ''] }), [{ link: '/c/demo', label: 'demo' }, { link: '/c/a%20b', label: 'a b' }]);
  assert.deepEqual(clustersOf({ clusters: [] }), []);
});
