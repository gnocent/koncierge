// The disks of a broker and the verdict and figures of its Health tab, one case after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { mock, test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { facts } = await import('../src/pages/health/broker/facts.ts');
const { gapSaid, topline } = await import('../src/pages/health/broker/top.ts');
const { fr: shared } = await import('../src/lib/i18n/health.ts');
const { fr } = await import('../src/lib/i18n/healthBroker.ts');
const { fr: replicas } = await import('../src/lib/i18n/brokerReplicas.ts');

const catalogue = { ...shared, ...fr, ...replicas } as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? key);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');

const NOW = Date.UTC(2026, 11, 23, 12);
mock.timers.enable({ apis: ['Date'], now: NOW }); // a date of another year than the clock's is written with its year
const grid = (cells: (number | null)[]) => ({ kind: 'x', from: NOW / 1000 - 4 * 3600, step: 3600, cols: 4, speed: false, rows: [{ key: '3', cells }] }) as never;
const dir = (path: string, used: number) => ({ broker: 3, dir: path, total: 1000, usable: 1000 * (1 - used), replicas: 5, led: 2 });
const cell = (value: number, more: object = {}) => ({ value, estimated: false, uneven: false, ...more });

interface O { used?: number[]; cells?: object; agent?: object; agents?: boolean; lost?: boolean; fenced?: boolean; out?: number; isr?: (number | null)[]; changes?: object[]; disks?: object[]; at?: number; median?: number | null }
const input = (o: O = {}) => ({
  id: 3,
  broker: {
    lost: o.lost, fenced: o.fenced, out_of_isr: o.out ?? 0, led_lag: 1200, deleted_rate: 20,
    log_dirs: (o.used ?? [0.25]).map((u, i) => dir(`/data/d${i}`, u)),
  },
  lot: {
    at: NOW, by: 'broker', odd: [],
    measures: [{ id: 'bytes_in', counted: 4, ...(o.median === null ? {} : { median: 100 }) }],
    brokers: [
      { id: 3, rack: 'a', machine: 'm', state: 'ok', agent: o.agent ?? { state: 'ok' }, cells: o.cells ?? { bytes_in: cell(100, { times: 1 }), bytes_out: cell(200) } },
      { id: 4, rack: 'a', machine: 'm', state: 'ok', cells: { bytes_in: cell(150) } },
    ],
  } as never,
  agents: o.agents ?? true,
  ratio: null,
  isr: grid(o.isr ?? [0, 0, 0, 0]),
  changes: o.changes as never,
  disks: (o.disks ?? []) as never,
  objective: 0.85,
  at: o.at,
  now: NOW,
});
const top = (o: O = {}, more: object = {}) => topline({ facts: facts(input(o)), objective: 0.85, level: undefined, cause: null, words, ...more });
const said = (o: O = {}, more: object = {}) => {
  const r = top(o, more);
  return [r.verdict.niveau, plain(r.verdict.nom), plain(r.verdict.texte)];
};
const item = (r: ReturnType<typeof top>, id: string) => r.items.find((i) => i.id === id)!;

test('the disks: one is not named, several are, and each is judged on the limit given', () => {
  assert.deepEqual(facts(input()).disks.map((d) => [d.name, d.used, d.level, d.replicas, d.led]), [[null, 0.25, 'ok', 5, 2]]);
  assert.deepEqual(facts(input({ used: [0.5, 0.9] })).disks.map((d) => [d.name, d.level]), [['d0', 'ok'], ['d1', 'warn']]);
});

test('a disk on a threshold is past it, the first one being the objective of its cluster', () => {
  const levels = (used: number[], objective = 0.85) => facts({ ...input({ used }), objective }).disks.map((d) => d.level);
  assert.deepEqual(levels([0.849, 0.85, 0.95]), ['ok', 'warn', 'bad']);
  assert.deepEqual(levels([0.8], 0.7), ['warn']);
});

test('nothing saturates: the five figures, the share of the writes of the cluster', () => {
  assert.deepEqual(said(), ['ok', 'Rien ne sature', 'aucun disque ne dépasse son seuil']);
  assert.equal(facts(input()).share, 0.4);
  assert.deepEqual(top().items.map((i) => i.id), ['written', 'gap', 'led-lag', 'deleted', 'isr']);
  assert.equal(plain(item(top(), 'isr').libelle), 'hors ISR en 4 h');
});

test('a disk over its limit speaks first, with the date it is full when it has one', () => {
  const disks = [{ scope: 'broker', name: '3', item: '/data/d0', status: 'full_in', full_on: NOW + 2 * 86_400_000 }];
  assert.equal(said({ used: [0.92] })[1], 'Disque à 92 %');
  assert.equal(said({ used: [0.92], disks, out: 2 })[1], 'Disque plein dès le 25/12');
  assert.deepEqual(top({ used: [0.92] }).lu, { disk: '/data/d0' });
  // A past date has no forecast.
  assert.equal(said({ used: [0.92], disks, at: NOW })[1], 'Disque à 92 %');
});

test('lost, then behind, then a silent agent, then back in the ISR', () => {
  assert.deepEqual(said({ lost: true, used: [0.92] }), ['bad', 'Broker perdu', 'ses leaders sont passés à d’autres']);
  assert.ok(!top({ lost: true }).items.some((i) => i.id === 'gap'));
  // Set aside by the controller and still running: never said lost.
  assert.deepEqual(said({ lost: true, fenced: true }), ['bad', 'Broker isolé', 'en marche, écarté du cluster']);
  assert.deepEqual(said({ out: 3, isr: [0, 0, 1, 3] }), ['bad', 'Réplicas en retard depuis 10:00', '3 hors ISR']);
  const mute = { state: 'down', since: NOW - 3600_000 };
  assert.deepEqual(said({ agent: mute, isr: [0, 2, 0, 0] }), ['warn', 'Agent muet depuis 11:00', 'Kafka, lui, répond']);
  assert.deepEqual(said({ isr: [0, 2, 0, 0] }), ['ok', 'Va bien depuis 10:00', '2 réplicas hors ISR pendant 60 min']);
});

test('the gap to the neighbours has a sign, but under one percent', () => {
  assert.deepEqual([1.12, 0.93, 1, 0.996, 1.004].map((x) => plain(gapSaid(x))), ['+12 %', '−7 %', '≈ 0 %', '≈ 0 %', '≈ 0 %']);
});

test('out of the lot: the measure is named', () => {
  const written = { bytes_in: cell(900, { times: 9, uneven: true }) };
  assert.deepEqual(said({ cells: written }), ['warn', 'Broker 3 travaille trop', '86 % des écritures ; rien ne sature']);
  assert.equal(plain(item(top({ cells: written }), 'gap').valeur), '9 ×');
  assert.equal(said({ cells: { ...written, leaders: cell(40, { times: 12, uneven: true }) } })[1], '12 fois plus de leaders que les autres');
});

test('what is not known is a dash, and no agent or a level still speaks', () => {
  const none = top({ cells: {}, median: null, at: NOW });
  assert.deepEqual(none.items.slice(0, 4).map((i) => [i.valeur, !!i.indisponible]), [['–', true], ['–', true], ['–', true], ['–', true]]);
  assert.deepEqual(said({ agents: false }), ['mute', 'Charge en partie inconnue', 'aucun agent déclaré sur ce cluster']);
  assert.deepEqual(said({}, { level: { state: 'warn', cause: 'x' }, cause: 'Threads saturés' }), ['warn', 'Threads saturés', '']);
});

test('the verdict follows the level served: a finished episode or an unread cause never turns it green', () => {
  const back = { isr: [2, 0, 0, 0] };
  assert.equal(said(back)[0], 'ok');
  assert.deepEqual(said(back, { level: { state: 'bad' }, cause: 'Disque plein demain' }).slice(0, 2), ['bad', 'Disque plein demain']);
  assert.deepEqual(said({}, { level: { state: 'warn' } }).slice(0, 2), ['warn', 'Point ouvert']);
});

test('a disk over the severe limit comes before one that only has a date', () => {
  const disks = [{ scope: 'broker', name: '3', item: '/data/d1', status: 'full_in', full_on: NOW + 50 * 86_400_000 }];
  assert.deepEqual(top({ used: [0.97, 0.86], disks }).lu, { disk: '/data/d0' });
});

test('out of the ISR: dated only when the episode reaches the last measure and its start was seen', () => {
  assert.equal(facts(input({ out: 2, isr: [0, 3, 0, 0] })).isr.since, null);
  assert.equal(facts(input({ out: 2, isr: [0, 0, 1, 2] })).isr.since, NOW - 2 * 3600_000);
  assert.equal(said({ out: 2, isr: [1, 1, 1, 2] })[1], 'Réplicas en retard depuis plus de 4 h');
});

const { blind, blindHead } = await import('../src/pages/health/served.ts');

test('a reading never made whole says « Pas lu » on the tile and the pill, not « Rien à signaler »', () => {
  const tile = blind({ niveau: 'ok', nom: 'Rien à signaler', texte: 'x' }, t('hbroker.unread'));
  assert.deepEqual(tile, { niveau: 'mute', nom: 'Pas lu', texte: '' });
  const advice = [{ texte: '', texteTestid: 'broker-health-todo' }];
  const pill = blindHead({ niveau: 'ok', texte: 'Rien à signaler', conseils: advice }, t('hbroker.unread'), undefined);
  assert.deepEqual([pill.niveau, pill.texte, pill.court, pill.conseils], ['mute', 'Pas lu', 'Pas lu', advice]);
  // An amber pill stays amber; an old reading keeps no advice.
  const old = blindHead({ niveau: 'warn', texte: 'À surveiller', conseils: advice }, 'Lecture de 09:00', 'Lecture ancienne');
  assert.deepEqual([old.niveau, old.texte, old.conseils, old.rien], ['warn', 'À surveiller', [], 'Lecture ancienne']);
});

test('a broker without a replica says so, and not that nothing saturates', () => {
  const i = input({ cells: { bytes_in: cell(0, { times: 0 }) } }) as { broker: Record<string, unknown> };
  i.broker.leaders = 0;
  i.broker.followers = 0;
  const f = facts(i as never);
  assert.equal(f.empty, true);
  const { verdict } = topline({ facts: f, objective: 0.85, level: undefined, cause: null, words });
  assert.equal(plain(verdict.nom), 'Aucun réplica sur ce broker');
  assert.equal(plain(verdict.texte), 'il n’écrit rien');
});

test('« n times its neighbours » is the whole number under it, never the one above', () => {
  const written = { bytes_in: cell(900, { times: 8.7, uneven: true }) };
  assert.equal(plain(item(top({ cells: written }), 'gap').valeur), '8 ×');
  assert.equal(said({ cells: { ...written, leaders: cell(40, { times: 12.6, uneven: true }) } })[1], '12 fois plus de leaders que les autres');
});

test('a minute out of the ISR falls between two measures of the series: the journal tells it, to the second', () => {
  const at = (h: number, min = 0) => NOW - h * 3600_000 + min * 60_000;
  const minute = { id: 'i', kind: 'isr', from: at(3), to: at(3, 1), partitions_max: 33 };
  // The series alone says « 0 in 4 h ».
  assert.equal(plain(item(top(), 'isr').libelle), 'hors ISR en 4 h');
  const r = top({ changes: [minute] });
  assert.equal(plain(item(r, 'isr').libelle), 'hors ISR, au plus 33');
  assert.deepEqual(said({ changes: [minute] }), ['ok', 'Va bien depuis 09:01', '33 réplicas hors ISR pendant 1 min']);
  // What the journal dates is not what a column covers.
  assert.equal(facts(input({ isr: [0, 2, 0, 0], changes: [minute] })).isr.back!.to, at(3, 1));
  // Still out: since the date of the journal, unless it had begun before the period.
  // A cluster collected for an hour says nothing of the four.
  assert.equal(facts({ ...input({}), began: NOW - 3_600_000 }).isr.hours, 1);
  const going = { id: 'g', kind: 'isr', from: at(1, 12), partitions_max: 4 };
  assert.deepEqual(said({ out: 3, isr: [0, 0, 0, 3], changes: [going] }), ['bad', 'Réplicas en retard depuis 11:12', '3 hors ISR']);
  assert.equal(said({ out: 2, isr: [1, 1, 1, 2], changes: [{ ...going, before: true }] })[1], 'Réplicas en retard depuis plus de 4 h');
  assert.equal(facts(input({ out: 3, changes: [going] })).isr.max, 4);
  // The most of the period is that of the journal, whichever stretch is told.
  assert.deepEqual(facts(input({ out: 3, changes: [going, minute] })).isr.peak, { max: 33, at: at(3) });
});

test('a state of another day is said with its day', () => {
  const mute = { state: 'down', since: NOW - 30 * 3600_000 };
  assert.equal(said({ agent: mute })[1], 'Agent muet depuis le 22/12 à 06:00');
  const night = { id: 'n', kind: 'isr', from: NOW - 14 * 3600_000, to: NOW - 13 * 3600_000, partitions_max: 2 };
  assert.equal(said({ changes: [night] })[1], 'Va bien depuis le 22/12 à 23:00');
});
