// The verdict, the figures, the pill and « Que faire ? » of In progress, one case after the other: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { OperationsLive, UnitState } from '../src/lib/api/operations.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { busy, topline, unjudged } = await import('../src/pages/operations/live/top.ts');
const { fr, en } = await import('../src/lib/i18n/operationsBoard.ts');

const ops = await import('../src/lib/i18n/operations.ts');
const catalogue = { ...ops.fr, ...fr } as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) } as never;

// 04:00 UTC, in ms.
const NOW = Date.UTC(2026, 11, 23, 4, 0);
const MIN = 60_000;
const defs = [1, 2, 3].map((b) => ({ id: `${b}`, kind: 'broker' as const, brokers: [b], rack: 'a' }));

function live(states: UnitState[], more: Partial<OperationsLive> = {}, op: object = {}): OperationsLive {
  const units = states.map((state, i) => ({ operation: 1, unit: `${i + 1}`, state, ...(state === 'pending' ? {} : { down: NOW - 10 * MIN }) }));
  return {
    at: NOW, every_ms: 5000, ended: 0,
    operation: { operation: { id: 1, unit: 'broker', parallel: 1, start: NOW - 20 * MIN, started: NOW - 20 * MIN, end: NOW + 60 * MIN, note: 'réglage', state: 'active', ...op }, state: 'active', units, defs } as never,
    now: { under_replicated: 15, under_min_isr: 0, offline: 0, copies: { left: 2, of: 3 } },
    ...more,
  };
}
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');
const said = (l: OperationsLive) => {
  const r = topline(l, NOW, words);
  return { r, verdict: plain(r.verdict.nom), tiles: Object.fromEntries(r.items.map((i) => [i.id, plain(`${i.valeur} | ${i.libelle}`)])), todo: plain(r.todo.text), strong: r.todo.strong?.map(plain) };
};
const seen = { from: NOW - 6 * MIN, restarts: [{ broker: 9, down: NOW - 6 * MIN, state: 'down' as const }], alerts: { sent: 2, open: 2 }, usual_ms: 4 * MIN };

test('a unit restarting: what is done, the end and the partitions', () => {
  const s = said(live(['checked', 'down', 'pending'], { forecast: { end_ms: NOW + 20 * MIN, units: [{ unit: '3', down: NOW + 5 * MIN }] }, held: [{ id: 'a', kind: 'broker_lost', from: 0, to: 0 }], course: undefined }));
  assert.equal(s.verdict, 'Broker 2 redémarre');
  assert.equal(s.tiles.done, '1 sur 3 | brokers redémarrés et contrôlés');
  assert.equal(s.tiles.end, 'Fini vers 04:20 | 40 min avant l’échéance');
  assert.equal(s.tiles.partitions, '15 partitions | à 2 copies sur 3');
  assert.equal(s.tiles.held, '1 alerte retenue | attendues, rien n’est envoyé');
  assert.equal(s.r.pill.words, '1 en cours');
  assert.equal(s.r.pill.level, 'ok');
  assert.match(s.todo, /^Attendre : broker 2 redémarre\. Ensuite broker 3, vers 04:05\.$/);
  assert.deepEqual(s.strong, ['broker 2', 'broker 3']);
});

test('an unknown end is not written, a soonest one is said so', () => {
  assert.equal(said(live(['down', 'pending', 'pending'])).tiles.end, 'Fin inconnue | échéance à 05:00');
  const s = said(live(['down', 'pending', 'pending'], { forecast: { end_ms: NOW + 70 * MIN, earliest: true } }));
  assert.equal(s.tiles.end, 'Au plus tôt 05:10 | 10 min après l’échéance');
  assert.match(s.todo, /ses alertes partent/);
});

test('the first case that applies', () => {
  const stale = said(live(['down', 'pending', 'pending'], { stale: true, at: NOW - 5 * MIN, seen_open: [seen] }));
  assert.equal(stale.verdict, 'Mesure figée');
  assert.equal(stale.tiles.end, 'Figée à 03:55 | plus rien n’est mesuré');
  const out = said(live(['down', 'pending', 'pending'], { seen_open: [seen], forecast: { late: { unit: '1', since: 0, usual_ms: MIN } } }));
  assert.equal(out.verdict, 'Broker 9 arrêté, pas prévu');
  assert.match(out.todo, /^Relancer d’abord le broker 9/);
  const two = live(['down', 'down', 'pending']);
  two.operation!.beyond = ['2'];
  assert.equal(said(two).verdict, '2 brokers arrêtés, 1 au plus prévus');
  const late = said(live(['down', 'pending', 'pending'], { forecast: { late: { unit: '1', since: NOW - 10 * MIN, usual_ms: 4 * MIN }, units: [{ unit: '2', down: NOW + MIN }] } }));
  assert.equal(late.verdict, 'Broker 1 ne revient pas');
  assert.match(late.todo, /dure 10 min.*au lieu de 4 min.*Ne pas toucher à : broker 2\./);
  assert.equal(late.r.pill.words, '1 en cours, 1 bloquée');
});

test('a restart nobody declared, a usual duration of 0 is not known', () => {
  const s = said({ every_ms: 5000, ended: 0, at: NOW, seen_open: [seen] });
  assert.equal(s.verdict, 'Broker 9 arrêté, rien n’est déclaré');
  assert.equal(s.tiles.alerts, '2 alertes | sonnent, rien n’est retenu');
  assert.equal(s.r.pill.words, '1 redémarrage pas déclaré');
  const unknown = said({ every_ms: 5000, ended: 0, at: NOW, seen_open: [{ ...seen, usual_ms: 0 }] });
  assert.equal(plain(unknown.r.verdict.texte), 'depuis 03:54');
});

test('a blocked work, at least since its last change', () => {
  const s = said({ every_ms: 5000, ended: 0, at: NOW, work: [{ kind: 'reassignment', job: 4, done: 120, of: 400, blocked: { since: NOW - 110 * MIN } }] });
  assert.equal(s.verdict, 'Travail bloqué');
  assert.equal(plain(s.r.verdict.texte), 'depuis au moins 02:10');
  assert.equal(s.tiles.work, '120 sur 400 | partitions déplacées');
  assert.equal(s.tiles.end, undefined);
});

test('all done, programmed, nothing', () => {
  assert.equal(said(live(['checked', 'checked', 'marked'])).verdict, 'Tout est fait');
  const worse = said(live(['checked', 'worse', 'checked']));
  assert.equal(worse.tiles.done, '2 sur 3 | contrôlés, 1 à revoir');
  assert.equal(worse.verdict, 'Terminé, 1 à revoir');
  assert.equal(worse.r.verdict.niveau, 'bad');
  // The pill is not green over a red answer.
  assert.deepEqual([worse.r.pill.level, worse.r.pill.words], ['bad', '1 en cours, 1 à revoir']);
  const next = live(['pending', 'pending', 'pending'], { impact: { '1': { missing: { left: 0, of: 15 }, leaders: 3 } } }, { state: 'programmed', started: undefined, start: NOW + 60 * MIN, end: NOW + 120 * MIN });
  next.operation!.state = 'programmed';
  // Every copy is there: what is missing now would be said before the checks to make.
  next.now = { under_replicated: 0, under_min_isr: 0, offline: 0 };
  const planned = said(next);
  assert.equal(planned.verdict, 'Rien en cours');
  assert.equal(planned.tiles.units, '3 brokers | un à la fois');
  assert.equal(planned.tiles.partitions, '15 partitions | sans toutes leurs copies à chaque arrêt');
  assert.equal(planned.r.todo.link, 'checks');
  const none = { every_ms: 5000, ended: 2 };
  assert.deepEqual(said(none).r.items, []);
  assert.equal(said(none).r.pill.words, 'rien en cours');
  assert.equal(busy(none), false);
});

test('both catalogues have the same keys', () => assert.deepEqual(Object.keys(en), Object.keys(fr)));

test('a unit marked by hand was not checked: said apart, never under « contrôlés », and the end is not green', () => {
  const going = said(live(['checked', 'marked', 'down']));
  assert.equal(going.tiles.done, '1 sur 3 | brokers redémarrés et contrôlés, 1 marqué à la main');
  const over = said(live(['checked', 'marked', 'marked']));
  assert.equal(over.verdict, 'Tout est fait');
  assert.match(plain(over.r.verdict.texte), /^2 marqués à la main, /);
  assert.equal(over.r.verdict.niveau, 'note');
  const both = said(live(['worse', 'marked', 'checked']));
  assert.equal(both.verdict, 'Terminé, 1 à revoir');
  assert.match(plain(both.r.verdict.texte), /1 marqué à la main/);
});

test('a reading that failed after a success: dated, grey, no advice to stop anything', () => {
  const l = live(['checked', 'pending', 'pending'], {}, {});
  l.operation!.advice = { kind: 'go', go: ['2'] } as never;
  const r = topline(l, NOW, words, true);
  assert.equal(r.pill.level, 'mute');
  assert.equal(plain(r.pill.words), 'lecture de 04:00');
  assert.equal(r.verdict.niveau, 'mute');
  assert.equal(plain(r.todo.text), 'Lecture de 04:00 : ne rien arrêter avant une lecture neuve.');
  assert.equal(r.todo.link, undefined);
  assert.equal(plain(r.items.find((i) => i.id === 'end')!.valeur), 'Figée à 04:00');
});

test('a broker back with a whole ISR, its group not judged yet, is not catching up', () => {
  const restarts = [{ broker: 9, down: NOW - 6 * MIN, back: NOW - 2 * MIN, synced: NOW - MIN, state: 'catching_up' as const }];
  assert.equal(said(live([], { operation: undefined, seen_open: [{ ...seen, restarts }] })).verdict, 'Broker 9 revenu, contrôle en cours, rien n’est déclaré');
});

test('nothing in progress is not « nothing to do » while copies are missing or not measured', () => {
  const at = (now: unknown) => topline({ at: NOW, every_ms: 5000, ended: 1, now } as never, NOW, words);
  const short = at({ under_replicated: 25, under_min_isr: 0, offline: 0 });
  assert.equal(short.pill.level, 'warn');
  assert.match(short.todo.text, /25 partitions sans toutes leurs copies/);
  assert.equal(short.todo.link, 'copies');
  assert.equal(at({ under_replicated: 2, under_min_isr: 2, offline: 0 }).pill.level, 'bad');
  assert.equal(at(undefined).pill.level, 'mute');
  assert.equal(at({ under_replicated: 0, under_min_isr: 0, offline: 0 }).pill.level, 'ok');
});

test('the alert of a broker that does not come back: when it goes out, then that it went', () => {
  const late = (more: object, down = 10) => said(live(['down', 'pending', 'pending'], { forecast: { late: { unit: '1', since: NOW - down * MIN, usual_ms: 4 * MIN, ...more } }, held: [] }));
  const before = late({ alert_at: NOW + 2 * MIN });
  assert.match(before.todo, /Son alerte partira à 04:02\./);
  assert.equal(before.tiles.held, '0 alerte retenue | attendues, rien n’est envoyé');
  const gone = late({ notified_at: NOW - 2 * MIN }, 15);
  assert.match(gone.todo, /Son alerte est partie à 03:58\./);
  assert.equal(gone.tiles.held, '0 alerte retenue | celles du broker 1 partent');
  // Past the delay with no sending known (silence, failed channel): it is not said to have gone.
  const released = late({ released_at: NOW - 3 * MIN }, 15);
  assert.match(released.todo, /Son alerte n’est plus retenue depuis 03:57\./);
  assert.doesNotMatch(released.todo, /partie/);
  assert.equal(released.tiles.held, '0 alerte retenue | celles du broker 1 ne sont plus retenues');
  // Nothing served (never expected, or another stop over it): no time is made up.
  assert.doesNotMatch(late({}, 15).todo, /Son alerte/);
  const over = live(['down', 'pending', 'pending'], { forecast: { late: { unit: '1', since: NOW - 10 * MIN, usual_ms: 4 * MIN } } });
  over.operation!.units![0].overlap = true;
  assert.doesNotMatch(said(over).todo, /Son alerte/);
});

test('a programmed operation or a work in progress does not hide partitions offline', () => {
  const offline = { under_replicated: 12, under_min_isr: 12, offline: 12 };
  const planned = said({ at: NOW, every_ms: 5000, ended: 0, now: offline, operation: { operation: { id: 1, unit: 'broker', parallel: 1, start: NOW + 1440 * MIN, end: NOW + 1500 * MIN, state: 'programmed' }, state: 'programmed', defs } as never });
  const moving = said({ at: NOW, every_ms: 5000, ended: 0, now: offline, work: [{ done: 1, of: 4 }] as never });
  for (const s of [planned, moving]) {
    assert.equal(s.r.pill.level, 'bad');
    assert.equal(s.r.verdict.niveau, 'bad');
    assert.match(s.tiles.partitions ?? '', /12 partitions \| sans aucun leader|12 partitions \|/);
    assert.match(s.todo, /12 partitions sans toutes leurs copies/);
  }
});

test('the direct not read is not judged « nothing in progress »', () => {
  assert.equal(unjudged(null, false, words), 'reading');
  assert.deepEqual(unjudged(null, true, words), { niveau: 'mute', texte: 'En cours pas lu : rien n’est jugé.' });
  assert.equal(unjudged(live(['down']), true, words), undefined);
});

const advised = (advice: object, states: UnitState[] = ['checked', 'pending', 'pending']) => {
  const l = live(states);
  l.operation!.advice = advice as never;
  return l;
};
const unit = { unit: '2', safe: true, offline: 0, under_min_isr: 0, structural: 0 };

test('a unit that can go with a reserve is never said green', () => {
  const s = said(advised({ kind: 'go', go: ['2'], candidates: [{ ...unit, quorum_unplaced: true }] }));
  assert.equal(s.r.pill.level, 'warn');
  assert.equal(plain(s.r.pill.words), '1 en cours, sous réserve');
  assert.equal(s.r.verdict.niveau, 'warn');
  assert.equal(s.verdict, 'Le suivant peut s’arrêter, sous réserve');
  assert.match(s.todo, /^Le suivant peut s’arrêter : broker 2\. Sous réserve : /);
});

test('no unit judged is said so, in amber, and no loss is announced', () => {
  const s = said(advised({ kind: 'blocked', candidates: [{ ...unit, safe: false, unknown: true }] }));
  assert.equal(s.r.pill.level, 'warn');
  assert.equal(s.r.verdict.niveau, 'warn');
  assert.equal(s.verdict, 'Aucune unité jugée');
  assert.match(s.todo, /^Aucune unité ne peut être jugée/);
  assert.doesNotMatch(s.todo, /hors ligne/);
});

test('partitions offline with no unit under way: red, never « all done »', () => {
  const now = { under_replicated: 12, under_min_isr: 12, offline: 12 };
  for (const states of [['checked', 'pending', 'pending'], ['checked', 'checked', 'checked']] as UnitState[][]) {
    const l = advised({ kind: states[1] === 'checked' ? 'done' : 'go', go: ['2'] }, states);
    l.now = now;
    const s = said(l);
    assert.equal(s.r.pill.level, 'bad');
    assert.equal(s.r.verdict.niveau, 'bad');
    assert.equal(s.verdict, '12 partitions hors ligne');
    assert.match(s.todo, /^Vérifier les 12 partitions/);
    assert.equal(s.r.todo.link, 'copies');
  }
});

test('all done over copies that are not measured is not green', () => {
  const l = advised({ kind: 'done' }, ['checked', 'checked', 'checked']);
  delete l.now;
  const s = said(l);
  assert.equal(s.r.pill.level, 'mute');
  assert.equal(s.r.verdict.niveau, 'note');
  assert.equal(s.verdict, 'Tout est fait');
});

test('the alerts of a stop outside are said to go only once one was sent', () => {
  const quiet = { ...seen, alerts: { sent: 0, open: 2 } };
  const l = live(['down', 'pending', 'pending'], { seen_open: [quiet], held: [] });
  assert.equal(said(l).tiles.held, '0 alerte retenue | attendues, rien n’est envoyé');
  assert.equal(said({ ...l, seen_open: [seen] }).tiles.held, '0 alerte retenue | celles du broker 9 partent');
});
