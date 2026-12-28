// The verdict and the figures at the head of the History tab, one case after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GroupDetail } from '../src/lib/api/groups.ts';
import type { GroupModel } from '../src/lib/groupModel.ts';
import type { HistoryFacts } from '../src/pages/group/history/facts.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { topline } = await import('../src/pages/group/history/top.ts');
const { fr, en } = await import('../src/lib/i18n/groupHistoryTab.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const DAY = 86_400;
const NOW = 20 * DAY + 12 * 3600;
const AT = NOW - 7200;
const story = (o: object = {}) => ({ atLeast: false, since: NOW - DAY, moves: [], turns: ((o as { moves?: unknown[] }).moves ?? []).length, departures: 0, arrivals: 0, bands: [], mover: null, stops: [], stoppedMs: 0, ...o });
const move = (o: object = {}) => ({ at: AT, from: AT - 48, exact: true, durationMs: 48_000, joined: [], left: ['app-0'], vague: false, ...o });
const commits = { slices: [], now: 144, most: 384, last: NOW - 2, steady: true, lateSince: null, why: null };
const moment = (o: object = {}) => ({ at: AT, kind: 'began', around: { slowed: { who: 'machine', host: '10.0.0.1' }, machines: [{ host: '10.0.0.1', read: [4.3, 2.5] }], members: [], group: { read: [9, 9] } }, still: true, change: null, near: 0, commits: [1, 1], steady: true, ...o });
type O = { facts?: Partial<Record<keyof HistoryFacts, unknown>>; members?: number; total?: object; group?: object; epoch?: number; narrow?: boolean };
function top(o: O = {}) {
  const f = { story: story(), since: NOW - DAY, stop: 'all', restless: false, rung: [], near: [], done: [], commits, moment: null, caught: null, assignMs: 300, going: null, ...o.facts } as unknown as HistoryFacts;
  const model = { now: NOW, win: { from: NOW - DAY, step: 900, cols: 96 }, members: [{ client: 'app-0', instance: null, read: 0 }], total: { late: 0, partitions: 12, lag: 100, lost: 0, behindCells: Array(96).fill(600), lagCells: Array(96).fill(42), ...o.total }, spell: { since: AT, open: false } } as unknown as GroupModel;
  const group = { summary: {}, group: { members: Array(o.members ?? 3).fill({}), ...(o.epoch ? { assignment_epoch: o.epoch } : {}) }, ...o.group } as unknown as GroupDetail;
  return topline({ model, facts: f, group, narrow: !!o.narrow, words });
}
const said = (r: ReturnType<typeof top>) => [r.verdict.niveau, r.verdict.nom, r.verdict.texte];
const tiles = (r: ReturnType<typeof top>) => r.items.map((i) => [i.id, i.valeur, i.libelle]);

test('1. no member left', () => {
  const r = top({ members: 0, total: { lost: 10 }, facts: { moment: moment({ kind: 'gone', left: 2 }), commits: { ...commits, last: AT } } });
  assert.deepEqual(said(r), ['bad', 'Ses 2 membres partent à 10:00', 'plus personne ne lit les 12 partitions']);
  assert.deepEqual(tiles(r), [['members', '0 membre', 'depuis 10:00'], ['alerts', '0 alerte', 'aucune règle n’a sonné'], ['unread', '90', 'non lus, encore lisibles']]);
  const old = top({ members: 0, total: { lag: null }, group: { summary: {} }, facts: { commits: { ...commits, last: NOW - 12 * DAY } } });
  assert.match(old.verdict.nom, /^Dernier commit le \S+ à 12:00$/);
  assert.match(old.items[0].libelle, /^depuis le /);
  assert.deepEqual([old.items[2].valeur, !!old.items[2].bulle], ['–', true]);
});

test('2. dated rebalances: who comes and goes, the time stopped, a least when the page is full', () => {
  const s = story({ moves: [move(), move()], departures: 60, arrivals: 60, mover: { key: 'app-3', departures: 60, arrivals: 60, every: 120 }, stoppedMs: 5_760_000 });
  const r = top({ facts: { story: { ...s, atLeast: true, since: NOW - 7260 }, since: NOW - 7260, restless: true, often: true } });
  assert.deepEqual(said(r), ['warn', 'au moins 2 rééquilibrages en 2 h', 'app-3 part et revient toutes les 2 min']);
  assert.deepEqual(tiles(r).slice(0, 2), [['stopped', 'au moins 1 h 36', 'à l’arrêt, au moins 79 % du temps'], ['departures', 'au moins 60 départs', 'et au moins 60 retours, du même membre']]);
  assert.deepEqual(r.items.map((i) => i.testid), ['group-history-stopped', 'group-history-departures', 'group-history-alerts', 'group-commits-rate']);
  assert.equal(top({ facts: { story: story({ moves: [move()], departures: 1 }) } }).verdict.niveau, 'note');
});

test('2a. a time stopped is a floor when a duration is a bound, never a share; a cooperative group is not said to stop', () => {
  const s = story({ moves: [move(), move()], departures: 4, arrivals: 4, mover: { key: 'app-3', departures: 4, arrivals: 4 }, stoppedMs: 5_760_000, stoppedAtLeast: true, since: NOW - 7260 });
  const bound = tiles(top({ facts: { story: s, since: NOW - 7260, restless: true, often: true } }))[0];
  assert.deepEqual(bound, ['stopped', 'au moins 1 h 36', 'à l’arrêt, au moins 79 % du temps']);
  const whole = tiles(top({ facts: { story: { ...s, stoppedAtLeast: false }, since: NOW - 7260, restless: true, often: true } }))[0];
  assert.deepEqual(whole, ['stopped', '1 h 36', 'à l’arrêt, 79 % du temps']);
  const soft = tiles(top({ facts: { story: s, stop: 'none', since: NOW - 7260, restless: true } }))[0];
  assert.deepEqual(soft, ['stopped', 'sans arrêt complet', 'rééquilibrages, chacun ne déplace que des partitions']);
  // Kafka tells nothing of the assignor: nothing is said of the stop, neither « no full stop » nor a time stopped.
  const unknown = tiles(top({ facts: { story: s, stop: 'unknown', since: NOW - 7260, restless: true } }))[0];
  assert.deepEqual(unknown, ['stopped', '–', 'à l’arrêt, en tout']);
});

test('2b. late: rebalances near the minute it began are the answer, in the colour of the lag; far from it, a figure among the others', () => {
  const s = story({ moves: [move()], departures: 1, mover: { key: 'app-3', departures: 1, arrivals: 0 } });
  const near = top({ total: { late: 2, behind: 7200 }, facts: { story: s, moment: moment({ near: 1 }) } });
  assert.deepEqual(said(near).slice(0, 2), ['bad', '1 rééquilibrage en 24 h']);
  const far = top({ total: { late: 2, behind: 120 }, facts: { story: s, moment: moment({ near: 0 }) } });
  assert.deepEqual(said(far).slice(0, 2), ['warn', '10.0.0.1 ralentit à 10:00']);
  assert.deepEqual(tiles(far).filter(([id]) => id === 'moves'), [['moves', '1 rééquilibrage', 'le dernier à 10:00']]);
});

test('3. arrival without a stop (KIP-848)', () => {
  const r = top({ epoch: 7, facts: { story: story({ moves: [move({ exact: false, durationMs: undefined, joined: ['app-0'], left: [] })], arrivals: 1 }) } });
  assert.deepEqual(said(r), ['warn', '1 arrivée à 10:00, aucun départ', 'app-0 est là, mais ne lit encore rien']);
  assert.deepEqual(tiles(r).slice(0, 2), [['members', '2 → 3 membres', 'à l’époque 7'], ['stops', '0 arrêt', 'protocole consumer, sans pause']]);
});

test('3b. changes that Kafka counts, without their hours or their member', () => {
  const changes = { count: 120, from: NOW - 3600, last: NOW - 60, over: true };
  const r = top({ epoch: 245, members: 2, facts: { changes, restless: true } });
  assert.deepEqual(said(r), ['warn', '120 changements d’affectation en 1 h', 'Kafka ne dit pas quel membre part ou revient']);
  assert.deepEqual(tiles(r).slice(0, 2), [['members', '2 membres', 'à l’époque 245'], ['stops', '0 arrêt', 'protocole consumer, sans pause']]);
  // A single restart is said, without raising anything; it does not explain a lag older than the period.
  const few = { ...changes, count: 2, over: false };
  assert.deepEqual(said(top({ epoch: 9, facts: { changes: few } })).slice(0, 2), ['note', '2 changements d’affectation en 1 h']);
  assert.match(top({ epoch: 9, total: { late: 1 }, facts: { changes: few } }).verdict.nom, /^En retard depuis /);
  // Far from the start of the lag: a figure among the others.
  const far = top({ epoch: 9, total: { late: 2, behind: 120 }, facts: { changes: few, moment: moment({ near: 0 }) } });
  assert.deepEqual(tiles(far).filter(([id]) => id === 'moves'), [['moves', '2 changements d’affectation en 1 h', 'le dernier vers 11:59']]);
});

test('4. a change less than an hour before: the minutes between the hours as written', () => {
  const r = top({ total: { late: 1 }, facts: { moment: moment({ change: { at: AT - 240, text: 'offsets déplacés' } }) } });
  assert.deepEqual(said(r), ['warn', 'Un changement 4 min avant', '09:56, offsets déplacés']);
  assert.deepEqual(r.items.map((i) => i.id), ['alerts', 'commits', 'assign']);
});

test('5. a machine, a member or the whole consumer group slows down', () => {
  const r = top({ total: { late: 1, behind: 600 }, facts: { moment: moment(), rung: [{ name: 'Retard croissant', since: AT + 3600, until: null }] } });
  assert.deepEqual(said(r), ['bad', '10.0.0.1 ralentit à 10:00', '4,3 msg/s lus l’heure d’avant, 2,5 l’heure d’après']);
  assert.deepEqual(tiles(r), [['alerts', '1 alerte', 'Retard croissant, depuis 11:00'], ['commits', '144 commits', 'le dernier il y a moins de 5 s'], ['assign', '300 ms', 'pour répartir les partitions']]);
  // The colour of the pill: amber while the age is under 5 min.
  assert.equal(top({ total: { late: 1, behind: 60 }, facts: { moment: moment() } }).verdict.niveau, 'warn');
  const all = top({ facts: { moment: moment({ around: { slowed: { who: 'group' }, group: { read: [9, 4] }, machines: [], members: [] } }) } });
  assert.deepEqual(said(all).slice(1), ['Tout le consumer group ralentit à 10:00', '9 msg/s lus l’heure d’avant, 4 l’heure d’après']);
  const one = top({ facts: { moment: moment({ around: { slowed: { who: 'member', host: 'h', member: 'app-0' }, group: { read: [9, 4] }, machines: [], members: [{ name: 'app-0', host: 'h', read: [2, null] }] } }) } });
  assert.deepEqual(said(one).slice(1), ['app-0 ralentit à 10:00', '2 msg/s lus l’heure d’avant, – l’heure d’après']);
});

test('6. late with nothing that explains it, and no rate of commits', () => {
  const r = top({ total: { late: 1 }, facts: { assignMs: null, commits: { ...commits, now: null, last: null, why: 'group.commits.why.denied' }, near: [{ on: { kind: 'broker', name: '2' } }] } });
  assert.deepEqual(said(r), ['warn', 'En retard depuis 10:00', 'rien, dans ce consumer group, ne l’explique']);
  assert.deepEqual(tiles(r), [['alerts', '0 alerte', '1 autre sur le broker 2'], ['commits', '–', 'dernier commit inconnu']]);
  assert.equal(r.items[1].testid, 'group-history-commits');
  // The rate alone is unknown: the dash is beside words that say of what the last one is.
  const dated = top({ total: { late: 1 }, facts: { assignMs: null, commits: { ...commits, now: null, why: 'group.commits.why.denied' } } });
  assert.deepEqual(tiles(dated).at(-1), ['commits', '–', 'dernier commit il y a moins de 5 s']);
});

test('7. a lag made up', () => {
  const r = top({ facts: { caught: { since: AT, until: AT + 1800, open: false } } });
  assert.deepEqual(said(r), ['note', 'En retard de 10:00 à 10:30, rattrapé', 'jusqu’à 10 min de retard, 42 non lus']);
});

test('8. nothing, over the period read', () => {
  assert.deepEqual(said(top()), ['ok', 'Rien ne l’a perturbé en 24 h', 'les mêmes 3 membres, sans un arrêt']);
  assert.equal(top({ facts: { since: NOW - 7 * DAY } }).verdict.nom, 'Rien ne l’a perturbé en 7 j');
});

test('9. a rebalance under way is the answer, before what the past hours counted and before « no member »', () => {
  const group = (o: object = {}) => ({ summary: { type: 'consumer', ...o }, group: { state: 'Reconciling', type: 'consumer', assignment_epoch: 7, members: Array(3).fill({}) } });
  const r = top({ group: group({ rebalances: { count: 0, longest_ms: 100_268_278, source: 'epoch', over: true } }), facts: { going: { s: 100_268 } } });
  assert.deepEqual(said(r), ['warn', 'Rééquilibrage en cours depuis 1 j 3 h', 'il ne se stabilise pas']);
  assert.deepEqual(tiles(r)[0], ['members', '3 membres', 'à l’époque 7']);
  const short = top({ group: group(), facts: { going: { s: null } } });
  assert.deepEqual(said(short), ['note', 'Rééquilibrage en cours', 'ses partitions changent de mains']);
  // While it prepares, Kafka tells no member of a classic group: nobody has left for all that.
  const preparing = top({ members: 0, facts: { going: { s: 4 } } });
  assert.deepEqual([preparing.verdict.niveau, preparing.verdict.nom], ['note', 'Rééquilibrage en cours']);
  assert.ok(!tiles(preparing).some(([id]) => id === 'members'));
});

test('the two languages have the same words', () => assert.deepEqual(Object.keys(en), Object.keys(fr)));

test('a share group: no commit figure, and its members come and go without a rebalance', () => {
  const group = { summary: { type: 'share' }, group: { type: 'share', members: Array(3).fill({}) } };
  const calm = top({ group, facts: { assignMs: null } });
  assert.deepEqual(calm.items.map((i) => i.id), ['alerts']);
  const came = top({ group, facts: { assignMs: null, story: story({ moves: [move({ exact: false, durationMs: undefined, joined: ['app-0'], left: [] })], arrivals: 1 }) } });
  assert.deepEqual(tiles(came)[0], ['members', '2 → 3 membres', 'le broker partage']);
  assert.deepEqual(came.items.map((i) => i.id), ['members', 'alerts']);
});

test('a manual group that is read has no member and is not left alone', () => {
  const r = top({ members: 0, group: { summary: { coordination: 'manual', active: 'active' }, group: { members: [] } }, facts: { moment: null } });
  assert.deepEqual([r.verdict.niveau, r.verdict.texte], ['ok', 'lu sans un arrêt']);
  assert.ok(!tiles(r).some(([id]) => id === 'members'));
});

test('2c. the rebalances said are those that count, not every one drawn', () => {
  const s = story({ moves: [move(), move(), move()], turns: 1, departures: 3, arrivals: 3, mover: { key: 'app-3', departures: 3, arrivals: 3 } });
  assert.match(top({ facts: { story: s } }).verdict.nom, /^1 rééquilibrage\b/);
});

test('2b. moves that count for nothing are not said as « 0 rebalances »: the verdict falls to the arrivals and the departures', () => {
  const r = top({ facts: { story: story({ moves: [move()], turns: 0, departures: 1 }) } });
  assert.doesNotMatch(String(r.verdict.nom), /^0 /);
  assert.doesNotMatch(String(r.verdict.nom), /rééquilibrage/);
  // A departure is not said an arrival, and a classic group has no « consumer protocol, without a pause ».
  assert.deepEqual([r.verdict.nom, r.verdict.texte], ['Arrivées : 0, départs : 1, le dernier à 10:00', 'app-0 est parti']);
  assert.ok(!tiles(r).some(([id]) => id === 'stops'));
});

test('5. « each » only when every duration is written alike: a bound is a minimum, else the longest is told', () => {
  const label = (moves: object[]) => tiles(top({ facts: { story: story({ moves, departures: 2, arrivals: 2, mover: { key: 'app-3', departures: 2, arrivals: 2 }, stoppedMs: 90_000, stoppedAtLeast: true }), restless: true } }))[0][2];
  assert.equal(label([move({ durationBound: true }), move({ durationBound: true })]), 'en tout, au moins 48 s chacun');
  assert.equal(label([move(), move({ durationMs: 40_000 })]), 'en tout, dont un de 48 s');
  assert.equal(label([move({ durationBound: true }), move({ durationMs: undefined })]), 'en tout, dont un d’au moins 48 s');
});
