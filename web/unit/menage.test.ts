// Unit tests of what the cleanup screen draws (map, asides, groups, states): `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { doneKeys, historyTooShort, offsetsErasedAt, pickedItems, pickedTotal, prepare, submitEach, type Picked } from '../src/lib/menage.ts';
import { fr, en } from '../src/lib/i18n/menage.ts';
import type { CleanupCandidate, CleanupReport } from '../src/lib/api/cleanup.ts';

const GIB = 1024 ** 3;
const AT = '2026-12-19T08:12:00Z';
const topic = (name: string, reason: CleanupCandidate['reason'], o: Partial<CleanupCandidate> = {}): CleanupCandidate => ({ kind: 'topic', name, reason, partitions: 3, ...o });
const group = (name: string, o: Partial<CleanupCandidate> = {}): CleanupCandidate => ({ kind: 'group', name, reason: 'no_members', partitions: 3, ...o });
const report = (candidates: CleanupCandidate[], o: { kept?: CleanupReport['kept']; ctx?: Partial<CleanupReport['context']> } = {}): CleanupReport => ({
  candidates,
  totals: { candidates: candidates.length, partitions: 0, bytes: 0, by_reason: {} },
  context: { collected_at: AT, cluster_bytes: 100 * GIB, topics_total: 10, topics_partitions: 45, groups_total: 5, groups_incomplete: false, observed_days: 43, offsets_retention_minutes: 60 * 24 * 60, ...o.ctx },
  kept: o.kept ?? [],
  kept_total: (o.kept ?? []).length,
});

test('the map holds the candidates and the topics kept that have a size, the largest first', () => {
  const m = prepare(
    report([topic('b', 'idle', { bytes: 12 * GIB }), topic('a', 'empty', { bytes: 12 * GIB })], { kept: [{ name: 'big', bytes: 96 * GIB, partitions: 12 }, { name: 'small', bytes: GIB, partitions: 2 }] }),
    30,
  );
  assert.deepEqual(m.cells.map((c) => [c.name, c.candidate]), [['big', false], ['a', true], ['b', true], ['small', false]]);
  assert.equal(m.state, 'ok');
  assert.equal(m.keeps, 8);
});

test('a size of 0 goes to « Sans octets », an absent size to « Taille non lue », both out of the map and of the total', () => {
  const m = prepare(report([topic('zero', 'never_written', { bytes: 0 }), topic('unread', 'idle'), topic('real', 'idle', { bytes: 5 * GIB })], { kept: [{ name: 'k0', bytes: 0, partitions: 1 }, { name: 'ku', partitions: 1 }] }), 30);
  assert.deepEqual(m.cells.map((c) => c.name), ['real']);
  assert.deepEqual(m.noBytes.map((c) => c.name), ['k0', 'zero']);
  assert.deepEqual(m.unread.map((c) => c.name), ['ku', 'unread']);
  assert.equal(m.recoverableBytes, 5 * GIB);
  assert.equal(m.recoverableUnreadTopics, 1);
});

test('the recoverable share is the bytes of the candidates over the bytes of the cluster', () => {
  const m = prepare(report([topic('a', 'idle', { bytes: 33 * GIB })], { ctx: { cluster_bytes: 200 * GIB } }), 30);
  assert.equal(m.recoverableBytes, 33 * GIB);
  assert.equal(m.recoverableShare, 33 / 200);
  assert.equal(prepare(report([topic('a', 'idle', { bytes: GIB })], { ctx: { cluster_bytes: 0 } }), 30).recoverableShare, undefined);
});

test('the partitions given back are the ones of the topics, not the ones of the groups', () => {
  const m = prepare(report([topic('a', 'idle', { bytes: GIB, partitions: 6 }), topic('b', 'empty', { partitions: 4 }), group('g', { partitions: 50 })]), 30);
  assert.equal(m.partitions, 10);
  assert.equal(m.topics, 2);
  assert.equal(m.groupsCount, 1);
  assert.equal(m.partitionsTotal, 45);
});

test('the groups are pills with the date when Kafka erases their offsets', () => {
  const since = '2026-11-09T00:00:00Z';
  const m = prepare(report([group('stock-reconciler', { since })]), 30);
  assert.equal(m.groups.length, 1);
  assert.equal(m.groups[0].offsetsErasedAt, Date.parse(since) + 60 * 86_400_000);
  assert.equal(new Date(m.groups[0].offsetsErasedAt!).toISOString().slice(0, 10), '2027-01-08');
});

test('the erasure date is absent when the since or the retention is unknown', () => {
  assert.equal(offsetsErasedAt(undefined, 100), undefined);
  assert.equal(offsetsErasedAt('2026-11-09T00:00:00Z', undefined), undefined);
  assert.equal(offsetsErasedAt('2026-11-09T00:00:00Z', 0), undefined);
});

test('the reasons are counted for the legend', () => {
  const m = prepare(report([topic('a', 'idle'), topic('b', 'idle'), topic('c', 'no_reader'), group('g')]), 30);
  assert.deepEqual(m.byReason, { never_written: 0, empty: 0, idle: 2, no_reader: 1, no_members: 1 });
});

test('groups_incomplete: the groups and the readers are not judged', () => {
  const m = prepare(report([topic('a', 'idle', { bytes: 12 * GIB })], { ctx: { groups_incomplete: true } }), 30);
  assert.equal(m.groupsUnjudged, true);
  assert.deepEqual(m.unjudgedReasons, ['no_reader', 'no_members']);
  assert.equal(m.state, 'ok');
  assert.equal(prepare(report([topic('a', 'idle')]), 30).groupsUnjudged, false);
});

test('nothing to clean: no candidate, the map stays', () => {
  const m = prepare(report([], { kept: [{ name: 'orders', bytes: 38 * GIB, partitions: 6 }] }), 30);
  assert.equal(m.state, 'nothing');
  assert.equal(m.recoverableBytes, 0);
  assert.equal(m.cells.length, 1);
  assert.equal(m.cells[0].candidate, false);
});

test('history too short: observed days known and under the delay, the candidates are grey and the date to wait for is given', () => {
  const m = prepare(report([topic('a', 'idle', { bytes: 12 * GIB })], { ctx: { observed_days: 12 } }), 30);
  assert.equal(m.state, 'tooShort');
  assert.equal(m.topics, 0);
  assert.equal(m.recoverableBytes, 0);
  assert.deepEqual(m.cells.map((c) => [c.name, c.candidate]), [['a', false]]);
  assert.equal(new Date(m.judgeableFrom!).toISOString().slice(0, 10), '2027-01-06');
  // The delay of 7 days can already be judged.
  assert.equal(prepare(report([topic('a', 'idle', { bytes: GIB })], { ctx: { observed_days: 12 } }), 7).state, 'ok');
});

test('history too short is never said when the observed days are absent', () => {
  const m = prepare(report([], { ctx: { observed_days: undefined } }), 30);
  assert.equal(m.state, 'nothing');
  assert.equal(m.judgeableFrom, undefined);
  assert.equal(historyTooShort(undefined, 30), false);
  assert.equal(historyTooShort(30, 30), false);
  assert.equal(historyTooShort(29, 30), true);
});

test('the two catalogues have the same keys and the action says one request per object', () => {
  assert.deepEqual(Object.keys(en).sort(), Object.keys(fr).sort());
  assert.equal(fr['menage.action.note'], 'Ouvre une demande d’approbation par objet : rien n’est supprimé avant qu’elle soit validée');
});

// --- the selection ---------------------------------------------------------------------------------

const GIB_ = 1024 ** 3;
const picks = (names: string[]): Picked[] => names.map((n) => ({ key: `topic:${n}`, kind: 'topic' as const, name: n, reason: 'idle' as const }));

test('the checked objects are listed in the order of the screen and the total counts topics only for the partitions', () => {
  const m = prepare(
    {
      candidates: [
        { kind: 'topic', name: 'small', reason: 'idle', partitions: 2, bytes: 1 * GIB_ },
        { kind: 'topic', name: 'big', reason: 'idle', partitions: 6, bytes: 9 * GIB_ },
        { kind: 'topic', name: 'blind', reason: 'empty', partitions: 3 },
        { kind: 'group', name: 'g1', reason: 'no_members', partitions: 4, since: '2026-10-01T00:00:00Z' },
      ],
      totals: { candidates: 4, partitions: 15, bytes: 10 * GIB_, by_reason: {} },
      context: { collected_at: '2026-12-19T08:00:00Z', cluster_bytes: 100 * GIB_, topics_total: 5, topics_partitions: 30, groups_total: 2, groups_incomplete: false, offsets_retention_minutes: 10080 },
      kept: [],
      kept_total: 0,
    },
    30,
  );
  const items = pickedItems(m, new Set(['group:g1', 'topic:small', 'topic:big', 'topic:blind', 'topic:nope']));
  assert.deepEqual(items.map((i) => i.key), ['topic:big', 'topic:small', 'topic:blind', 'group:g1']);
  assert.ok(items[3].offsetsErasedAt !== undefined);
  assert.deepEqual(pickedTotal(items), { bytes: 10 * GIB_, partitions: 11, topics: 3, groups: 1, unread: 1 });
  assert.deepEqual(pickedItems(m, new Set()), []);
});

test('the objects are sent one at a time in order, and a failure does not stop the next ones', async () => {
  const seen: string[] = [];
  let open = 0;
  let overlap = false;
  const out = await submitEach(picks(['a', 'b', 'c', 'd']), async (i) => {
    open++;
    overlap ||= open > 1;
    await Promise.resolve();
    seen.push(i.name);
    open--;
    if (i.name === 'b') throw Object.assign(new Error('blocked'), { code: 'plan_blocked' });
    if (i.name === 'c') throw Object.assign(new Error('x'), { code: 'approval_not_required' });
    if (i.name === 'd') throw new TypeError('network down');
    return 41;
  });
  assert.deepEqual(seen, ['a', 'b', 'c', 'd']);
  assert.equal(overlap, false);
  assert.deepEqual(out.map((o) => o.state), ['created', 'refused', 'notRequired', 'refused']);
  assert.equal(out[0].state === 'created' && out[0].id, 41);
  assert.equal(out[1].state === 'refused' && out[1].message, 'blocked');
  assert.equal(out[3].state === 'refused' && out[3].message, 'network down');
  assert.deepEqual(doneKeys(out), ['topic:a']);
});

test('the refusal is worded by the function given', async () => {
  const out = await submitEach(picks(['a']), async () => { throw new Error('raw'); }, () => 'in words');
  assert.equal(out[0].state === 'refused' && out[0].message, 'in words');
});

test('submitEach stops before the next object once the screen left: what is left is not sent', async () => {
  const sent: string[] = [];
  let here = true;
  const out = await submitEach(picks(['a', 'b', 'c']), async (i) => {
    sent.push(i.name);
    if (i.name === 'a') here = false; // the screen changes while the first one is sent
    return 1;
  }, undefined, () => here);
  assert.deepEqual(sent, ['a']);
  assert.deepEqual(out.map((o) => o.item.name), ['a']);
});
