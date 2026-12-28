// The guards of the decision of a request: this gesture runs an action on a cluster, each way of closing it has its test. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { ApprovalDetail } from '../src/lib/api/actions.ts';
import { focusOf, gate, send, shut, type Read } from '../src/pages/approvals/decide.ts';

const now = 1_000_000;
const plan = (more: object = {}) => ({ kind: 'topic.delete', target: 't', fingerprint: 'f1', destructive: true, confirm: 't', before: { partitions: 1 }, ...more });
const detail = (more: object = {}): ApprovalDetail => ({
  id: 4, cluster: 'c', kind: 'topic.delete', target: 't', destructive: true, confirm: 't', author: 'ana', state: 'pending', created: 0, expires: now + 1000,
  can_decide: true, can_approve: true, preview: plan(), preview_now: plan(), ...more,
} as ApprovalDetail);
const read = (more: Partial<Read> = {}, d: object = {}): Read => ({ wanted: 4, cluster: 'c', detail: detail(d), me: 'bob', now, mute: false, reading: false, unreadable: false, ...more });
const ok = { typed: 't', why: 'no', busy: null };
const closed = (g: ReturnType<typeof gate>) => shut(g, ok);

test('nothing held back: approve and refuse are open, the withdrawal is not', () => {
  assert.equal(gate(read()).view, 'decide');
  assert.deepEqual(closed(gate(read())), { approve: false, refuse: false, withdraw: true });
});

test('A1: approve is closed with its reason', () => {
  const why = (r: Read) => gate(r).approve;
  assert.equal(why(read({}, { expires: now })), 'expired');
  assert.equal(why(read({}, { can_approve: false, preview_now: plan({ blockers: [{ code: 'x' }] }) })), 'blocked');
  assert.equal(why(read({}, { can_approve: false, preview_now: { error: { code: 'e', error: 'down' } } })), 'nopreview');
  assert.equal(why(read({}, { preview_now: undefined })), 'nopreview');
  assert.equal(why(read({ mute: true })), 'mute');
  assert.equal(why(read({ reading: true })), 'reading');
  assert.equal(why(read({ unreadable: true })), 'unreadable');
  for (const r of [read({ mute: true }), read({ reading: true }), read({ unreadable: true }), read({}, { expires: now })]) assert.equal(closed(gate(r)).approve, true);
  // Their own, or a cluster they do not operate (`can_decide` false), or closed: no decision is drawn at all.
  assert.equal(gate(read({ me: 'ana' }, { can_decide: false, cannot: 'own' })).view, 'withdraw');
  assert.equal(gate(read({}, { can_decide: false, cannot: 'target_role' })).view, 'none');
  assert.equal(gate(read({}, { state: 'refused' })).view, 'none');
});

test('A2: refuse is closed like approve, but stays open on a blocked or unpreviewable request', () => {
  for (const r of [read({ reading: true }), read({ unreadable: true }), read({}, { expires: now })]) assert.equal(closed(gate(r)).refuse, true);
  assert.equal(closed(gate(read({}, { can_approve: false, preview_now: undefined }))).refuse, false);
  assert.equal(closed(gate(read({}, { can_approve: false, preview_now: plan({ blockers: [{ code: 'x' }] }) }))).refuse, false);
  assert.equal(closed(gate(read({}, { can_decide: false, cannot: 'target_role' }))).refuse, true);
});

test('A3: only its author withdraws, and only while it waits', () => {
  const mine = { can_decide: false, cannot: 'own' };
  assert.equal(closed(gate(read({ me: 'ana' }, mine))).withdraw, false);
  assert.equal(closed(gate(read({ me: 'zoe' }, mine))).withdraw, true);
  assert.equal(closed(gate(read({ me: 'ana' }, { ...mine, state: 'executed' }))).withdraw, true);
  assert.equal(closed(gate(read({ me: undefined }, mine))).withdraw, true);
});

test('A4: nothing is decided of a request that the address does not name', () => {
  for (const r of [read({ wanted: undefined }), read({ wanted: 5 }), read({ cluster: 'd' }), read({ detail: null })]) {
    assert.equal(gate(r).view, 'none');
    assert.deepEqual(closed(gate(r)), { approve: true, refuse: true, withdraw: true });
  }
});

test('A5: the « … » buttons give the focus to a field or a section, never to a button that writes', () => {
  const g = gate(read());
  assert.equal(focusOf('approve', g), 'approval-typed');
  assert.equal(focusOf('approve', gate(read({}, { can_approve: false, preview_now: plan({ blockers: [{ code: 'x' }] }) }))), 'approval-decide');
  assert.equal(focusOf('approve', gate(read({}, { destructive: false, preview_now: plan({ destructive: false }) }))), 'approval-decide');
  assert.equal(focusOf('refuse', g), 'approval-refuse-reason');
  assert.equal(focusOf('withdraw', g), 'approval-withdraw-zone');
});

test('A6: a destructive action asks its exact name', () => {
  const g = gate(read());
  assert.equal(g.destructive, true);
  for (const typed of ['', 'T', 't ', 'tt']) assert.equal(shut(g, { ...ok, typed }).approve, true, typed);
  assert.equal(shut(g, ok).approve, false);
  // No name to compare with: closed, whatever is typed.
  const nameless = gate(read({}, { confirm: undefined, preview_now: plan({ confirm: undefined }) }));
  assert.equal(shut(nameless, { ...ok, typed: '' }).approve, true);
});

test('A8: « it changed » and « it may have changed »', () => {
  assert.equal(gate(read()).diff, null);
  assert.equal(gate(read({}, { plan_moved: true })).diff, 'changed');
  assert.equal(gate(read({}, { preview_now: plan({ fingerprint: 'f2' }) })).diff, 'changed');
  assert.equal(gate(read({}, { preview_now: plan({ before: { partitions: 2 } }) })).diff, 'changed');
  assert.equal(gate(read({}, { preview: plan({ fingerprint: '' }) })).diff, 'maybe');
  assert.equal(gate(read({}, { preview: undefined })).diff, 'maybe');
});

/** What `send` did, in order. */
async function sent(what: 'approve' | 'refuse' | 'withdraw', r: Read = read(), more: { typed?: string; why?: string; fails?: string; wanted?: number } = {}) {
  const log: unknown[][] = [];
  const say = (name: string) => async (...a: unknown[]) => {
    log.push([name, ...a]);
    if (more.fails && ['approve', 'refuse', 'withdraw'].includes(name)) throw { code: more.fails };
  };
  await send(what, gate(r), { id: 4, typed: more.typed ?? 't', why: more.why ?? '  no  ' }, {
    approve: say('approve'), refuse: say('refuse'), withdraw: say('withdraw'), done: say('done'), reread: say('reread'),
    wanted: () => more.wanted ?? 4,
    code: (e) => (e as { code: string }).code,
    say: (e, stale) => void log.push(['say', e && (e as { code: string }).code, stale]),
  });
  return log;
}

test('A7: the approval carries the fingerprint of the preview shown; a preview that moved is read again and said', async () => {
  assert.deepEqual(await sent('approve'), [['approve', 4, 'f1', 't'], ['done', 'approve', 4]]);
  assert.deepEqual(await sent('approve', read({}, { destructive: false, preview_now: plan({ destructive: false }) }), { typed: '' }), [['approve', 4, 'f1', undefined], ['done', 'approve', 4]]);
  for (const code of ['plan_stale', 'plan_blocked']) {
    assert.deepEqual((await sent('approve', read(), { fails: code })).slice(1), [['say', code, true], ['reread', 4], ['say', null, true]]);
  }
});

test('A9: a refusal carries its reason, trimmed; without one nothing is sent', async () => {
  assert.deepEqual(await sent('refuse'), [['refuse', 4, 'no'], ['done', 'refuse', 4]]);
  assert.deepEqual(await sent('refuse', read(), { why: '   ' }), []);
});

test('A10: a closed gesture sends nothing, and the error of a request no longer open is not shown', async () => {
  assert.deepEqual(await sent('approve', read({ mute: true })), []);
  assert.deepEqual(await sent('approve', read(), { typed: 'x' }), []);
  assert.deepEqual(await sent('withdraw'), []);
  assert.deepEqual(await sent('approve', read(), { fails: 'boom', wanted: 9 }), [['approve', 4, 'f1', 't']]);
});

test('A11: a request decided meanwhile is read again, and the reason stays on screen', async () => {
  assert.deepEqual((await sent('approve', read(), { fails: 'approval_decided' })).slice(1), [['say', 'approval_decided', false], ['reread', 4]]);
});
