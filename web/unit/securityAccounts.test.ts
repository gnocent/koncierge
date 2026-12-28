// Unit tests of the accounts of the security: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { accountAdvice, accountCards, accountFigures, accountVerdict, accountZones, chosenCard, reviewed, sharedRights, steps, type AccountCard } from '../src/pages/security/accounts/model.ts';
import type { SCRAMUser, SecurityRights, SecurityUsers } from '../src/lib/api/security.ts';

const user = (name: string, over: Partial<SCRAMUser> = {}, its = 8192): SCRAMUser => ({ name, mechanisms: [{ mechanism: 'SCRAM-SHA-512', iterations: its }], super_user: false, acl_count: 2, admin: false, reads: [], writes: [], review: [], ...over });
const page = (items: SCRAMUser[], over: Partial<SecurityUsers> = {}): SecurityUsers => ({
  state: 'ok', at: 1, total: items.length, offset: 0, items, acls: { state: 'ok', at: 1 },
  summary: { accounts: items.length, weak: items.filter((u) => u.weak?.length).length, sha256: 0, sha512_only: items.length, supers: 1 },
  ...over,
});
const rights = (over: Partial<SecurityRights> = {}): SecurityRights => ({ state: 'ok', at: 1, all_topics: true, rows: [], ...over });
const unread = (name: string): SCRAMUser => ({ name, mechanisms: [{ mechanism: 'SCRAM-SHA-512', iterations: 8192 }] });

test('calm only when everything is read and nothing is to look at', () => {
  assert.deepEqual(accountVerdict(page([user('a')]), rights()), { level: 'ok', code: 'calm' });
  for (const r of [rights({ all_topics: false }), rights({ all_topics: null }), rights({ topology: false, all_topics: undefined }), undefined]) {
    assert.deepEqual(accountVerdict(page([user('a')]), r), { level: 'mute', code: 'hidden' });
  }
});

test('accounts not read, or a cluster that does not answer, never reassure', () => {
  assert.equal(accountVerdict(page([], { state: 'denied', summary: undefined }), rights()).code, 'unread');
  assert.equal(accountVerdict(page([user('a')]), rights(), true).code, 'unread');
  assert.equal(accountVerdict(page([], { state: 'pending' }), rights()).level, 'mute');
  assert.deepEqual(accountVerdict(page([]), rights()), { level: 'mute', code: 'none' });
});

test('every account doing everything comes first', () => {
  const star = rights({ rows: [{ pattern: 'literal', name: '*', acls: 2, writers: [], readers: [], everyone: { read: {}, write: {} } }] });
  assert.deepEqual(accountVerdict(page([user('a', { review: [{ reason: 'no_acl' }] })]), star), { level: 'bad', code: 'everyone_all' });
});

test('the accounts to review are counted once, with their reasons', () => {
  const v = accountVerdict(page([user('a', { review: [{ reason: 'all_rights' }, { reason: 'gone_topic', topic: 'x' }] }), user('b', { review: [{ reason: 'no_acl' }] }, 4096), user('c')]), rights());
  assert.deepEqual(v, { level: 'warn', code: 'review', n: 2, why: { no_acl: 1, all_rights: 1, gone_topic: 1 } });
});

test('a list cut short does not add reasons into accounts', () => {
  const p = page([user('a')], { total: 1200 });
  p.summary!.review = { no_acl: 3, all_rights: 2 };
  assert.deepEqual(accountVerdict(p, rights()), { level: 'warn', code: 'review', why: { no_acl: 3, all_rights: 2, gone_topic: 0 } });
});

test('the least iterations, then the rights not read', () => {
  const p = page([user('a', { weak: ['SCRAM-SHA-512'] }, 4096)]);
  assert.deepEqual(accountVerdict(p, rights()), { level: 'warn', code: 'weak', n: 1 });
  const q = page([{ ...unread('a'), weak: ['SCRAM-SHA-512'] }], { acls: { state: 'denied', at: 1 } });
  assert.deepEqual(accountVerdict(q, undefined), { level: 'mute', code: 'rights_unread' });
  assert.equal(accountFigures(q).find((f) => f.id === 'weak')?.n, 1);
});

test('rights not read are not « no right »', () => {
  const [c] = accountCards(page([unread('a')], { acls: { state: 'error', at: 1 } }));
  assert.deepEqual([c.reads.state, c.writes.state, c.tag, c.zone], ['unread', 'unread', undefined, 'unread']);
});

test('what each account reads and writes, and its tag', () => {
  const orders = [{ pattern: 'prefixed' as const, name: 'orders' }];
  const cards = accountCards(page([
    user('root', { super_user: true, acl_count: 0 }),
    user('all', { review: [{ reason: 'all_rights' }] }),
    user('nobody', { acl_count: 0, review: [{ reason: 'no_acl' }] }),
    user('hidden', { acl_count: 0, super_user: undefined, review: [{ reason: 'no_acl' }] }),
    user('old', { reads: orders, reads_more: 2, review: [{ reason: 'gone_topic', topic: 'legacy' }] }),
  ]));
  const by = Object.fromEntries(cards.map((c) => [c.name, c]));
  assert.deepEqual([by.root.reads.state, by.root.tag, by.root.zone], ['all', 'super', 'fine']);
  assert.deepEqual([by.all.writes.state, by.all.tag], ['all', 'all']);
  assert.deepEqual([by.nobody.reads.state, by.nobody.tag], ['none', 'no_acl']);
  assert.equal(by.hidden.tag, 'maybe_super');
  assert.deepEqual([by.old.reads, by.old.writes.state, by.old.tag, by.old.gone], [{ state: 'rows', rows: orders, more: 2 }, 'none', 'gone', 'legacy']);
  assert.deepEqual(cards.map((c) => c.name), ['all', 'hidden', 'nobody', 'old', 'root']);
});

test('the zones stand worst first, the empty ones left out', () => {
  const cards = accountCards(page([user('ok'), user('low', {}, 4096), user('low2', { weak: ['SCRAM-SHA-512'] }, 4096), user('odd', { review: [{ reason: 'no_acl' }] })]));
  assert.deepEqual(accountZones(cards).map((z) => [z.zone, z.accounts.map((a) => a.name)]), [['review', ['odd']], ['weak', ['low2']], ['fine', ['low', 'ok']]]);
});

test('the figures; super users hidden by the brokers are not zero', () => {
  const p = page([user('a'), user('b')]);
  p.summary = { accounts: 2, weak: 0, sha256: 1, sha512_only: 1 };
  assert.deepEqual(accountFigures(p), [{ id: 'accounts', n: 2 }, { id: 'weak', n: 0 }, { id: 'sha256', n: 1, only512: 1 }, { id: 'supers', n: undefined }]);
  assert.deepEqual(accountFigures(page([], { summary: undefined })), []);
});

test('three steps of iterations', () => {
  assert.deepEqual([4096, 8192, 10000, 16384].map(steps), [1, 2, 2, 3]);
});

test('the account shown, the advice and the review of the address', () => {
  const card = (name: string, zone: string, extra: object = {}, user: object = {}) => ({ name, zone, user, ...extra }) as unknown as AccountCard;
  const cards = [card('b', 'fine'), card('a', 'review', { tag: 'no_acl' }, { review: [{ reason: 'no_acl' }] })];
  assert.equal(chosenCard(cards, 'b')?.name, 'b');
  assert.equal(chosenCard(cards, 'gone-away')?.name, 'a');
  assert.deepEqual(accountAdvice(cards, { level: 'warn', code: 'review' }, 'none'), { code: 'no_acl', name: 'a' });
  assert.deepEqual(accountAdvice([cards[0]], { level: 'mute', code: 'hidden' }), { code: 'unknown' });
  assert.deepEqual(accountAdvice([cards[0]], { level: 'ok', code: 'calm' }), { code: 'calm' });
  assert.deepEqual(reviewed(cards, 'no_acl').map((c) => c.name), ['a']);
  assert.equal(reviewed(cards, '').length, 2);
});

test('an account without ACL is removed only when nothing is given to every account', () => {
  const summary = (fallback: string, grants: number, any = grants) => rights({ summary: { fallback, everyone: { any, grants, operations: [] } } as unknown as SecurityRights['summary'] });
  assert.equal(sharedRights(summary('deny', 0)), 'none');
  assert.equal(sharedRights(summary('allow', 0)), 'some');
  assert.equal(sharedRights(summary('deny', 2)), 'some');
  assert.equal(sharedRights(summary('unknown', 0)), 'unknown');
  // Describe alone counts for no grant, and an account may still live on it.
  assert.equal(sharedRights(summary('deny', 0, 1)), 'some');
  assert.equal(sharedRights(undefined), 'unknown');
  const cards = accountCards(page([user('bare', { acl_count: 0, review: [{ reason: 'no_acl' }] })]));
  const v = { level: 'warn', code: 'review' } as const;
  assert.deepEqual(accountAdvice(cards, v, 'some'), { code: 'bare_shared', name: 'bare' });
  assert.deepEqual(accountAdvice(cards, v, 'unknown'), { code: 'bare_unknown', name: 'bare' });
});
