import { lot, spread } from '../src/pages/approvals/lanes.ts';
// The address, the head and the pills of the Approvals screen: `npm run test:unit`. The words are echoed: key, then values.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import { kindPicto } from '../src/pages/approvals/picto.ts';
import { allRead } from '../src/pages/approvals/lanes.ts';
import type { ApprovalRequest } from '../src/lib/api/actions.ts';
import type { Words } from '../src/pages/topics/top.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { readAddress, serverState, stateParam, translate } = await import('../src/pages/approvals/address.ts');
const { pills, topline } = await import('../src/pages/approvals/top.ts');

const said = (key: string, vars: Record<string, string | number> = {}) => [key.replace(/^aps\./, ''), ...Object.values(vars)].join('|').replace(/\s/g, ' ');
const words: Words = { t: said, tn: (key, n, vars = {}) => said(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) };
const q = (s: string) => new URLSearchParams(s);
const now = Date.UTC(2026, 0, 10, 12);
const ask = (id: number, more: Partial<ApprovalRequest> = {}): ApprovalRequest => ({
  id, cluster: 'c', kind: 'topic.delete', target: 't', destructive: false, author: 'ana', state: 'pending', created: now - 1000, expires: now + id * 3_600_000, can_decide: true, ...more,
});
const head = (requests: ApprovalRequest[], more: object = {}) => topline({ requests, counts: {}, checks: {}, now, words, ...more });

test('the address: its pills, its axes, its old forms', () => {
  assert.deepEqual(readAddress(q('')), { approval: undefined, state: 'todo', by: 'due', view: 'draw', kind: undefined, who: undefined, destructive: false, q: '' });
  assert.deepEqual(readAddress(q('approval=4&state=notmine&by=who&as=table&kind=acl&who=b&nature=destructive&q=x')),
    { approval: 4, state: 'notmine', by: 'who', view: 'table', kind: 'acl', who: 'b', destructive: true, q: 'x' });
  assert.equal(readAddress(q('state=all')).state, 'all');
  assert.equal(readAddress(q('state=nope')).state, 'todo');
  assert.deepEqual(translate(q('as=kinds&state=pending')), { as: null, by: 'kind', state: null });
  assert.equal(translate(q('state=failed')), null);
  assert.equal(stateParam('todo'), null);
  assert.equal(serverState('mine'), 'pending');
  assert.equal(serverState('failed'), 'failed');
});

test('no pill at zero, except the one chosen', () => {
  const requests = [ask(1), ask(2, { can_decide: false, cannot: 'own' })];
  assert.deepEqual(pills(requests, { withdrawn: 2, executed: 0 }, 'refused'), [{ id: 'todo', n: 1 }, { id: 'mine', n: 1 }, { id: 'refused', n: 0 }, { id: 'withdrawn', n: 2 }]);
});

test('the head: what waits, and what was not read again', () => {
  const two = head([ask(5), ask(2)]);
  assert.equal(two.verdict.nom, 'top.todo.other|2');
  assert.match(two.verdict.texte ?? '', /^top\.first\|2 h/);
  assert.equal(two.items.find((i) => i.id === 'unread')?.valeur, '2');
  const read = head([ask(1, { destructive: true }), ask(2)], { checks: { 1: 'blocked', 2: 'ok' }, stats: { days: 7, decided: 3, median_ms: 60_000, failed: 1 }, counts: { failed: 4 } });
  assert.deepEqual(read.items.map((i) => i.id), ['destructive', 'blocked', 'decided', 'failed']);
  assert.equal(head([]).verdict.nom, 'top.nothing');
  assert.equal(head([ask(1, { can_decide: false, cannot: 'target_role' })]).verdict.texte, 'top.nothing.others');
});

const { copyOf, fromPlan, fromSummary, gates, targetOf, worst } = await import('../src/pages/approvals/shape.ts');
const size = (b: number) => `${b} B`;
const change = (kind: string, plan: object) => fromPlan(kind, plan, words, size);
const facts = (kind: string, list: ApprovalRequest['summary']) => fromSummary(kind, list, words, size);

test('the shapes: what a preview does not carry is not drawn', () => {
  const gone = change('topic.delete', { before: { partitions: 3, readers: ['g'] } })!;
  assert.equal(gone.before.sub, '');
  assert.deepEqual(gone.after.cells.map((c) => c[0]), ['cut', 'cut', 'cut']);
  assert.deepEqual(gone.readers, ['g']);
  assert.equal(change('topic.delete', {}), null);
  assert.equal(change('scram.upsert', { after: { exists: true } }), null);
  const cut = change('topic.purge', { after: { messages: 10, removed: 4 } })!;
  assert.deepEqual(cut.after.cells, [['cut', 4], ['disk', 6]]);
  const shorter = change('topic.config', { before: [{ key: 'retention.ms', before: '7200000', after: '3600000' }] })!;
  assert.equal(shorter.after.bad, true);
  assert.deepEqual(shorter.after.cells.map((c) => c[0]), ['cut', 'disk']);
  assert.equal(change('topic.config', { before: [{ key: 'cleanup.policy', before: 'delete', after: null }] })!.after.cells.length, 0);
  assert.equal(change('topic.partitions', { before: { partitions: 2 }, after: { partitions: 3 } })!.after.cells.at(-1)![0], 'new');
});

test('the offsets: the way of a partition is only said when every change is shown', () => {
  const rows = [{ group: 'g', topic: 't', partition: 0, old: 10, new: 4 }, { group: 'g', topic: 't', partition: 1, old: 2, new: 5 }];
  const all = change('offsets.reset', { changes: rows })!;
  assert.deepEqual(all.after.cells.map((c) => c[0]), ['late', 'cut']);
  assert.match(all.after.big, /again\.other\|6.*skipped\.other\|3/);
  const cut = change('offsets.reset', { changes: rows, changes_total: 9 })!;
  assert.equal(cut.after.cells.length, 0);
  assert.equal(cut.after.big, 'shape.moved');
});

test('the shapes from the facts of the list', () => {
  assert.equal(facts('topic.purge', [{ code: 'messages', before: 9, after: 3 }])!.after.cells[0][1], 6);
  assert.equal(facts('topic.partitions', [{ code: 'partitions', before: 1, after: 2 }])!.after.cells.length, 2);
  assert.equal(facts('topic.delete', undefined), null);
  assert.equal(facts('topic.config', [{ code: 'config:retention.ms', before: '1000', after: '2000' }])!.after.cells.length, 2);
});

test('the gates: not read again is never taken for unchanged', () => {
  assert.deepEqual(gates(ask(1), null, undefined).map((g) => g.code), ['other', 'unread', 'unchecked']);
  assert.deepEqual(gates(ask(1), null, 'ok').map((g) => g.code), ['other', 'same', 'free']);
  assert.equal(worst(gates(ask(1), null, 'moved'))!.code, 'moved');
  assert.equal(worst(gates(ask(1, { can_decide: false, cannot: 'own' }), null, 'ok'))!.code, 'own');
  const detail = { ...ask(1), can_approve: true, preview_now: { fingerprint: 'b', blockers: [] }, preview: {} as never };
  assert.equal(gates(ask(1), detail, 'ok')[1].code, 'maybe');
  assert.equal(gates(ask(1), { ...detail, preview: { fingerprint: 'a' } as never }, 'ok')[1].code, 'moved');
  assert.deepEqual(gates(ask(1, { state: 'executed' }), null, 'ok'), []);
});

test('lot: an item with no answer is not done', () => {
  const result = JSON.stringify({ items: [{ outcome: 'done' }, { outcome: 'refused' }, { outcome: 'unknown' }, { outcome: 'skipped' }] });
  assert.deepEqual(lot({ kind: 'connector.bulk', state: 'executed', result }), { done: 1, refused: 1, failed: 2 });
  assert.equal(lot({ kind: 'connector.bulk', state: 'executed', result: 'x' }), null);
});

test('spread: no chip over another, none out of the lane, null when they cannot hold', () => {
  assert.deepEqual(spread([{ x: 0, w: 40 }, { x: 10, w: 40 }, { x: 190, w: 40 }], 200), [0, 46, 160]);
  assert.equal(spread([{ x: 0, w: 150 }, { x: 0, w: 150 }], 200), null);
});

test('the head opens the first deadline the caller may decide, and the oldest of the caller', async () => {
  const r = (id: number, more: object) => ({ id, state: 'pending', can_decide: false, author: 'zoe', created: id, expires: 100 - id, ...more }) as never;
  const all = [r(1, { can_decide: true }), r(2, { can_decide: true }), r(3, { author: 'me' }), r(4, { author: 'me' }), r(5, { can_decide: true, state: 'refused' })];
  const { nextToDecide, oldestOfMine } = await import('../src/pages/approvals/top.ts');
  assert.equal(nextToDecide(all)?.id, 2);
  assert.equal(oldestOfMine(all, 'me')?.id, 3);
  assert.equal(oldestOfMine(all, undefined), undefined);
  assert.equal(nextToDecide(null), undefined);
});

const { MOST, merge, ofCluster, outdated, readPending } = await import('../src/pages/approvals/reading.ts');
const { gate } = await import('../src/pages/approvals/decide.ts');
const read = (preview_now: object, more: object = {}) => ({ ...ask(1), can_approve: true, preview: { fingerprint: 'a' }, preview_now, ...more }) as never;

test('a newer moved or blocked wins over the detail read before it', () => {
  const old = read({ fingerprint: 'a', blockers: [] }, { plan_moved: false });
  assert.equal(worst(gates(ask(1), old, 'moved'))!.code, 'moved');
  assert.equal(worst(gates(ask(1), old, 'blocked'))!.code, 'blocked');
  const open = (check?: 'moved' | 'blocked') => gate({ wanted: 1, cluster: 'c', detail: old, now, mute: false, reading: false, unreadable: false, check });
  assert.equal(open().approve, null);
  assert.equal(open('blocked').approve, 'blocked');
  assert.equal(open('moved').diff, 'changed');
  assert.equal(outdated(old, ask(1), 'ok', true), false);
  assert.equal(outdated(old, ask(1), 'moved', true), true);
  assert.equal(outdated(old, ask(1), 'blocked', true), true);
  assert.equal(outdated(old, ask(1, { state: 'refused' }), undefined, true), true);
  assert.equal(outdated(old, undefined, undefined, true), true);
  assert.equal(outdated(old, undefined, undefined, false), false);
  assert.equal(outdated(read({ fingerprint: 'b' }), ask(1), 'moved', true), false);
});

test('what was read of one cluster is not shown under another', () => {
  assert.equal(ofCluster({ cluster: 'a' }, 'b'), null);
  assert.deepEqual(ofCluster({ cluster: 'a' }, 'a'), { cluster: 'a' });
});

test('the waiting requests are read page by page, and past the most they are a floor', async () => {
  const server = (total: number) => async (before?: number) => ({ items: Array.from({ length: Math.min(200, (before ?? total + 1) - 1) }, (_, i) => ask((before ?? total + 1) - 1 - i)), counts: { pending: total } });
  const some = await readPending(server(250));
  assert.deepEqual([some.items.length, some.partial, some.items.at(-1)!.id], [250, false, 1]);
  assert.equal((await readPending(server(MOST))).partial, false);
  const many = await readPending(server(MOST + 50));
  assert.deepEqual([many.items.length, many.partial], [MOST, true]);
  assert.deepEqual(merge([ask(2)], [ask(2), ask(1)]).map((r) => r.id), [2, 1]);
  const top = head([ask(1), ask(2)], { partial: true });
  assert.equal(top.verdict.nom, 'top.atleast.other|2');
  assert.equal(top.verdict.texte, 'top.partial.why');
  assert.equal(top.items.find((i) => i.id === 'unread')?.valeur, '≥ 2');
  assert.equal(head([], { partial: true }).verdict.niveau, 'warn');
  assert.equal(pills([ask(1)], {}, 'todo', true)[0].least, true);
});

test('the decisions of a person are only counted when every request was read', () => {
  assert.equal(allRead({ pending: 2, executed: 3 }, 5), true);
  assert.equal(allRead({ pending: 2, executed: 300 }, 202), false);
});

test('a kind of request has its own picture, not the stamp', () => {
  assert.equal(kindPicto('topic.delete'), 'broom');
  assert.equal(kindPicto('offsets.reset'), 'people');
  assert.equal(kindPicto('acl'), 'lock');
  assert.equal(kindPicto('unheard.of'), 'stamp');
});

test('the gates: without a second reading, a detail older than a minute says nothing sound', async () => {
  const { gates } = await import('../src/pages/approvals/shape.ts');
  const plan = { fingerprint: 'a' };
  const d = { ...ask(1), preview: plan, preview_now: plan, plan_moved: false, read_at: now } as never;
  const codes = (later: number, check?: 'ok', detail = d) => gates(ask(1), detail, check, now + later).map((g) => g.code);
  assert.deepEqual(codes(60_000), ['other', 'same', 'free']);
  assert.deepEqual(codes(61_000), ['other', 'unread', 'unchecked']);
  assert.deepEqual(codes(61_000, 'ok'), ['other', 'same', 'free']);
  // What was found against the request stays said.
  const blocked = { ...(d as object), plan_moved: true, preview_now: { ...plan, blockers: [{ code: 'x' }] } } as never;
  assert.deepEqual(codes(61_000, undefined, blocked), ['other', 'moved', 'blocked']);
});

test('the families a cluster submits are said in a sentence, never by the names of the configuration', async () => {
  const { fr } = await import('../src/lib/i18n/approvals.ts');
  const { familiesSaid } = await import('../src/pages/approvals/top.ts');
  const t = (key: string, vars: Record<string, string> = {}) => (fr as Record<string, string>)[key]?.replace(/\{(\w+)\}/g, (_, k) => vars[k]!);
  const tk = (key: string, _: object, own: string) => t(key) ?? own;
  const said = (families: string[]) => familiesSaid(families, t as never, tk as never, 'fr');
  assert.equal(said(['destructive', 'security']), 'Sur ce cluster, un second opérateur approuve les gestes destructeurs et de sécurité.');
  assert.equal(said(['topics', 'messages', 'offsets']), 'Sur ce cluster, un second opérateur approuve les gestes de topics, de messages et d’offsets.');
  assert.equal(said(['all']), 'Sur ce cluster, un second opérateur approuve tous les gestes.');
});

test('the pill of the failed requests says that those to check are in it', async () => {
  const { fr, en } = await import('../src/lib/i18n/approvalsScreen.ts');
  assert.match(fr['aps.pill.failed'], /à vérifier/);
  assert.match(en['aps.pill.failed'], /to check/);
});

test('a copy of rights: the other account holds some, the bar fills up to all of them, and the title names both accounts', () => {
  const c = change('acl.create', { after: { bindings: [{}, {}, {}], copy: { from: 'User:contractor', to: 'User:prestataire-2', held: 1 } } });
  assert.equal(c?.before.big, 'shape.acls.one|1');
  assert.equal(c?.before.sub, 'prestataire-2');
  assert.deepEqual(c?.before.cells, [['read', 1], ['none', 3]]);
  assert.equal(c?.after.big, 'shape.acls.other|4');
  assert.deepEqual(c?.after.cells, [['read', 4]]);
  const facts = [{ code: 'rights', n: 3 }, { code: 'copy', before: 'User:contractor', after: 'User:prestataire-2', n: 1 }];
  assert.deepEqual(copyOf(facts), { from: 'contractor', to: 'prestataire-2' });
  assert.equal(targetOf({ target: 'User:prestataire-2', summary: facts }), 'prestataire-2');
  assert.equal(fromSummary('acl.create', facts, words, size)?.after.big, 'shape.acls.other|4');
  assert.equal(targetOf({ target: 'User:bob', summary: [{ code: 'rights', n: 1 }] }), 'User:bob');
});
