// Unit tests of the placing of the ACLs by resource: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { aclRead, listedAccounts, tickState, accountBlocks, accountName, layoutBlocks, accountZones, aclName, layoutCrowd, chosenAccount, columns, defaultRow, reachOf, unservedKey, layoutAccounts, layoutResources, resourcesMinHeight, pillsOf, rowLines, rowName, coversKey, tableAccounts } from '../src/pages/security/acl/model.ts';
import type { ACL, Account, Party, PatternAccess, Right, TopicRightsRow } from '../src/lib/api/security.ts';

const party = (principal: string, over: Partial<Party> = {}): Party => ({ principal, effect: 'allow', topics: 4, acls: [], acls_total: 1, ...over });
const row = (over: Partial<TopicRightsRow> = {}): TopicRightsRow => ({ pattern: 'prefixed', name: 'orders', topics: 4, acls: 1, writers: [], readers: [], ...over });

test('everyone comes first, on the side it is given', () => {
  const r = row({ readers: [party('User:a')], everyone: { read: { topics: 4 } } });
  assert.deepEqual(pillsOf(r, 'read').map((p) => p.principal), ['User:*', 'User:a']);
  assert.deepEqual(pillsOf(r, 'write'), []);
});

test('a refusal is told, then a part, then the machines', () => {
  const r = row({
    writers: [party('User:no', { effect: 'deny', topics: 0 }), party('User:part', { topics: 1, only_from: ['10.0.0.1'] }), party('User:from', { only_from: ['10.0.0.1'] }), party('User:but', { except_from: ['10.0.0.1'] }), party('User:var', { by_host: true }), party('User:all')],
  });
  assert.deepEqual(pillsOf(r, 'write').map((p) => [p.state, p.note?.kind]), [['deny', 'denied'], ['partial', 'partial'], ['allow', 'from'], ['allow', 'except'], ['allow', 'by_host'], ['allow', undefined]]);
});

test('without the topics read, nothing is said to be on a part', () => {
  assert.equal(pillsOf(row({ topics: undefined, writers: [party('User:a', { topics: undefined })] }), 'write')[0].state, 'allow');
});

test('names', () => {
  assert.equal(accountName('User:CN=billing,OU=it'), 'billing');
  assert.equal(accountName('User:app-1'), 'app-1');
  assert.equal(rowName(row()), 'orders*');
  assert.equal(rowName(row({ pattern: 'literal', name: '*' })), '*');
});

test('the columns stand in order inside the drawing', () => {
  for (const w of [971, 1131, 1611]) {
    const c = columns(w);
    assert.ok(c.l1 < c.m0 && c.m1 < c.r0 && c.r1 < c.z0 && c.z1 <= w, String(w));
  }
});

test('the rows follow one another in the height, each pill in its row', () => {
  const rows = [row({ writers: [party('User:a'), party('User:b'), party('User:c')] }), row({ name: 'pay', readers: [party('User:a')], refused: [{ operation: 'Delete', principal: 'User:*' }] })];
  const { rows: placed, crowd } = layoutResources(rows, 1131, 568);
  assert.equal(crowd, false);
  assert.ok(placed[0].y + placed[0].h < placed[1].y);
  assert.ok(placed[1].y + placed[1].h <= 568 - 38);
  for (const p of placed[0].writers) assert.ok(p.y > placed[0].y && p.y < placed[0].y + placed[0].h);
  assert.equal(placed[1].refused, 'Delete');
  assert.equal(placed[1].readers[0].ribbon.to[1], placed[1].readers[0].y);
});

test('a crowd is not placed', () => {
  const many = Array.from({ length: 15 }, (_, i) => row({ name: `t${i}` }));
  assert.equal(layoutResources(many, 1131, 568).crowd, true);
});

test('who is not drawn is counted, served or folded to keep the pills legible', () => {
  assert.equal(pillsOf(row({ writers: [party('User:a')], writers_more: 3 }), 'write').at(-1)!.more, 3);
  const readers = Array.from({ length: 30 }, (_, i) => party(`User:r${i}`));
  const [placed] = layoutResources([row({ readers, readers_more: 5 })], 1200, 600).rows;
  assert.equal(placed.readers.at(-1)!.more! + placed.readers.length - 1, 35);
  assert.ok(placed.readers.length * 18 <= 600);
});

test('the detail of a row puts everyone first, then the refusals, and counts what it leaves out', () => {
  const r = row({ writers: [party('User:a'), party('User:no', { effect: 'deny' })], readers: [party('User:b'), party('User:c')], everyone: { read: { topics: 4 } }, readers_more: 2 });
  const { lines, more } = rowLines(r);
  assert.deepEqual(lines.map((l) => l.principal), ['User:*', 'User:no', 'User:a', 'User:b']);
  assert.equal(more, 3);
});

test('the row shown by default is the one everyone is given', () => {
  assert.equal(defaultRow([row({ name: 'a' }), row({ name: 'b', everyone: { read: {} } })])?.name, 'b');
  assert.equal(defaultRow(undefined), undefined);
});

test('an ACL is named with its refusal, everyone and its machine', () => {
  const words = { deny: 'deny', everyone: 'of User:*', from: (h: string) => `from ${h}` };
  const acl = { resource_type: 'topic', pattern: 'literal', name: 't', principal: 'User:*', host: '10.0.0.1', operation: 'Read', permission: 'deny' } as const;
  assert.equal(aclName(acl, words), 'deny Read of User:*, from 10.0.0.1');
});

const account = (principal: string, kind: Account['kind'], over: Partial<Account> = {}): Account => ({ principal, kind, acls: 1, acls_kept: 1, denies: 0, writes: [], reads: [], other: [], refused: [], scram: [], ...over });

test('accounts stand kind by kind, the one that reaches everything chosen', () => {
  const list = [account('User:r', 'read'), account('User:w', 'write'), account('User:e', 'everywhere', { everywhere: { write: {} } }), account('User:*', 'read'), account('User:n', 'none')];
  assert.deepEqual(accountZones(list).map((z) => z.id), ['admin', 'write', 'read', 'none']);
  assert.equal(chosenAccount(list, ''), 'User:e');
  assert.equal(chosenAccount(list, 'User:r'), 'User:r');
});

test('the accounts fit in their column or are not drawn at all', () => {
  const list = Array.from({ length: 30 }, (_, i) => account(`User:${i}`, 'read'));
  const laid = layoutAccounts(list, 500, 38, 530, () => 80)!;
  assert.ok(laid.zones[0].items.every((p) => p.x + p.w <= 500 && p.y < 530));
  assert.equal(layoutAccounts(Array.from({ length: 600 }, (_, i) => account(`User:${i}`, 'read')), 500, 38, 530, () => 80), null);
});

test('a few dozen accounts are always drawn, by name or in squares', () => {
  const list = Array.from({ length: 39 }, (_, i) => account(`User:${i}`, 'read'));
  const named = layoutAccounts(list, 500, 38, 470, () => 190)!;
  assert.ok(named.zones[0].items.every((p) => !p.square && p.x + p.w <= 500 && p.y < 470));
  const tight = layoutAccounts(list, 400, 38, 220, () => 190)!;
  assert.ok(tight.zones[0].items.every((p) => p.square && p.y + p.w <= 220));
});

const acl = (principal: string, operation: string, permission: 'allow' | 'deny' = 'allow') => ({ resource_type: 'topic' as const, pattern: 'literal' as const, name: 'a', principal, host: '*', operation, permission });

test('what an account may do: its own first, what no ACL gives said once', () => {
  const blocks = accountBlocks([
    { resource_type: 'topic', pattern: 'literal', name: 'all', rights: [{ operation: 'Delete', effect: 'deny', acls: [acl('User:*', 'Delete', 'deny')] }] },
    { resource_type: 'topic', pattern: 'literal', name: 'mine', rights: [{ operation: 'Read', effect: 'allow', acls: [acl('User:a', 'Read')] }, { operation: 'Write', effect: 'none', hosts: [{ host: '10.0.0.1', effect: 'allow' }], acls: [acl('User:a', 'Write')] }] },
  ]);
  assert.deepEqual(blocks.map((b) => [b.name, b.shared]), [['mine', false], ['all', true]]);
  assert.deepEqual(blocks[0].lines.map((l) => [l.operations, l.state]), [[['Read'], 'allow'], [['Write'], 'partial'], [['Create', 'Delete', 'AlterConfigs'], 'none']]);
  assert.equal(blocks[1].lines[0].state, 'deny');
});

test('the blocks that do not fit are counted', () => {
  const one = (name: string) => ({ resource_type: 'group' as const, pattern: 'literal' as const, name, rights: [{ operation: 'Read', effect: 'allow' as const, acls: [] }] });
  const laid = layoutBlocks(accountBlocks(['a', 'b', 'c', 'd'].map(one)), 0, 150);
  assert.equal(laid.blocks.length + laid.more, 4);
  assert.ok(laid.more > 0);
});

test('a crowd: a square an account, the rest counted, the refused first', () => {
  const many = Array.from({ length: 60 }, (_, i) => party(`User:a${i}`, i === 59 ? { effect: 'deny', topics: 0 } : {}));
  const rows = Array.from({ length: 27 }, (_, i) => row({ name: `r${i}`, topics: i + 1, writers: many, writers_more: 40, everyone: { read: { topics: i + 1 } } }));
  const c = columns(1131);
  const drawn = layoutCrowd(rows, c, 598);
  assert.equal(drawn.rows.length, 27);
  assert.equal(drawn.rows[0].row.name, 'r26');
  const [write, read] = drawn.rows[0].sides;
  assert.equal(write.squares[0].pill.state, 'deny');
  assert.equal(write.squares.length + write.left, 100);
  assert.ok(write.squares.every((q) => q.x >= c.l0 && q.x <= c.l1));
  assert.ok(read.everyone && !read.squares.length);
});

test('hundreds of accounts are squares, the few of a kind keep their names', () => {
  const account = (i: number, kind: string) => ({ principal: `User:${kind}${i}`, kind }) as Account;
  const list = [account(0, 'admin'), ...Array.from({ length: 300 }, (_, i) => account(i, 'write'))];
  const laid = layoutAccounts(list, 500, 38, 560, () => 40)!;
  assert.ok(laid);
  assert.equal(laid.zones[0].items[0].square, undefined);
  assert.ok(laid.zones[1].items.every((p) => p.square && p.x + p.w <= 500 && p.y + p.w <= 560));
});

const acc = (principal: string, over: Partial<Account> = {}): Account => ({ principal, kind: 'write', acls: 2, acls_kept: 2, denies: 0, writes: [], reads: [], other: [], refused: [], scram: [], ...over });

test('under a filter the account chosen is one of those listed', () => {
  const accounts = [acc('User:etl-legacy', { kind: 'everywhere', everywhere: { write: {} }, acls_kept: 0 }), acc('User:app-orders')];
  assert.equal(chosenAccount(listedAccounts({ accounts }, false), ''), 'User:etl-legacy');
  assert.equal(chosenAccount(listedAccounts({ accounts }, true), ''), 'User:app-orders');
});

test('a part keeps its machines, and is a refusal only when an ACL denies', () => {
  const narrow = party('User:a', { topics: 1, only_from: ['10.1.2.3'] });
  const denied = party('User:b', { topics: 1, acls: [{ ...grant('User:b'), permission: 'deny' }] });
  const [b, a] = pillsOf(row({ writers: [denied, narrow] }), 'write');
  assert.equal(b.note?.kind, 'partial_denied');
  assert.equal(a.note?.kind, 'partial');
  assert.deepEqual(a.also, { kind: 'from', hosts: ['10.1.2.3'] });
  assert.deepEqual(rowLines(row({ writers: [narrow] })).lines[0].note, { kind: 'partial' });
});

const grant = (principal: string): ACL => ({ principal, resource_type: 'topic', pattern: 'literal', name: 'orders', host: '*', operation: 'Write', permission: 'allow' });
const right = (operation: string): Right => ({ operation, effect: 'allow', acls: [grant('User:a')] });
const pattern = (name: string, ops: string[], over: Partial<PatternAccess> = {}): PatternAccess => ({ resource_type: 'topic', pattern: 'literal', name, rights: ops.map(right), ...over });

test('what a covering block or the cluster gives is not told as given by no ACL', () => {
  const none = (patterns: PatternAccess[]) => accountBlocks(patterns).find((b) => b.name === 'orders')!.lines.find((l) => l.state === 'none')?.operations;
  assert.deepEqual(none([pattern('orders', ['Read'])]), ['Write', 'Create', 'Delete', 'AlterConfigs']);
  const star = { ...pattern('*', ['Write']), rights: [{ ...right('Write'), acls: [grant('User:*')] }] };
  assert.deepEqual(none([pattern('orders', ['Read']), star]), ['Create', 'Delete', 'AlterConfigs']);
  assert.deepEqual(none([pattern('orders', ['Read']), pattern('kafka-cluster', ['Create'], { resource_type: 'cluster' })]), ['Write', 'Delete', 'AlterConfigs']);
});

test('an export reads the ACLs with the search and the filter of everyone', () => {
  const read = aclRead({ q: 'orders', everyone: 1, match: 'resource', name: 'x' });
  assert.equal(read.q, 'orders');
  assert.equal(read.everyone, 1);
  assert.equal(read.match, 'resource');
});

test('the box of an account counts the ACLs that pass the filters', () => {
  // Two ticked outside the filter, two inside that are not.
  assert.deepEqual(tickState(['x', 'y'], new Set(['a', 'b']), 2, false), { n: 0, checked: false, indeterminate: false });
  assert.deepEqual(tickState(['a', 'b', 'x'], new Set(['a', 'b']), 2, false), { n: 2, checked: true, indeterminate: false });
  // Read in part: what is not read may pass.
  assert.deepEqual(tickState(['x'], new Set(['a']), 2, true), { n: 0, checked: false, indeterminate: true });
  assert.deepEqual(tickState(['x'], null, 2, false), { n: 1, checked: false, indeterminate: true });
});

test('a drawn row that the whole does not serve is asked for by name', () => {
  assert.equal(unservedKey(row({ name: 'z' }), [row({ name: 'a' })]), 'topic:z');
  assert.equal(unservedKey(row({ name: 'a' }), [row({ name: 'a' })]), '');
  assert.equal(unservedKey(undefined, []), '');
});

test('accounts counted together are not said to write when they only read', () => {
  const read = { everywhere: { read: {} } };
  const both = { everywhere: { read: {}, write: {} } };
  assert.equal(reachOf([read, read]), 'read');
  assert.equal(reachOf([both]), 'writeRead');
  assert.equal(reachOf([{ everywhere: { write: {} } }]), 'write');
  assert.equal(reachOf([both, read]), 'mixed');
});

test('thirteen rows ask for more height than the drawing has at least, so that the card scrolls before they are crushed', () => {
  const rows = Array.from({ length: 13 }, (_, i) => ({ pattern: 'literal', name: `t${i}`, writers: [], readers: [] }));
  assert.ok(resourcesMinHeight(rows as never) >= 13 * 30 + 12 * 6 + 60);
  assert.equal(resourcesMinHeight(rows.slice(0, 3) as never), 420);
});

test('the count of a right on every consumer group counts consumer groups, never topics', () => {
  assert.equal(coversKey('group'), 'security.covers.group');
  assert.equal(coversKey('topic'), 'securityAcl.topics.covered');
});

test('the lines of the table: everyone first and once, then the accounts with an ACL, or with one that passes the filters', () => {
  const account = (principal: string, acls: number, acls_kept = 0) => ({ principal, acls, acls_kept }) as unknown as Account;
  const r = { everyone: account('User:*', 2), accounts: [account('User:*', 2), account('User:a', 1, 1), account('User:b', 0)] };
  const lines = (filtered: boolean) => tableAccounts(r, filtered).map((a) => a.principal);
  assert.deepEqual(lines(false), ['User:*', 'User:a']);
  assert.deepEqual(lines(true), ['User:a']);
  assert.deepEqual(tableAccounts(null, false), []);
});
