import { allServes, familyKeys, familyLines, given, lastSign } from '../src/pages/cleanup/gates.ts';
// The address, the gates and the head of the Clean-up screen: `npm run test:unit`. The words are echoed: key, then values.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { CleanupCandidate, CleanupGate, CleanupReport } from '../src/lib/api/cleanup.ts';
import type { Words } from '../src/pages/topics/top.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { aclKey, objectKey, readAddress, translate } = await import('../src/pages/cleanup/address.ts');
const { familyRibbon, items, thickness, tickHint, why } = await import('../src/pages/cleanup/gates.ts');
const { topline } = await import('../src/pages/cleanup/top.ts');
const { fr } = await import('../src/lib/i18n/cleanupScreen.ts');

const said = (key: string, vars: Record<string, string | number> = {}) => [key.replace(/^cls\./, ''), ...Object.values(vars)].join('|').replace(/\s/g, ' ');
const words: Words = { t: said, tn: (key, n, vars = {}) => said(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) };
const q = (s: string) => new URLSearchParams(s);
const ok: CleanupGate = { state: 'passed' };
const topic = (name: string, gates: CleanupCandidate['gates'] = { read: ok, written: ok, used: ok }, more: Partial<CleanupCandidate> = {}): CleanupCandidate =>
  ({ kind: 'topic', name, reason: 'idle', partitions: 1, bytes: 10, gates, ...more });
const report = (candidates: CleanupCandidate[], held: CleanupCandidate[] = [], ctx: Partial<CleanupReport['context']> = {}): CleanupReport => ({
  candidates, held, held_total: held.length, families: [], kept: [], kept_total: held.length,
  totals: { candidates: candidates.length, partitions: 0, bytes: 10, by_reason: {}, topic_partitions: 0 },
  context: { collected_at: '2026-01-10T12:00:00Z', observed_days: 40, cluster_bytes: 100, topics_total: 3, topics_partitions: 3, groups_total: 0, groups_incomplete: false, ...ctx },
});

test('the address: the delay, the view, the old values', () => {
  assert.deepEqual(readAddress(q('')), { idle: 30, view: 'draw', lu: undefined });
  assert.deepEqual(readAddress(q('idle=7&as=time&lu=topic:a')), { idle: 7, view: 'time', lu: 'topic:a' });
  assert.equal(readAddress(q('idle=8&lu=x')).idle, 30);
  assert.equal(readAddress(q('lu=x')).lu, undefined);
  assert.deepEqual(translate(q('as=timeline')), { as: 'time' });
  assert.deepEqual(translate(q('as=frieze')), { as: 'time' });
  assert.equal(translate(q('as=table')), null);
});

test('an ACL is named by its seven fields, whatever its place', () => {
  const acl = { resource_type: 'topic' as const, pattern: 'literal' as const, name: 'a|b', principal: 'User:x', host: '*', operation: 'read', permission: 'allow' as const };
  assert.equal(aclKey(acl), 'topic|literal|a%7Cb|User%3Ax|*|read|allow');
  assert.equal(objectKey({ kind: 'acl', name: 'shown', acl }), `acl:${aclKey(acl)}`);
  assert.equal(objectKey({ kind: 'group', name: 'g' }), 'group:g');
});

test('only a candidate that every gate lets through can be ticked', () => {
  const all = items(report(
    [topic('free'), topic('blind', { read: ok, written: ok, used: { state: 'unknown', code: 'connect', name: 'etl' } }), topic('bare', { read: ok, used: ok }),
      { kind: 'group', name: 'g', reason: 'no_members', partitions: 1, gates: { read: ok, used: ok } }],
    [topic('held', { read: ok, written: { state: 'held', code: 'written' }, used: ok })],
  ));
  assert.deepEqual(all.map((i) => i.ready), [true, false, false, true, false]);
  assert.equal(all[2].stop?.name, 'written');
  assert.deepEqual(all[3].gates.map((g) => g.state), ['passed', 'none', 'passed']);
});

test('why a gate holds, a code not known included', () => {
  assert.deepEqual(why({ state: 'unknown', code: 'connect', name: 'etl' }), { key: 'cls.why.unknown.connect.named', vars: { name: 'etl' } });
  assert.deepEqual(why({ state: 'held', code: 'open_transaction' }), { key: 'cls.why.held.other', vars: { code: 'open transaction' } });
  assert.deepEqual(why(undefined), { key: 'cls.why.unknown', vars: {} });
  for (const state of ['held', 'unknown'] as const) {
    for (const code of ['members', 'active', 'reader', 'new', 'written', 'compacted', 'connector', 'replay', 'critical', 'deleted', 'readers', 'group', 'offsets', 'policy', 'write_date', 'first_seen', 'observation', 'connect']) {
      for (const name of [undefined, 'n']) assert.ok(why({ state, code, name }).key in fr, `${state} ${code}`);
    }
  }
});

test('the ribbons', () => {
  assert.equal(thickness(undefined, 100, 48), 3);
  assert.equal(thickness(100, 100, 48), 35);
  assert.deepEqual(familyRibbon({ count: 10, held: [2, 3, 1], ready: 4 }), { reaching: [1, 0.8, 0.5], through: 0.4 });
});

test('the head: too short, not known, nothing, candidates', () => {
  const head = (r: CleanupReport) => topline(r, words);
  assert.equal(head(report([], [], { too_short: true })).verdict.nom, 'top.tooShort');
  assert.equal(head(report([], [], { groups_incomplete: true })).verdict.nom, 'top.incomplete');
  assert.equal(head(report([])).verdict.nom, 'top.nothing');
  const held = head(report([], [topic('b', { read: { state: 'unknown', code: 'readers' }, written: ok, used: ok })]));
  assert.equal(held.verdict.nom, 'top.noneReady');
  assert.equal(held.items.find((i) => i.id === 'unknown')?.valeur, '1');
  const some = head(report([topic('a', undefined, { bytes: undefined })]));
  assert.equal(some.verdict.nom, 'top.ready.one|1');
  assert.match(some.verdict.texte ?? '', /top\.unsized\.one\|1$/);
});

const { outbox, request, readAsked } = await import('../src/pages/cleanup/send.ts');

const picks = (...names: string[]) => names.map((name) => ({ key: `topic:${name}`, kind: 'topic' as const, name, reason: 'idle' as const }));
function api(run: (name: string) => Promise<{ approval?: { id: number } }> = async () => ({ approval: { id: 7 } })) {
  const calls: unknown[][] = [];
  return {
    calls,
    actionPlan: async (...a: unknown[]) => (calls.push(['plan', ...a]), { fingerprint: 'fp', destructive: true, execution_token: 'tok' }),
    actionRun: async (...a: unknown[]) => (calls.push(['run', ...a]), run((a[1] as { topic: string }).topic)),
  };
}

test('a deletion is only ever asked with require_approval, its plan, its name and its token', async () => {
  const fake = api();
  assert.equal(await request(fake, 'c', picks('a')[0], 'x'.repeat(300)), 7);
  const body = { kind: 'topic.delete', topic: 'a' };
  assert.deepEqual(fake.calls, [['plan', 'c', body], ['run', 'c', body, 'fp', 'a', { require_approval: true }, 'x'.repeat(200), 'tok']]);
  await assert.rejects(request(api(async () => ({})), 'c', picks('a')[0], 'x'), /no request/);
});

test('one after the other, and nothing more once the page is left', async () => {
  let box!: ReturnType<typeof outbox>;
  const fake = api(async (name) => {
    if (name === 'b') box.leave();
    return { approval: { id: 1 } };
  });
  const created: string[] = [];
  let last = { busy: false, results: [] as unknown[] };
  box = outbox(fake, String, (s) => (last = s), (k) => created.push(k));
  await box.send('c', picks('a', 'b', 'c'), () => 'r');
  assert.deepEqual(fake.calls.map((c) => `${c[0]} ${(c[2] as { topic: string }).topic}`), ['plan a', 'run a', 'plan b', 'run b']);
  assert.deepEqual(created, ['topic:a']);
  assert.deepEqual(last, { busy: false, results: [] });
});

test('each result is shown as it arrives, a refusal keeps its words, and only Close empties them', async () => {
  const fake = api(async (name) => {
    if (name === 'b') throw new Error('blocked');
    return { approval: { id: 3 } };
  });
  const shown: string[] = [];
  let box!: ReturnType<typeof outbox>;
  box = outbox(fake, (e) => (e as Error).message, (s) => {
    shown.push(`${s.busy} ${s.results.map((o) => (o.state === 'refused' ? o.message : o.state)).join(',')}`);
    if (s.busy) box.close();
  }, () => {});
  await box.send('c', picks('a', 'b'), () => 'r');
  assert.deepEqual(shown, ['true ', 'true created', 'true created,blocked', 'false created,blocked']);
  box.close();
  assert.equal(shown.at(-1), 'false ');
});

const { dropped } = await import('../src/pages/cleanup/gates.ts');

test('a ticked object that passes no more loses its tick, and why is said', () => {
  const all = items(report([topic('free')], [topic('back', { read: { state: 'held', code: 'reader' }, written: ok, used: ok }), topic('blind', { read: ok, written: ok, used: { state: 'unknown', code: 'connect' } })]));
  const got = dropped(['topic:free', 'topic:back', 'topic:blind', 'topic:served', 'topic:away', 'group:served'], all, [{ name: 'served' }]);
  assert.deepEqual(got.map((d) => `${d.key} ${d.why}`), ['topic:back useful', 'topic:blind unknown', 'topic:served useful', 'topic:away gone', 'group:served gone']);
  assert.equal(got[0].gate?.code, 'reader');
});

const { pickedAcls, tickable } = await import('../src/pages/cleanup/gates.ts');

const rule = (name: string) => ({ resource_type: 'topic' as const, pattern: 'literal' as const, name, principal: 'User:x', host: '*', operation: 'read', permission: 'allow' as const });
const orphan = (name: string): CleanupCandidate => ({ kind: 'acl', name: 'x', reason: 'topic_deleted', partitions: 0, acl: rule(name), gates: { used: ok } });

test('the ticked rule is the one sent, whatever the order of the reading', async () => {
  const [one, two] = [orphan('one'), orphan('two')];
  const key = new Set([objectKey(two)]);
  for (const order of [[one, two], [two, one]]) {
    const sent: unknown[] = [];
    const fake = {
      actionPlan: async (_c: string, body: unknown) => (sent.push(body), { fingerprint: 'f' }),
      actionRun: async (_c: string, body: unknown) => (sent.push(body), { approval: { id: 1 } }),
    };
    const picked = pickedAcls(items(report(order)), key);
    assert.equal(picked.length, 1);
    await request(fake, 'c', picked[0], 'r');
    assert.deepEqual(sent, [{ kind: 'acl.delete', acls: [rule('two')] }, { kind: 'acl.delete', acls: [rule('two')] }]);
  }
});

test('without the security of the cluster no rule is ticked, the rest is', () => {
  const all = items(report([orphan('one'), topic('free')]));
  assert.deepEqual(all.map((i) => tickable(i, false)), [false, true]);
  assert.deepEqual(all.map((i) => tickable(i, true)), [true, true]);
});

test('« nothing to delete » is never said while something is held or unread; no size is « 0 »', () => {
  const r = { candidates: [], held_total: 0, context: { groups_incomplete: false } } as never;
  assert.equal(allServes(r), true);
  assert.equal(allServes({ ...(r as object), held_total: 2 } as never), false);
  assert.equal(allServes({ ...(r as object), context: { groups_incomplete: true } } as never), false);
  assert.deepEqual([given(0, 0, 0), given(2, 0, 0), given(2, 0, 1), given(2, 5, 1)], ['none', 'count', 'unread', 'size']);
});

test('a family ticks only what can be ticked; the small families fold without losing a count', () => {
  const item = (key: string, kind: 'topic' | 'acl', ready: boolean) => ({ key, ready, object: { kind, family: 'a' }, gates: [] }) as never;
  const listed = [item('1', 'topic', true), item('2', 'topic', false), item('3', 'acl', true)];
  assert.deepEqual(familyKeys(listed, { kind: 'topic', name: 'a' }, false), ['1']);
  assert.deepEqual(familyKeys(listed, { kind: 'acl', name: 'a' }, false), []);
  const fam = (name: string, count: number) => ({ kind: 'topic' as const, name, count, ready: 1, held: [1, 0, 0], bytes: count, ready_bytes: count, partitions: 1 });
  const lines = familyLines([fam('a', 5), fam('b', 3), fam('c', 1)], 2);
  assert.deepEqual(lines.map((x) => [x.name, x.count, x.folded]), [['a', 5, 1], ['', 4, 2]]);
});

test('the last sign of life is never made up', () => {
  const c = (o: object) => ({ kind: 'topic', name: 'a', reason: 'idle', partitions: 1, ...o }) as never;
  assert.deepEqual(lastSign(c({}), 0), {});
  assert.deepEqual(lastSign(c({ gates: { written: { state: 'held', at: 5 } } }), 0), { at: 5 });
  assert.deepEqual(lastSign(c({ since_at_least_days: 1 }), 86_400_000), { at: 0, atLeast: true });
});

test('an object asked for once is not ticked again with its family', () => {
  const all = items(report([topic('a', undefined, { family: 'f' }), topic('b', undefined, { family: 'f' })]));
  assert.deepEqual(familyKeys(all, { kind: 'topic', name: 'f' }, true, new Set(['topic:a'])), ['topic:b']);
});

test('an old reading says its delay and is never green', () => {
  const failed = topline(report([]), words, { failed: true });
  assert.equal(failed.verdict.niveau, 'mute');
  const other = topline(report([topic('a')]), words, { judged: 7 });
  assert.match(other.verdict.texte, /top\.judged\.other\|7/);
  assert.equal(topline(report([]), words).verdict.niveau, 'ok');
});

const { viewLink } = await import('../src/lib/photoView.ts');

test('the photo of the Clean-up screen keeps its delay and its view, not the object opened', () => {
  assert.equal(viewLink('cleanup', '/c/x/cleanup', q('idle=7&as=table&lu=topic:a')), '/c/x/cleanup?idle=7&as=table');
});

test('what a waiting request already asks for is read by its key, a rule by its seven fields', async () => {
  const rule = { resource_type: 'topic', pattern: 'literal', name: 'gone', principal: 'User:a', host: '*', operation: 'Read', permission: 'allow' };
  const found = await readAsked(
    {
      approvals: async () => ({
        items: [
          { id: 1, kind: 'topic.delete', target: 'a' },
          { id: 2, kind: 'group.delete', target: 'g' },
          { id: 3, kind: 'acl.delete', target: 'User:a' },
          { id: 4, kind: 'topic.purge', target: 'b' },
        ] as never,
        counts: null,
      }),
      approval: async () => ({ preview: { after: { bindings: [rule] } } }),
    },
    'c',
  );
  assert.deepEqual([...found], [['topic:a', 1], ['group:g', 2], [objectKey({ kind: 'acl', name: 'User:a', acl: rule as never }), 3]]);
});

test('a report is out of date as soon as the last reading did not succeed, not only when it failed', async () => {
  const { outOfDate } = await import('../src/pages/cleanup/gates.ts');
  for (const s of ['failed', 'waiting', 'nodata', 'notfound'] as const) assert.equal(outOfDate(s), true, s);
  for (const s of ['ok', 'idle'] as const) assert.equal(outOfDate(s), false, s);
});

test('requests that wait and are not read close the asking, never taken for none', async () => {
  const { askedHold } = await import('../src/pages/cleanup/send.ts');
  assert.equal(askedHold(true, 'idle', false), 'reading');
  assert.equal(askedHold(true, 'ok', true), undefined);
  for (const s of ['failed', 'waiting', 'nodata', 'notfound'] as const) assert.equal(askedHold(true, s, true), 'failed', s);
  // Where nothing can be asked, they are not read at all.
  assert.equal(askedHold(false, 'idle', false), undefined);
});

test('the requests that wait are read again just before sending', async () => {
  const { outbox } = await import('../src/pages/cleanup/send.ts');
  const planned: string[] = [];
  const api = {
    actionPlan: async (_c: string, b: object) => (planned.push((b as { topic: string }).topic), { fingerprint: 'f' }),
    actionRun: async () => ({ approval: { id: 9 } }),
  };
  const picked = ['a', 'b'].map((name) => ({ key: `topic:${name}`, kind: 'topic' as const, name, reason: 'idle' as const }));
  let state: { busy: boolean; results: { state: string; message?: string }[] } = { busy: false, results: [] };
  const made: string[] = [];
  const box = outbox(api, String, (s) => (state = s), (key, id) => made.push(`${key}=${id}`));
  const check = { unread: 'unread', already: (id: number) => `already ${id}`, asked: async (): Promise<Map<string, number>> => { throw new Error('down'); } };
  await box.send('c', picked, () => 'why', check);
  assert.deepEqual(planned, []);
  assert.deepEqual(state.results.map((o) => o.message), ['unread', 'unread']);
  await box.send('c', picked, () => 'why', { ...check, asked: async () => new Map([['topic:a', 4]]) });
  assert.deepEqual(planned, ['b']);
  assert.deepEqual(state.results.map((o) => o.message ?? o.state), ['already 4', 'created']);
  assert.deepEqual(made, ['topic:a=4', 'topic:b=9']);
  assert.equal(state.busy, false);
});

test('a rule whose request cannot be opened holds that account alone, and is asked again', async () => {
  const { readAsked, accountKey } = await import('../src/pages/cleanup/send.ts');
  let calls = 0;
  const api = {
    approvals: async () => ({ items: [{ id: 1, kind: 'acl.delete', target: 'User:x' }, { id: 2, kind: 'topic.delete', target: 'a' }] as never, counts: null }),
    approval: async (): Promise<never> => { calls++; throw new Error('down'); },
  };
  const kept = new Map();
  assert.deepEqual([...await readAsked(api, 'c', undefined, kept)], [[accountKey('User:x'), 1], ['topic:a', 2]]);
  await readAsked(api, 'c', undefined, kept);
  assert.equal(calls, 2);
});

test('a preview is read once, 200 at most are kept, and only for requests still waiting', async () => {
  const { readAsked } = await import('../src/pages/cleanup/send.ts');
  let calls = 0;
  let items = Array.from({ length: 300 }, (_, i) => ({ id: i + 1, kind: 'acl.delete', target: 'User:x' }));
  const api = { approvals: async (_c: string, _s: string, _a?: AbortSignal, before?: number) => ({ items: (before === undefined ? items.slice(0, 200) : items.filter((r) => r.id > before)) as never, counts: null }), approval: async () => (calls++, { preview: { after: { bindings: [] } } }) };
  const kept = new Map();
  await readAsked(api, 'c', undefined, kept);
  assert.equal(kept.size, 200);
  calls = 0;
  await readAsked(api, 'c', undefined, kept);
  assert.equal(calls, 100);
  items = items.slice(0, 1);
  await readAsked(api, 'c', undefined, kept);
  assert.equal(kept.size, 1);
});

test('a request made here and gone from a later reading no longer closes its box', async () => {
  const { stillMine } = await import('../src/pages/cleanup/send.ts');
  const mine = new Map([['topic:a', 1], ['topic:b', 2], ['topic:c', 3]]);
  // c was asked while the reading was going: it is not judged by it.
  assert.deepEqual([...stillMine(mine, new Set(['topic:a', 'topic:b']), new Map([['topic:a', 1]]))], [['topic:a', 1], ['topic:c', 3]]);
});

test('the column offers to tick only where there is a box, and else says why there is none', () => {
  const at = (r: CleanupReport, security = true, asked = new Set<string>()) => tickHint(items(r), security, asked, r.context.too_short === true);
  const held: CleanupCandidate['gates'] = { read: ok, written: { state: 'held', cause: 'recent_write' }, used: ok };
  const unread: CleanupCandidate['gates'] = { read: { state: 'unknown', cause: 'no_history' }, written: ok, used: ok };
  const rule = topic('r', undefined, { kind: 'acl' });
  assert.equal(at(report([topic('a')])), 'menage.sel.empty');
  assert.equal(at(report([], [topic('a', held)], { too_short: true })), 'menage.sel.none.early');
  assert.equal(at(report([], [topic('a', held)])), 'menage.sel.none.held');
  assert.equal(at(report([], [topic('a', held), topic('b', unread)])), 'menage.sel.none.unread');
  assert.equal(at(report([topic('a')]), true, new Set(['topic:a'])), 'menage.sel.none.asked');
  assert.equal(at(report([rule]), false), 'cls.pick.acl.shut');
  assert.equal(at(report([])), 'menage.sel.none');
});

test('a request on several accounts that cannot be opened holds every rule', async () => {
  const { readAsked, heldBy } = await import('../src/pages/cleanup/send.ts');
  const api = { approvals: async () => ({ items: [{ id: 1, kind: 'acl.delete', target: 'User:a (+2)' }] as never, counts: null }), approval: async (): Promise<never> => { throw new Error('down'); } };
  const listed = [{ key: 'r1', object: { acl: { principal: 'User:a' } } }, { key: 'r2', object: { acl: { principal: 'User:b' } } }, { key: 'topic:t', object: {} }];
  const held = heldBy(await readAsked(api as never, 'c'), new Map(), listed as never);
  assert.deepEqual([held.get('r1'), held.get('r2'), held.has('topic:t')], [{ id: 1, unread: true }, { id: 1, unread: true }, false]);
  // The sending holds them too.
  const { outbox } = await import('../src/pages/cleanup/send.ts');
  let results: { state: string; message?: string }[] = [];
  const box = outbox({} as never, String, (s) => (results = s.results as never), () => {});
  await box.send('c', [{ key: 'r2', kind: 'acl', name: 'User:b', acl: { principal: 'User:b' } }] as never, () => 'why', { asked: () => readAsked(api as never, 'c'), unread: 'unread', unopened: (id) => `unopened ${id}`, already: (id) => `already ${id}` });
  assert.deepEqual([results[0].state, results[0].message], ['refused', 'unopened 1']);
});

test('a request not read is never said as « already asked »', async () => {
  const { heldBy, askedWord } = await import('../src/pages/cleanup/send.ts');
  const listed = [{ key: 'r1', object: { acl: { principal: 'User:x' } } }, { key: 'topic:a', object: {} }];
  const held = heldBy(new Map([['account:User:x', 1], ['topic:a', 2]]), new Map(), listed as never);
  assert.deepEqual([askedWord(held.get('r1')!), askedWord(held.get('topic:a')!)], ['cls.pick.unopened', 'cls.pick.asked']);
  assert.ok(fr['cls.pick.unopened'] && fr['cls.pick.todo.unopened']);
  const rule = topic('r', undefined, { kind: 'acl' });
  const key = items(report([rule]))[0].key;
  assert.equal(tickHint(items(report([rule])), true, new Map([[key, { id: 1, unread: true }]]), false), 'menage.sel.none.unopened');
});

test('the verdict says the partitions of the topics given back, and keeps the old sentence without any', () => {
  const r = report([topic('a')]);
  assert.match(topline(r, words).verdict.texte, /top\.given\|/);
  r.totals.topic_partitions = 84;
  assert.match(topline(r, words).verdict.texte, /top\.given\.parts\.other\|.*84/);
});

test('the verdict says the partitions given back when no size was', () => {
  const r = report([topic('a')]);
  r.totals.bytes = 0;
  r.totals.topic_partitions = 84;
  assert.match(topline(r, words).verdict.texte, /top\.givenParts\.other\|.*84/);
});
