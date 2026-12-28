// Unit tests of the shape of the screen Contrôles: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { cause, deep, figures, fold, heights, markOf, pill, rackLines, tileOf, underRacks, rowSaid, said, verdict, type Context } from '../src/pages/checks/shape.ts';
import { luParam, readAddress } from '../src/pages/checks/address.ts';
import { fr } from '../src/lib/i18n/checksBoard.ts';
import type { CheckFinding, CheckId, CheckStatus, ChecksFull, PopulationBroker } from '../src/lib/api/checks.ts';

const cat = fr as Record<string, string>;
const fill = (k: string, v: Record<string, string | number> = {}) => {
  assert.ok(cat[k] !== undefined, `no text for ${k}`);
  return cat[k].replace(/\{(\w+)\}/g, (_, n) => String(v[n]));
};
const x: Context = { words: { t: (k, v) => fill(k, v), tn: (k, n, v) => fill(`${k}.${n <= 1 ? 'one' : 'other'}`, { ...v, n }) }, clock: (ms) => `@${ms}`, duration: (ms) => `${ms / 36e5} h` };

const brokers = (n: number, o: Partial<PopulationBroker> = {}): PopulationBroker[] => Array.from({ length: n }, (_, i) => ({ id: i + 1, rack: i < n / 2 ? 'a' : 'b', config: 'read', apart: [], ...o }));
const IDS: CheckId[] = ['broker_config_differs', 'listeners_differ', 'auto_create', 'unclean_election', 'min_isr_one', 'family_outlier'];
function report(over: Partial<Record<CheckId, Partial<CheckStatus>>> = {}, o: Partial<ChecksFull> = {}): ChecksFull {
  const checks = IDS.map((check, i): CheckStatus => ({ check, state: 'passed', unit: i < 4 ? 'brokers' : 'topics', judged: 6, unread: 0, old: 0, of: 6, ...(check === 'family_outlier' ? { families: { same: 2, apart: 0, no_majority: 0, partial: 0, small: 1 } } : {}), ...over[check] }));
  return { at: 1000, answered_at: 2000, live: true, findings: [], skipped: [], checks, population: { brokers: brokers(6), families: [], topics: [], copies: { ok: 6, weak: 0, few: 0, moving: 0, unread: 0 }, topics_total: 14 }, ...o };
}
const finding = (o: Partial<CheckFinding>): CheckFinding => ({ check: 'broker_config_differs', severity: 'warn', scope: 'broker', objects: ['2'], total: 1, expected: '', found: '', key: 'num.io.threads', values: [{ value: '16', objects: ['2'], total: 1 }], majority_value: '8', majority_count: 5, of: 6, ...o });

test('green is read and good only', () => {
  assert.equal(verdict(report(), x).niveau, 'ok');
  assert.equal(pill(report(), x).niveau, 'ok');
  for (const state of ['partial', 'unjudged'] as const) {
    const r = report({ auto_create: { state, unread: 1, judged: 5 } });
    assert.equal(verdict(r, x).niveau, 'note', state);
    assert.equal(pill(r, x).niveau, 'mute');
    assert.equal(markOf(r, 'auto_create', false), 'unsure');
  }
});

test('unread, old and stale each have their word and their sign', () => {
  const blind = report({ listeners_differ: { state: 'partial', unread: 1, judged: 5 } });
  blind.population.brokers[5].config = 'unread';
  assert.equal(verdict(blind, x).nom, '5 brokers sur 6 jugés');
  assert.deepEqual([rowSaid(blind, 'listeners_differ', x).a, rowSaid(blind, 'listeners_differ', x).b], ['5 pareils', '1 non lu']);
  const old = report({ auto_create: { state: 'partial', old: 6, old_at: 500 } });
  assert.equal(verdict(old, x).nom, 'Réglages lus à @500');
  assert.equal(markOf(old, 'auto_create', false), 'past');
  assert.equal(rowSaid(old, 'auto_create', x).note, 'réglages de @500');
  const stale = report({}, { live: false });
  assert.equal(verdict(stale, x).nom, 'Rien ne s’écartait à @1000');
  assert.equal(markOf(stale, 'auto_create', true), 'past');
  assert.equal(pill(stale, x).texte, 'Relevé ancien');
  assert.equal(figures(stale, x).at(-1)?.niveau, 'warn');
  const none = report(Object.fromEntries(IDS.map((k) => [k, { state: 'unjudged', judged: 0, unread: 6 }])));
  assert.equal(verdict(none, x).nom, 'Aucun contrôle jugé');
  none.population.brokers.forEach((b) => (b.config = 'unread'));
  assert.equal(figures(none, x).find((f) => f.id === 'judged'), undefined);
});

test('the bad news is counted and leads the verdict, a permitting broker without a finding included', () => {
  const r = report({ broker_config_differs: { state: 'found', level: 'warn' }, unclean_election: { state: 'found', level: 'warn', allowed_by: 1 } }, { findings: [finding({})] });
  assert.deepEqual(verdict(r, x), { niveau: 'warn', nom: '2 à surveiller', texte: 'broker 2 à part' });
  assert.equal(rowSaid(r, 'broker_config_differs', x).a, '1 broker à part');
  assert.equal(rowSaid(r, 'unclean_election', x).a, 'permise sur 1');
  assert.equal(figures(r, x)[0].valeur, '4 sur 6');
});

test('a tie names nobody: no tick, no cross', () => {
  const r = report({ broker_config_differs: { state: 'found', level: 'warn' } }, { findings: [finding({ tie: true })] });
  assert.equal(markOf(r, 'broker_config_differs', false), 'none');
  assert.equal(rowSaid(r, 'broker_config_differs', x).a, 'pas de majorité');
});

test('the cause in two lines and the value as said', () => {
  assert.deepEqual(cause(finding({}), x), ['num.io.threads', '16, quand 5 sur 6 ont 8']);
  assert.deepEqual(cause(finding({ check: 'listeners_differ', values: [{ value: 'A,EXT', objects: ['2'], total: 1 }], majority_value: 'A' }), x), ['EXT', 'que les 5 autres n’ont pas']);
  assert.deepEqual(cause(finding({ check: 'listeners_differ', values: [{ value: 'A', objects: ['2'], total: 1 }], majority_value: 'A,B' }), x), ['B', 'manque, les 5 autres l’ont']);
  assert.equal(said('log.retention.hours', '24', x), '24 h');
  assert.equal(said('retention.ms', '-1', x), 'sans limite');
  assert.equal(said('cleanup.policy', 'compact', x), 'compact');
});

test('one fold for everything, what stands apart first', () => {
  assert.deepEqual(fold([0, 0, 2, 0, 1], 3, (v) => v), { shown: [2, 1], more: [0, 0, 0] });
  assert.deepEqual(fold([0, 1], 3, (v) => v).more, []);
});

test('the rows fill the height, and never squeeze below their need', () => {
  const r = report();
  const h = heights(r, 800, 600);
  assert.equal(Math.round(h.reduce((a, v) => a + v, 0)), 800 - 38);
  assert.ok(heights(r, 100, 600).every((v) => v >= 40));
  const two = report({}, { findings: [finding({}), finding({ key: 'b' })] });
  assert.equal(deep(two, 'broker_config_differs'), 2);
});

test('the address keeps only what it knows', () => {
  assert.deepEqual(readAddress(new URLSearchParams('control=nope&lu=disk:1')), { control: null, lu: null });
  const a = readAddress(new URLSearchParams('control=min_isr_one&lu=topic:a:b'));
  assert.equal(a.control, 'min_isr_one');
  assert.equal(luParam(a.lu), 'topic:a:b');
});

test('the topics figure counts the internal ones, and families only when some are compared', () => {
  const topic = (name: string, left_out?: 'internal') => ({ name, left_out });
  const fam = (state: 'same' | 'small') => ({ name: state, declared: false, state, topics: 5, unread: 0, excluded: [], excluded_total: 0, compared: [] });
  const said = (topics: ReturnType<typeof topic>[], families: ReturnType<typeof fam>[]) => {
    const r = report();
    Object.assign(r.population, { topics, families, topics_total: topics.length });
    return figures(r, x).find((f) => f.id === 'topics')!.libelle;
  };
  assert.equal(said([topic('__consumer_offsets', 'internal'), topic('_schemas'), topic('a')], []), 'dont 2 internes');
  assert.equal(said([topic('a')], [fam('small')]), '');
  assert.equal(said([topic('a')], [fam('same'), fam('small')]), 'en 1 famille');
});

test('a broker square: green is read and good, unread, old and nothing to compare each look otherwise', () => {
  const r = report({ auto_create: { state: 'partial', unread: 1, old: 1, judged: 5 }, listeners_differ: { state: 'nothing' } });
  const [a, b, c] = r.population.brokers;
  b.config = 'unread';
  c.config = 'old';
  assert.deepEqual([a, b, c].map((v) => tileOf(r, 'auto_create', v, false)), ['good', 'unread', 'past']);
  assert.equal(tileOf(r, 'auto_create', a, true), 'past');
  assert.equal(tileOf(r, 'listeners_differ', a, false), 'plain');
  const tie = report({ auto_create: { state: 'partial', allowed_by: 3 } });
  assert.equal(tileOf(tie, 'auto_create', tie.population.brokers[0], false), 'plain');
  const bad = report({ auto_create: { state: 'found', level: 'info', allowed_by: 1 } });
  bad.population.brokers[0].apart = ['auto_create'];
  assert.equal(tileOf(bad, 'auto_create', bad.population.brokers[0], false), 'info');
});

test('the causes stand under the rack of their brokers, a permitting broker without a finding included', () => {
  const r = report({ auto_create: { state: 'found', level: 'info', allowed_by: 2 } }, { findings: [finding({ objects: ['2', '5'], total: 2 })] });
  r.population.brokers[0].apart = ['auto_create'];
  r.population.brokers[1].apart = ['auto_create'];
  assert.deepEqual(underRacks(r, 'broker_config_differs').map((l) => l.map((c) => c.brokers)), [[[2]], [[5]]]);
  assert.deepEqual(underRacks(r, 'auto_create').map((l) => l.map((c) => c.brokers)), [[[1, 2]], []]);
  assert.equal(deep(r, 'auto_create'), 1);
});

test('a creation that nobody allows is still ticked when a broker is not read', () => {
  const r = report({ auto_create: { state: 'partial', unread: 1, judged: 5, allowed_by: 0 } });
  assert.equal(tileOf(r, 'auto_create', r.population.brokers[0], false), 'good');
});

test('a tie alone names nobody in the verdict, whatever its objects', () => {
  for (const objects of [[], ['1', '2']]) {
    const r = report({ broker_config_differs: { state: 'found', level: 'warn' } }, { findings: [finding({ tie: true, objects, total: objects.length })] });
    assert.equal(verdict(r, x).texte, 'pas de majorité sur 1 réglage');
  }
});

test('past 999 topics the column names them without their number', () => {
  const of = (judged: number) => rowSaid(report({ unclean_election: { topics: { judged, unread: 0, old: 0, of: judged } } }), 'unclean_election', x).b;
  assert.equal(of(14), 'brokers et 14 topics');
  assert.equal(of(2003), 'brokers et topics');
});

test('the boxes of a rack stand on two lines, then as squares, before they stop being read', () => {
  assert.deepEqual(rackLines(95, 2, 8), { per: 2, lines: 1 });
  assert.deepEqual(rackLines(72, 2, 8), { per: 1, lines: 2 });
  assert.equal(rackLines(72, 3, 8), 'squares');
  assert.equal(rackLines(400, 9, 8), 'squares');
});
