// What leaves the browser to try a certificate: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { hasPrivateKey, outgoing } from '../src/lib/certificate.ts';

const body = 'MIIBszCCAVmgAwIBAgIUAAAAAAAAAAAAAAAAAAAAAAAAAAAwCgYIKoZIzj0EAwIw';
const cert = (n = 1) => `-----BEGIN CERTIFICATE-----\n${body}\n-----END CERTIFICATE-----\n`.repeat(n);
const ed25519 = 'MC4CAQAwBQYDK2VwBCIEIAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA';

test('only the CERTIFICATE blocks leave, never the text pasted', () => {
  const pasted = `subject=CN=alice\nnotes that stay here\n${cert()}more notes\n`;
  assert.deepEqual(outgoing(pasted), { kind: 'certificate', certificate: cert() });
});

test('a private key, before or after a certificate, with or without its header, sends nothing', () => {
  const key = `-----BEGIN PRIVATE KEY-----\n${ed25519}\n-----END PRIVATE KEY-----\n`;
  for (const text of [key, cert() + key, key + cert(), key.toLowerCase(), '-----BEGIN ENCRYPTED PRIVATE KEY-----\nxx']) {
    assert.equal(hasPrivateKey(text), true);
    assert.deepEqual(outgoing(text), { kind: 'key' });
  }
});

test('the body of a key alone, on one line, is not taken for a name', () => {
  assert.deepEqual(outgoing(ed25519), { kind: 'missing' });
  assert.deepEqual(outgoing(ed25519.slice(0, 50) + '=='), { kind: 'missing' });
});

test('a line of a file of properties never goes, whatever it holds', () => {
  for (const text of [
    'ssl.key.password=hunter2hunter2',
    'ssl.keystore.password=changeit',
    `ssl.keystore.key=${ed25519}`,
    `ssl.keystore.key=MIGHAgEAMBMGByqGSM49AgEGCCqGSM49AwEHBG0wawIBAQQg${'A'.repeat(60)}`,
    'password=x',
    'sasl.jaas.config=org.apache.kafka.common.security.plain.PlainLoginModule required username="a" password="b";',
  ])
    assert.deepEqual(outgoing(text), { kind: 'missing' }, text);
});

test('the body of a key cut short, on several lines or of OpenSSH is not taken for a name', () => {
  const openssh = btoa('openssh-key-v1\0' + 'x'.repeat(40));
  for (const text of [ed25519.slice(0, 48), `${ed25519.slice(0, 32)}\n${ed25519.slice(32)}`, `${ed25519.slice(0, 32)}\\\n  ${ed25519.slice(32)}`, openssh, `CN=${ed25519}`, `O=Acme,CN=${ed25519}`])
    assert.deepEqual(outgoing(text), { kind: 'missing' }, text);
});

test('ten blocks at most, and Windows line ends are read', () => {
  const sent = outgoing(cert(12).replace(/\n/g, '\r\n'));
  assert.equal(sent.kind, 'certificate');
  assert.equal((sent as { certificate: string }).certificate.match(/BEGIN CERTIFICATE/g)?.length, 10);
  assert.ok(!(sent as { certificate: string }).certificate.includes('\r'));
});

test('a name is sent as it is, on one line', () => {
  assert.deepEqual(outgoing('  CN=alice,OU=Payments,O=Acme \n'), { kind: 'name', name: 'CN=alice,OU=Payments,O=Acme' });
  assert.deepEqual(outgoing('alice'), { kind: 'name', name: 'alice' });
  // Kafka writes the number of an attribute that it has no word for.
  const email = '1.2.840.113549.1.9.1=#1603614062,CN=alice';
  assert.deepEqual(outgoing(email), { kind: 'name', name: email });
  // Read as base64, these start with 0x30, as a key does: short, they are names all the same.
  for (const name of ['MCP', 'MARKETING', 'MAGASINPARIS']) assert.deepEqual(outgoing(name), { kind: 'name', name });
});

test('a block whose base64 is broken from its first characters is refused, without an exception', () => {
  const block = (body: string) => `-----BEGIN CERTIFICATE-----\n${body}\n-----END CERTIFICATE-----`;
  for (const body of ['MIID=XTCCAkWgAwIBAgIUQ2xhc3', '='.repeat(30), 'MII=']) assert.deepEqual(outgoing(block(body)), { kind: 'missing' }, body);
});

test('anything else is refused on the spot', () => {
  for (const text of ['', '   ', 'CN=a\nCN=b', 'CN=a\rCN=b', 'CN=', `${'A'.repeat(64)}==`, `${'A'.repeat(43)}=`, '1.2=', 'a/b', 'x'.repeat(65)])
    assert.deepEqual(outgoing(text), { kind: 'missing' }, text);
  // The format of OpenSSL with trust settings is told by its name: the refusal says how to write it otherwise.
  assert.deepEqual(outgoing('-----BEGIN TRUSTED CERTIFICATE-----\nxx\n-----END TRUSTED CERTIFICATE-----'), { kind: 'trusted' });
});

test('between two lines of certificate, only what starts as a certificate leaves', () => {
  const rsa = btoa('\x30\x82\x04\xa4\x02\x01\x00\x02\x82\x01\x01\x00' + 'x'.repeat(40));
  const pkcs8 = btoa('\x30\x82\x04\xbd\x02\x01\x00\x30\x0d\x06\x09' + 'x'.repeat(40));
  const ec = btoa('\x30\x77\x02\x01\x01\x04\x20' + 'x'.repeat(40));
  const encrypted = btoa('\x30\x82\x04\x10\x30\x4b\x06\x09' + 'x'.repeat(40));
  const block = (b: string) => `-----BEGIN CERTIFICATE-----\n${b}\n-----END CERTIFICATE-----\n`;
  for (const key of [rsa, pkcs8, ec, encrypted]) {
    assert.deepEqual(outgoing(block(key)), { kind: 'missing' });
    // A key between lines of certificate leaves nothing of itself; the certificate does.
    assert.deepEqual(outgoing(block(key) + cert()), { kind: 'certificate', certificate: cert().trimEnd() + '\n' });
  }
  // A certificate cut short, then the body of a key, then a whole certificate: the block does not run from the first BEGIN to the first END.
  const cut = `-----BEGIN CERTIFICATE-----\n${body}\n${rsa}\n`;
  assert.deepEqual(outgoing(cut + cert()), { kind: 'certificate', certificate: cert().trimEnd() + '\n' });
  // Anything but base64 between the lines.
  assert.deepEqual(outgoing(`-----BEGIN CERTIFICATE-----\n${body}\nnotes: keep\n-----END CERTIFICATE-----\n`), { kind: 'missing' });
});

test('a long name of capitals that only decodes to the first byte of a key is a name', () => {
  for (const name of ['MARKETING_CAMPAIGN_EVENTS_PRODUCTION_EUROPE_V2', 'MARKETING-CAMPAIGN-EVENTS-PRODUCTION-EUROPE']) assert.deepEqual(outgoing(name), { kind: 'name', name });
});

test('a topic whose name decodes to a sequence and an integer that is no version is a name, the start of a PKCS#12 of any length is a key', () => {
  // MEMC decodes to 30 43 02: a sequence, a valid length, an integer that is not a version.
  const name = 'MEMCACHED_INVALIDATION_EVENTS_PRODUCTION_EU';
  assert.deepEqual(outgoing(name), { kind: 'name', name });
  const pkcs12 = btoa('\x30\x80\x02\x01\x03\x30\x80\x06\x09\x2a\x86\x48\x86\xf7\x0d\x01\x07\x01\xa0\x80\x24\x80\x04\x82\x01\x00' + 'x'.repeat(20));
  assert.deepEqual(outgoing(pkcs12), { kind: 'missing' });
  assert.deepEqual(outgoing(pkcs12.slice(0, 40)), { kind: 'missing' });
});

test('a name of 40 letters and digits or more is a line of a key, not a name', () => {
  assert.deepEqual(outgoing('0123456789abcdef'.repeat(4)), { kind: 'missing' });
  assert.deepEqual(outgoing('a'.repeat(39)), { kind: 'name', name: 'a'.repeat(39) });
  assert.deepEqual(outgoing('partenaire-paiement-de-la-chaine-de-magasins'), { kind: 'name', name: 'partenaire-paiement-de-la-chaine-de-magasins' });
});
