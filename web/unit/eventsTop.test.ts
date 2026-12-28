// The verdict, the figures and the advice of the Events screen, one case after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { LanesAnswer } from '../src/lib/api/chronicle.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { topline, gesturesWhy } = await import('../src/pages/events/top.ts');
const { fr, en } = await import('../src/lib/i18n/eventsBoard.ts');

const catalogue = { ...fr, 'event.offsets_rewound': 'Positions reculées' } as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const H = 3_600_000;
const TO = 100 * 24 * H + 12 * H; // noon, UTC
const answer = (o: Partial<LanesAnswer> = {}, events: Partial<LanesAnswer['events']> = {}): LanesAnswer => ({
  from: TO - 24 * H, to: TO, gestures: { total: 0 }, gaps: [], alerts: [], ...o,
  events: { total: 40, severities: {}, told: [], ...events },
});
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');
const top = (a: LanesAnswer) => {
  const r = topline(a, words)!;
  return { said: [r.verdict.niveau, plain(r.verdict.nom), plain(r.verdict.texte)], items: r.items.map((i) => [i.id, plain(i.valeur), plain(i.libelle)]), advice: plain(r.advice?.texte) };
};

test('nothing happened', () => assert.equal(topline(answer({}, { total: 0 }), words), null));

test('the figure of the events says on how many objects', () => {
  const r = top(answer({}, { total: 214, objects: 31, severities: { warn: 1 } }));
  assert.deepEqual(r.items[0], ['events', '214', 'événements en 24 h, sur 31 objets']);
});

test('calm', () => {
  const r = top(answer({}, { severities: { warn: 1, expected: 4 }, told: [{ ts: TO - H, type: 'offsets_rewound', level: 'warn', subject: 'payments', count: 1 }] }));
  assert.deepEqual(r.said, ['ok', 'Rien d’inquiétant', 'aucune alerte en 24 h']);
  assert.deepEqual(r.items, [['events', '40', 'événements en 24 h'], ['expected', '4 attendus', 'pendant une opération déclarée'], ['warn', '1 à surveiller', 'Positions reculées : payments, à 11:00']]);
});

test('alerts without a cause', () => {
  const r = top(answer({ alerts: [{ id: 1, alert: 'x' }] }));
  assert.deepEqual(r.said, ['warn', '1 alerte en 24 h', 'sans cause parmi les événements']);
});

test('a broker that came back, unexplained', () => {
  const moment = { at: TO - 9 * H, end: TO - 9 * H + 46 * 60_000, kind: 'brokers' as const, level: 'severe' as const, explained: 'none' as const, brokers: [7], alerts: 3, still_open: 1, partitions: 12, groups: ['a', 'b'] };
  const r = top(answer({ moment }));
  assert.deepEqual(r.said, ['bad', 'Broker 7 arrêté 46 min', 'de 03:00 à 03:46, revenu']);
  assert.deepEqual(r.items, [['alerts', '3 alertes', 'à la suite, 1 encore ouverte'], ['partitions', '12 partitions', 'touchées'], ['groups', '2 consumer groups', 'rééquilibrés au même moment']]);
  assert.equal(r.advice, 'Chercher pourquoi le broker 7 s’est arrêté : aucun geste, aucune opération déclarée ne l’explique.');
});

test('a machine still down, to a reader', () => {
  const moment = { at: TO - H, kind: 'brokers' as const, level: 'severe' as const, explained: 'none' as const, brokers: [1, 2], machine: 'kfk-03', alerts: 0, still_open: 2, offline: 5, offline_ms: 12 * 60_000 };
  const a = answer({ moment, gestures: undefined, partitions_from: TO });
  const r = top(a);
  assert.deepEqual(r.said, ['bad', '2 brokers arrêtés depuis 11:00', 'pas revenus']);
  assert.deepEqual(r.items.slice(1), [['partitions', '–', 'touchées'], ['offline', '5 hors ligne', 'pendant 12 min']]);
  assert.equal(r.advice, 'Chercher pourquoi la machine kfk-03 s’est arrêtée : aucune opération déclarée ne l’explique.');
  assert.equal(gesturesWhy(a, words), 'réservé aux opérateurs');
  assert.equal(gesturesWhy(answer(), words), undefined);
});

test('a hole behind', () => {
  const r = top(answer({ moment: { at: TO - H, kind: 'partitions', level: 'warn', explained: 'none', alerts: 0, still_open: 0 }, gaps: [{ from: TO - 6 * H, to: TO - 6 * H + 90 * 60_000, ongoing: false }] }));
  assert.deepEqual(r.items.at(-1), ['gaps', '1 h 30', 'pas collecté, de 06:00 à 07:30']);
});

test('the alert of the stop counts with those that followed, and a cut list by its total', () => {
  const r = top(answer({ moment: { at: TO - H, end: TO, kind: 'brokers', level: 'severe', explained: 'none', brokers: [1], episodes: [4], alerts: 0, still_open: 1, partitions: 3, at_least: true, groups: ['a'], groups_total: 9 } }));
  assert.deepEqual(r.items, [['alerts', '1 alerte', 'à la suite, 1 encore ouverte'], ['partitions', 'au moins 3 partitions', 'touchées'], ['groups', '9 consumer groups', 'rééquilibrés au même moment']]);
});

test('nothing is seen', () => {
  const r = topline(answer({ gaps: [{ from: TO - 6 * H, to: TO, ongoing: true }] }), words)!;
  assert.deepEqual([r.verdict.niveau, r.verdict.nom, r.advice.link], ['bad', 'Rien n’est vu depuis 06:00', 'health']);
});

test('both languages', () => assert.deepEqual(Object.keys(en), Object.keys(fr)));

test('nothing is said unexplained unless it was looked for', () => {
  const moment = { at: TO - H, kind: 'partitions' as const, level: 'warn' as const, alerts: 0, still_open: 0 };
  for (const explained of [undefined, 'gesture', 'operation'] as const) {
    assert.equal(top(answer({ moment: { ...moment, explained } })).advice, 'Chercher pourquoi des partitions sont hors ligne.');
  }
});

test('a hole is said first and is never green', () => {
  const gaps = [{ from: TO - 21 * H, to: TO - H, ongoing: false }];
  const empty = top(answer({ gaps }, { total: 0 }));
  assert.deepEqual(empty.said, ['mute', 'Collecte coupée 20 h 00', 'ce qui s’est passé pendant ce temps n’est pas vu']);
  assert.equal(empty.items[0][1], '–');
  assert.equal(top(answer({ gaps }, { total: 1 })).said[0], 'mute');
});

test('a reading cut short gives minimums', () => {
  const r = top(answer({ partial: true }));
  assert.deepEqual([r.said[0], r.said[1], r.items[0][1]], ['mute', 'Lecture coupée', 'au moins 40']);
});

test('a hole that began before the period keeps its start', () => {
  const r = top(answer({ gaps: [{ from: TO - 24 * H, to: TO, ongoing: true, since: TO - 72 * H }] }));
  assert.equal(r.items[1][1], '3 j');
});

test('at a past date nothing is advised and nothing is green', () => {
  const calm = topline(answer(), words, true)!;
  assert.equal(calm.verdict.niveau, 'note');
  assert.equal(calm.advice, undefined);
  const alert = topline(answer({ alerts: [{ id: 1, alert: 'x', kind: 'k', severity: 'warn', from: TO - H }] as never }), words, true)!;
  assert.equal(alert.verdict.niveau, 'warn');
  assert.equal(alert.advice, undefined);
});

test('at a past date a source silent today hides neither the severe alert nor its level', async () => {
  const { pillOf } = await import('../src/pages/events/top.ts');
  const t = ((k: string) => k) as never;
  const words = { t, tn: ((k: string, n: number) => `${k} ${n}`) as never };
  const open = [{ severity: 'severe' }];
  assert.deepEqual(pillOf({ silent: 1, past: true, open, warned: false }, words), { mute: false, niveau: 'bad', texte: 'evb.state.open 1' });
  assert.deepEqual(pillOf({ silent: 1, past: false, open, warned: false }, words), { mute: true, niveau: 'mute', texte: 'events.state.mute' });
  assert.deepEqual(pillOf({ silent: 0, past: true, open: [], warned: false }, words), { mute: false, niveau: 'mute', texte: 'events.state.ok' });
  assert.deepEqual(pillOf({ silent: 0, past: false, open: [], warned: false }, words), { mute: false, niveau: 'ok', texte: 'events.state.ok' });
});

test('one alert that followed, closed, is said in the singular', () => {
  const r = top(answer({ moment: { at: TO - H, end: TO, kind: 'brokers', level: 'severe', explained: 'none', brokers: [1], episodes: [4], alerts: 0, still_open: 0 } }));
  assert.deepEqual(r.items[0], ['alerts', '1 alerte', 'à la suite, close']);
  const two = top(answer({ moment: { at: TO - H, end: TO, kind: 'brokers', level: 'severe', explained: 'none', brokers: [1], alerts: 2, still_open: 0 } }));
  assert.deepEqual(two.items[0], ['alerts', '2 alertes', 'à la suite, toutes closes']);
});
