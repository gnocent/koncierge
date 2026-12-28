// The steps and the choices when controllers are not placed: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { RestartReady } from '../src/lib/api/operations';
import { answer, steps, type Words } from '../src/pages/broker/restarts/steps.ts';

const said = (key: string) => key;
const words = { t: said, tn: said, num: String } as unknown as Words;

test('a « yes, but » on unplaced controllers: leaders may be taken away, the restart keeps the reserve', () => {
  assert.equal(answer('yes_but', false, true), 'brst.answer.yes_but');
  assert.equal(answer('yes', false, true), 'brst.answer.unknown');
  const ready: RestartReady = { unit: 'r1', kind: 'rack', brokers: [1], at: 9, quorum: { voters: [7], left: [], unknown: [7], need: 1 }, ready: { verdict: 'yes_but', reasons: ['quorum_unplaced'], quorum: 'unknown', counts: { leaders: 2 } } };
  const [one, two] = steps({ id: 1, by: 'rack', ready, away: { demotions: [] } as never, lost: false, words }).cards;
  assert.deepEqual([one.state, one.sub, (one.acts[0] as { off?: string }).off], ['on', 'brst.step.others', undefined]);
  assert.ok(two.warn && two.sub.endsWith('brst.step.ifNoController'));
});

test('a paused removal keeps « resume » when the first step is done', () => {
  const ready: RestartReady = { unit: '1', kind: 'broker', brokers: [1], at: 9, ready: { verdict: 'yes', reasons: [], quorum: 'kept', counts: { leaders: 0 } } };
  const d = { job: 4, away: [1], open: 2, held: 0, failed: 0, state: 'paused', created: 1 };
  const s = steps({ id: 1, by: 'broker', ready, away: { demotions: [d] } as never, lost: false, words });
  assert.equal(s.cards[0].state, 'done');
  assert.deepEqual(s.removals[0]!.acts.map((a) => a.kind), ['resume']);
});
