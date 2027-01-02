// Unit tests of what the drawing of a copy of rights reads: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { ACL, ACLCopyView, Account, Quota } from '../src/lib/api';
import { BOX, ends, isCompact, layoutCopy, lineKind, midCut, moreRights, moreSaid, notCopied, pickable, resourceOf, toggleWithout } from '../src/lib/aclCopy.ts';

const acl = (operation: string, name: string, permission: 'allow' | 'deny' = 'allow', host = '*'): ACL => ({ resource_type: 'topic', pattern: 'prefixed', name, principal: 'User:contractor', host, operation, permission });

const view: ACLCopyView = {
  from: 'User:contractor',
  to: 'User:prestataire-2',
  held: 1,
  entries: [
    { acl: acl('Read', 'audit.user-actions.'), state: 'create' },
    { acl: acl('Write', 'audit.user-actions.', 'allow', '10.1.2.3'), state: 'create' },
    { acl: acl('Read', 'audit.user-actions.v1', 'deny'), state: 'removed' },
    { acl: acl('Describe', 'audit.user-actions.'), state: 'held' },
  ],
  counts: { create: 2, held: 1, removed: 1 },
};

test('the other account reads « 1 ACL, then 3 » and the source keeps its four', () => {
  assert.deepEqual(ends(view), { source: 4, before: 1, after: 3 });
  // The list of the ACLs may be cut: the counts are about them all.
  assert.deepEqual(ends({ held: 0, counts: { create: 640, held: 1200, removed: 0 } }), { source: 1840, before: 0, after: 640 });
});

test('a click takes an ACL out of the copy and a second one puts it back', () => {
  const denial = view.entries[2].acl;
  const out = toggleWithout([], denial);
  assert.equal(out.length, 1);
  assert.deepEqual(toggleWithout(out, { ...denial }), []);
  assert.equal(toggleWithout(out, view.entries[0].acl).length, 2);
});

test('what the other account has already cannot be taken out', () => {
  assert.deepEqual(view.entries.map(pickable), [true, true, true, false]);
});

test('a list past fourteen ACLs gives up its ribbons', () => {
  assert.equal(isCompact(14), false);
  assert.equal(isCompact(15), true);
});

test('a long name is cut in its middle, a short one stays whole', () => {
  assert.equal(midCut('audit.v1', 20), 'audit.v1');
  const cut = midCut('audit.user-actions.very-long-name-of-a-topic.v1', 20);
  assert.equal([...cut].length, 20);
  assert.ok(cut.startsWith('audit.user'), cut);
  assert.ok(cut.endsWith('pic.v1'), cut);
  assert.ok(cut.includes('…'));
});

const type = (code: string) => (code === 'group' ? 'consumer group' : code);

test('a resource reads as its name, its type for another than a topic, a star for a prefix', () => {
  assert.equal(resourceOf({ resource_type: 'topic', pattern: 'prefixed', name: 'audit.' }, type), 'audit.*');
  assert.equal(resourceOf({ resource_type: 'group', pattern: 'literal', name: 'g1' }, type), 'consumer group g1');
  assert.equal(resourceOf({ resource_type: 'transactional_id', pattern: 'prefixed', name: 'tx-' }, type), 'transactional_id tx-*');
  assert.equal(resourceOf({ resource_type: 'cluster', pattern: 'literal', name: 'kafka-cluster' }, type), 'cluster');
});

test('the colour of a line: violet reads, blue writes, a denial apart, and what is there already whatever it is', () => {
  assert.deepEqual(view.entries.map(lineKind), ['read', 'write', 'deny', 'held']);
  assert.equal(lineKind({ acl: acl('IdempotentWrite', 'x'), state: 'create' }), 'write');
  assert.equal(lineKind({ acl: acl('Describe', 'x'), state: 'create' }), 'other');
  assert.equal(lineKind({ acl: acl('Read', 'x', 'deny'), state: 'held' }), 'held');
});

test('a ribbon leaves the source for each ACL, and reaches the other account only for what the copy writes', () => {
  const laid = layoutCopy(view.entries);
  assert.deepEqual(laid.from.map((r) => r.i), [0, 1, 2, 3]);
  assert.deepEqual(laid.to.map((r) => r.i), [0, 1]);
  // Four boxes are the tallest: the ribbons of an account are stacked around its middle, in the order of the boxes.
  assert.equal(laid.height, 4 * 42 - 8);
  assert.deepEqual(laid.from.map((r) => r.account - laid.height / 2), [-21, -7, 7, 21]);
  assert.deepEqual(laid.to.map((r) => r.account - laid.height / 2), [-7, 7]);
  assert.deepEqual(laid.from.map((r) => r.box), [17, 59, 101, 143]);
});

test('the ribbons stay in the card of the account, for one ACL as for fourteen', () => {
  const one = layoutCopy(view.entries.slice(0, 1));
  assert.ok(one.height === one.card && one.card >= 92);
  // The list is then the shorter of the two: its box is at the middle.
  assert.equal(one.from[0].box, one.height / 2);
  const many = layoutCopy(Array.from({ length: 14 }, (_, i) => ({ acl: acl('Read', `t${i}`), state: 'create' as const })));
  for (const l of [one, many]) for (const r of [...l.from, ...l.to]) assert.ok(r.account - 5 >= (l.height - l.card) / 2 && r.account + 5 <= (l.height + l.card) / 2 && r.box >= BOX / 2);
});

test('the rights that the denials left out give back: the same right is said once, with its resources and its machine', () => {
  const row = { principal: 'User:p', resource_type: 'topic', pattern: 'literal', name: 'audit.v1', count: 1, gains: [{ operation: 'Read' }], losses: [] } as const;
  const rows = [
    row,
    { ...row, name: 'pay.', pattern: 'prefixed', count: 12 },
    { ...row, gains: [{ operation: 'Read', host: '10.1.2.3' }, { operation: 'Write' }] },
    { ...row, principal: 'User:other' },
    { ...row, name: 'x', gains: [] },
  ] as unknown as Parameters<typeof moreRights>[0];
  const one = { name: 'audit.v1', count: 1 };
  assert.deepEqual(moreRights(rows, type), [
    { principal: 'User:p', operation: 'Read', host: '', resources: [one, { name: 'pay.*', count: 12 }] },
    { principal: 'User:p', operation: 'Read', host: '10.1.2.3', resources: [one] },
    { principal: 'User:p', operation: 'Write', host: '', resources: [one] },
    { principal: 'User:other', operation: 'Read', host: '', resources: [one] },
  ]);
  assert.deepEqual(moreRights(undefined, type), []);
});

test('the sentence tells one account in full, and counts the resources and the accounts that it does not name', () => {
  type Row = NonNullable<ACLCopyView['more']>[number];
  const row = (name: string, operations: string[], principal = 'User:p', host?: string) =>
    ({ principal, resource_type: 'topic', pattern: 'literal', name, count: 1, gains: operations.map((operation) => ({ operation, ...(host && { host }) })), losses: [] }) as unknown as Row;
  const said = (more: Row[], more_total = more.length, to = 'User:p') => moreSaid({ to, more, more_total }, type);
  // One right on five topics of a hundred: three are named, whatever the page holds of the others.
  const many = said(['a', 'b', 'c', 'd', 'e'].map((n) => row(n, ['Read'])), 100)!;
  assert.deepEqual([many.resources, many.accounts, many.cut, many.others], [97, 0, false, []]);
  // Two rights on the same two topics: nothing is left out.
  assert.equal(said([row('a', ['Read', 'Write']), row('b', ['Read', 'Write'])])!.resources, 0);
  // Every right of a denial of all: none is silent, and the topic is said.
  const all = said([row('a', ['Read', 'Write', 'Create', 'Delete', 'Alter'])])!;
  assert.deepEqual([all.said.length, all.others.map((o) => o.operation), all.resources], [3, ['Delete', 'Alter'], 0]);
  // Given to everyone, the server names each account that gains: the first is told, and never the rights of another under its name.
  const ops = ['Read', 'Write', 'Create', 'Delete'];
  const everyone = said([row('a', ops, 'User:x'), row('a', ['Read', 'Alter'], 'User:y'), row('a', ['Read'], 'User:z')], 3, 'User:*')!;
  assert.deepEqual([everyone.principal, everyone.others.map((o) => o.operation), everyone.resources, everyone.accounts, everyone.cut], ['User:x', ['Delete'], 0, 2, false]);
  assert.equal(said([row('a', ops, 'User:x'), row('a', ['Read'], 'User:y')], 80, 'User:*')!.cut, true);
  // Every account gains itself, on two topics of a family: one that gains on five of them is counted, and nothing says whose the rows left out are.
  const family = (principal: string, count: number) => ({ ...row('app.', ['Read'], principal), pattern: 'prefixed', count }) as Row;
  const both = said([family('User:*', 2), family('User:x', 5)], 2, 'User:*')!;
  assert.deepEqual([both.principal, both.resources, both.accounts, both.cut], ['User:*', 0, 1, false]);
  const cut = said([family('User:*', 2)], 90, 'User:*')!;
  assert.deepEqual([cut.resources, cut.accounts, cut.cut], [0, 0, true]);
  // The same right from two machines is two rights.
  const hosts = said([row('a', ['Read', 'Write', 'Create']), row('a', ['Delete'], 'User:p', '10.1.2.3'), row('a', ['Delete'], 'User:p', '10.1.2.4')])!;
  assert.deepEqual(hosts.others, [{ operation: 'Delete', host: '10.1.2.3' }, { operation: 'Delete', host: '10.1.2.4' }]);
  assert.equal(said([]), null);
});

const account = (principal: string, scram: string[] | null): Account =>
  ({ principal, kind: 'user', acls: 4, acls_kept: 4, denies: 1, writes: [], reads: [], other: [], refused: [], scram }) as Account;
const quota = (entity: Quota['entity'], values: Record<string, number>): Quota => ({ entity, values });

test('what does not travel says the quotas of the source and its password', () => {
  const quotas = [
    quota([{ type: 'user', name: 'contractor' }], { producer_byte_rate: 1048576, consumer_byte_rate: 1048576 }),
    quota([{ type: 'user', name: 'someone-else' }], { producer_byte_rate: 5 }),
    quota([{ type: 'user', name: '' }], { producer_byte_rate: 9 }),
    // Limited for one client-id: it is not the quota of the account.
    quota([{ type: 'user', name: 'contractor' }, { type: 'client-id', name: 'etl' }], { producer_byte_rate: 5242880 }),
  ];
  assert.deepEqual(notCopied('User:contractor', quotas, [account('User:contractor', ['SCRAM-SHA-256'])]), {
    read: true,
    quotas: [
      { key: 'consumer_byte_rate', value: 1048576 },
      { key: 'producer_byte_rate', value: 1048576 },
    ],
    clients: 1,
    password: true,
  });
  assert.deepEqual(notCopied('User:contractor', quotas.slice(3), [account('User:contractor', [])]), { read: true, quotas: [], clients: 1, password: false });
});

test('an account by certificate has no password, and no quota reads as none', () => {
  assert.deepEqual(notCopied('User:CN=app', [], [account('User:CN=app', [])]), { read: true, quotas: [], clients: 0, password: false });
});

test('quotas or accounts not read, or a source past the accounts held, are said as not read', () => {
  const list = [account('User:contractor', [])];
  assert.deepEqual(notCopied('User:contractor', null, list), { read: false });
  assert.deepEqual(notCopied('User:contractor', [], null), { read: false });
  assert.deepEqual(notCopied('User:contractor', [], [account('User:contractor', null)]), { read: false });
  assert.deepEqual(notCopied('User:gone', [], list, 12), { read: false });
  assert.deepEqual(notCopied('User:gone', [], list), { read: true, quotas: [], clients: 0, password: false });
});
