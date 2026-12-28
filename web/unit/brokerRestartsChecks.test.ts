// The four checks beside « why it can stop »: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { RestartReady } from '../src/lib/api/operations';
import { checks, type Words } from '../src/pages/broker/restarts/checks.ts';

const words = { t: (k: string) => k, tn: (k: string) => k, num: String, clock: String, reason: (c: string) => c } as unknown as Words;
const placed = Array.from({ length: 6 }, (_, i) => ({ id: i + 1, rack: `r${i % 3}`, machine: `m${i}` }));
const ready = (more: Partial<RestartReady> = {}, counts: RestartReady['ready']['counts'] = {}, reasons: string[] = []): RestartReady => ({ unit: '1', kind: 'broker', brokers: [1], at: 9, ready: { verdict: 'yes', reasons, quorum: 'kept', counts }, ...more });
const of = (r: RestartReady) => Object.fromEntries(checks(r, placed, words).cards.map((c) => [c.id, c]));

test('what is not said is never a tick', () => {
  const got = of(ready({ ready: { verdict: 'unknown', reasons: [], quorum: 'kept', counts: {} } }));
  assert.deepEqual(Object.values(got).map((c) => c.level), ['mute', 'mute', 'mute', 'mute']);
});

test('one copy left, or copies on one machine, is not a tick', () => {
  assert.equal(of(ready({ margin: { left: 1, min: 1, factor: 2 } })).margin.level, 'warn');
  const mercy = of(ready({ margin: { left: 2, min: 2, factor: 3 } }, { at_mercy: 4 }, ['at_mercy'])).margin;
  assert.deepEqual([mercy.level, mercy.text, mercy.facts.map((f) => f.code)], ['warn', 'brst.check.mercy', ['at_mercy']]);
  assert.equal(of(ready({ margin: { left: 1, min: 2, factor: 3 } })).margin.level, 'bad');
});

test('the controller, the voters and the stopped brokers', () => {
  const got = of(ready({ last: true, quorum: { voters: [1, 2, 3], left: [2], unknown: [3], need: 2 }, stopped: [{ broker: 4 }] }));
  assert.equal(got.controller.level, 'warn');
  assert.deepEqual(got.quorum.voters!.map((v) => v.state), ['off', 'kept', 'unknown']);
  assert.equal(got.quorum.level, 'mute');
  assert.equal(got.stopped.level, 'bad');
  assert.deepEqual(got.stopped.others!.filter((b) => b.off).map((b) => b.id), [4]);
});

test('the reasons no card says, and the coordinators, are notes', () => {
  const { notes } = checks(ready({}, { group_coordinators: 3 }, ['reassigning', 'under_min']), placed, words);
  assert.deepEqual(notes.map((n) => n.id), ['reassigning', 'coordinators']);
});
