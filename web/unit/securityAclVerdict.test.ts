// Unit tests of the sentence of the ACLs: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { aclAdvice, aclFigures, aclVerdict } from '../src/pages/security/acl/verdict.ts';
import type { Account, RightsSummary, SecurityRights, TopicRightsRow } from '../src/lib/api/security.ts';

const summary = (over: Partial<RightsSummary> = {}, everyone: Partial<RightsSummary['everyone']> = {}): RightsSummary => ({
  accounts: 2, acls: 5, denies: 0, denied: { count: 0, sample: [] }, fallback: 'deny', ...over,
  everyone: { read: 0, written: 0, any: 0, grants: 0, operations: [], ...everyone },
});
const read = (over: Partial<SecurityRights> = {}): SecurityRights => ({
  state: 'ok', at: 1, topology: true, all_topics: true, rows: [], accounts: [], summary: summary(),
  beyond: { admins: { count: 0, sample: [] }, everywhere: { count: 0, sample: [] }, groups: { named: { count: 0, sample: [] }, accounts: { count: 0, sample: [] } }, uncovered: { count: 0, sample: [] } },
  ...over,
});
const account = (over: Partial<Account>): Account => ({ principal: 'User:etl', kind: 'everywhere', acls: 1, acls_kept: 1, denies: 0, writes: [], reads: [], other: [], refused: [], scram: [], ...over });
const uncovered = (n: number) => ({ ...read().beyond!, uncovered: { count: n, sample: [] } });
const starRow = (over: Partial<TopicRightsRow>): TopicRightsRow => ({ pattern: 'literal', name: '*', topics: 12, acls: 1, writers: [], readers: [], ...over });
const code = (r: SecurityRights, mute = false) => [aclVerdict(r, mute).level, aclVerdict(r, mute).code];

test('calm only when everything is read and closed', () => {
  assert.deepEqual(code(read()), ['ok', 'calm']);
  assert.deepEqual(code(read({ summary: summary({ fallback: 'unknown' }) })), ['ok', 'calm']);
  assert.equal(aclAdvice(read(), aclVerdict(read()))?.code, 'nothing');
});

test('what is not read is never green', () => {
  assert.deepEqual(code(read(), true), ['mute', 'unread']);
  assert.deepEqual(code(read({ state: 'pending' })), ['mute', 'unread']);
  assert.deepEqual(code({ state: 'denied', at: 1 }), ['mute', 'unread']);
  assert.deepEqual(code(read({ topology: false, beyond: { ...read().beyond!, uncovered: undefined } })), ['mute', 'topics_unread']);
  assert.deepEqual(code(read({ all_topics: null, summary: summary({ fallback: 'unknown' }) })), ['mute', 'hidden_topics']);
  assert.equal(aclAdvice(read(), aclVerdict(read(), true)), undefined);
  assert.deepEqual(code({ state: 'no_authorizer', at: 1 }), ['bad', 'no_authorizer']);
});

test('a sentence that rests on a default that was declared carries its date, no other does', () => {
  const declared = { super_users: false, allow_everyone: true, by: 'sofia', at: 42 };
  const open = summary({ fallback: 'allow' });
  for (const r of [read({ summary: open }), read({ summary: open, beyond: uncovered(3) }), read({ summary: summary({ acls: 0, fallback: 'deny' }) })]) {
    assert.equal(aclVerdict(r).declared, undefined);
    assert.equal(aclVerdict({ ...r, declared }).declared, 42, aclVerdict(r).code);
    assert.equal(aclVerdict({ ...r, declared: { ...declared, allow_everyone: false, super_users: true } }).declared, undefined);
  }
  // Adapted (point 10 of the corrections): the green itself rests on the default declared, so it carries the date too.
  assert.equal(aclVerdict({ ...read(), declared }).declared, 42);
});

test('no ACL is never green, whatever the default', () => {
  for (const [fallback, want] of [['allow', 'empty_allow'], ['deny', 'empty_deny'], ['unknown', 'empty_unknown']] as const) {
    assert.deepEqual(code(read({ summary: summary({ acls: 0, fallback }) })), ['warn', want]);
  }
});

test('writing everywhere is red: everyone first, a refusal told, a super user aside', () => {
  const reach = { topics: 12 };
  assert.deepEqual(aclVerdict(read({ accounts: [account({ everywhere: { write: reach } })] })), { level: 'bad', code: 'writes_all', principal: 'User:etl', n: 12, except: undefined });
  assert.equal(aclVerdict(read({ accounts: [account({ everywhere: { write: { topics: 10, except: { count: 2, sample: [] } } } })] })).code, 'writes_except');
  assert.equal(aclVerdict(read({ accounts: [account({ everywhere: { write: {} } })] })).code, 'writes_star');
  assert.equal(aclVerdict(read({ accounts: [account({ super_user: true, everywhere: { write: reach } })] })).code, 'calm');
  const r = read({ rows: [starRow({ everyone: { write: { topics: 11 } } })], accounts: [account({ everywhere: { write: reach } })] });
  assert.deepEqual([aclVerdict(r).principal, aclVerdict(r).except], ['User:*', 1]);
  assert.deepEqual(aclAdvice(r, aclVerdict(r)), { code: 'narrow', principal: 'User:*' });
});

test('the order of the warnings', () => {
  const all = { everywhere: { read: { topics: 12 } } };
  const r = read({ summary: summary({ fallback: 'allow' }, { written: 3, read: 4, grants: 2 }), beyond: uncovered(7), accounts: [account(all)] });
  assert.equal(aclVerdict(r).code, 'uncovered_open');
  r.beyond = uncovered(0);
  assert.equal(aclVerdict(r).code, 'everyone_writes');
  r.summary!.everyone.written = 0;
  assert.equal(aclVerdict(r).code, 'reads_all');
  r.accounts = [];
  assert.equal(aclVerdict(r).code, 'everyone_reads');
  r.summary!.everyone.read = 0;
  assert.equal(aclVerdict(r).code, 'open_default');
  r.summary!.fallback = 'unknown';
  r.beyond = uncovered(7);
  assert.equal(aclVerdict(r).code, 'uncovered_unsaid');
});

test('the other rights of everyone: grey, amber when they change something', () => {
  assert.deepEqual(code(read({ summary: summary({}, { grants: 1, operations: ['Read'] }) })), ['mute', 'grants']);
  assert.deepEqual(code(read({ summary: summary({}, { grants: 1, operations: ['Delete'] }) })), ['warn', 'grants']);
});

test('the row to close is one that everyone holds', () => {
  const r = read({ summary: summary({}, { read: 3 }), rows: [starRow({ pattern: 'prefixed', name: 'public.', everyone: { read: { topics: 3 } } })] });
  assert.deepEqual(aclAdvice(r, aclVerdict(r)), { code: 'close', row: { pattern: 'prefixed', name: 'public.' }, side: 'read' });
});

test('the figures: unknown is not zero', () => {
  const f = aclFigures(read(), true);
  assert.deepEqual(f.map((x) => x.id), ['accounts', 'supers', 'denies', 'fallback']);
  assert.equal(f[1].n, undefined);
  assert.equal(aclFigures(read({ beyond: uncovered(3) }), true)[1].id, 'uncovered');
  assert.deepEqual(aclFigures({ state: 'denied', at: 1 }), []);
});

test('the super users a person declared carry the date of the declaration, the others none', () => {
  const declared = { super_users: true, allow_everyone: false, by: 'alice', at: 1767139200000 };
  const supers = (r: SecurityRights) => aclFigures(r, false).find((x) => x.id === 'supers')!;
  assert.equal(supers(read({ declared })).declared, 1767139200000);
  assert.ok(!('declared' in supers(read())));
  assert.ok(!('declared' in supers(read({ declared: { ...declared, super_users: false } }))));
});

test('a right of some machines only is said with them', () => {
  const from = { only_from: ['10.0.0.1'] };
  assert.deepEqual(aclVerdict(read({ summary: summary({}, { written: 2, written_from: from }) })).from, from);
  assert.deepEqual(aclVerdict(read({ summary: summary({}, { read: 2, read_from: { by_host: true } }) })).from, { by_host: true });
  assert.deepEqual(aclVerdict(read({ rows: [starRow({ everyone: { write: { topics: 12, ...from } } })] })).from, from);
  assert.deepEqual(aclVerdict(read({ accounts: [account({ everywhere: { write: { topics: 12, except_from: ['10.0.0.2'] } } })] })).from, { except_from: ['10.0.0.2'] });
  assert.equal(aclVerdict(read({ summary: summary({}, { written: 2 }) })).from, undefined);
});

test('a green that rests on a declaration says so: the default, or the super users the verdict leaves out', () => {
  const by = (o: object) => ({ super_users: false, allow_everyone: false, by: 'sofia', at: 42, ...o });
  assert.equal(aclVerdict(read()).declared, undefined);
  assert.deepEqual(code(read({ declared: by({ allow_everyone: true }) })), ['ok', 'calm']);
  assert.equal(aclVerdict(read({ declared: by({ allow_everyone: true }) })).declared, 42);
  assert.equal(aclVerdict(read({ declared: by({ super_users: true }) })).declared, 42);
  // The sentence names what was declared: a default that the brokers give is not said to be declared.
  const onlySupers = (o: object) => aclVerdict(read({ declared: by(o) })).onlySupers;
  assert.equal(onlySupers({ super_users: true }), true);
  assert.equal(onlySupers({ allow_everyone: true }), undefined);
  assert.equal(onlySupers({ super_users: true, allow_everyone: true }), undefined);
});
