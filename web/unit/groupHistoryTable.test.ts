// The journal of the History tab of a consumer group, one case after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GroupDetail } from '../src/lib/api/groups.ts';
import type { GroupModel } from '../src/lib/groupModel.ts';
import type { HistoryFacts } from '../src/pages/group/history/facts.ts';
import type { Told } from '../src/pages/group/history/pick.ts';
import type { Shown } from '../src/pages/group/history/frame.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { journal } = await import('../src/pages/group/history/table.ts');
const { fr, en } = await import('../src/lib/i18n/groupHistoryTab.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const DAY = 86_400;
const NOW = 20 * DAY + 12 * 3600;
const AT = NOW - 7200;
let ids = 0;
function told(at: number, o: { left?: string[]; joined?: string[]; exact?: boolean; ms?: number | null; details?: object } = {}): Told {
  const exact = o.exact ?? true;
  const ms = o.ms === null ? undefined : (o.ms ?? 48_000);
  const id = String(++ids);
  return {
    id,
    move: { at, from: at - (exact ? (ms ?? 0) / 1000 : 0), exact, ...(exact && ms !== undefined ? { durationMs: ms } : {}), vague: false, joined: o.joined ?? [], left: o.left ?? [] },
    event: { id: Number(id), ts_lo: 0, ts_hi: at * 1000, type: exact ? 'group_rebalanced' : 'group_members_changed', severity: 'info', subject: 'g', details: { members: 3, ...o.details } },
  } as Told;
}
type O = { moves?: Told[]; facts?: Partial<Record<keyof HistoryFacts, unknown>>; members?: number; model?: object; total?: object; group?: object; epoch?: number; shown?: Shown; narrow?: boolean };
function read(o: O = {}) {
  const facts = { story: { atLeast: false, since: NOW - DAY, mover: null }, since: NOW - DAY, rung: [], near: [], done: [], commits: { now: 144, last: NOW - 2, steady: true }, moment: null, caught: null, ...o.facts } as unknown as HistoryFacts;
  const model = { now: NOW, win: { from: NOW - DAY, step: 900, cols: 96 }, since: NOW - DAY, cut: false, spell: null, total: { late: 0, partitions: 6, rows: [], behindCells: Array(96).fill(null), lagCells: Array(96).fill(null), ...o.total }, ...o.model } as unknown as GroupModel;
  const group = { group: { members: Array(o.members ?? 3).fill({}), ...(o.epoch ? { assignment_epoch: o.epoch } : {}) }, ...o.group } as unknown as GroupDetail;
  return journal({ model, facts, moves: o.moves ?? [], group, shown: o.shown, narrow: o.narrow, words });
}
const said = (l: ReturnType<typeof read>['lines'][number]) => `${l.lead}${l.rest}`;
const of = (r: ReturnType<typeof read>, genre: string) => r.lines.filter((l) => l.genre === genre);

test('nothing happened: one line says what did not', () => {
  const r = read();
  assert.deepEqual(r.lines.map((l) => [l.when, l.what, l.rest]), [['en 24 h', 'Inchangé', 'Ni rééquilibrage, ni arrivée, ni départ, ni alerte, ni geste ; 144 commits par minute, sans interruption']]);
  assert.deepEqual([r.dated, r.most, r.lines[0].pick], [false, null, null]);
});

test('a rebalance under way has its line, and is not among what did not happen', () => {
  const r = read({ epoch: 7, facts: { going: { s: 5400 } } });
  assert.deepEqual([r.lines[0].what, said(r.lines[0]), r.lines[0].tookText, r.lines[0].ongoing], ['Rééquilibrage', 'En cours : ses partitions changent de mains', '1 h 30', true]);
  assert.match(r.lines[0].when, /^vers .*10:30$/);
  assert.ok(!/rééquilibrage/i.test(of(r, 'calm')[0].rest));
  assert.equal(read({ facts: { going: { s: null } } }).lines[0].tookText, '–');
});

test('changes that Kafka only counts: a line of their own, and nothing false in the line of what did not happen', () => {
  const r = read({ epoch: 245, members: 2, facts: { changes: { count: 120, from: NOW - 3600, last: NOW - 60, over: true } } });
  assert.match(r.lines[0].when, /^vers .*11:59$/);
  assert.deepEqual([r.lines[0].what, said(r.lines[0]), r.lines[0].tookText], ['Rééquilibrage', '120 changements d’affectation en 1 h, le dernier à cette heure ; Kafka ne dit pas quel membre part ou revient', 'sans arrêt']);
  assert.deepEqual(r.lines[0].pick, { kind: 'changes' });
  assert.equal(r.lines[1].rest, 'Ni alerte, ni geste ; 144 commits par minute, sans interruption');
  assert.deepEqual(read({ epoch: 245, facts: { changes: { count: 2, from: NOW - 3600, last: null, over: false } }, shown: { move: false } }).lines.map((l) => l.genre), ['calm']);
});

test('a departure and a return, then stable or not', () => {
  const moves = [told(AT, { left: ['app-3'], details: { members: 2, generation: 119, previous_generation: 118 } }), told(AT + 48, { joined: ['app-3'], details: { generation: 120 } })];
  const r = read({ moves });
  assert.deepEqual([r.dated, r.most], [true, 48]);
  const [back, gone] = r.lines;
  assert.deepEqual([gone.what, gone.chip, said(gone), gone.members, gone.stable, gone.restless, gone.generation], ['Départ', 'go', 'app-3 est parti, 6 partitions reprises par les 2 autres', '2', 'aucun', true, '118 → 119']);
  assert.deepEqual([back.what, back.chip, said(back), back.stable, back.tookText, back.bar], ['Retour', 'come', 'app-3 est revenu, 6 partitions réparties entre 3', 'en cours', '48 s', true]);
  assert.deepEqual(back.pick, { kind: 'move', id: moves[1].id });
  assert.equal(said(read({ moves, narrow: true }).lines[1]), 'app-3 parti, 6 partitions pour les 2 autres');
});

test('an arrival seen between captures: no stop with the consumer protocol, else unknown', () => {
  const moves = [told(AT, { exact: false, joined: ['app-4'], details: { members: undefined, to: 4 } })];
  const [a] = read({ moves, epoch: 42 }).lines;
  assert.deepEqual([a.what, a.chip, said(a), a.took, a.tookText, a.stable, a.generation], ['Arrivée', 'seen', 'app-4 est arrivé, 4 membres', null, 'sans arrêt', '–', '–']);
  assert.equal(read({ moves }).lines[0].tookText, 'durée inconnue');
});

test('the members did not change; all leave', () => {
  assert.equal(said(read({ moves: [told(AT)] }).lines[0]), 'les membres n’ont pas changé');
  const moves = [told(AT, { left: ['a', 'b'], details: { members: 0 } })];
  const r = read({ moves, members: 0, facts: { moment: { kind: 'gone', at: AT } } });
  const [left] = of(r, 'departure');
  assert.deepEqual([said(left), left.moment], ['Les 2 membres partent ensemble : plus personne ne lit les 6 partitions', 1]);
});

test('more than 24 dated rebalances: the last six, the others in one line', () => {
  const rounds = (n: number) => Array.from({ length: n }, (_, i) => told(AT + i * 60, { [i % 2 ? 'joined' : 'left']: ['app-3'], details: { generation: i + 2 } }));
  assert.equal(of(read({ moves: rounds(24) }), 'others').length, 0);
  const r = read({ moves: rounds(30), facts: { story: { atLeast: false, since: NOW - DAY, mover: { key: 'app-3', every: 120 } } } });
  const [others] = of(r, 'others');
  assert.deepEqual([others.what, others.rest, others.tookText, others.generation, others.folded.length], ['12 autres', 'app-3 part, puis revient, toutes les 2 min', '48 s chacun', '2 à 25', 24]);
  assert.equal(r.lines.filter((l) => l.chip).length, 6);
  assert.equal(r.lines.indexOf(others), 6);
  const least = read({ moves: rounds(30), facts: { story: { atLeast: true, since: NOW - DAY, mover: null } } });
  assert.deepEqual([of(least, 'others')[0].what, of(least, 'others')[0].rest], ['au moins 24 autres', 'les membres changent']);
});

const rung = (o: object) => ({ key: 'e1', name: 'Retard croissant', type: 'growing_lag', since: AT + 3600, until: null, on: null, ...o });
const spell = { spell: { since: AT, open: false } };

test('alerts: the delay since the lag began or all left, and those of a neighbour with their object', () => {
  const r = read({ model: spell, total: { late: 1 }, facts: { rung: [rung({})], near: [rung({ key: 'e2', name: 'Disque', since: AT - 600, until: AT - 60, on: { kind: 'broker', name: '2' } })] } });
  const [own, near] = of(r, 'alert');
  assert.deepEqual([said(own), own.bad, own.tookText, own.ongoing, own.members], ['Retard croissant, 1 h 00 après le début du retard', true, '1 h 00', true, '3']);
  assert.deepEqual([said(near), near.bad, near.tookText, near.ongoing], ['Disque, sur le broker 2', false, '9 min', false]);
  const gone = read({ members: 0, facts: { rung: [rung({})], moment: { kind: 'gone', at: AT } } });
  assert.match(said(of(gone, 'alert')[0]), /après le départ$/);
});

const around = (who: string) => ({ slowed: { who, host: 'h1', member: 'app-1' }, group: { read: [9, 4] }, machines: [{ host: 'h1', read: [4.3, 2.5] }, { host: 'h2', read: [4, 4] }, { host: 'h3', read: [4, 4] }], members: [{ name: 'app-1', host: 'h1', read: [2, null] }] });
const moment = (o: object = {}) => ({ kind: 'began', at: AT, around: around('machine'), still: true, change: null, ...o });
const late = { late: 1, rows: [{ late: true, host: 'h1' }, { late: true, host: 'h1' }] };

test('the machine, the member or the whole consumer group that reads less, listed after the lag it explains', () => {
  const r = read({ model: spell, total: late, facts: { moment: moment() } });
  assert.deepEqual(r.lines.slice(0, 2).map((l) => [l.genre, l.what, said(l), l.moment]), [['lag', 'Retard', 'Début du retard, sur 2 partitions lues par la machine h1', 3], ['slow', 'Machine', 'h1 lit moins : 4,3 → 2,5 msg/s, les 2 autres tiennent', 0]]);
  assert.equal(said(of(read({ facts: { moment: moment({ around: around('member') }) } }), 'slow')[0]), 'app-1 lit moins : 2 → – msg/s, les 2 autres tiennent');
  assert.equal(said(of(read({ facts: { moment: moment({ around: around('group') }) } }), 'slow')[0]), 'Tout le consumer group lit moins : 9 → 4 msg/s');
  assert.equal(of(read({ facts: { moment: moment({ change: { at: AT - 60 } }) } }), 'slow').length, 0);
});

test('already late before the period; the lag rises again; a lag caught up', () => {
  const before = of(read({ model: { spell: { open: true } }, total: { late: 1 } }), 'lag')[0];
  assert.deepEqual([before.rest, before.tookText, before.ongoing], ['Déjà en retard', '24 h au moins', true]);
  assert.match(before.when, /^avant /);
  const rises = of(read({ facts: { moment: moment({ kind: 'rises', around: null, change: { at: AT - 240 } }) } }), 'lag')[0];
  assert.deepEqual([rises.rest, rises.moment, rises.when], ['Le retard remonte, 4 min après le changement', 2, rises.when]);
  assert.match(rises.when, /^vers .*10:00$/);
  const cells = (v: number) => Array(96).fill(v);
  const caught = of(read({ total: { behindCells: cells(600), lagCells: cells(42) }, facts: { caught: { since: AT, until: AT + 1800, open: false } } }), 'lag')[0];
  assert.deepEqual([caught.rest, caught.tookText, caught.pick], ['En retard, puis rattrapé : jusqu’à 10 min, 42 messages non lus', '30 min', { kind: 'caught' }]);
  assert.equal(of(read({ facts: { caught: { since: AT, until: AT + 1800, open: false } } }), 'lag')[0].rest, 'En retard, puis rattrapé');
});

test('gestures with their author, and the last commit when nobody reads', () => {
  const done = [{ at: AT, text: 'Nouveau modèle', by: 'ops', mark: { key: 'a1', kind: 'note', type: 'note' } }];
  const r = read({ members: 0, facts: { done, commits: { now: null, last: NOW - 12 * DAY, steady: false } } });
  assert.deepEqual(r.lines.slice(0, 2).map((l) => [l.genre, l.what, said(l), l.tookText]), [['done', 'Annotation', 'Nouveau modèle, par ops', ''], ['commit', 'Commit', 'Dernier commit, avant l’arrêt', '12 j']]);
  assert.equal(r.lines[2].rest, 'Ni rééquilibrage, ni arrivée, ni alerte');
});

test('not collected: since when, then what is not known', () => {
  const r = read({ model: { cut: true }, facts: { since: AT, commits: { now: 72, last: NOW - 600, steady: false } } });
  assert.deepEqual(r.lines.map((l) => [l.when, l.what]), [[r.lines[0].when, 'Inchangé'], [r.lines[1].when, 'Pas collecté']]);
  assert.match(r.lines[0].when, /^depuis .*10:00$/);
  assert.match(r.lines[1].when, /^avant .*10:00$/);
  assert.deepEqual([r.lines.length], [2]);
  assert.match(r.lines[0].rest, /commits 72 par minute à .*11:50$/);
});

test('the latest first, and the filter hides a kind but never the lag', () => {
  const o: O = { model: spell, total: late, moves: [told(AT + 100)], facts: { rung: [rung({})], done: [{ at: AT + 200, text: 'x', mark: { key: 'a1', kind: 'gesture', type: 'action.x' } }] } };
  assert.deepEqual(read(o).lines.map((l) => l.genre), ['alert', 'done', 'changes', 'lag', 'calm']);
  const r = read({ ...o, shown: { move: false, alerts: false, done: false, commit: false } });
  assert.deepEqual(r.lines.map((l) => l.genre), ['lag']);
});

test('what is not known is never written 0', () => {
  const r = read({ moves: [told(AT, { exact: false, joined: ['a'], details: { members: undefined } })], group: { group: { members: [] }, coord_lost: true }, facts: { commits: { now: null, last: null, steady: false } } });
  for (const l of r.lines) for (const v of [l.members, l.stable, l.generation, l.tookText, l.rest]) assert.doesNotMatch(v, /(^|\s)0(\s|$)/);
  assert.equal(r.lines[0].members, '–');
});

test('every key of the table has both languages', () => {
  assert.deepEqual(Object.keys(en).sort(), Object.keys(fr).sort());
});
