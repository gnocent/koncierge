// Unit tests of the flow of an action, preview to run: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { askPlan, canConfirm, drawnPlan, forget, madeSecret, rereadRun, runCall, runPlan, shownPlan, startAgain, type FlowIO, type FlowState, type RunAnswer } from '../src/lib/actionFlow.ts';
import type { ActionBody, ActionPlan } from '../src/lib/api';

const state = (): FlowState => ({ plan: null, planned: '', asked: 0, gesture: 0, ran: null, busy: null, failure: '', changed: null, moved: false, kafka: null, unknown: null, finished: null, sent: null });
const body = { kind: 'topic.delete' } as ActionBody;
const plan = { kind: 'topic.delete', blockers: [], destructive: true, confirm: 'orders' } as unknown as ActionPlan;
const call = (done: ActionPlan = plan) => runCall('c1', body, done, 'orders', undefined, false, '');
const refusal = (code: string, extra?: Record<string, unknown>) => Object.assign(new Error(code), { code, body: extra });

function fake(over: Partial<FlowIO> = {}) {
  const log: string[] = [];
  const io: FlowIO = {
    preview: async (b) => (log.push(b.no_try ? 'preview no_try' : 'preview'), plan),
    execute: async () => (log.push('execute'), {}),
    applied: async () => void log.push('applied'),
    again: async () => void log.push('again'),
    kind: () => 'topic.delete',
    clusterChange: () => null,
    errorText: (e) => (e as Error).message,
    kafkaRefusal: () => null,
    apiError: (e) => ((e as { code?: string }).code ? (e as { code: string }) : null),
    ...over,
  };
  return { io, log };
}

test('a preview, the name typed again, then the run', async () => {
  const s = state();
  const { io, log } = fake();
  await askPlan(s, io, body, 'k', true);
  assert.equal(s.plan, plan);
  assert.equal(s.planned, 'k');
  assert.equal(canConfirm(s, s.plan, 'order'), false);
  assert.equal(canConfirm(s, s.plan, 'orders'), true);
  await runPlan(s, io, call());
  assert.deepEqual(log, ['preview no_try', 'execute', 'applied']);
});

test('the answer of an earlier preview is dropped', async () => {
  const s = state();
  const answers: ((p: ActionPlan) => void)[] = [];
  const { io } = fake({ preview: () => new Promise<ActionPlan>((r) => answers.push(r)) });
  const first = askPlan(s, io, body, 'one', false);
  const second = askPlan(s, io, body, 'two', false);
  answers[1](plan);
  answers[0]({ ...plan });
  await Promise.all([first, second]);
  assert.equal(s.planned, 'two');
  assert.equal(s.plan, plan);
});

test('an expired token asks a new preview and says that the cluster moved', async () => {
  const s = state();
  const { io, log } = fake({ execute: async () => Promise.reject(refusal('execution_token_expired')) });
  await runPlan(s, io, call());
  assert.equal(s.moved, 'stale');
  assert.equal(s.failure, '');
  assert.deepEqual(log, ['again']);
});

test('a run that needs approval is submitted, and nothing follows as done', async () => {
  const s = state();
  const approval = { id: 7 } as never;
  const { io, log } = fake({ execute: async () => ({ approval, generated_password: 'x' }) });
  await runPlan(s, io, call());
  assert.deepEqual(s.sent, { approval, password: 'x' });
  assert.equal(s.busy, null);
  assert.deepEqual(log, []);
});

test('a lost answer of a production is unknown, a finished plan cannot be confirmed again', async () => {
  const produce = { ...plan, kind: 'message.produce', destructive: false } as ActionPlan;
  const lost = state();
  await runPlan(lost, fake({ execute: async () => Promise.reject(new TypeError('cut')) }).io, call(produce));
  assert.deepEqual(lost.unknown, { audit: undefined, call: call(produce) });
  assert.equal(canConfirm(lost, produce, ''), false);
  const over = state();
  await runPlan(over, fake({ execute: async () => Promise.reject(refusal('action_failed', { plan_finished: true })) }).io, call(produce));
  assert.deepEqual(over.finished, { replayed: false });
  assert.equal(over.failure, 'action_failed');
  assert.equal(canConfirm(over, produce, ''), false);
});

const production = { ...plan, kind: 'message.produce', destructive: false } as ActionPlan;
/** A run held until the test answers it. */
function held() {
  let answer!: (r: RunAnswer) => void;
  let cut!: (e: unknown) => void;
  const promise = new Promise<RunAnswer>((ok, ko) => ((answer = ok), (cut = ko)));
  return { execute: () => promise, answer, cut };
}

test('a lost answer stays through a new gesture and a new preview, until the person starts again', async () => {
  const s = state();
  const h = held();
  const { io, log } = fake({ execute: h.execute, preview: async () => ({ ...production }) });
  await askPlan(s, io, body, 'one', false);
  const run = runPlan(s, io, call(production));
  forget(s);
  h.cut(new TypeError('cut'));
  await run;
  assert.deepEqual(s.unknown?.call, call(production));
  await askPlan(s, io, body, 'two', false);
  forget(s);
  await askPlan(s, io, body, 'two', false);
  assert.ok(s.unknown);
  assert.equal(canConfirm(s, s.plan, 'orders'), false);
  await startAgain(s, io);
  assert.equal(s.unknown, null);
  assert.deepEqual(log, ['again']);
});

test('a run in flight keeps the gesture busy, and its answer is not read by the next one', async () => {
  for (const next of [async (s: FlowState, io: FlowIO) => forget(s), (s: FlowState, io: FlowIO) => askPlan(s, io, body, 'two', true)]) {
    const s = state();
    const h = held();
    const currents: boolean[] = [];
    const { io } = fake({ execute: h.execute, applied: async (_r, _c, current) => void currents.push(current) });
    const run = runPlan(s, io, call());
    await next(s, io);
    assert.equal(s.busy, 'run');
    assert.equal(canConfirm(s, plan, 'orders'), false);
    h.answer({});
    await run;
    assert.deepEqual(currents, [false]);
    assert.equal(s.busy, null);
  }
  const s = state();
  const h = held();
  const { io, log } = fake({ execute: h.execute });
  const run = runPlan(s, io, call());
  forget(s);
  h.cut(refusal('plan_stale'));
  await run;
  assert.deepEqual([s.busy, s.moved, s.failure, log], [null, false, '', []]);
});

test('after a success the gesture is free again, and the plan that ran cannot be confirmed twice', async () => {
  const s = state();
  const busy: FlowState['busy'][] = [];
  const { io } = fake({ applied: async () => void busy.push(s.busy) });
  await askPlan(s, io, body, 'k', false);
  await runPlan(s, io, call());
  assert.deepEqual(busy, ['run']);
  assert.equal(s.busy, null);
  assert.equal(canConfirm(s, s.plan, 'orders'), false);
});

test('a form that changes takes the preview away', async () => {
  const s = state();
  await askPlan(s, fake().io, body, 'one', false);
  assert.equal(shownPlan(s, 'one'), plan);
  assert.equal(shownPlan(s, 'two'), null);
});

test('the run sends the name typed again, the reason and the token', async () => {
  const done = { ...plan, fingerprint: 'f', execution_token: 'tk' } as ActionPlan;
  const sent: unknown[] = [];
  await runPlan(state(), fake({ execute: async (c) => (sent.push([c.fingerprint, c.confirm, c.reason, c.token]), {}) }).io, runCall('c1', body, done, 'orders', undefined, true, ' why '));
  assert.deepEqual(sent, [['f', 'orders', 'why', 'tk']]);
  const plain = runCall('c1', body, { ...done, destructive: false }, 'x', undefined, false, 'why');
  assert.deepEqual([plain.confirm, plain.reason], [undefined, undefined]);
});

test('a late request for approval is still said, with its password', async () => {
  const s = state();
  const h = held();
  const run = runPlan(s, fake({ execute: h.execute }).io, call());
  forget(s);
  const approval = { id: 7 } as never;
  h.answer({ approval, generated_password: 'x' });
  await run;
  assert.deepEqual(s.sent, { approval, password: 'x' });
});

test('a late success that made a password still gives it', async () => {
  const s = state();
  const h = held();
  const given: unknown[] = [];
  const { io } = fake({ execute: h.execute, applied: async (r, _c, current) => void given.push([current, madeSecret(r), r.result?.password]) });
  const run = runPlan(s, io, call());
  forget(s);
  h.answer({ result: { password: 'x' } as never });
  await run;
  assert.deepEqual(given, [[false, true, 'x']]);
});

test('a failed run is said when the form has changed or is gone', async () => {
  const said: string[] = [];
  const failed = (e: unknown) => void said.push((e as Error).message);
  const run = async (gone: boolean, move: (s: FlowState, io: FlowIO) => void) => {
    const s = state();
    const h = held();
    const { io } = fake({ execute: h.execute, failed, gone: () => gone });
    const done = runPlan(s, io, call());
    move(s, io);
    h.cut(refusal('action_failed'));
    await done;
    return s;
  };
  const changed = await run(false, (s) => void s.asked++);
  assert.deepEqual([said.splice(0), changed.failure], [['action_failed'], '']);
  await run(true, () => {});
  assert.deepEqual(said.splice(0), ['action_failed']);
  const stayed = await run(false, () => {});
  assert.deepEqual([said, stayed.failure], [[], 'action_failed']);
});

test('a lost answer of any gesture is told as unknown, a refusal as a failure', async () => {
  for (const [code, lost] of [[undefined, true], ['http', true], ['action_failed', false]] as const) {
    const said: unknown[] = [];
    const { io } = fake({
      execute: async () => { throw code ? refusal(code) : new Error('Failed to fetch'); },
      failed: (_e, _c, l) => void said.push(l),
      gone: () => true,
    });
    await runPlan(state(), io, call());
    assert.deepEqual(said, [lost], String(code));
  }
});

test('a run that ends after the panel left is applied as not current: it says so and does not move the screen', async () => {
  const seen: boolean[] = [];
  let gone = false;
  const { io } = fake({ execute: async () => ((gone = true), {}), applied: async (_r, _c, current) => void seen.push(current), gone: () => gone });
  await runPlan(state(), io, call());
  assert.deepEqual(seen, [false]);
});

test('a lost answer of any gesture stays on the form as unknown, and nothing is ready to send again', async () => {
  for (const [code, lost] of [[undefined, true], ['http', true], ['action_failed', false]] as const) {
    const s = state();
    const { io } = fake({ execute: async () => { throw code ? refusal(code) : new Error('Failed to fetch'); } });
    await runPlan(s, io, call());
    assert.equal(!!s.unknown, lost, String(code));
    assert.equal(s.failure === '', lost, String(code));
    if (lost) assert.equal(canConfirm(s, plan, 'orders'), false);
  }
});

test('an answer the server calls unknown is told as unknown', async () => {
  const s = state();
  await runPlan(s, fake({ execute: async () => Promise.reject(refusal('action_result_unknown')) }).io, call());
  assert.ok(s.unknown);
  assert.equal(canConfirm(s, plan, 'orders'), false);
});

test('only a production is read again with its token: no other gesture is executed a second time', async () => {
  for (const [kind, again] of [['topic.delete', 1], ['message.produce', 2]] as const) {
    const s = state();
    const { io, log } = fake({ execute: async () => (log.push('execute'), Promise.reject(new TypeError('cut'))) });
    await runPlan(s, io, runCall('c1', { kind } as ActionBody, { ...plan, kind } as ActionPlan, 'orders', undefined, false, ''));
    await rereadRun(s, io);
    assert.equal(log.filter((l) => l === 'execute').length, again, kind);
  }
});

test('the password made for an account comes with a lost answer, and only when it is given', async () => {
  const gesture = { ...plan, kind: 'scram.upsert', destructive: false } as ActionPlan;
  const given = state();
  await runPlan(given, fake({ execute: async () => Promise.reject(refusal('action_result_unknown', { generated_password: 'pw1' })) }).io, call(gesture));
  assert.deepEqual(given.unknown, { audit: undefined, call: call(gesture), password: 'pw1' });
  const none = state();
  await runPlan(none, fake({ execute: async () => Promise.reject(refusal('action_result_unknown', {})) }).io, call(gesture));
  assert.deepEqual(none.unknown, { audit: undefined, call: call(gesture) });
});

test('a click of the drawing keeps the previous drawing, stale, and the new preview replaces it', async () => {
  const s = state();
  await askPlan(s, fake().io, body, 'one', true);
  assert.deepEqual(drawnPlan(s, 'one', true), { plan, stale: false });
  // The form changed by a click: the old plan is drawn, stale; the form typed in (not live) draws nothing.
  assert.deepEqual(drawnPlan(s, 'two', true), { plan, stale: true });
  assert.deepEqual(drawnPlan(s, 'two', false), { plan: null, stale: false });
  assert.equal(shownPlan(s, 'two'), null);
  // A preview that fails takes it away; the new one replaces it.
  await askPlan(s, fake({ preview: async () => Promise.reject(new Error('boom')) }).io, body, 'two', true);
  assert.deepEqual(drawnPlan(s, 'two', true), { plan: null, stale: false });
  await askPlan(s, fake().io, body, 'two', true);
  assert.equal(drawnPlan(s, 'two', true).stale, false);
});
