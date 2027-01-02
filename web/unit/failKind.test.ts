// Unit tests of the kind that the step Security reads in a failed connection: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { failKind } from '../src/components/wizard/failKind.ts';

test('an unknown name and a missing route are unreachable, not « other »', () => {
  assert.equal(failKind({ cause: 'dial tcp: lookup kafka-1.paris.example: no such host' }), 'unreachable');
  assert.equal(failKind({ cause: 'dial tcp 10.0.0.4:9092: connect: no route to host' }), 'unreachable');
  assert.equal(failKind({ cause: 'dial tcp 10.0.0.4:9092: connect: network is unreachable' }), 'unreachable');
  assert.equal(failKind({ cause: 'dial tcp 10.0.0.4:9092: connect: connection refused' }), 'refused');
});

test('TLS is read before SASL, and the kind given by the server wins', () => {
  assert.equal(failKind({ cause: 'x509: certificate signed by unknown authority (sasl-kafka.example)' }), 'tls');
  assert.equal(failKind({ cause: 'SASL authentication failed' }), 'sasl');
  assert.equal(failKind({ kind: 'unreachable', cause: 'timeout' }), 'unreachable');
  assert.equal(failKind({ cause: 'i/o timeout' }), 'timeout');
  assert.equal(failKind({}), 'other');
});
