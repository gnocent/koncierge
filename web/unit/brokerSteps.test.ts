import assert from 'node:assert/strict';
import { test } from 'node:test';
import { answer, steps, type Input } from '../src/pages/broker/restarts/steps.ts';

const t = ((k: string) => k) as Input['words']['t'];
const words: Input['words'] = { t, tn: t as unknown as Input['words']['tn'], num: String };
const ready = (verdict = 'yes', leaders: number | undefined = 26, more = {}) => ({ brokers: [3], ready: { verdict, counts: { leaders } }, ...more }) as unknown as Input['ready'];
const demotion = (more = {}) => ({ job: 7, state: 'done', away: [3], open: 26, held: 0, ready: 26, not_ready: 0, failed: 0, created: 100, ...more });
const read = (...demotions: object[]) => ({ demotions }) as unknown as Input['away'];
const of = (more: Partial<Input>) => steps({ id: 3, by: 'broker', lost: false, ready: ready(), away: read(), words, ...more });
const states = (s: ReturnType<typeof of>) => s.cards.map((c) => c.state).join();

test('the removal is offered on a yes only', () => {
  assert.equal(states(of({})), 'on,todo,todo');
  assert.equal(of({}).cards[0].acts[0]!.off, undefined);
  for (const v of ['wait', 'no', 'unknown']) {
    const one = of({ ready: ready(v) }).cards[0];
    assert.equal(one.state, 'todo', v);
    assert.ok(one.acts[0]!.off, v);
  }
  assert.ok(of({ ready: ready('yes', 26, { quorum: {} }) }).cards[0].acts[0]!.off);
  assert.equal(of({ shut: 'read only' }).cards[0].acts[0]!.off, 'read only');
});

test('leaders removed: step 1 done, step 2 to do; restarted: step 3', () => {
  const s = of({ ready: ready('yes', 0), away: read(demotion()) });
  assert.equal(states(s), 'done,on,todo');
  assert.equal(s.cards[2].acts[0]!.off, undefined);
  const runs = { items: [{ left_at: 200, back_at: 300 }] } as unknown as Input['runs'];
  assert.equal(states(of({ ready: ready('yes', 0), away: read(demotion()), runs })), 'done,done,on');
});

test('leaders not known to be gone are not done', () => {
  assert.equal(of({ ready: ready('yes', 0), away: undefined }).cards[0].state === 'done', false);
  for (const held of [2, undefined]) {
    const one = of({ ready: ready('yes', 0), away: read(demotion({ held })) }).cards[0];
    assert.notEqual(one.state, 'done');
    assert.equal(one.warn, true);
  }
});

test('paused resumes, partly ready gives back what is ready', () => {
  const paused = of({ away: read(demotion({ state: 'paused' })) });
  assert.equal(paused.cards[0].acts[0]!.kind, 'resume');
  const part = of({ ready: ready('yes', 0), away: read(demotion({ ready: 4, not_ready: 2 })) }).cards[2];
  assert.deepEqual(part.acts.map((a) => [a.kind, !!a.off]), [['back', true], ['backReady', false]]);
});

test('a broker away is awaited', () => {
  assert.equal(states(of({ lost: true, ready: undefined })), 'done,on,todo');
});

test('nothing is said ready on a doubt', () => {
  assert.equal(answer('yes', false, false), 'brst.answer.yes');
  assert.equal(answer('yes', true, false), 'brst.answer.last');
  assert.equal(answer('yes', false, true), 'brst.answer.unknown');
  assert.equal(answer('wait', false, false), 'brst.answer.wait');
});
