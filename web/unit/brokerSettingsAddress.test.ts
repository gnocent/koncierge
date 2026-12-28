// The address of the tab Settings of a broker: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { readAddress } from '../src/pages/broker/settings/address.ts';

const read = (s: string) => readAddress(new URLSearchParams(s));

test('what differs without a view; the word and the domain belong to « All »', () => {
  assert.deepEqual(read('tab=config&q=x&dom=storage'), { view: 'gaps', lu: null, q: '', dom: null });
  assert.deepEqual(read('view=all&q=threads&dom=network&lu=num.io.threads'), { view: 'all', lu: 'num.io.threads', q: 'threads', dom: 'network' });
});
