import { test } from 'node:test';
import assert from 'node:assert/strict';
import { failureOf } from '../src/pages/mails/failure.ts';
import { linesByRecipient } from '../src/pages/mails/read.ts';
import { channel, mail, outgoing } from './mailsData.ts';

const of = (o: Parameters<typeof outgoing>[0]) => {
  const data = outgoing(o);
  return failureOf(data, linesByRecipient(data)[0]);
};

test('a webhook nobody listens to stops at the second step, with its tries', () => {
  const f = of({ channels: [channel('webhook', { kind: 'webhook', state: 'failing', waiting: 2, failing: { since: 5, reason: 'refused', tries: 3, max: 30, next: 9, text: 'x' } })] });
  assert.deepEqual(f?.steps, ['ok', 'bad', 'unknown', 'unknown']);
  assert.equal(f?.tries, 3);
  assert.equal(f?.givenUp, false);
});

test('an answer that refuses was joined; given up, no try is left', () => {
  const f = of({ channels: [channel('webhook', { state: 'given_up', failing: { since: 5, reason: 'status' } })] });
  assert.deepEqual(f?.steps, ['ok', 'ok', 'bad', 'unknown']);
  assert.equal(f?.givenUp, true);
});

test('the relay counts the recipients it starves', () => {
  const f = of({ channels: [channel('mail', { state: 'failing', failing: { since: 5, reason: 'timeout' } })], relay: { reason: 'timeout', since: 5, channels: ['mail', 'team:a'] } });
  assert.equal(f?.relay, 2);
});

test('a mail refused says the address, a sound line says nothing', () => {
  const f = of({ channels: [channel('mail', { state: 'mail_failed' })], mails: [mail(1, { state: 'failed', reason: 'smtp', refused: { code: 550, address: 'a@b' } })] });
  assert.equal(f?.refused?.address, 'a@b');
  assert.deepEqual(f?.steps, ['ok', 'ok', 'bad', 'unknown']);
  assert.equal(of({ channels: [channel('mail')] }), undefined);
});

test('a cause nobody classed does not say the relay was joined', () => {
  for (const reason of ['other', 'no such word', undefined]) {
    const f = of({ channels: [channel('webhook', { kind: 'webhook', state: 'failing', failing: { since: 5, reason } })] });
    assert.deepEqual(f?.steps, ['ok', 'unknown', 'unknown', 'unknown'], String(reason));
  }
});
