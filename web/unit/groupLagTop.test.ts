// The verdict and the figures at the head of the Lag tab, one case after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GroupDetail } from '../src/lib/api/groups.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { groupModel } = await import('../src/lib/groupModel.ts');
const { story } = await import('../src/lib/groupDay.ts');
const { topline } = await import('../src/pages/group/lag/top.ts');
const { fr, en } = await import('../src/lib/i18n/groupLag.ts');
const groups = await import('../src/lib/i18n/groups.ts');

const catalogue = { ...groups.fr, ...fr } as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;

const AT = 2_000_000;
interface P { m?: number; topic?: string; produced?: number; read?: number | null; lag?: number; behind?: number | null; open?: boolean; past?: number; lost?: number }
interface O { behind?: number[]; summary?: object; members?: number; at?: number; narrow?: boolean; coordLost?: boolean; total?: number; detail?: object; volume?: Parameters<typeof topline>[0]['volume'] }
function top(parts: P[], o: O = {}) {
  const members = Array.from({ length: o.members ?? 2 }, (_, i) => ({ id: `m${i}`, client_id: `app-${i}`, client_host: `10.0.0.${i}` }));
  const positions = parts.map((p, j) => ({ topic: p.topic ?? 't', partition: j, member: members.length ? `m${p.m ?? 0}` : undefined, leader: 1, produced: p.produced ?? 4, rate: p.read === null ? undefined : (p.read ?? p.produced ?? 4), lag: p.lag ?? 0, lost: p.lost, beyond_end: p.past, behind: p.behind === null ? undefined : (p.behind ?? 0), retention_left_open: p.open, last_advance: (AT - 3600) * 1000 }));
  const detail = { at: AT * 1000, summary: { name: 'g', ...o.summary }, group: { name: 'g', state: 'Stable', members }, positions, positions_total: o.total ?? parts.length, brokers: [{ id: 1, rack: 'a' }], roles: {}, ...(o.coordLost ? { coord_lost: { since: 0, cause: 'aside' } } : {}), ...o.detail } as unknown as GroupDetail;
  // With `behind`, a grid of the first partition: its worst age column by column, up to now.
  const grids = o.behind ? { t: { from: AT - o.behind.length * 900, step: 900, hours: o.behind.length, rows: [{ partition: 0, cells: o.behind.map(() => 0), behind: o.behind }] } as never } : {};
  const model = groupModel({ detail, grids, at: AT * 1000 });
  return topline({ model, story: story(model, []), group: detail, at: o.at, period: null, narrow: !!o.narrow, words, volume: o.volume });
}
type Top = ReturnType<typeof top>;
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');
const said = (r: Top) => [r.verdict.niveau, r.verdict.nom, r.verdict.texte];
const tiles = (r: Top) => r.items.map((i) => [i.id, i.valeur, i.libelle]);
const item = (r: Top, id: string) => r.items.find((i) => i.id === id)!;
const late: P = { behind: 4 * 3600_000, lag: 1000, read: 2 };

test('no member: what waits, what is erased, what is produced', () => {
  const r = top([{ ...late, lost: 10 }, late], { members: 0 });
  assert.deepEqual([r.verdict.niveau, r.verdict.nom], ['bad', '2 partitions sur 2 en retard']);
  assert.match(r.verdict.texte, /^aucun lecteur depuis \d\d:\d\d$/);
  assert.deepEqual(r.items.map((i) => [i.id, i.valeur.replace(/\s/g, ' ')]), [['readable', '1 990'], ['erased', '10'], ['total', '2 000'], ['produced', '8 msg/s']]);
  assert.equal(r.items[0].testid, 'group-lag-readable');
  // What is deleted is not known: nothing is said to be still readable.
  assert.deepEqual(tiles(top([late, late], { members: 0 }))[0].slice(2), ['non lus']);
});

test('a lost coordinator and no member known is not "no reader"', () => {
  const r = top([late], { members: 0, coordLost: true });
  assert.deepEqual(said(r), ['mute', 'Membres inconnus', 'le coordinateur est injoignable']);
  assert.deepEqual(r.items, []);
});

test('a date long past: late by the age of its topics, the partitions are not kept', () => {
  const readings = [{ topic: 't', lag: 500, rate: 2, behind: { age: 3 * 3600_000 } }];
  const r = top([], { at: AT * 1000, detail: { positions: null, readings } });
  assert.deepEqual(said(r), ['bad', 'En retard de 3 h 00', 'détail par partition gardé 3 jours']);
  assert.deepEqual(tiles(r).map((i) => i.slice(1).map(plain))[0], ['500', 'non lus à cette date']);
  const fine = top([], { at: AT * 1000, detail: { positions: null, readings: [{ topic: 't', lag: 3, rate: 2, behind: { age: 2000 } }] } });
  assert.deepEqual(said(fine).slice(0, 2), ['ok', 'Aucune partition en retard']);
});

test('past the end of the log: it wins over the lag', () => {
  const r = top([{ past: 5 }, { behind: 0 }], { summary: { usual: { lag: { value: 112 } } } });
  assert.deepEqual(said(r), ['bad', '1 partition sur 2 après la fin du log', 'position plus loin que le dernier message : rien n’y sera lu avant']);
  assert.deepEqual(tiles(r), [['others', '1 à jour', 'les autres partitions'], ['unread', '0', 'non lus, 112 d’habitude'], ['reads', '8 msg/s', 'lus sur 8 produits']]);
  assert.deepEqual(r.items.map((i) => i.valeurTestid), ['group-behind', 'group-lag', 'group-catchup']);
  assert.equal(item(top([{ past: 5 }]), 'unread').valeur, 'après la fin du log');
  // No other partition: the tile does not speak of any.
  assert.deepEqual(tiles(top([{ past: 5 }]))[0], ['others', '0 à jour', 'aucune autre partition']);
});

test('none late: the last lag, what waits and the good pace', () => {
  const r = top([{}, {}], { summary: { usual: { read_p95: { value: 5190 } } } });
  assert.deepEqual(said(r), ['ok', 'Aucune partition en retard', '']);
  assert.equal(top([{}], { behind: [0, 0, 0, 0] }).verdict.texte, 'ni maintenant, ni en 24 h');
  assert.equal(top([{}], { behind: [0, 0, 0, 0], at: AT * 1000 }).verdict.texte, 'ni à cette date, ni en 24 h');
  assert.match(top([{}], { behind: [0, 420, 0, 0] }).verdict.texte, /^dernier retard : 7 min, fini vers \d\d:\d\d$/);
  assert.match(top([{}], { behind: [420, 420, 0, 0] }).verdict.texte, /^en retard avant \d\d:\d\d$/);
  assert.equal(r.items[0].libelle, 'non lus en ce moment');
  assert.deepEqual(tiles(r)[1], ['reads', 'lit 100 %', '8 msg/s sur 8 produits']);
  assert.equal(item(r, 'pace').bulle, '95 % du temps, il lit moins que cela (7 jours)');
});

test('an unknown age is not said up to date, an unknown figure is a dash, never 0', () => {
  const r = top([{ behind: null, lag: 50, read: null }]);
  assert.deepEqual([r.verdict.niveau, r.verdict.nom], ['mute', 'Retard inconnu']);
  assert.deepEqual([item(r, 'reads').valeur, item(r, 'reads').indisponible], ['–', true]);
  const l = top([{ ...late, read: null }, { behind: null, read: null }]);
  assert.equal(item(l, 'reads').valeur, '–');
  assert.deepEqual([item(l, 'catch').valeur, item(l, 'margin').valeur], ['–', '–']);
});

test('late: the colour of the pill, one machine, what the lag gains, its age', () => {
  const summary = { level: { state: 'warn' }, usual: { lag: { value: 16 } } };
  const r = top([late, { m: 1 }], { summary });
  assert.deepEqual([r.verdict.niveau, r.verdict.nom], ['warn', '1 partition sur 2']);
  assert.match(r.verdict.texte, /^en retard depuis .*, une machine · 1 se creuse encore$/);
  assert.doesNotMatch(r.verdict.texte, /depuis plus de/);
  assert.deepEqual([plain(item(r, 'unread').unite), item(r, 'unread').libelle, item(r, 'unread').niveau], ['↗ +7 200/h', 'non lus, 16 d’habitude', 'warn']);
  assert.deepEqual(tiles(r).slice(1, 3), [['age', '4 h 00', 'âge du plus ancien non lu'], ['reads', 'lit 75 %', '6 msg/s sur 8']]);
  assert.equal(top([late, { m: 1 }], { summary: { level: { state: 'bad' } } }).verdict.niveau, 'bad');
  assert.equal(item(top([{ ...late, open: true }], { narrow: true }), 'age').libelle, 'du plus ancien non lu');
  assert.equal(item(top([{ ...late, open: true }]), 'age').valeur, 'plus de 4 h 00');
});

test('catch-up: draining, never, at its good pace', () => {
  const drains = top([{ ...late, read: 6 }, {}], { summary: { catchup: { state: 'eta', eta_ms: 1800_000 } } });
  assert.deepEqual([item(drains, 'catch').valeur, item(drains, 'catch').valeurTestid], ['se résorbe', 'group-catchup']);
  assert.match(item(drains, 'catch').libelle, /^à jour vers \d\d:\d\d, estimé au rythme actuel$/);
  assert.equal(item(top([late], { summary: { catchup: { state: 'never' } } }), 'catch').libelle, 'il lit moins qu’on ne produit');
  const hypothesis = { read_p95: 37, produced: 30, days: 7, eta_ms: 3600_000 };
  const at = item(top([late], { summary: { catchup: { state: 'never', hypothesis } } }), 'catch');
  assert.match(at.libelle, /^rattrapé vers \d\d:\d\d à 37 msg\/s$/);
  assert.match(at.bulle!, /37 msg\/s.*30 msg\/s sur 1 topic, mesuré sur 7 jours/);
  assert.equal(item(top([late], { summary: { catchup: { state: 'never', hypothesis: { ...hypothesis, eta_ms: undefined } } } }), 'catch').libelle, 'même à 37 msg/s');
});

test('keeping pace, said of the whole by the server: the lag of the late partitions still grows', () => {
  const r = top([late, { read: 400, produced: 400 }], { summary: { catchup: { state: 'keeping_pace' } } });
  assert.deepEqual([item(r, 'catch').valeur, item(r, 'catch').libelle], ['suit la production', 'sauf 1 partition']);
  assert.match(plain(item(r, 'unread').unite), /^↗ \+/);
});

test('the whole reads what is produced but for some partitions: never caught up, because of them', () => {
  const frozen = { ...late, read: 0, produced: 4 };
  const r = top([frozen, { read: 400, produced: 400 }], { summary: { catchup: { state: 'never' } } });
  assert.deepEqual([item(r, 'catch').valeur, item(r, 'catch').libelle], ['ne rattrape pas', 'à cause de 1 partition']);
});

test('the partitions up to date do not make a lag that nobody reads drain', () => {
  const r = top([{ ...late, read: 0, produced: 0 }, { read: 401, produced: 400 }], { summary: { catchup: { state: 'stopped' } } });
  assert.deepEqual([item(r, 'catch').valeur, item(r, 'catch').libelle], ['ne rattrape pas', 'rien n’y est lu']);
  assert.equal(item(r, 'unread').unite, undefined);
});

test('a lag said stable gains nothing an hour', () => {
  const r = top([{ ...late, read: 3.9 }], { summary: { catchup: { state: 'keeping_pace' } } });
  assert.equal(item(r, 'catch').valeur, 'suit la production');
  assert.equal(item(r, 'unread').unite, undefined);
});

test('before a loss: to the hour, "at most", bytes, why not, and what is deleted already', () => {
  const margin = (retention_left: object, more: object = {}) => item(top([late], { summary: { retention_left, ...more } }), 'margin');
  assert.equal(margin({ ms: (6 * 86400 + 19 * 3600 + 600) * 1000 }).valeur, '6 j 19 h');
  assert.equal(margin({ ms: 7 * 86400_000 }).valeur, '7 j');
  assert.match(margin({ ms: 1000, open: true, bytes_too: true }).bulle!, /^Au plus.*rétention en octets/);
  assert.deepEqual([margin({ reason: 'compacted' }).valeur, margin({ reason: 'compacted' }).bulle], ['–', 'Topic compacté']);
  assert.deepEqual([margin({ lost: true }, { lost: 30 }).valeur, margin({ lost: true }, { lost: 30 }).libelle], ['30', 'déjà effacés sans être lus']);
});

test('the bubble of "reads": nothing unusual, or what coincides', () => {
  const bubble = (lag_context?: object) => item(top([late], { summary: { lag_context } }), 'reads').bulle;
  assert.equal(bubble(), undefined);
  assert.equal(bubble({}), t('lagtrend.co.nothing'));
  assert.equal(bubble({ slow: 0.5 }), t('lagtrend.co.slow', { pct: 50 }));
});

test('at a past date: neither catch-up nor loss', () => {
  assert.deepEqual(top([late], { at: AT * 1000 }).items.map((i) => i.id), ['unread', 'age', 'reads']);
});

test('two topics: the rates are those of all the positions, not the base of the catch-up', () => {
  const r = top([{ ...late, topic: 'a', produced: 10, read: 1 }, { topic: 'b', produced: 20, read: 20 }], { summary: { catchup: { state: 'never', read: 1, produced: 10 } } });
  assert.equal(item(r, 'reads').libelle, '21 msg/s sur 30');
});

test('a page of the positions is said', () => {
  assert.match(top([late], { total: 40 }).verdict.texte, /1 position lue sur 40$/);
});

test('both languages', () => assert.deepEqual(Object.keys(en), Object.keys(fr)));

test('a manual group is read by somebody: not "no reader"', () => {
  const r = top([late, {}], { members: 0, summary: { coordination: 'manual', active: 'active' } });
  assert.deepEqual([r.verdict.niveau, r.verdict.nom], ['bad', '1 partition sur 2']);
  assert.ok(!r.verdict.texte.includes('lecteur'), r.verdict.texte);
});

test('unread messages of an age not known take the green away, and are counted', () => {
  const r = top([{}, {}, { behind: null, lag: 1_000_000 }]);
  assert.deepEqual(said(r), ['mute', 'Retard inconnu', '1 partition pas mesurée']);
  assert.match(top([late, { behind: null, lag: 5 }]).verdict.texte, / · 1 partition pas mesurée$/);
});

test('the catch-up is the server’s: its longest, or never, never a sum of the screen', () => {
  const parts = [{ ...late, lag: 1_000_000, read: 1004 }, { ...late, topic: 'b', lag: 1_000_000, read: 14 }];
  const eta = item(top(parts, { summary: { catchup: { state: 'eta', eta_ms: 27 * 3600_000 } } }), 'catch');
  assert.match(eta.libelle, /^à jour en .*estimé au rythme actuel$/);
  assert.equal(item(top(parts, { summary: { catchup: { state: 'never' } } }), 'catch').valeur, 'ne rattrape pas');
  assert.equal(item(top(parts), 'catch').valeur, '–');
});

test('read and produced are compared where both are known', () => {
  assert.equal(item(top([{ produced: 10, read: 10 }, { produced: 10, read: null }]), 'reads').valeur, 'lit 100 %');
  assert.equal(item(top([{ produced: 10, read: null }]), 'reads').valeur, '–');
});

test('a date of another day says its day', () => {
  const r = top([{}], { behind: [420, ...Array.from({ length: 300 }, () => 0)] });
  assert.match(r.verdict.texte, /^en retard avant .*\d\d[\/ ].*\d\d:\d\d$/);
});

test('a partition whose lag is not read: no good answer', () => {
  const r = top([{ behind: 0 }, { behind: 0 }], { detail: { positions: [{ topic: 't', partition: 0, member: 'm0', lag: 0, behind: 0, rate: 4, produced: 4 }, { topic: 't', partition: 1, member: 'm0' }] } });
  assert.deepEqual([r.verdict.niveau, r.verdict.nom], ['mute', 'Retard inconnu']);
});

test('no member and nothing late: the word of the server, grey, on an idle group and on one it could not judge', () => {
  const idle = top([{}, {}], { members: 0, summary: { verdict: { name: 'idle' } } });
  assert.deepEqual([idle.verdict.niveau, idle.verdict.nom], ['mute', 'Inactif']);
  assert.equal(top([late], { members: 0, summary: { verdict: { name: 'idle' } } }).verdict.niveau, 'bad');
  assert.equal(top([{}], { members: 0, summary: { verdict: { name: 'stopped' } } }).verdict.niveau, 'bad');
  const unsure = top([{ lag: 5, behind: null }], { members: 0, summary: { verdict: { name: 'unknown' } } });
  assert.deepEqual([unsure.verdict.niveau, unsure.verdict.nom], ['mute', 'Indéterminé']);
  assert.match(unsure.verdict.texte, /glag\.top\.undated|pas mesur/);
});

test('a date long past, no member, hours behind: late, never an idle grey', () => {
  const r = top([], { members: 0, at: AT * 1000, detail: { positions_total: 0, readings: [{ topic: 't', lag: 500, rate: 0, behind: { age: 3 * 3600_000 } }] } });
  assert.equal(r.verdict.niveau, 'bad');
  assert.match(plain(r.verdict.nom), /3 h/);
});

test('late: those that still fall behind now are counted in the second phrase, among the late ones', () => {
  assert.match(top([late, late]).verdict.texte, /^en retard depuis .* · 2 se creusent encore$/);
  // One that catches up has risen over the day all the same; one that is on time is not counted whatever it reads.
  assert.match(top([late, { ...late, read: 6 }, { read: 1 }]).verdict.texte, / · 1 se creuse encore$/);
  assert.doesNotMatch(top([{ ...late, read: 6 }, { ...late, read: 4 }]).verdict.texte, /creus/);
  // All of them, in a group that does not catch up: its own figure says it, in the same line.
  const never = { summary: { catchup: { state: 'never' } } };
  assert.doesNotMatch(top([late, late], never).verdict.texte, /creus/);
  assert.match(top([late, { ...late, read: 6 }], never).verdict.texte, / · 1 se creuse encore$/);
  // Not measured, or at a past date: nothing is said.
  assert.doesNotMatch(top([{ ...late, read: null }]).verdict.texte, /creus/);
  assert.doesNotMatch(top([late], { at: AT * 1000 }).verdict.texte, /creus/);
});

test('the word of the server: caught by the retention is said once messages are lost', () => {
  const nom = (summary: object) => top([{}], { summary: { verdict: { name: 'retention' }, ...summary } }).verdict.nom;
  assert.equal(nom({ retention_left: { ms: 3600_000 } }), 'Bientôt rattrapé par la rétention');
  assert.equal(nom({ retention_left: { lost: true } }), 'Rattrapé par la rétention');
  assert.equal(nom({ retention_left: { ms: 1 }, lost: 3 }), 'Rattrapé par la rétention');
  // Not known: the word of the server, as it is.
  assert.equal(nom({}), 'Rattrapé par la rétention');
});

test('what is read of what is produced is said in bytes in the bubble of the figure, on the rates of the figure', () => {
  const volume = (read: number | null, produced: number | null) => (read === null || produced === null ? undefined : `${read} o/s lus sur ${produced}`);
  for (const o of [{}, { narrow: true }]) assert.match(item(top([late, { read: 4 }], { ...o, volume }), 'reads').bulle!, /^6 o\/s lus sur 8/);
  assert.equal(item(top([{ past: 5 }, { behind: 0 }], { volume }), 'reads').bulle, '8 o/s lus sur 8');
  assert.equal(item(top([{ behind: 0 }], { volume: () => undefined }), 'reads').bulle, undefined);
});
