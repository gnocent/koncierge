// Unit tests of the plain-language description of a dashboard block (fr and en): `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { agreement, describe, lowerFirst, titleOf, type Tr } from '../src/lib/dashboardDescribe.ts';
import { en, fr } from '../src/lib/i18n/dashboard.ts';
import type { DashboardBlock } from '../src/lib/api/dashboard.ts';

const mk = (cat: Record<string, string>): Tr => ({
  t: (k, v = {}) => (cat[k] ?? k).replace(/\{(\w+)\}/g, (_, n) => String(v[n])),
});
const TR = mk(fr);
const TEN = mk(en);
const block = (x: Partial<DashboardBlock>): DashboardBlock => ({
  id: 'b', form: 'line', title: '', w: 6, h: 4, clusters: ['prod-paris'], object: 'group',
  selection: { mode: 'names', names: ['billing-service'] }, measure: 'group_lag', reduce: 'each', window: '24h', ...x,
});
const readers = { mode: 'readers', of: { mode: 'pattern', pattern: 'orders.*' } } as const;

test('title of a top 3 proposal by group_lag', () => {
  const b = block({ form: 'bars', selection: { mode: 'top', n: 3, by: 'group_lag' }, window: 'now' });
  assert.equal(titleOf(b, TR), 'Les 3 consumer groups au plus fort retard');
});

test('a title the block has is kept', () => {
  assert.equal(titleOf(block({ title: 'Mon titre' }), TR), 'Mon titre');
});

test('line: readers of orders.*, one series per group, 24 h', () => {
  assert.equal(describe(block({ selection: readers }), TR), 'Retard en messages · consumer groups lecteurs de orders.* · une série par groupe · 24 h');
});

test('bars: ranked', () => {
  const b = block({ form: 'bars', object: 'topic', measure: 'topic_size', selection: { mode: 'pattern', pattern: 'orders.*' }, window: 'now' });
  assert.equal(describe(b, TR), 'Taille sur disque · topics orders.* · classés · maintenant');
});

test('flow of orders.*', () => {
  const b = block({ form: 'flow', object: 'topic', selection: { mode: 'pattern', pattern: 'orders.*' }, window: 'now' });
  assert.equal(describe(b, TR), 'orders.* → leurs consumer groups · retard en couleur · maintenant');
});

test('an indicator has no description', () => {
  assert.equal(describe(block({ form: 'indicator', object: 'broker', measure: 'broker_disk', reduce: 'max', window: 'now' }), TR), '');
});

test('english', () => {
  assert.equal(describe(block({ selection: readers }), TEN), 'Lag in messages · consumer groups reading orders.* · one series per group · 24 h');
});

const prop = (id: string, x: Partial<DashboardBlock>) => block({ id, form: 'bars', window: 'now', ...x });

test('the three proposals are titled from their ids, fr and en', () => {
  const lag = prop('proposal-lag', { selection: { mode: 'top', n: 3, by: 'group_lag' } });
  const disk = prop('proposal-disk', { form: 'indicator', object: 'broker', measure: 'broker_disk', selection: { mode: 'top', n: 1, by: 'broker_disk' } });
  const grow = prop('proposal-growth', { object: 'topic', measure: 'topic_growth', selection: { mode: 'top', n: 3, by: 'topic_growth' } });
  assert.equal(titleOf(lag, TR), 'Les 3 consumer groups au plus fort retard');
  assert.equal(titleOf(disk, TR), 'Disque des brokers · maximum');
  assert.equal(titleOf(grow, TR), 'Les topics qui grossissent');
  assert.equal(titleOf(lag, TEN), 'The 3 consumer groups with the highest lag');
  assert.equal(titleOf(disk, TEN), 'Broker disk · maximum');
  assert.equal(titleOf(grow, TEN), 'The topics that are growing');
});

test('top 1 is singular', () => {
  const b = block({ object: 'broker', measure: 'broker_disk', selection: { mode: 'top', n: 1, by: 'broker_disk' } });
  assert.equal(titleOf(b, TR), 'Le broker au plus fort disque');
  assert.equal(titleOf(b, TEN), 'The broker with the highest disk');
});

test('a ranking by another measure says the measure of the numbers, with its unit', () => {
  const b = block({ form: 'heat', object: 'topic', measure: 'topic_rate', selection: { mode: 'top', n: 5, by: 'topic_size' } });
  assert.equal(titleOf(b, TR), 'Débit entrant (msg/s) · les 5 topics au plus fort volume sur disque');
  assert.equal(titleOf(b, TEN), 'Incoming rate (msg/s) · the 5 topics with the highest size on disk');
});

test('a ranking by the measure drawn says its unit once', () => {
  const b = block({ object: 'topic', measure: 'topic_rate', selection: { mode: 'top', n: 5 } });
  assert.equal(titleOf(b, TR), 'Les 5 topics au plus fort débit entrant (msg/s)');
  assert.equal(titleOf(b, TEN), 'The 5 topics with the highest incoming rate (msg/s)');
});

test('topic growth has its own feminine-safe wording', () => {
  const b = block({ object: 'topic', measure: 'topic_growth', selection: { mode: 'top', n: 3, by: 'topic_growth' } });
  assert.equal(titleOf(b, TR), 'Les 3 topics qui grossissent le plus');
  assert.equal(titleOf(b, TEN), 'The 3 fastest-growing topics');
});

test('a cluster block is titled measure · cluster', () => {
  const b = block({ object: 'cluster', measure: 'cluster_partitions', clusters: ['demo'], selection: { mode: 'names', names: ['demo'] } });
  assert.equal(titleOf(b, TR), 'Partitions à risque · demo');
  assert.equal(titleOf(b, TEN), 'Partitions at risk · demo');
});

test('a cluster state block is titled and described as in the mockup, fr and en', () => {
  const b = block({ form: 'cluster_state', object: 'cluster', measure: '', clusters: ['prod-paris', 'prod-lyon', 'recette'], selection: { mode: 'names', names: [] }, window: 'now' });
  assert.equal(titleOf(b, TR), 'État des clusters');
  assert.equal(describe(b, TR), '3 clusters · problèmes par niveau · fraîcheur de la collecte');
  assert.equal(describe({ ...b, clusters: ['prod-paris'] }, TR), '1 cluster · problèmes par niveau · fraîcheur de la collecte');
  assert.equal(titleOf(b, TEN), 'Cluster state');
});

test('thread, events and saturation: default title and line, fr and en, without a measure', () => {
  const th = block({ form: 'thread', object: 'topic', measure: '', selection: { mode: 'names', names: ['orders.paid'] }, window: '24h' });
  const ev = block({ form: 'events', object: 'cluster', measure: '', selection: { mode: 'all' }, window: '7d' });
  const sa = block({ form: 'saturation', object: 'host', measure: '', selection: { mode: 'all' }, window: 'now' });
  assert.equal(titleOf(th, TR), 'Le fil de orders.paid');
  assert.equal(titleOf(th, TEN), 'The thread of orders.paid');
  assert.equal(titleOf(ev, TR), "Ce qui s'est passé sur prod-paris");
  assert.equal(titleOf(sa, TR), 'Machines de prod-paris : plein quand ?');
  assert.equal(titleOf({ ...sa, object: 'rack' }, TR), 'Racks de prod-paris : plein quand ?');
  assert.equal(titleOf({ ...sa, object: 'broker' }, TEN), 'Disks of prod-paris: full when?');
  assert.equal(describe(th, TR), "Production, lecture et retard d'un topic ou d'un consumer group · orders.paid · 24 h");
  assert.equal(describe(ev, TEN), 'The alerts, brokers, topics, operations and notes of the cluster · 7 d');
  assert.equal(describe(sa, TR), 'Dans combien de temps chaque disque est plein · machines · maintenant');
});

test('partitions, matrix, calendar and usual: title and line', () => {
  const sel = { mode: 'names', names: ['orders'] } as const;
  const p = block({ form: 'partitions', object: 'topic', measure: 'topic_size', selection: sel, window: 'now' });
  assert.equal(titleOf(p, TR), 'Partitions de orders');
  assert.equal(describe(p, TR), 'Une barre par partition, haute comme sa taille sur disque · orders · maintenant');
  const m = block({ form: 'matrix', selection: { mode: 'all' } });
  assert.equal(titleOf(m, TR), 'Qui lit quoi, et avec quel retard');
  assert.equal(describe(m, TR), 'Une ligne par groupe, une colonne par topic, une bulle par couple · 24 h');
  const c = block({ form: 'calendar', object: 'topic', measure: 'topic_rate', selection: sel, window: '7d' });
  assert.match(titleOf(c, TR), /^.+ de orders, 7 j$/);
  assert.match(describe(c, TR), /Une ligne par jour, une colonne par heure, pour un seul objet · orders · 7 j$/);
  assert.match(describe(block({ usual: true }), TR), / · plage habituelle$/);
});

test('the seven cross-cutting forms, saturation limits, timed partitions and matrix: title and line', () => {
  const q = block({ form: 'quadrant', object: 'topic', measure: 'topic_rate', measure_y: 'topic_size', selection: { mode: 'all' }, window: 'now' });
  assert.equal(titleOf(q, TR), 'Topics : débit entrant (msg/s) contre taille sur disque');
  assert.equal(describe(q, TR), 'Débit entrant (msg/s) · Taille sur disque · Un point par objet, placé par deux mesures · maintenant');
  assert.match(describe({ ...q, measure_size: 'topic_readers' }, TEN), /as big as Reading groups · now$/);
  const sat = block({ form: 'saturation', object: 'group', measure: '', selection: { mode: 'all' }, window: 'now' });
  assert.equal(titleOf(sat, TR), 'Rétention des consumer groups de prod-paris : perdu quand ?');
  assert.equal(describe(sat, TR), 'Dans combien de temps la rétention efface des messages non lus · consumer groups · maintenant');
  assert.equal(titleOf({ ...sat, object: 'broker', measure: 'broker_fd_used_ratio' }, TEN), 'File descriptors of the brokers of prod-paris: exhausted when?');
  assert.equal(titleOf({ ...sat, object: 'host', measure: 'host_memory_used_ratio' }, TR), 'Mémoire des machines de prod-paris : pleine quand ?');
  assert.equal(titleOf({ ...sat, object: 'broker' }, TR), 'Disques de prod-paris : plein quand ?');
  const p = block({ form: 'partitions', object: 'topic', measure: 'topic_rate', selection: { mode: 'names', names: ['orders'] }, window: '24h' });
  assert.equal(titleOf(p, TR), 'Partitions de orders : Débit entrant (msg/s)');
  assert.equal(describe(p, TR), 'Une ligne par partition, une colonne par tranche de temps · orders · 24 h');
  const m = block({ form: 'matrix', measure: 'group_topic_delay', selection: { mode: 'all' }, window: 'now' });
  assert.equal(titleOf(m, TR), 'Qui lit quoi, avec quel retard en temps');
  assert.match(describe(m, TEN), /its size tells the lag in messages, its colour the lag in time · now$/);
  for (const form of ['ranking', 'horizon', 'beforeafter', 'deviation', 'waterfall', 'balance'] as const) {
    const b = block({ form, object: 'broker', measure: 'broker_in', selection: { mode: 'all' }, window: '24h' });
    assert.ok(!titleOf(b, TR).startsWith('dashboard.'), form);
    assert.ok(!describe(b, TR).includes('dashboard.'), form);
    assert.ok(!titleOf(b, TEN).startsWith('dashboard.'), form);
  }
});

test('cumulative flow and marimekko: title and line', () => {
  const c = block({ form: 'cumulative', measure: '', window: '24h' });
  assert.equal(titleOf(c, TR), 'billing-service : écrits et lus');
  assert.equal(titleOf(c, TEN), 'billing-service: written and read');
  assert.equal(describe(c, TR), '24 h');
  assert.equal(describe(c, TEN), '24 h');
  const m = block({ form: 'marimekko', object: 'topic', measure: 'topic_size', selection: { mode: 'all' }, window: 'now' });
  assert.equal(titleOf(m, TR), 'Topics : taille par broker');
  assert.equal(titleOf(m, TEN), 'Topics: size per broker');
  assert.equal(describe(m, TR), 'maintenant');
  assert.equal(describe(m, TEN), 'now');
});

test('candles and ridges: title and line, of one object and of a cluster, the four candle widths', () => {
  const c = block({ form: 'candles', object: 'topic', measure: 'topic_rate', selection: { mode: 'names', names: ['orders'] }, window: '24h' });
  assert.equal(titleOf(c, TR), 'orders : Débit entrant (msg/s)');
  assert.equal(titleOf(c, TEN), `orders: ${en['dashboard.measure.topic_rate']}`);
  const widths = [
    ['24h', '24 h · une bougie par heure', '24 h · one candle per hour'],
    ['72h', '72 h · une bougie par 3 h', '72 h · one candle per 3 h'],
    ['7d', '7 j · une bougie par 6 h', '7 d · one candle per 6 h'],
    ['15d', '15 j · une bougie par 12 h', '15 d · one candle per 12 h'],
  ] as const;
  for (const [window, wantFr, wantEn] of widths) {
    assert.equal(describe({ ...c, window }, TR), wantFr);
    assert.equal(describe({ ...c, window }, TEN), wantEn);
  }
  const r = { ...c, form: 'ridges', window: '15d' as const };
  assert.equal(titleOf(r, TR), 'orders : Débit entrant (msg/s), un jour par ligne');
  assert.equal(titleOf(r, TEN), `orders: ${en['dashboard.measure.topic_rate']}, one day per line`);
  assert.equal(describe(r, TR), '15 j · par heure');
  assert.equal(describe(r, TEN), '15 d · per hour');
  for (const form of ['candles', 'ridges']) {
    const k = block({ form, object: 'cluster', measure: 'cluster_partitions', selection: { mode: 'all' }, window: '7d' });
    assert.ok(titleOf(k, TR).startsWith('prod-paris : '), form);
    assert.ok(titleOf(k, TEN).startsWith('prod-paris: '), form);
    assert.ok(!titleOf(k, TR).includes('dashboard.'), form);
  }
});

test('parallel: the number of measures in words, from three to six', () => {
  const axes = ['broker_out', 'broker_partitions', 'broker_leaders', 'broker_disk', 'broker_fd_used_ratio'];
  const words = [['trois', 'three'], ['quatre', 'four'], ['cinq', 'five'], ['six', 'six']];
  words.forEach(([wantFr, wantEn], i) => {
    const p = block({ form: 'parallel', object: 'broker', measure: 'broker_in', measures: axes.slice(0, i + 2), selection: { mode: 'top', n: 5, by: 'broker_in' }, window: 'now' });
    assert.equal(titleOf(p, TR), `Brokers : ${wantFr} mesures`);
    assert.equal(titleOf(p, TEN), `Brokers: ${wantEn} measures`);
    assert.equal(describe(p, TR), 'maintenant');
    assert.equal(describe(p, TEN), 'now');
  });
});

test('a sum the server answered with the worst value says it, fr and en', () => {
  const b = block({ object: 'broker', measure: 'broker_cpu', reduce: 'sum', selection: { mode: 'all' } });
  assert.match(describe(b, TR, true), /au pire : cette mesure ne s’additionne pas/);
  assert.match(describe(b, TEN, true), /at worst: this measure does not add up/);
  assert.match(describe(b, TR), /la somme/);
});

test('an adjective agrees with the measure it is said of, an initialism keeps its capitals', () => {
  assert.equal(agreement('Taille sur disque'), '.f');
  assert.equal(agreement('Entrée (octets/s)'), '.f');
  assert.equal(agreement('Partitions menées'), '.fp');
  assert.equal(agreement('Réplicas hors ISR'), '.p');
  assert.equal(agreement('Retard en messages'), '');
  assert.equal(agreement('Temps d’entrées-sorties'), '');
  assert.equal(lowerFirst('Débit entrant'), 'débit entrant');
  assert.equal(lowerFirst('CPU du broker'), 'CPU du broker');
});
