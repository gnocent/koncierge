// The link `#c=` of the tool add_cluster and the assistant: what the tool puts in the link comes out identical. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { clusterBody, fromCluster, namesSecretFile, newMetricsForm, newSecurityForm, portMissing, portOf, rightsVerdict } from '../src/components/wizard/cluster.ts';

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

test('a port that is typed goes in a line to copy only when it is one', () => {
  assert.deepEqual(['9404', 8778, '', '0', '-5', '99999', '8778.5', 'x', undefined, true].map(portOf), [9404, 8778, null, null, null, null, null, null, null, null]);
});

test('agents chosen without a port that can be read keep the step, and never reach the server', () => {
  const metrics = (port: string, more = {}) => ({ ...newMetricsForm(), source: 'prometheus' as const, port, ...more });
  assert.deepEqual(['', '99999', '8778.5', '9404'].map((p) => portMissing(metrics(p))), [true, true, true, false]);
  assert.equal(portMissing(newMetricsForm()), false);
  assert.equal(portMissing(metrics('', { sim: true })), false);
  const sent = (port: string) => clusterBody(['k:9092'], newSecurityForm(), { metrics: metrics(port) }).metrics;
  assert.equal(sent('99999'), undefined);
  assert.deepEqual(sent('9404'), { source: 'prometheus', port: 9404 });
});

test('the mechanism of a link is read whatever its case', () => {
  const p = fromCluster(link({ bootstrap: ['k:9092'], sasl: { mechanism: 'scram-sha-512', username: 'u' } }));
  assert.equal(p!.security.mechanism, 'SCRAM-SHA-512');
});

test('the port of the metrics is a whole number, or is not taken over: it goes in a line to copy', () => {
  const port = (v: unknown) => {
    const p = fromCluster(link({ bootstrap: ['k:9092'], metrics: { source: 'jolokia', port: v } }));
    assert.ok(p);
    return [p.metrics.port, p.ignored];
  };
  assert.deepEqual(port(8778), ['8778', []]);
  assert.deepEqual(port('8778'), ['8778', []]);
  assert.deepEqual(port(undefined), ['', []]);
  for (const odd of ['8778"; id #', 0.5, -1, 65536, '$(id)', {}]) assert.deepEqual(port(odd), ['', ['metrics.port']], String(odd));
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
