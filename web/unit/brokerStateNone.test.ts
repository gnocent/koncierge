import { test } from 'node:test';
import assert from 'node:assert/strict';
import { brokerState, type BrokerFacts } from '../src/lib/physique/state.ts';

const calm: BrokerFacts = { past: false, fenced: false, lost: false, level: { state: 'ok' } };
const ids = (f: BrokerFacts) => brokerState(f, (k) => k).conseils?.map((c) => c.texteTestid);

test('the reading gives banners only: what to do is the server’s, and « nothing to do » is never made here', () => {
  assert.deepEqual(ids(calm), []);
  assert.deepEqual(ids({ ...calm, level: undefined }), []);
  assert.deepEqual(ids({ ...calm, level: { state: 'warn', cause: 'replicas_out_of_isr' } }), []);
  assert.deepEqual(ids({ ...calm, lost: true }), ['broker-lost']);
});
