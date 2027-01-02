// Unit tests of the accounts of the security: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { accountAdvice, accountCards, accountFigures, accountVerdict, accountZones, certLabels, chosenCard, chosenOrigin, firstAttribute, fromQuotas, givenInstead, listenerNames, originAxes, reviewed, sharedRights, steps, type AccountCard } from '../src/pages/security/accounts/model.ts';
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

test('the super users a person declared carry the date of the declaration, the others none', () => {
  const declared = { super_users: true, allow_everyone: false, by: 'alice', at: 1767139200000 };
  const supers = (p: SecurityUsers) => accountFigures(p).find((f) => f.id === 'supers')!;
  assert.equal(supers(page([user('a')], { declared })).declared, 1767139200000);
  assert.ok(!('declared' in supers(page([user('a')]))));
  assert.ok(!('declared' in supers(page([user('a')], { declared: { ...declared, super_users: false } }))));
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

const cert = (name: string, over: Partial<SCRAMUser> = {}): SCRAMUser => ({ name, mechanisms: [], acl_count: 2, admin: false, reads: [], writes: [], review: [], ...over });
const origins = (password: number, certificate: number, unknown: number) => ({ password, certificate, unknown });

test('a switch of blocks only when two are not empty, on the first that is', () => {
  assert.deepEqual(originAxes(undefined), []);
  assert.deepEqual(originAxes(origins(5, 0, 0)), []);
  assert.deepEqual(originAxes(origins(0, 3, 1)), ['certificate', 'unknown']);
  assert.deepEqual(originAxes(origins(2, 3, 1)), ['password', 'certificate', 'unknown']);
  assert.equal(chosenOrigin(origins(0, 3, 1), ''), 'certificate');
  assert.equal(chosenOrigin(origins(2, 3, 1), ''), 'password');
  assert.equal(chosenOrigin(origins(2, 3, 1), 'unknown'), 'unknown');
  assert.equal(chosenOrigin(origins(2, 0, 0), 'certificate'), 'password');
  assert.equal(chosenOrigin(origins(2, 3, 0), 'nonsense'), 'password');
  assert.equal(chosenOrigin(origins(0, 0, 0), ''), 'password');
  assert.equal(chosenOrigin(undefined, 'certificate'), 'certificate');
});

test('a name no listener gives is to review, first; an account of a certificate has no iterations', () => {
  const p = page([cert('ok'), cert('facturation', { never: true, never_why: 'spaces', acl_count: 4 }), cert('dark', { why: 'sasl_any', review: undefined }), cert('blind', { review: undefined })]);
  const cards = accountCards(p);
  assert.deepEqual(cards.map((c) => [c.name, c.zone, c.tag, c.iterations]), [['facturation', 'review', 'never', 0], ['blind', 'unread', undefined, 0], ['dark', 'unknown', undefined, 0], ['ok', 'fine', undefined, 0]]);
  assert.deepEqual(accountZones(cards).map((z) => z.zone), ['review', 'unknown', 'unread', 'fine']);
  assert.deepEqual(reviewed(cards, 'never').map((c) => c.name), ['facturation']);
});

test('the verdict of the certificates says the names that Kafka does not give, with the ACLs that serve nothing', () => {
  const p = page([cert('facturation', { never: true, never_why: 'spaces', acl_count: 4 }), cert('a')]);
  p.summary = { accounts: 2, weak: 0, sha256: 0, sha512_only: 0, never: 1, never_acls: 4 };
  assert.deepEqual(accountVerdict(p, rights(), false, 'certificate'), { level: 'warn', code: 'never', n: 1, acls: 4 });
  p.summary.never = 0;
  assert.deepEqual(accountVerdict(p, rights(), false, 'certificate'), { level: 'ok', code: 'calm' });
  // None counted where the names could not be judged: nothing green, and no 0.
  p.summary.never_known = false;
  assert.deepEqual(accountVerdict(p, rights(), false, 'certificate'), { level: 'mute', code: 'unjudged' });
  assert.equal(accountFigures(p, 'certificate').find((f) => f.id === 'never')?.n, undefined);
  p.summary.never = 2;
  assert.equal(accountVerdict(p, rights(), false, 'certificate').code, 'never');
  assert.equal(accountFigures(p, 'certificate').find((f) => f.id === 'never')?.n, 2);
  assert.deepEqual(accountVerdict(page([], { summary: { accounts: 0, weak: 0, sha256: 0, sha512_only: 0, never: 0, never_acls: 0 } }), rights(), false, 'certificate'), { level: 'mute', code: 'none_certificate' });
  // What is to look at in the block comes before its origin that is not known.
  const wide = page([cert('a', { why: 'sasl_any', review: [{ reason: 'all_rights' }] })]);
  assert.equal(accountVerdict(wide, rights(), false, 'unknown').code, 'review');
  assert.equal(accountVerdict(page([cert('a', { why: 'sasl_any' })], { acls: { state: 'denied', at: 1 } }), rights(), false, 'unknown').code, 'rights_unread');
  // An unknown origin is never calm, and ACLs not read are not « nothing to review ».
  assert.deepEqual(accountVerdict(page([cert('a', { why: 'sasl_any' })], { total: 3 }), rights(), false, 'unknown'), { level: 'mute', code: 'unknown_origin', n: 3 });
  assert.equal(accountVerdict(page([cert('a')], { acls: { state: 'denied', at: 1 } }), rights(), false, 'certificate').code, 'rights_unread');
});

test('the figures of the certificates', () => {
  const p = page([cert('a')], { origins: origins(0, 18, 2), listeners: [{ name: 'PROD', auth: 'certificate', inter: false, state: 'ok', differs: false }, { name: 'PARTENAIRES', auth: 'certificate', inter: false, state: 'ok', differs: false }, { name: 'CLIENT', auth: 'sasl', inter: false, state: 'ok', differs: false }] });
  p.summary = { accounts: 18, weak: 0, sha256: 0, sha512_only: 0, supers: 2, never: 1, never_acls: 4 };
  assert.deepEqual(accountFigures(p, 'certificate'), [{ id: 'never', n: 1, acls: 4 }, { id: 'certs', n: 18 }, { id: 'listeners', n: 2 }, { id: 'passwords', n: 0 }, { id: 'supers', n: 2 }]);
  assert.deepEqual(accountFigures(p, 'unknown').map((f) => f.id), ['never', 'unknown', 'passwords', 'supers']);
  p.listeners = [];
  assert.deepEqual(accountFigures(p, 'certificate')[2], { id: 'listeners', n: undefined });
});

test('the advice on a name that Kafka does not give, and on an origin that is not known', () => {
  const p = page([cert('facturation', { never: true, never_why: 'spaces', acl_count: 4 })]);
  const cards = accountCards(p);
  const v = { level: 'warn', code: 'never', n: 1, acls: 4 } as const;
  assert.deepEqual(accountAdvice(cards, v, 'none'), { code: 'never', name: 'facturation', why: 'spaces', acls: 4 });
  assert.deepEqual(accountAdvice(accountCards(page([cert('dark', { why: 'sasl_any' })])), { level: 'mute', code: 'unknown_origin', n: 1 }, 'none'), { code: 'unknown_origin' });
  // The names of the blocks not shown are told when nothing else is, and only then.
  assert.deepEqual(accountAdvice(accountCards(page([cert('a')])), { level: 'ok', code: 'calm' }, 'none', 2), { code: 'never_elsewhere', n: 2 });
  assert.deepEqual(accountAdvice(accountCards(page([cert('a', { review: [{ reason: 'all_rights' }] })])), { level: 'warn', code: 'review' }, 'none', 2), { code: 'narrow', name: 'a' });
});

const certCard = (name: string, cn: string | undefined, ou?: string): AccountCard => accountCards(page([user(name, { mechanisms: [], ...(cn && { cn }), ...(ou && { ou }) })]))[0];

test('a certificate is named by its CN and its OU; the whole name when two would read alike', () => {
  const [a, b, c, d] = [certCard('CN=x,OU=a,O=E', 'x', 'a'), certCard('CN=x,OU=b,O=E', 'x', 'b'), certCard('CN=y,O=E', 'y'), certCard('short', undefined)];
  const label = certLabels([a, b, c, d]);
  assert.deepEqual(label(a), { main: 'x', ou: 'a' });
  assert.deepEqual(label(b), { main: 'x', ou: 'b' });
  assert.deepEqual(label(c), { main: 'y' });
  assert.deepEqual(label(d), { main: 'short' });
  const twin = certCard('CN=x,OU=a,O=Other', 'x', 'a');
  assert.deepEqual(certLabels([a, twin])(a), { main: 'CN=x,OU=a,O=E' });
  assert.deepEqual(certLabels([a, c])(a), { main: 'x', ou: 'a' });
});

test('the name each listener gives, in the order of the listeners, those that did not answer left out', () => {
  const l = (name: string, inter = false) => ({ name, auth: 'certificate' as const, inter, state: 'ok' as const, differs: false });
  const u = user('O=E,CN=x', { names: [{ listener: 'B', gives: 'no', rule: 1, name: 'x' }, { listener: 'A', gives: 'yes', rule: 0 }] });
  assert.deepEqual(listenerNames(u, [l('A'), l('B', true), l('C')]), [
    { listener: 'A', inter: false, gives: 'yes', rule: 0 },
    { listener: 'B', inter: true, gives: 'no', rule: 1, name: 'x' },
  ]);
  assert.deepEqual(listenerNames(user('x'), [l('A')]), []);
});

test('the first attribute of a name written as a certificate\'s', () => {
  assert.equal(firstAttribute('O=Example,OU=Pay,CN=x'), 'O');
  assert.equal(firstAttribute('CN=x,O=E'), 'CN');
  assert.equal(firstAttribute('facturation'), '');
});

test('a short name and a CN of the same words are never written alike', () => {
  const [short, full] = [certCard('partenaire-paiement', undefined), certCard('CN=partenaire-paiement,O=Exemple', 'partenaire-paiement')];
  const label = certLabels([short, full]);
  assert.deepEqual(label(short), { main: 'partenaire-paiement' });
  assert.deepEqual(label(full), { main: 'CN=partenaire-paiement,O=Exemple' });
});

test('« by password » is not « none » when the SCRAM accounts are not read', () => {
  const p = page([cert('a')], { origins: { password: 0, certificate: 1, unknown: 0 } });
  assert.equal(accountFigures(p, 'certificate').find((f) => f.id === 'passwords')?.n, 0);
  assert.equal(accountFigures(p, 'certificate', false).find((f) => f.id === 'passwords')?.n, undefined);
});

test('the rights of a name never given are copied to the name that Kafka gives', () => {
  const names = (...of: [string, number, string?][]) => of.map(([listener, rule, name]) => ({ listener, gives: 'no' as const, rule, ...(name !== undefined && { name }) }));
  const spaced = 'CN=billing, OU=Payment, O=Example';
  const whole = 'CN=billing,OU=Payment,O=Example';
  // Whole on one listener and short on another: the ACLs were written with a whole name.
  assert.equal(givenInstead(user(spaced, { never: true, names: names(['PARTNERS', 1, 'billing'], ['PROD', 0, whole]) })), whole);
  assert.equal(givenInstead(user(spaced, { never: true, names: names(['PARTNERS', 1, 'billing'], ['OTHER', 2, 'billing'], ['CLOSED', 0]) })), 'billing');
  // Two short names, a certificate that every listener refuses, a name that is given: nothing is chosen for the person.
  assert.equal(givenInstead(user(spaced, { never: true, names: names(['PARTNERS', 1, 'billing'], ['OTHER', 2, 'BILLING']) })), undefined);
  assert.equal(givenInstead(user(spaced, { never: true, names: names(['CLOSED', 0]) })), undefined);
  assert.equal(givenInstead(user(whole, { names: [{ listener: 'PROD', gives: 'yes', rule: 0 }, { listener: 'PARTNERS', gives: 'no', rule: 1, name: 'billing' }] })), undefined);
});

test('the names come from the quotas alone when the ACLs are not read, not when they come late', () => {
  const quotas = [unread('client')];
  assert.equal(fromQuotas(page(quotas, { acls: { state: 'denied', at: 1 } })), true);
  assert.equal(fromQuotas(page(quotas, { acls: { state: 'pending', at: 1 } })), true);
  // Late, but the last reading is kept: the accounts of the ACLs are there.
  assert.equal(fromQuotas(page([user('a')], { acls: { state: 'pending', at: 1 } })), false);
  assert.equal(fromQuotas(page([user('a')])), false);
  assert.equal(fromQuotas(page(quotas, { acls: { state: 'no_authorizer', at: 1 } })), false);
  assert.equal(fromQuotas(page([], { acls: { state: 'denied', at: 1 } })), false);
});
