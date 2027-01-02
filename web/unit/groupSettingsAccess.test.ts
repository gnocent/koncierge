// Who may do what on a consumer group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { ACL, SecurityAccess } from '../src/lib/api/security.ts';
import { access } from '../src/pages/group/settings/access.ts';

const acl = (principal: string, operation: string, o: Partial<ACL> = {}): ACL => ({ resource_type: 'group', pattern: 'literal', name: 'g', principal, host: '*', operation, permission: 'allow', ...o });
const read = (principals: object[], o: object = {}, resource: object = {}) =>
  ({ state: 'ok', at: 42, total: principals.length, settings: { super_users_known: true, super_users: ['User:admin'] }, resource: { resource_type: 'group', name: 'g', acls: 1, no_acl: false, principals, ...resource }, ...o }) as unknown as SecurityAccess;
const of = (a: SecurityAccess | null) => access({ access: a, group: 'g' });

test('not read: nothing yet, a right missing, the answer for another consumer group', () => {
  assert.deepEqual(of(null), { unread: { state: 'loading' }, at: null, accounts: [], truncated: false, supers: null, noAcl: false, others: null });
  const denied = of(read([], { state: 'denied', message: 'no Describe on the cluster', resource: undefined }));
  assert.deepEqual([denied.unread, denied.others, denied.at], [{ state: 'denied', message: 'no Describe on the cluster' }, null, 42]);
  assert.equal(access({ access: read([]), group: 'other' }).unread?.state, 'loading');
});

test('what an operation gives, and what follows from another', () => {
  const r = acl('User:app', 'Read');
  const f = of(read([{ principal: 'User:app', rights: [{ operation: 'Read', effect: 'allow', acls: [r] }, { operation: 'Describe', effect: 'allow', acls: [r] }] }]));
  const [a] = f.accounts;
  assert.deepEqual([a.ops.Read.state, a.ops.Describe.state, a.ops.Describe.from, a.ops.Delete.state], ['allow', 'implied', 'Read', 'none']);
  assert.deepEqual(a.lines.map((l) => [l.scope, l.host]), [['group', null]]);
  assert.deepEqual([f.others, f.supers, f.unread], ['deny', { list: ['User:admin'] }, null]);
});

test('two ACLs for one account, a denial that wins, a host of its own', () => {
  const allow = acl('User:app', 'Read', { pattern: 'prefixed', name: 'g' });
  const deny = acl('User:app', 'Read', { permission: 'deny', name: '*', host: '10.0.0.4' });
  const f = of(read([{ principal: 'User:app', rights: [{ operation: 'Read', effect: 'deny', hosts: [{ host: '10.0.0.4', effect: 'deny' }], acls: [allow, deny] }, { operation: 'Describe', effect: 'allow', acls: [allow] }] }]));
  assert.equal(f.accounts.length, 1);
  assert.deepEqual(f.accounts[0].lines.map((l) => [l.acl.permission, l.scope, l.host]), [['deny', 'all', '10.0.0.4'], ['allow', 'prefix', null]]);
  assert.deepEqual([f.accounts[0].ops.Read.state, f.accounts[0].ops.Read.hosts.length], ['deny', 1]);
});

test('everyone: its ACLs are on its own line, and no other account is left to tell', () => {
  const all = acl('User:*', 'Describe');
  const own = acl('User:app', 'Read');
  const f = of(read([{ principal: 'User:*', rights: [{ operation: 'Describe', effect: 'allow', acls: [all] }] }, { principal: 'User:app', rights: [{ operation: 'Describe', effect: 'allow', acls: [own, all] }] }]));
  assert.deepEqual(f.accounts.map((a) => [a.everyone, a.lines.length]), [[true, 1], [false, 1]]);
  assert.equal(f.others, null);
});

test('a list cut with no line for everyone: what the others may do is not known', () => {
  assert.equal(of(read([], { truncated: true })).others, 'unknown');
});

test('super users a person declared say by whom and when; the brokers answering, nothing', () => {
  const declared = { super_users: true, allow_everyone: false, by: 'alice', at: 42 };
  const f = of(read([], { settings: { super_users_known: true, super_users: ['User:k'], declared } }));
  assert.deepEqual(f.supers, { list: ['User:k'], declared: { by: 'alice', at: 42 } });
  assert.deepEqual(of(read([], { settings: { super_users_known: true, super_users: ['User:k'], declared: { ...declared, super_users: false } } })).supers, { list: ['User:k'] });
});

test('no ACL: the fallback of the broker, and super users that cannot be read', () => {
  for (const fallback of ['allow', 'deny', 'unknown'] as const) {
    const f = of(read([], { settings: { super_users_known: false } }, { no_acl: true, fallback }));
    assert.deepEqual([f.noAcl, f.others, f.supers, f.accounts], [true, fallback, { list: null }, []]);
  }
});
