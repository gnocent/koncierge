// What a task and a cause are said to be: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { advice, ageTone, outsideOf, taskWord } from '../src/lib/connectSay.ts';
import { en, fr } from '../src/lib/i18n/connectSay.ts';

const words = (catalogue: Record<string, string>) => ({ t: (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`) }) as never;
const FR = words(fr), EN = words(en);
const s3 = { system: 's3', place: 'shop-clicks' } as const;

const SAID: Record<string, string> = {
  unreadable_message: 'Lire le message refusé, corriger k.v, puis redémarrer la tâche 1.',
  schema_incompatible: 'Rendre le schéma du message compatible avec celui du registre, puis redémarrer la tâche 1.',
  message_too_large: 'Réduire le message ou relever la limite k.v, puis redémarrer la tâche 1.',
  plugin_missing: 'Installer le plugin sur le worker, ou corriger k.v, puis redémarrer la tâche 1.',
  topic_missing: 'Créer le topic, ou corriger k.v, puis redémarrer la tâche 1.',
  kafka_acl: 'Donner au connecteur le droit que Kafka refuse (ACL), puis redémarrer la tâche 1.',
  timeout: 'Vérifier que le système appelé répond à temps, puis redémarrer la tâche 1.',
  target_unreachable: 'Vérifier que shop-clicks répond et que le worker l’atteint, puis redémarrer la tâche 1.',
  target_auth: 'Corriger les identifiants refusés (k.v), puis redémarrer la tâche 1.',
  target_rejected: 'Lire le message refusé, corriger le message ou la cible, puis redémarrer la tâche 1.',
  invalid_config: 'Corriger k.v, puis redémarrer la tâche 1.',
  data_conversion: 'Lire le message refusé, corriger le type ou le convertisseur, puis redémarrer la tâche 1.',
  target_missing: 'Créer le compartiment shop-clicks, ou corriger k.v, puis redémarrer la tâche 1.',
};

test('one phrase a code, in both languages', () => {
  assert.equal(Object.keys(SAID).length, 13);
  for (const [code, said] of Object.entries(SAID)) {
    assert.equal(advice(code, 'k.v', s3, 1, FR), said, code);
    for (const setting of ['k.v', undefined]) {
      for (const w of [FR, EN]) assert.doesNotMatch(advice(code, setting, undefined, -1, w), /[?{}]/, code);
    }
    assert.match(advice(code, 'k.v', s3, 1, EN), /then restart task 1\.$/, code);
  }
});

test('what is not known is not named', () => {
  assert.equal(advice(undefined, undefined, undefined, 2, FR), 'Lire la trace de la tâche 2.');
  assert.equal(advice('from_a_newer_server', undefined, s3, undefined, FR), 'Lire la trace du connecteur.');
  assert.equal(advice('target_missing', undefined, { system: 's3' }, -1, FR), 'Créer le compartiment visé, puis redémarrer le connecteur.');
  assert.equal(advice('target_missing', undefined, { system: 'elasticsearch', place: 'es:9200' }, 0, FR), 'Créer l’index visé, puis redémarrer la tâche 0.');
  assert.equal(advice('target_unreachable', undefined, undefined, 0, FR), 'Vérifier que la cible répond et que le worker l’atteint, puis redémarrer la tâche 0.');
});

test('the words of a task and of the other end', () => {
  assert.deepEqual(['RUNNING', 'FAILED', 'PAUSED', 'STOPPED', 'UNASSIGNED', 'RESTARTING', 'NEW'].map((s) => taskWord(s, FR)), ['en marche', 'en échec', 'en pause', 'arrêtée', 'sans worker', 'redémarre', 'NEW']);
  assert.equal(outsideOf({ system: 'database' }, FR), 'Base de données');
  assert.equal(outsideOf(undefined, FR), null);
});

test('the tone of an age: amber from a minute, red from five, none for an age not known', () => {
  assert.deepEqual([0, 59_000, 60_000, 299_000, 300_000].map(ageTone), ['ok', 'ok', 'warn', 'warn', 'bad']);
  assert.equal(ageTone(undefined), null);
  assert.equal(ageTone(null), null);
});

test('the bubble of the rejects says whether they go on and who shares the queue', async () => {
  const { rejectsTip } = await import('../src/lib/connectSay.ts');
  const t = ((k: string, v: Record<string, unknown> = {}) => [k, ...Object.values(v)].join(' ')) as never;
  const q = { topic: 'd', read: true, in_1h: 40, in_24h: 128, hourly: [], stale: false, shared_with: [] as string[] };
  assert.equal(rejectsTip(q, { t }), 'clist.rejects.hour 40');
  assert.equal(rejectsTip({ ...q, in_1h: 0, shared_with: ['c/x'], shared_total: 3 }, { t }), 'clist.rejects.none · clist.rejects.shared c/x +2');
  assert.equal(rejectsTip({ ...q, in_24h: 0, in_1h: 0 }, { t }), undefined);
  assert.equal(rejectsTip({ ...q, stale: true }, { t }), undefined);
});
