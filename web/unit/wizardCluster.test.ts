// The link `#c=` of the tool add_cluster and the assistant: what the tool puts in the link comes out identical. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { clusterBody, fromCluster, namesSecretFile, newMetricsForm, newSecurityForm, rightsVerdict } from '../src/components/wizard/cluster.ts';

const link = (c: unknown) => '#c=' + Buffer.from(JSON.stringify(c)).toString('base64url');

function roundTrip(c: Record<string, unknown>) {
  const p = fromCluster(link(c));
  assert.ok(p);
  assert.deepEqual(p.ignored, []);
  const back = clusterBody(p.addresses, p.security, { name: p.name, metrics: p.metrics, environment: p.environment, principal: p.principal, sim: p.sim });
  assert.deepEqual(back, c);
}

test('a cluster with Java stores, environment, principal and a metrics agent comes out identical', () => {
  roundTrip({
    name: 'Prod Paris',
    environment: 'production',
    bootstrap: ['k1:9093', 'k2:9093'],
    principal: 'User:CN=koncierge',
    tls: { enabled: true, truststore_file: '/s/trust.jks', truststore_password_file: '/s/trust.pw', keystore_file: '/s/ks.p12', keystore_password_file: '/s/ks.pw', skip_hostname_verify: true },
    metrics: { source: 'prometheus', port: 7071, brokers: { '1': 'h1:7072' }, path: '/m', scheme: 'https', username: 'u', password_file: '/s/m.pw', tls: { ca_file: '/s/ca.pem' } },
  });
});

test('sasl over tls and mtls with PEM files come out identical', () => {
  roundTrip({ bootstrap: ['k:9093'], tls: { enabled: true, ca_file: '/s/ca.pem' }, sasl: { mechanism: 'SCRAM-SHA-256', username: 'kc', password_file: '/s/p' } });
  roundTrip({ bootstrap: ['k:9093'], tls: { enabled: true, ca_file: '/s/ca.pem', cert_file: '/s/c.pem', key_file: '/s/k.pem' } });
});

test('a name and a sim open the assistant in demo, filled', () => {
  const p = fromCluster(link({ name: 'Démo', sim: 'small' }));
  assert.ok(p);
  assert.equal(p.sim, 'small');
  assert.equal(p.name, 'Démo');
  assert.deepEqual(p.addresses, []);
  roundTrip({ name: 'Démo', sim: 'small' });
});

test('what the assistant does not take over is reported, not lost in silence', () => {
  const p = fromCluster(link({ bootstrap: ['k:9092'], schema_registry: { urls: ['x'] }, tls: { enabled: true, foo: 1 }, sasl: { mechanism: 'PLAIN', username: 'u', cert_file: 'x' } }));
  assert.ok(p);
  assert.deepEqual(p.ignored.sort(), ['sasl.cert_file', 'schema_registry', 'tls.foo']);
  assert.equal(fromCluster(link({ name: 'x' })), null);
});

test('a CA alone is not a secret, a key or a password file is', () => {
  const s = { ...newSecurityForm(), mode: 'tls' as const, ca: '/s/ca.pem' };
  assert.equal(namesSecretFile(s), false);
  assert.equal(namesSecretFile({ ...s, mode: 'mtls', cert: '/s/c.pem' }), false);
  assert.equal(namesSecretFile({ ...s, mode: 'mtls', key: '/s/k.pem' }), true);
  assert.equal(namesSecretFile({ ...s, mode: 'sasl', passwordFile: '/s/p' }), true);
  assert.equal(namesSecretFile({ ...s, mode: 'sasl', saslTls: true }), false);
  assert.deepEqual(clusterBody(['a:1'], newSecurityForm(), { metrics: newMetricsForm() }), { bootstrap: ['a:1'] });
});

test('the verdict of the rights follows the seventh tile', () => {
  assert.equal(rightsVerdict('ok'), 'wizard.rights.allOk');
  assert.equal(rightsVerdict(null), 'wizard.rights.allOk');
  assert.equal(rightsVerdict('missing'), 'wizard.rights.exceptMessages');
  assert.equal(rightsVerdict('partial'), 'wizard.rights.exceptSome');
  assert.equal(rightsVerdict('none'), 'wizard.rights.messagesNotTried');
  assert.equal(rightsVerdict('unknown'), 'wizard.rights.messagesNotTried');
});
