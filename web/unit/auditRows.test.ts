import assert from 'node:assert/strict';
import { test } from 'node:test';
import { rowsOfEntries, type Words, asksReaders, foldLines, isPending, retentionLine, underGesture, type Row } from '../src/pages/audit/rows.ts';
import { explainedBy } from '../src/lib/auditExplained.ts';

const words = { t: (k: string) => k, tn: (k: string) => k, tk: (k: string, _?: unknown, f?: string) => f ?? k, when: String, cluster: (id: string) => `c:${id}`, said: (a: string) => a } as unknown as Words;
const known = (id: string) => id === 'par';
const min = 60_000;
const e = (id: number, at: number, action: string, more: object = {}) => ({ id, ts: at * min, actor: 'ann', action, ...more });

test('repeated refusals of one account on one target make one line, 10 minutes apart at the most', () => {
  const rows = rowsOfEntries([e(4, 40, 'login.failure'), e(3, 35, 'login.failure'), e(2, 26, 'login.failure'), e(1, 1, 'login.failure')], known, words);
  assert.deepEqual(rows.map((r) => [r.id, r.times, r.nature]), [[4, 3, 'denied'], [1, 1, 'denied']]);
});

test('a gesture outside the usual hours says so, and what it was done on', () => {
  const [off, login, failed] = rowsOfEntries(
    [e(3, 3, 'action.topic.create', { target: 'par/orders', off: true }), e(2, 2, 'login', { details: { ip: '10.0.0.1' } }), e(1, 1, 'action.failed.topic.create', { target: 'gone/x', details: { error: 'no' } })],
    known,
    words,
  );
  assert.deepEqual([off.nature, off.cluster, off.object], ['off', 'c:par', 'orders']);
  assert.deepEqual([login.nature, login.object], ['login', 'aub.from']);
  assert.deepEqual([failed.nature, failed.cluster, failed.object, failed.after], ['failed', '', 'gone/x', 'no']);
});

test('several changes of one entry: the first and how many more', () => {
  const [r] = rowsOfEntries([e(1, 1, 'action.topic.config', { details: { changes: [{ before: '1', after: '2' }, { before: 'a', after: 'b' }] } })], known, words);
  assert.deepEqual([r.before, r.after], ['1', '2 +1']);
});

test('the moves at once of a reassignment say before and after, and the reassignment is named', () => {
  const [r] = rowsOfEntries([e(1, 1, 'move.concurrency', { target: 'par/12', details: { from: 1, to: 3 } })], known, words);
  assert.deepEqual([r.object, r.before, r.after], ['journal.job', '1', '3']);
});

test('a lot sent says its partitions and what Kafka refused in it, one phrase per code', () => {
  const said = { ...words, tn: (k: string, n: number, p?: { phrase: string }) => `${k} ${n}${p ? ` ${p.phrase}` : ''}`, refusal: (c: string) => c.toLowerCase() } as unknown as Words;
  const after = (details: object) => rowsOfEntries([e(1, 0, 'move.lot', { details })], known, said)[0].after;
  assert.equal(after({ sent: ['a/0', 'a/1'], refusals: [{ code: 'NOT_CONTROLLER', n: 1 }] }), 'unit.partitions 2 · refusal.lot 1 not_controller');
  assert.equal(after({ sent: ['a/0'], refusals: null }), 'unit.partitions 1');
});

test('an entry that is not an action of a cluster says its detail, where nothing says before and after', () => {
  const said = { ...words, detail: (a: string, d: { address?: string }) => (a === 'platform.refused_address' ? `from ${d.address}` : '') } as unknown as Words;
  const [refused, made] = rowsOfEntries([e(2, 2, 'platform.refused_address', { nature: 'denied', target: 'agent', details: { address: '10.0.0.9' } }), e(1, 1, 'login', { details: { ip: '10.0.0.1' } })], known, said);
  assert.deepEqual([refused.nature, refused.object, refused.after], ['denied', 'agent', 'from 10.0.0.9']);
  assert.equal(made.after, '');
});

test('a change opens the gesture that explains it, and says by whom', () => {
  const seen = { ...words, change: () => ({ by: 'koncierge', what: 'created' }) };
  const [r] = rowsOfEntries([{ id: 0, ts: 1, actor: '', action: 'change.topic_created', change_id: 'par/1', gesture: 7, target: 'par/x' }], known, seen);
  assert.deepEqual([r.id, r.actor, r.what, r.object], [7, 'koncierge', 'created', 'x']);
});

test('a line gathered more than once keeps the entries it stands for; an off-hours one says so', () => {
  const [run, off] = rowsOfEntries([e(3, 40, 'login.failure'), e(2, 35, 'login.failure'), e(1, 1, 'action.topic.create', { off: true })], known, words);
  assert.deepEqual([run.times, run.entries.map((x) => x.id)], [2, [3, 2]]);
  assert.deepEqual([off.nature, off.entries.length], ['off', 1]);
});

const change = (id: string) => ({ key: id, id: 0, entry: { id: 0, change_id: id, ts: 1, action: 'change.replicas_changed' }, what: 'moved', times: 1, entries: [], object: id }) as never;
const series = [{ key: 'out:c', changes: [{ change_id: 'a' }, { change_id: 'b' }], partitions: 2, topics: ['pay'] }] as never;

test('a series of changes of replicas is one line, unfolded on demand', () => {
  const rows = [change('a'), change('b'), change('z')];
  const shut = foldLines(rows, series, {}, () => 'title');
  assert.deepEqual(shut.map((r) => [r.key, r.what, r.fold?.n]), [['fold:a', 'title', 2], ['z', 'moved', undefined]]);
  assert.deepEqual(foldLines(rows, series, { 'fold:a': true }, () => 'title').map((r) => [r.key, !!r.child]), [['fold:a', false], ['a', true], ['b', true], ['z', false]]);
});

test('a gesture waits for its change ten minutes, and only where changes are listed', () => {
  const e = { id: 7, ts: 0, action: 'action.topic.create', nature: 'gesture' } as never;
  const waits = (now: number, changes = true, seen: number[] = []) => isPending(e, { changes, explained: new Set(seen), awaits: () => true, now });
  assert.deepEqual([waits(1), waits(600_000), waits(1, false), waits(1, true, [7])], [true, false, false, false]);
});

test('the readers are counted for one object of one cluster', () => {
  const f = { show: 'reads', object: 'pay', clusters: ['c'] };
  assert.deepEqual([asksReaders(f, false), asksReaders({ ...f, object: '' }, false), asksReaders({ ...f, clusters: ['c', 'd'] }, false), asksReaders(f, true)], [true, false, false, false]);
});

test('the retention is one sentence, with what each cluster keeps of its changes', () => {
  const words = { t: (k: string, p?: object) => (p ? `${k}${JSON.stringify(p)}` : k), date: String, cluster: (id: string) => id.toUpperCase() };
  const line = retentionLine({ days: 365, parts: [{ days: 30, clusters: ['a'] }], down: [{ cluster: 'b' }] }, words);
  assert.match(line, /audit\.sum\.keep\{"days":365\}/);
  assert.match(line, /names[\\"]*:[\\"]*A/);
  assert.match(line, /audit\.sum\.down\{"names":"B","last":""\}/);
});

test('a change that a gesture of the page explains is told with that gesture, the others keep their line', () => {
  const row = (entry: object) => ({ entry }) as unknown as Row;
  const gesture = row({ id: 7, action: 'action.topic.create' });
  const explained = row({ id: 0, change_id: '1', gesture: 7 });
  const elsewhere = row({ id: 0, change_id: '2', gesture: 99 });
  const unknown = row({ id: 0, change_id: '3' });
  const got = underGesture([gesture, explained, elsewhere, unknown]);
  assert.deepEqual(got.map((r) => r.entry.change_id ?? r.entry.id), [7, '2', '3']);
  assert.deepEqual(got[0].seen, [explained.entry]);
});

test('every change that one gesture explains is kept with it, the same on the page and in the journal', () => {
  const changes = [3, 2].map((n) => ({ id: 0, change_id: `c${n}`, ts: n * min, actor: '', action: 'change.topic_config_changed', gesture: 1 }));
  const gesture = e(1, 1, 'action.topic.config');
  const said = { ...words, change: () => ({ by: 'ann', what: 'x' }) } as unknown as Words;
  const [r] = underGesture(rowsOfEntries([...changes, gesture], known, said));
  assert.deepEqual(r.seen?.map((c) => c.change_id), ['c3', 'c2']);
  assert.deepEqual(explainedBy([...changes, gesture], new Set([1])).get(1)?.map((c) => c.change_id), ['c3', 'c2']);
});
