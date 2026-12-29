// The words of the alerts of the writes, in French and in English: the line of the list and the lines of the column on the right.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { prefs } = (await import(PREFS)) as { prefs: { lang: 'fr' | 'en' } };
const al = await import('../src/lib/writes/alertSaid.ts');
const { fr, en } = await import('../src/lib/i18n/writes.ts');

type Lang = 'fr' | 'en';
const CATALOGUES: Record<Lang, Record<string, string>> = { fr, en };

const words = (lang: Lang) => {
  prefs.lang = lang;
  const t = (key: string, vars: Record<string, string | number> = {}) => {
    prefs.lang = lang;
    return Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), CATALOGUES[lang][key] ?? `?${key}`);
  };
  return { t, tn: (key: string, n: number, vars: Record<string, string | number> = {}) => t(`${key}.${(lang === 'fr' ? n <= 1 : n === 1) ? 'one' : 'other'}`, { n, ...vars }) };
};

const NB = '\u00a0';
const alert = (more: Record<string, unknown> = {}) => ({ subject: 'slow_writes', total: 1, measures: [{ name: '5', what: 'metric', value: 48, unit: 'ms' }], ...more });
const facts = (step: string, waiting: number[] = []) => al.factsOf({ step, waiting, mean_ms: 48, usual_ms: 1.3 });
const LINES: Record<Lang, Record<string, string>> = {
  fr: { copies: `fait attendre 8 brokers, 48${NB}ms par écriture`, queue: `48${NB}ms par écriture, surtout en file d’attente`, leader: `48${NB}ms par écriture, surtout chez lui`, response: `48${NB}ms par écriture, surtout la réponse` },
  en: { copies: `makes 8 brokers wait, 48${NB}ms per write`, queue: `48${NB}ms per write, mostly in its queue`, leader: `48${NB}ms per write, mostly on its own side`, response: `48${NB}ms per write, mostly the response` },
};

for (const lang of ['fr', 'en'] as const) {
  test(`the line of a slow write says its step (${lang})`, () => {
    const w = words(lang);
    assert.equal(al.writeAlertLine(alert(), facts('copies', [1, 2, 3, 4, 9, 10, 11, 12]), w), LINES[lang].copies);
    for (const step of ['queue', 'leader', 'response']) assert.equal(al.writeAlertLine(alert(), facts(step), w), LINES[lang][step]);
  });
  test(`one broker waits, nobody is named, several objects, no time (${lang})`, () => {
    const w = words(lang);
    assert.match(al.writeAlertLine(alert(), facts('copies', [3]), w)!, lang === 'fr' ? /^fait attendre 1 broker,/ : /^makes 1 broker wait,/);
    assert.equal(al.writeAlertLine(alert(), facts('copies', []), w), lang === 'fr' ? `attend ses copies, 48${NB}ms par écriture` : `waits for its copies, 48${NB}ms per write`);
    // No cause said: the time may be another broker's, held by the 5 minutes of the return to calm.
    assert.equal(al.writeAlertLine(alert(), undefined, w), lang === 'fr' ? `48${NB}ms par écriture au dernier dépassement` : `48${NB}ms per write when last over the limit`);
    assert.equal(al.writeAlertLine(alert({ total: 5 }), facts('copies', [1, 2]), w), lang === 'fr' ? `5 brokers, 48${NB}ms au plus` : `5 brokers, 48${NB}ms at most`);
    assert.equal(al.writeAlertLine(alert({ measures: undefined }), facts('copies', [1]), w), null);
  });
  test(`the cause of the cluster is said of its broker only (${lang})`, () => {
    const w = words(lang);
    const own = lang === 'fr' ? `attend ses copies, 48${NB}ms par écriture` : `waits for its copies, 48${NB}ms per write`;
    const plain = lang === 'fr' ? `48${NB}ms par écriture au dernier dépassement` : `48${NB}ms per write when last over the limit`;
    // The cause is broker 7, the alert is about broker 5: the cause is not its story.
    assert.equal(al.factsOf({ broker: 7, step: 'queue', waiting: [1] }, 5), undefined);
    assert.equal(al.writeAlertLine(alert(), al.factsOf({ broker: 7, step: 'queue', waiting: [1] }, 5), w), plain);
    assert.deepEqual(al.factsOf({ broker: 5, step: 'queue', waiting: [] }, 5)?.broker, 5);
    // Nobody but itself waits: it waits for its copies.
    assert.equal(al.writeAlertLine(alert(), al.factsOf({ broker: 5, step: 'copies', waiting: [5] }, 5), w), own);
    // The route: the cause of another broker gives the step of this broker when it is slow, else nothing.
    const route = { cause: { broker: 7, step: 'queue', waiting: [1, 2] }, mean_ms: 48, brokers: [{ id: 5, state: 'slow', step: 'copies', since: 10 }, { id: 6, state: 'ok', step: 'queue' }] };
    assert.equal(al.factsOfRoute(route as never, 7)?.step, 'queue');
    const f = al.factsOfRoute(route as never, 5);
    assert.deepEqual([f?.broker, f?.step, f?.waiting, f?.since], [5, 'copies', [], 10]);
    assert.equal(al.writeAlertLine(alert(), f, w), own);
    assert.equal(al.factsOfRoute(route as never, 6), undefined);
    assert.equal(al.brokerOf('5'), 5);
    assert.equal(al.brokerOf('5', 3), undefined);
  });
  test(`the producers throttled (${lang})`, () => {
    const w = words(lang);
    const a = alert({ subject: 'writes_throttled', measures: [{ name: '5', what: 'metric', value: 240, unit: 'ms' }] });
    assert.equal(al.writeAlertLine(a, undefined, w), lang === 'fr' ? `producteurs bridés, 240${NB}ms par écriture` : `producers throttled, 240${NB}ms per write`);
  });
  test(`the lines of the column on the right (${lang})`, () => {
    const w = words(lang);
    const r = al.writeAlertRows(alert(), facts('copies', [12, 1, 2, 9]), w);
    assert.deepEqual(r.head.map((x) => x.testid), ['alert-write-step', 'alert-write-ms', 'alert-write-usual']);
    assert.equal(r.head[0].value, lang === 'fr' ? 'ses copies' : 'its copies');
    assert.equal(r.head[2].value, `1,3${NB}ms`.replace(',', lang === 'fr' ? ',' : '.'));
    assert.equal(r.tail[0].value, '1, 2, 9, 12');
    // Without a step nor a habit, only the time; the queue names nobody.
    assert.deepEqual(al.writeAlertRows(alert(), undefined, w).head.map((x) => x.testid), ['alert-write-ms']);
    assert.equal(al.writeAlertRows(alert(), facts('queue'), w).tail.length, 0);
    assert.deepEqual(al.writeAlertRows(alert({ subject: 'writes_throttled' }), undefined, w).head.map((x) => x.testid), ['alert-write-ms']);
  });
}
test('the alerts of the writes are those of the two thresholds', () => {
  assert.ok(al.isWriteAlert({ kind: 'rule_crossed', subject: 'slow_writes' }));
  assert.ok(al.isWriteAlert({ kind: 'rule_crossed', subject: 'writes_throttled' }));
  assert.ok(!al.isWriteAlert({ kind: 'rule_crossed', subject: 'mine' }));
  assert.ok(!al.isWriteAlert({ kind: 'disk_full', subject: 'slow_writes' }));
});
