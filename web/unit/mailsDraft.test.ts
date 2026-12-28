// Unit tests of what stands beside the sheet of a draft: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { checksOf, fateOf, sheetShown, toOf } from '../src/pages/mails/draft.ts';
import type { MessagePreview } from '../src/lib/api/compose';

const preview = (o: Partial<MessagePreview>) => ({ token: 't', count: 4, ...o }) as MessagePreview;
const states = (...a: Parameters<typeof checksOf>) => checksOf(...a).map((c) => c.state);

test('before the sheet is made, nothing that was not read is ticked', () => {
  assert.deepEqual(states('s', null, undefined, false), ['ok', 'unknown', 'unknown', 'unknown', 'no']);
});

test('a token ticks all but the reading back; a reason named by the server crosses its line and ticks no other', () => {
  assert.deepEqual(states('s', preview({}), true, false), ['ok', 'ok', 'ok', 'ok', 'no']);
  assert.deepEqual(states('', preview({ token: '', count: 0, reason: 'no_relay' }), false, false), ['no', 'no', 'unknown', 'no', 'no']);
  assert.deepEqual(states('s', preview({ token: '', reason: 'not_operator' }), true, false), ['ok', 'ok', 'no', 'ok', 'no']);
});

test('the recipients of the draft: their addresses counted when listed, never 0 when not read', () => {
  assert.deepEqual(toOf(['mail', 'team:x:mail'], [{ channel: 'mail', addresses: ['a', 'b', 'c'] }]), [
    { channel: 'mail', team: undefined, addresses: 3 },
    { channel: 'team:x:mail', team: undefined, addresses: undefined },
  ]);
});

test('a draft made from a template shows its sheet only once its subject and photos are on it', () => {
  assert.equal(sheetShown(7, 7, 7), false);
  assert.equal(sheetShown(7, 7, 0), true);
  assert.equal(sheetShown(7, 0, 0), false);
  assert.equal(sheetShown(7, 7, 8), true);
});

test('a send interrupted or in hand is never said to have left', () => {
  assert.equal(fateOf({}), 'unsent');
  assert.equal(fateOf({ sent_ms: 5, sent_state: 'unknown' }), 'unknown');
  assert.equal(fateOf({ sent_ms: 5, sent_state: 'sending' }), 'sending');
  assert.equal(fateOf({ sent_state: 'sending' }), 'sending');
  assert.equal(fateOf({ sent_ms: 5 }), 'unknown');
  assert.equal(fateOf({ sent_ms: 5, sent_state: 'sent' }), 'sent');
});
