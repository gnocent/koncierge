// The effect of a lower retention, the verdict and the figures at the head of the History tab of a topic: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { Change, ConfigChanged, PastFacts } from '../src/pages/topic/past/facts.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { effectOf } = await import('../src/pages/topic/past/effect.ts');
const { topline, changeSay } = await import('../src/pages/topic/past/top.ts');
const { fr } = await import('../src/lib/i18n/topicPast.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const DAY = 86400;
const GIB = 1024 ** 3;
const NOW = 2 * DAY;
const config = (at: number, over: Partial<ConfigChanged> = {}): ConfigChanged => ({ kind: 'config', key: `c${at}`, at, since: at - 60, setting: 'retention.ms', from: '604800000', to: '86400000', ...over });
const size = [[100, 30], [900, 30], [2000, 28], [3000, 20], [9000, 10]].map(([t_, v]) => ({ t: t_, v: v * GIB }));

test('effect: from the last point before to the lowest of the two hours after', () => {
  const c = config(1000);
  assert.deepEqual(effectOf(c, size, [c]), { bytes: 10 * GIB, after: 2000 });
});

test('effect: none for a raise, under 2 %, another change in between, or nothing measured', () => {
  const c = config(1000);
  assert.equal(effectOf(config(1000, { from: '1', to: '2' }), size, []), null);
  assert.deepEqual(effectOf(config(1000, { setting: 'retention.bytes', from: '-1', to: '1000' }), size, [])?.bytes, 10 * GIB);
  assert.equal(effectOf(config(1000, { setting: 'segment.bytes' }), size, []), null);
  assert.equal(effectOf(c, [{ t: 900, v: 1000 }, { t: 2000, v: 990 }], [c]), null);
  assert.equal(effectOf(c, size, [c, config(2500)]), null);
  assert.equal(effectOf(c, size.slice(2), [c]), null);
});

const facts = (over: Partial<PastFacts> = {}) => ({ from: NOW - DAY - 1, to: NOW - 1, period: DAY, rate: 12, sum: 1000, most: { v: 40, at: 3600 }, sizeNow: 10 * GIB, sizeWas: 10 * GIB, changes: [], holes: [], born: null, stopped: null, stoppedAfter: null, partitions: 6, partial: false, pending: false, ...over }) as PastFacts;
const read = (over: Partial<PastFacts> = {}, stale?: number) => {
  const top = topline({ facts: facts(over), stale, words });
  return { ...top, said: `${top.verdict.niveau} | ${top.verdict.nom} | ${top.verdict.texte}`, figures: Object.fromEntries(top.items.map((i) => [i.id, i.valeur])) };
};

test('calm, and the five figures', () => {
  const r = read();
  assert.equal(r.said, 'ok | Rien ne lui est arrivé | ni réglage, ni leader, ni réplica en 24 h');
  assert.deepEqual(r.figures, { rate: '12 msg/s', sum: (1000).toLocaleString('fr-FR'), most: '40 msg/s', size: '10 Gio', partitions: '6' });
  assert.equal(r.items[3].libelle, 'sur disque, réplicas compris');
});

test('not read, or not whole, is never calm', () => {
  assert.equal(read({ pending: true }).verdict.niveau, 'mute');
  assert.equal(read({ partial: true }).said, 'mute | Aucun changement vu | l’historique peut être incomplet');
  assert.equal(read({ rate: null }).figures.rate, '–');
});

test('one change, then several', () => {
  assert.equal(read({ changes: [config(DAY + 3600)] }).said, 'mute | 1 changement en 24 h | à 01:00 : rétention : 7 j → 1 j');
  assert.equal(read({ changes: [config(DAY + 3600), config(DAY + 7200)] }).said, 'mute | 2 changements en 24 h | le dernier à 02:00 : rétention : 7 j → 1 j');
  // On another day than the end of the period, its day is said.
  assert.equal(read({ changes: [config(3600)] }).said, 'mute | 1 changement en 24 h | le 01/01 à 01:00 : rétention : 7 j → 1 j');
});

test('stopped, born, a hole, unreachable, in that order', () => {
  const holes = [{ from: 0, to: 3600 }];
  const stopped = { stopped: NOW - 3600, stoppedAfter: config(NOW - 4200), holes };
  assert.equal(read(stopped, 3600).said, 'warn | Cluster injoignable | depuis 01:00, voici la dernière lecture');
  assert.equal(read(stopped).said, 'bad | Plus rien d’écrit depuis 23:00 | 10 min après un réglage changé');
  assert.equal(read(stopped).items[0].niveau, 'bad');
  const born = (at: number, over = {}) => read({ born: at, holes, changes: [{ kind: 'born', key: 'b', at, since: at, partitions: 6 }], ...over }).said;
  assert.equal(born(DAY + 3600), 'mute | Créé à 01:00 | rien d’autre depuis');
  assert.equal(born(3600), 'mute | Créé le 01/01 à 01:00 | rien d’autre depuis');
  assert.equal(born(3600, { period: 7 * DAY }), 'mute | Créé le 01/01 | rien d’autre depuis');
  assert.equal(read({ ...stopped, stopped: 3600 }).verdict.nom, 'Plus rien d’écrit depuis le 01/01 à 01:00');
  assert.equal(read({ holes }).said, 'warn | 1 h 00 sans relevé | aucun changement vu le reste du temps');
});

test('the size that moved, against the start', () => {
  assert.equal(read({ sizeWas: 20 * GIB }).items[3].libelle, 'sur disque, 20 Gio au début');
  assert.equal(read({ sizeWas: 20 * GIB, period: 7 * DAY }).items[3].libelle, 'sur disque, −10 Gio en 7 j');
});

test('each change in a few words', () => {
  const leaders = { kind: 'leaders' as const, key: 'l', at: 1, since: 1, until: null, broker: 5 as number | null, moved: [{ id: 0, from: 5, to: 1 }], shrunk: [0] };
  const all: Change[] = [leaders, { ...leaders, broker: null }, { ...leaders, moved: [] }, { kind: 'partitions', key: 'p', at: 1, since: 1, from: 6, to: 12 }, { kind: 'replicas', key: 'r', at: 1, since: 1, until: 2, count: 3 }, config(1, { setting: 'retention.bytes', from: '-1', to: String(GIB) })];
  assert.deepEqual(all.map((c) => changeSay(c, words)), ['broker 5 parti', '1 leader déplacé', '1 partition sans une copie', '6 → 12 partitions', '3 partitions : réplicas déplacés', 'taille max. : sans limite → 1 Gio']);
});

test('the figures say what they are, the partitions that changed, and why a size of a past date is missing', () => {
  const change = { kind: 'partitions', key: 'k', at: 3600, since: 3600, from: 6, to: 12 } as never;
  const top = topline({ facts: facts({ changed: 3, cut: true, changes: [change], sizeNow: null }), words, past: true });
  const by = Object.fromEntries(top.items.map((i) => [i.id, i]));
  for (const id of ['rate', 'sum', 'most']) assert.ok(by[id].bulle, id);
  assert.match(by.partitions.detail!, /ont changé/);
  assert.match(by.partitions.bulle!, /Plus ancien changement connu.*5 000/);
  assert.match(by.size.bulle!, /en direct seulement/);
  assert.equal(by.size.valeur, '–');
});
