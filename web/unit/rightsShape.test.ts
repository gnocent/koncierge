// Unit tests of the logic of the board of the rights of Koncierge: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { chosenCluster, column, columns, exportRows, grantedWords, homeOf, hurting, stateOf, todoOf, topline, zones } from '../src/pages/rights/shape.ts';
import { fr } from '../src/lib/i18n/rightsBoard.ts';
import type { ClusterRights, FunctionRights, RightNeed } from '../src/lib/api/platform.ts';
import type { Tr } from '../src/lib/fleetSummary.ts';

const cat = fr as Record<string, string>;
const fill = (s: string, v: Record<string, string | number> = {}) => s.replace(/\{(\w+)\}/g, (_, k) => String(v[k]));
const words: Tr = { t: (k, v) => fill(cat[k], v), tn: (k, n, v) => fill(cat[`${k}.${n <= 1 ? 'one' : 'other'}`], { ...v, n }) };

const need = (operation: string, resource: string, state: RightNeed['state'] = 'granted', name?: string): RightNeed => ({ operation, resource, state, name });
const fn = (id: string, ...needs: RightNeed[]): FunctionRights => ({ id, group: 'read', state: 'complete', needs });
const cluster = (id: string, counts: Partial<ClusterRights['counts']> = {}, o: Partial<ClusterRights> = {}): ClusterRights => ({
  id, name: id, actions: true, read_at: 1000, readable: true, groups_asked: 0, groups_total: 0, topics: 0,
  counts: { complete: 3, degraded: 0, closed: 0, unknown: 0, shut: 0, ...counts }, functions: [], missing: [], copy: [], rights: [], ...o,
});

test('a function is drawn under its own right, else the first it asks', () => {
  assert.equal(homeOf(fn('placement', need('Describe', 'Cluster'), need('Alter', 'Cluster')))!.operation, 'Alter');
  assert.equal(homeOf(fn('metadata', need('Describe', 'Topic')))!.operation, 'Describe');
  assert.equal(homeOf(fn('connect')), undefined);
});

test('rows are by resource; a named topic or an unknown resource is internal; a lacking right has its row', () => {
  const z = zones({
    functions: [
      fn('messages-produce', need('Write', 'Topic')),
      fn('metadata', need('Describe', 'Topic')),
      fn('offsets-stream', need('Read', 'Topic', 'granted', '__consumer_offsets')),
      fn('x', need('Describe', 'Widget')),
      fn('placement', need('Alter', 'Cluster'), need('AlterConfigs', 'Topic', 'missing'), need('Describe', 'Cluster')),
      fn('connect'),
    ],
  });
  assert.deepEqual(z.map((x) => [x.zone, x.rows.map((r) => r.key)]), [
    ['topics', ['Describe Topic', 'Write Topic', 'AlterConfigs Topic']],
    ['cluster', ['Alter Cluster']],
    ['internal', ['Describe Widget', 'Read __consumer_offsets']],
    ['none', ['']],
  ]);
});

test('the cluster read is that of the address, else the one that lacks the most', () => {
  const list = [cluster('a'), cluster('b', { degraded: 9 }), cluster('c', { closed: 1 })];
  assert.equal(chosenCluster(list, null)!.id, 'c');
  assert.equal(chosenCluster(list, 'a')!.id, 'a');
  assert.deepEqual(list.map(stateOf), ['open', 'bad', 'bad']);
  assert.equal(stateOf(cluster('d', {}, { read_at: 0 })), 'unread');
  assert.equal(stateOf(cluster('e', { shut: 2 })), 'readOnly');
});

test('in a crowd, those that lack are named and the one read with them; a search names what it finds', () => {
  const list = Array.from({ length: 12 }, (_, i) => cluster(`k${i}`, i < 2 ? { closed: 1 } : {}));
  assert.deepEqual(column(list, list[0], '').named.map((c) => c.id), ['k0', 'k1']);
  assert.deepEqual(column(list, list[7], '').named.map((c) => c.id), ['k0', 'k1', 'k7']);
  assert.equal(column(list, list[0], '').rest.length, 10);
  assert.deepEqual(column(list, list[0], 'k11').named.map((c) => c.id), ['k11']);
  assert.equal(column(list.slice(0, 7), list[0], '').rest.length, 0);
});

test('the verdict and the figures', () => {
  const c = cluster('a', { closed: 4, degraded: 7, complete: 24 }, { rights: [{ ...need('Alter', 'Cluster', 'missing'), functions: [] }] });
  const top = topline({ c, clusters: [c, cluster('b')], narrow: false, time: () => '13:00', words });
  assert.deepEqual(top.verdict, { niveau: 'bad', nom: '4 fonctions fermées', texte: 'faute de 1 droit Kafka' });
  assert.deepEqual(top.items.map((i) => i.valeur), ['7 en partie', '24 ouvertes', '1 sur 2', 'lu à 13:00']);
  const unread = topline({ c: cluster('b', {}, { read_at: 0 }), clusters: [], narrow: true, time: () => '', words });
  assert.equal(unread.verdict.niveau, 'mute');
  assert.equal(unread.items.at(-1)!.valeur, 'jamais lu');
});

test('a right that only serves what the configuration shut is not a lack', () => {
  const right = (operation: string, functions: string[]) => ({ operation, resource: 'Cluster', state: 'missing' as const, functions });
  const c = cluster('a', {}, { rights: [right('Alter', ['leaders']), right('Describe', ['groups'])], functions: [{ ...fn('leaders'), state: 'shut' }, { ...fn('groups'), state: 'closed' }] });
  assert.deepEqual(hurting(c).map((r) => r.operation), ['Describe']);
});

test('the table names every cluster up to five, then those that lack and the one read', () => {
  const few = [cluster('a'), cluster('b', { closed: 1 })];
  assert.deepEqual(columns(few, few[0]).named.map((c) => c.id), ['b', 'a']);
  const many = [cluster('a'), cluster('b', { closed: 1 }), cluster('c'), cluster('d'), cluster('e'), cluster('f')];
  const { named, rest } = columns(many, many[5]);
  assert.deepEqual([named.map((c) => c.id), rest.length], [['b', 'a', 'f'], 3]);
});

test('the export says every function of every cluster, and what it lacks', () => {
  const c = cluster('a', {}, { account: 'User:koncierge', functions: [{ ...fn('groups', need('Describe', 'Group', 'missing')), state: 'closed' }] });
  assert.deepEqual(exportRows([c], (id) => id), [{ cluster: 'a', function: 'groups', label: 'groups', group: 'read', state: 'closed', lacking: 'Describe Group' }]);
});

test('a function that could not be checked leaves no green, on the verdict, the column or the advice', () => {
  const unsure = cluster('a', { unknown: 2 });
  assert.equal(stateOf(unsure), 'unsure');
  assert.equal(stateOf(cluster('a', { shut: 1, unknown: 1 })), 'unsure');
  const top = topline({ c: unsure, clusters: [unsure, cluster('b')], narrow: false, time: () => '13:00', words });
  assert.deepEqual(top.verdict, { niveau: 'mute', nom: '2 fonctions pas vérifiées', texte: 'inconnu n’est pas un manque' });
  const lacking = top.items.find((i) => i.id === 'clusters')!;
  assert.deepEqual([lacking.valeur, lacking.libelle], ['1 sur 2', 'clusters pas vérifiés']);
  assert.match(todoOf(unsure, false, words, () => '', String), /pas vérifiées/);
  const mixed = [cluster('c', { closed: 1 }), unsure];
  assert.equal(topline({ c: mixed[0], clusters: mixed, narrow: false, time: () => '', words }).items.find((i) => i.id === 'clusters')!.valeur, '≥ 1 sur 2');
});

test('a failed reading, of the brokers or of the page, is neither green nor "nothing to do"', () => {
  const failed = cluster('a', {}, { err: 'boom' });
  assert.equal(stateOf(failed), 'unsure');
  const top = topline({ c: failed, clusters: [failed], narrow: false, time: () => '13:00', words });
  assert.equal(top.verdict.niveau, 'mute');
  assert.equal(top.items.at(-1)!.libelle, 'la dernière lecture a échoué');
  assert.equal(topline({ c: cluster('b'), clusters: [], narrow: false, time: () => '', stale: true, words }).verdict.niveau, 'mute');
  assert.match(todoOf(cluster('b'), true, words, () => '', String), /^Réessayer/);
  assert.match(todoOf(cluster('b', {}, { read_at: 0, err: 'boom' }), false, words, () => '', String), /^Revérifier/);
  for (const o of [{ read_at: 0 }, { read_at: 0, readable: false }]) assert.doesNotMatch(todoOf(cluster('b', {}, o), false, words, () => '', String), /^Rien\./);
});

test('a function closed by a refusal that no Kafka right explains is not "0 right" nor "nothing"', () => {
  const c = cluster('a', { closed: 1 }, { functions: [{ ...fn('connect'), state: 'closed' }] });
  assert.equal(topline({ c, clusters: [c], narrow: false, time: () => '', words }).verdict.texte, 'accès refusé');
  assert.equal(todoOf(c, false, words, () => '', (id) => id), 'Vérifier les identifiants REST du cluster, refusés : connect.');
});

test('the rights of the account are a floor while one is not known, and unsaid when none is', () => {
  const r = (operation: string, state: 'granted' | 'unknown') => ({ operation, resource: 'Cluster', state, functions: [] });
  assert.equal(grantedWords(cluster('a', {}, { rights: [r('Alter', 'granted'), r('Describe', 'unknown')] }), words), '≥ 1 droit');
  assert.equal(grantedWords(cluster('a', {}, { rights: [r('Describe', 'unknown')] }), words), 'droits inconnus');
  assert.equal(grantedWords(cluster('a', {}, { rights: [r('Alter', 'granted')] }), words), '1 droit');
});

test('a refusal of Connect or of the registry names the REST credentials, not the Kafka account', () => {
  const closed = (id: string): FunctionRights => ({ id, group: 'service', state: 'closed', needs: [] });
  const todo = (...functions: FunctionRights[]) => todoOf(cluster('a', { closed: functions.length }, { account: 'User:kc', functions }), false, words, () => '12:00', (id) => id);
  assert.equal(todo(closed('connect'), closed('registry')), 'Vérifier les identifiants REST du cluster, refusés : connect, registry.');
  assert.equal(todo(closed('metadata')), 'Ouvrir à User:kc l’accès refusé : metadata.');
  assert.equal(todo(closed('metadata'), closed('registry')), 'Ouvrir à User:kc l’accès refusé : metadata. Vérifier les identifiants REST du cluster, refusés : registry.');
});

test('a function closed by Connect or the registry is not said to lack a Kafka right', () => {
  const closed = (id: string): FunctionRights => ({ id, group: 'service', state: 'closed', needs: [] });
  const rights = [{ ...need('Alter', 'Cluster', 'missing'), functions: ['leaders'] }];
  const said = (c: ClusterRights, narrow = false) => topline({ c, clusters: [c], narrow, time: () => '', words });
  const rest = cluster('a', { closed: 2 }, { functions: [closed('connect'), closed('registry')] });
  assert.equal(said(rest).verdict.texte, 'accès refusé');
  assert.equal(said(rest).items.find((i) => i.id === 'clusters')!.libelle, 'clusters en manque');
  const mixed = cluster('a', { closed: 2 }, { rights, functions: [closed('leaders'), closed('connect')] });
  assert.equal(said(mixed).verdict.texte, 'faute de 1 droit Kafka, et accès REST refusé');
  const degraded = cluster('a', { closed: 1, degraded: 1 }, { rights, functions: [closed('connect'), { ...fn('leaders'), state: 'degraded' }] });
  assert.equal(said(degraded).verdict.texte, 'accès refusé');
});
