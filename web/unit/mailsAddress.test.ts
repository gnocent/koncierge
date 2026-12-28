// Unit tests of the address of the mails: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { readAddress } from '../src/pages/mails/address.ts';

const read = (s: string) => readAddress(new URLSearchParams(s));

test('without a parameter, what was sent over seven days, by recipient', () => {
  assert.deepEqual(read(''), { tab: 'sent', by: 'to', table: false, span: '7d' });
  assert.deepEqual(read('tab=sent&by=genre&as=table&span=30d&ch=team%3Apay&id=12'), { tab: 'sent', by: 'genre', table: true, span: '30d', channel: 'team:pay', id: 12 });
  assert.equal(read('span=1y').span, '7d');
  assert.equal(read('id=x').id, undefined);
});

test('the draft: said, or named by the old addresses', () => {
  for (const q of ['tab=draft', 'draft=4', 'tpl=new&cluster=c1', 'tpl=incident&episode=3']) assert.equal(read(q).tab, 'draft', q);
  assert.equal(read('draft=4').draft, 4);
  assert.equal(read('tab=sent&draft=4').tab, 'sent');
});
