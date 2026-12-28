// The head of the Flow tab of a connector: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Connector } from '../src/lib/api/ecosystem.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { flowTop } = await import('../src/pages/connector/flow/top.ts');
const { topline } = await import('../src/pages/connector/top.ts');
const flowWords = await import('../src/lib/i18n/connectorFlow.ts');
const sheetWords = await import('../src/lib/i18n/connectorSheet.ts');

const speak = (lang: 'fr' | 'en') => {
  const all: Record<string, string> = { ...sheetWords[lang], ...flowWords[lang] };
  const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), all[key] ?? `?${key}`);
  return { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) } as never;
};
const reader = (group: string, health = 'ok', own = false) => ({ group, health, own });
const flow = (more: object = {}) => ({ topic: 't', read: true, rate: 100, sink: { read: true, lag: 10, read_rate: 90, at: 1 }, ...more });
const connector = (more: object = {}) => ({ type: 'sink', state: 'RUNNING', behind_ms: 0, outside: { system: 's3' }, tasks: [{ id: 0, state: 'RUNNING' }], failures_7d: 0, flows: [flow()], ...more }) as unknown as Connector;
const source = (...flows: object[]) => connector({ type: 'source', behind_ms: undefined, flows: flows.map((f, i) => ({ topic: `t${i}`, read: true, rate: 5, ...f })) });

const stopped = [flow({ sink: { read: true, lag: 10, read_rate: 0, at: 1 } })];
const failure = { tasks: [{ id: 0, state: 'FAILED' }], failed_since: 1000 };
// Every line of the table of the verdicts: the connector, the level, the words.
const cases: [Connector, string, string][] = [
  [connector({ ...failure, flows: stopped }), 'bad', 'S3 ne reçoit rien'],
  [{ ...source({ rate: 0 }), ...failure } as Connector, 'bad', 'Il n’écrit plus'],
  [connector(failure), 'bad', 'En échec depuis 00:00'],
  [connector({ state: 'PAUSED' }), 'warn', 'En pause'],
  [connector({ state: 'ODD' }), 'note', 'ODD'],
  [connector({ first_loss: { lost: true, topic: 't' } }), 'bad', 'Amazon S3 a perdu des messages'],
  [connector({ behind_ms: 90_000, flows: stopped }), 'warn', 'Amazon S3 ne reçoit rien'],
  [connector({ behind_ms: 400_000 }), 'bad', 'Amazon S3 a '],
  [connector({ flows: [] }), 'note', 'Amazon S3 reçoit : pas connu'],
  [connector({ behind_ms: undefined }), 'note', '10 non lus, leur âge'],
  [connector(), 'ok', 'Amazon S3 reçoit tout'],
  [source({ no_reader: true }), 'note', 'Personne ne lit ce qu’il écrit'],
  [source({ no_reader: true }, { readers: [reader('g')] }), 'note', 'Personne ne lit 1 de ses topics'],
  [source({ readers: [reader('g', 'warn')] }), 'warn', '1 lecteur en retard'],
  [source({ readers: [reader('g')] }), 'ok', 'Ce qu’il écrit est lu'],
  [source({ readers: [reader('g')] }, {}), 'note', 'Ses lecteurs ne sont pas tous connus'],
];

test('each verdict, never greener than the head of the connector; every key is in both languages', () => {
  const grade: Record<string, number> = { ok: 0, note: 1, warn: 2, bad: 3 };
  for (const [c, niveau, nom] of cases) {
    const args = { connector: c, now: 2000, words: speak('fr') };
    const out = flowTop(args);
    assert.deepEqual([out.verdict.niveau, out.verdict.nom.startsWith(nom)], [niveau, true], `${nom}: ${out.verdict.nom}`);
    const head = topline(args).verdict.niveau;
    assert.ok(head === 'ok' || grade[out.verdict.niveau] >= grade[head], `${nom}: greener than ${head}`);
    for (const lang of ['fr', 'en'] as const) assert.doesNotMatch(JSON.stringify(flowTop({ ...args, words: speak(lang) })), /\?c(flow|sheet)\./);
  }
});

const figures = (c: Connector) => flowTop({ connector: c, now: 2000, words: speak('fr') }).items.map((i) => [i.id, i.valeur, i.niveau ?? null]);

test('before losing some: the time left, red under a day; without a date, why', () => {
  const loss = (first_loss?: object, more: object = {}) => figures(connector({ first_loss, ...more }))[1];
  assert.equal(loss({ ms: 3_600_000 })[2], 'bad');
  assert.equal(loss({ ms: 500_000_000 })[2], null);
  assert.equal(loss({ reason: 'no_retention' })[1], 'jamais');
  assert.equal(loss({ reason: 'no_retention', bytes_too: true })[1], 'pas de date');
  assert.equal(loss({ reason: 'unread' })[1], '–');
  assert.equal(loss(undefined)[1], '–');
});

test('what is not measured is a dash, never 0, never up to date', () => {
  assert.deepEqual(figures(connector()).slice(3).map((f) => f[1]), ['–', '–']);
  assert.deepEqual(figures(source({})).map((f) => [f[0], f[1]]), [['rate', '5 msg/s'], ['kept', '–'], ['topics', '1 topic']]);
});

test('at a past date the row is that of the other tabs', () => {
  const args = { connector: connector(), now: 2000, past: true, words: speak('fr') };
  assert.deepEqual(flowTop(args), topline(args));
});
