// The sections at their default, the bootstrap boxes and what they advise: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { fr } from '../src/lib/i18n/settingsDefaults.ts';
import { defaultsAdvice, shown } from '../src/pages/settings/adviceDefaults.ts';
import { DEFAULTED, SKETCHES, bootRows, isDefaulted, signIn, span, tail } from '../src/pages/settings/defaults.ts';

const say = (key: string) => key;

test('every word of the four sketches is in the catalogue', () => {
  const words = fr as Record<string, string>;
  for (const key of DEFAULTED) {
    const s = SKETCHES[key];
    const used = [
      ...[...s.today, ...s.then].flatMap((f) => [f.from, f.to].filter(Boolean)),
      ...s.steps.flatMap((x) => [`settingsDefaults.${key}.step${x.id}`, `settingsDefaults.${key}.step${x.id}.items`]),
      ...s.end.flatMap((x) => [`settingsDefaults.end.${x.id}`, `settingsDefaults.${key}.end.${x.id}`]),
      ...s.facts.flat(),
      ...['sub', 'today', 'today.sub', 'then', 'then.sub', 'todo', ...(s.more ? ['more'] : [])].map((n) => `settingsDefaults.${key}.${n}`),
    ];
    for (const w of used) assert.ok(words[w], w);
  }
  assert.equal(isDefaulted('teams'), false);
});

test('nobody is told to set the rescue password ahead of time', () => {
  const rescue = (fr as Record<string, string>)['settingsDefaults.auth.ldap.rescue'];
  assert.equal(rescue, 'Si l’annuaire tombe, redémarrer avec `KONCIERGE_BOOTSTRAP_PASSWORD` : `admin` entre, super administrateur si `auth.super_admins` le nomme.');
  for (const w of Object.values(fr)) assert.ok(!/garde son mot de passe|aucun des deux/.test(w), w);
});

test('how people sign in: an unknown mode is read as local accounts', () => {
  assert.deepEqual(['local', 'oidc', 'none', 'ldap', undefined].map(signIn), ['local', 'oidc', 'none', 'ldap', 'local']);
});

test('every key of the bootstrap stands in a box or apart, a secret as set or not, the directory left to its section', () => {
  const { boxes, rest } = bootRows({
    path: '/etc/k.yaml',
    read_at: 1,
    server: { listen: ':1', data_dir: '/d', secrets_dir: '/s', tls: { enabled: false, cert_file: '' } },
    auth: { mode: 'local', super_admins: ['ops'], bootstrap_password: { set: false }, ldap: { url: 'x' } },
    later: { key: 3 },
  });
  assert.deepEqual(boxes.map((b) => b.rows.map((r) => r.path)), [
    ['server.listen', 'server.tls.enabled'],
    ['server.data_dir', 'server.secrets_dir'],
    ['auth.mode', 'auth.super_admins'],
    ['auth.bootstrap_password'],
  ]);
  assert.equal(boxes[3].rows[0].set, false);
  assert.deepEqual(rest.map((r) => r.path), ['server.tls.cert_file', 'later.key']);
});

test('durations and long paths', () => {
  assert.deepEqual([43200, 604800, 86400, 5400, 45].map(span), [[12, 'h'], [7, 'd'], [24, 'h'], [90, 'min'], [45, 's']]);
  assert.equal(tail('/srv/koncierge/demo-revue/data/secrets'), '…/data/secrets');
  assert.equal(tail('/var/lib/k'), '/var/lib/k');
});

test('the advice follows the panel open, and says nothing without one', () => {
  const o = {} as never;
  shown.now = () => null;
  assert.equal(defaultsAdvice(o, say), null);
  shown.now = () => ({ kind: 'default', key: 'masking' });
  assert.equal(defaultsAdvice(o, say)?.conseils[0].texte, 'settingsDefaults.masking.todo');
  shown.now = () => ({ kind: 'file', tls: false });
  assert.equal(defaultsAdvice(o, say)?.conseils[0].texte, 'settingsDefaults.file.todo.plain');
  shown.now = () => ({ kind: 'yaml', line: 8 });
  assert.equal(defaultsAdvice(o, say)?.niveau, 'bad');
  shown.now = () => null;
});
