// The verdict and the figures at the head of the list of the connectors: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { ConnectCluster, ConnectTotals } from '../src/lib/api/ecosystem.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { lateOf, topline } = await import('../src/pages/connect/top.ts');
const { fr, en } = await import('../src/lib/i18n/connectList.ts');
const said = await import('../src/lib/i18n/ecosystem.ts');
const sheet = await import('../src/lib/i18n/connectorSheet.ts');

const words = (catalogue: Record<string, string>) => {
  const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
  return { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;
};
const FR = words({ ...said.fr, ...sheet.fr, ...fr }), EN = words({ ...said.en, ...sheet.en, ...en });

const NOW = 20_000 * 86_400 + 12 * 3600;
const since = (NOW - 3600) * 1000;
const cluster = (more: Partial<ConnectCluster> = {}): ConnectCluster => ({ name: 'main', version: '3.9.0', reachable: true, connectors: 3, failed: 0, at: (NOW - 600) * 1000, ...more });
const totals = (more: Partial<ConnectTotals> = {}): ConnectTotals => ({ connectors: 3, tasks: 5, tasks_running: 5, paused: 0, workers: 2, workers_failed: 0, lag: 120, lag_unread: 0, worst: { connect: 'main', name: 's3', lag: 120, behind_ms: 0 }, running: (more.connectors ?? 3) - (more.paused ?? 0), ...more });
const top = (o: Partial<ConnectTotals> = {}, clusters = [cluster()], w = FR) => topline({ totals: totals(o), clusters, now: NOW, words: w });
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');
type Top = ReturnType<typeof top>;
const verdict = (r: Top) => [r.verdict.niveau, r.verdict.nom, plain(r.verdict.texte)];
const tiles = (r: Top) => r.items.map((i) => [i.id, plain(i.valeur), plain(i.libelle), i.niveau]);
const failed = (n: number, more = {}) => ({ tasks_running: 5 - n, workers_failed: 1, failed: { n, connect: 'main', name: 's3', since, ...more } });

test('one failed: its name and since when', () => {
  const r = top({ ...failed(1), lag: 93_000_000, worst: { connect: 'main', name: 's3', lag: 93_000_000, behind_ms: 7_200_000 } });
  assert.deepEqual(verdict(r), ['bad', '1 connecteur sur 3 en échec', 's3, depuis 11:00']);
  assert.deepEqual(tiles(r), [
    ['tasks', '4 tâches sur 5', 'en marche', undefined],
    ['lag', '93 M non lus', 'dont 93 M pour s3', 'bad'],
    ['workers', '2 workers', 'Connect 3.9.0, répond', undefined],
  ]);
  assert.deepEqual(r.axes, { connector: '1 sur 3', worker: '1 sur 2' });
  assert.equal(r.items[0].testid, 'connect-top-tasks');
});

test('failed already at the first reading: at least since', () => {
  assert.equal(top(failed(1, { since_at_least: true })).verdict.texte, 's3, au moins depuis 11:00');
  assert.equal(top(failed(1, { since: undefined })).verdict.texte, 'une tâche au moins ne tourne plus');
});

test('several failed', () => {
  assert.deepEqual(verdict(top(failed(2))), ['bad', '2 connecteurs sur 3 en échec', 'une tâche au moins ne tourne plus']);
});

test('none failed: how many run, the paused ones apart', () => {
  const r = top();
  assert.deepEqual(verdict(r), ['ok', '3 connecteurs tournent', 'aucune tâche en échec']);
  assert.deepEqual(tiles(r)[1], ['lag', '120 non lus', 'par les connecteurs sink', undefined]);
  assert.deepEqual(r.axes, { connector: '0 sur 3', worker: '0 sur 2' });
  const paused = top({ paused: 1 });
  assert.deepEqual([paused.verdict.nom, tiles(paused)[0][2]], ['2 connecteurs tournent', 'en marche, 1 connecteur en pause']);
  assert.deepEqual(verdict(top({ paused: 3 })).slice(0, 2), ['note', '3 connecteurs en pause']);
  // A stopped one does not run.
  assert.deepEqual(verdict(top({ running: 2 })).slice(0, 2), ['ok', '2 connecteurs tournent']);
  assert.deepEqual(verdict(top({ running: 0, paused: 1 })).slice(0, 2), ['note', 'Aucun connecteur ne tourne']);
  assert.deepEqual(verdict(top({ connectors: 0 })).slice(0, 2), ['mute', 'Aucun connecteur']);
});

test('a Connect that does not answer is said first, with since when', () => {
  const mute = cluster({ name: 'edge', reachable: false, reason: 'unreachable' });
  const r = top({}, [cluster(), mute]);
  assert.deepEqual(verdict(r), ['bad', 'edge ne répond pas depuis 11:50', 'ses connecteurs sont ceux de sa dernière lecture']);
  assert.deepEqual(tiles(r)[2], ['workers', '2 workers', '1 Connect sur 2 ne répond pas', 'bad']);
  assert.equal(r.items[2].bulle, 'edge : ne répond pas');
  assert.equal(top(failed(1), [mute]).verdict.texte, '1 connecteur en échec');
  const never = top({ workers: 0, connectors: 0, tasks: 0, tasks_running: 0 }, [cluster({ reachable: false, at: 0 })]);
  assert.deepEqual([never.verdict.nom, never.verdict.texte, never.items[2].valeur, never.items[2].indisponible], ['main ne répond pas', 'jamais lu', '–', true]);
  // The first reading under way is not a silence.
  assert.equal(top({}, [cluster({ reachable: false, reading: true, at: 0 })]).verdict.niveau, 'ok');
});

test('a lag not known is a dash, never 0; an age not known leaves the number plain', () => {
  const unread = top({ lag: undefined, worst: undefined, lag_unread: 2 }).items[1];
  assert.deepEqual([unread.valeur, unread.indisponible, unread.bulle], ['–', true, 'le retard des connecteurs sink n’est pas lu']);
  assert.equal(top({ lag: undefined, worst: undefined }).items[1].bulle, 'aucun connecteur sink');
  const partly = top({ lag_unread: 1, lag: 20_000, worst: { connect: 'main', name: 's3', lag: 20_000 } }).items[1];
  assert.deepEqual([plain(partly.libelle), partly.niveau], ['dont 20 k pour s3 · 1 sink sans retard connu', undefined]);
});

test('what waits for a worker or restarts is amber, never « nothing wrong »', () => {
  const r = top({ running: 2, unassigned: 1, tasks_running: 4, tasks_unassigned: 1 });
  assert.deepEqual(verdict(r), ['warn', '1 connecteur sans worker', 'aucune tâche en échec']);
  assert.deepEqual(tiles(r)[0], ['tasks', '4 tâches sur 5', 'en marche, 1 sans worker', 'warn']);
  assert.deepEqual(verdict(top({ running: 1, restarting: 2, tasks_restarting: 2 })).slice(0, 2), ['warn', '2 connecteurs en redémarrage']);
});

test('the colour of the unread is that of the worst age, not of the sink with the most', () => {
  assert.equal(top({ behind_ms: 10_800_000 }).items[1].niveau, 'bad');
});

test('English says it all', () => {
  for (const r of [top(failed(1), [cluster()], EN), top({}, [cluster({ reachable: false })], EN), top({ lag: undefined, paused: 1 }, [cluster(), cluster({ name: 'b' })], EN)]) {
    assert.doesNotMatch(JSON.stringify(r), /\?(clist|connect)\.|\{\w+\}/);
  }
});

test('short of room, the figures say less and their bubble says the rest', () => {
  const totals = { connectors: 2, tasks: 2, tasks_running: 1, paused: 1, workers: 1, workers_failed: 0, lag: 20_000, lag_unread: 1, worst: { connect: 'main', name: 's3', lag: 20_000 } };
  const r = topline({ totals: totals as never, clusters: [cluster()], now: NOW, narrow: true, words: FR });
  const [tasks, lag] = r.items;
  assert.deepEqual([tasks.libelle, tasks.bulle, plain(lag.libelle), plain(lag.bulle)], ['en marche, 1 en pause', 'en marche, 1 connecteur en pause', '1 sink sans retard connu', 'dont 20 k pour s3 · 1 sink sans retard connu']);
});

test('green is for a reading of now where every connector has a task', () => {
  const of = (more: object) => topline({ totals: totals(), clusters: [cluster()], now: NOW, words: FR, ...more }).verdict;
  const none = of({ totals: totals({ no_task: 1 }) });
  assert.deepEqual([none.niveau, none.nom], ['warn', '1 connecteur sans tâche']);
  assert.deepEqual([of({ past: true }).niveau, of({ past: true }).nom], ['mute', 'État pas su à cette date']);
  assert.deepEqual([of({ read: NOW - 3600 }).niveau, plain(of({ read: NOW - 3600 }).nom)], ['note', 'Lu à 11:00']);
});

test('a sink that is late: the list says it as its sheet does, never « all well »', () => {
  assert.deepEqual(verdict(top({ behind_ms: 7_200_000 })), ['bad', 'En retard', 'le plus ancien : 2 h 00']);
  assert.equal(top({ behind_ms: 90_000 }).verdict.niveau, 'warn');
  assert.equal(top({ behind_ms: 0 }).verdict.niveau, 'ok');
  const unread = top({ behind_ms: 0, lag_unread: 1 }).verdict;
  assert.deepEqual([unread.niveau, unread.texte], ['mute', '1 sink sans retard connu']);
  assert.equal(lateOf(totals({ behind_ms: 7_200_000 })), 'bad');
  assert.equal(lateOf(totals({ behind_ms: 7_200_000, running: 0, paused: 3 })), null);
});

test('the pill, the verdict and the advice judge alike', () => {
  const unread = top({ behind_ms: 0, lag_unread: 1 });
  assert.deepEqual([unread.pill.niveau, unread.pill.texte, unread.calm], ['mute', unread.verdict.nom, false]);
  // A known red is not hidden by the amber of a connector with no task.
  const late = top({ behind_ms: 7_200_000, no_task: 1 });
  assert.deepEqual([late.verdict.niveau, late.pill.niveau, late.pill.texte, late.calm], ['bad', 'bad', 'En retard', false]);
  const ok = top();
  assert.deepEqual([ok.pill.niveau, ok.pill.texte, ok.calm], ['ok', ok.verdict.nom, true]);
  assert.deepEqual([top({ paused: 3 }).pill.niveau, top({ paused: 3 }).calm], ['mute', true]);
  // The count of the failed ones keeps its own words.
  assert.equal(top(failed(1)).pill.texte, '1 connecteur en échec');
  assert.equal(top({}, [cluster({ reachable: false })]).pill.texte, '1 cluster Connect ne répond pas');
});
