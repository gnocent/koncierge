// Unit tests of the addresses of the security screens: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { securityAddress } from '../src/pages/security/address.ts';

const of = (q: string) => securityAddress(new URLSearchParams(q));

test('an address of today stands as it is', () => {
  for (const q of ['', 'tab=users', 'tab=quotas&as=table', 'by=account&as=table&open=p:User:a', 'open=r:topic:literal:orders', 'open=settings', 'plan=x']) assert.equal(of(q), null, q);
});

test('a chosen account, or its search, opens By account on the ACLs', () => {
  assert.deepEqual(of('open=p:User:a'), { by: 'account' });
  assert.deepEqual(of('open=who'), { by: 'account' });
  assert.equal(of('tab=users&open=p:User:a'), null);
});

test('the table of the ACLs is by account, the drawing is not written', () => {
  assert.deepEqual(of('as=table'), { by: 'account' });
  assert.deepEqual(of('as=draw'), { as: null });
  assert.deepEqual(of('tab=quotas&as=draw'), { as: null });
  assert.deepEqual(of('as=table&by=resource'), { by: 'account' });
});

test('the table keeps the axis by team; an account chosen on the drawing by team opens By account', () => {
  assert.equal(of('by=team&as=table'), null);
  assert.equal(of('by=team&as=table&open=p:User:a'), null);
  assert.equal(of('by=team&open=team:sales'), null);
  assert.deepEqual(of('by=team&open=p:User:a'), { by: 'account' });
  assert.deepEqual(of('by=team&open=who'), { by: 'account' });
});

test('a ribbon opens its account, and nothing when it left no account', () => {
  assert.deepEqual(of('open=l:p:User:a|o:Read'), { open: 'p:User:a', by: 'account' });
  assert.deepEqual(of('open=l:p:others|o:Read'), { open: null });
  assert.deepEqual(of('open=l:o:Read|r:topic:literal:orders'), { open: null });
});

test('what folded several into one opens nothing', () => {
  assert.deepEqual(of('open=p:others'), { open: null });
  assert.deepEqual(of('open=r:topic:named'), { open: null });
});

test('the iterations sort opens the table of the accounts, and pages are gone', () => {
  assert.deepEqual(of('tab=users&sort=iterations&offset=100'), { as: 'table', offset: null });
  assert.equal(of('tab=users&sort=iterations&as=table'), null);
});
