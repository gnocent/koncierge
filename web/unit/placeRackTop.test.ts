// The head and the touched topics of a rack or of a machine: `npm run test:unit`. The words are echoed: key, then values.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { placeTopline, placeGestures, touched } = await import('../src/pages/place/board/placeTop.ts');
const { facts } = await import('../src/pages/place/board/facts.ts');
const { fr } = await import('../src/lib/i18n/placeBoard.ts');

const used = new Set<string>();
const said = (key: string, vars: Record<string, string | number> = {}) => (used.add(key), [key.slice(3), ...Object.values(vars)].join('|'));
const words = { t: said, tn: (key: string, n: number, vars = {}) => said(`${key}.${n <= 1 ? 'one' : 'other'}`, vars) };
const cell = (value: number, more: object = {}) => ({ value, estimated: false, uneven: false, ...more });
const counts = { brokers: 4, topics: 13, partitions: 189, replicas: 567, offline: 0, under_replicated: 0, under_min_isr: 0, groups: 4 };
const safe = { offline_added: 0, under_min_isr_added: 0 } as never;

interface B { map?: object; cells?: object }
/** Two racks of one machine each: `a` holds the first two brokers, `b` the two others. */
function input(mine: B[] = [{}, {}], more: object = {}, rack: { cells?: object; kind?: 'rack' | 'machine'; objective?: number } = {}) {
  const all = [...mine, ...[{}, {}].slice(0, 4 - mine.length)];
  const broker = (b: B, i: number) => ({ id: i + 1, lost: false, replicas: 6, leaders: 2, out_of_isr: 0, quorum_leader: i === 0, disk_total: 100, disk_usable: 60, ...b.map });
  const place = (name: string, from: number, to: number) => ({ name, machines: [{ name: `m${name}`, brokers: all.slice(from, to).map((b, i) => broker(b, i + from)) }] });
  const map = { racks: [place('a', 0, mine.length), place('b', mine.length, 4)] } as never;
  const lot = {
    broker: { measures: [{ id: 'bytes_in', median: 10 }], brokers: all.map((b, i) => ({ id: i + 1, lost_since: 3_600_000, cells: b.cells ?? { bytes_in: cell(10), bytes_out: cell(20) } })) },
    rack: { groups: [{ name: 'a', rack: 'a', cells: rack.cells ?? { bytes_in: cell(20, { times: 1 }) } }] },
  } as never;
  return { facts: facts(map, lot, rack.objective), kind: rack.kind ?? ('rack' as const), name: rack.kind === 'machine' ? 'ma' : 'a', counts: { ...counts, ...more }, loss: safe, words };
}
const verdict = (i: ReturnType<typeof input>) => {
  const v = placeTopline(i)!.verdict;
  return [v.niveau, v.nom.split('|')[0]];
};

const gone: B = { map: { lost: true }, cells: {} };
const late: B = { map: { out_of_isr: 2 } };
const full: B = { cells: { bytes_in: cell(10), disk: cell(0.96) } };
const hot: B = { cells: { bytes_in: cell(30, { uneven: true, out: 'over', times: 3 }) } };

test('the verdicts, each before the next', () => {
  assert.deepEqual(verdict(input([gone, gone])), ['bad', 'place.offSince.rack']);
  assert.deepEqual(verdict(input([{ map: { replicas: 0 } }, { map: { replicas: 0 } }])), ['ok', 'place.bare.rack']);
  assert.deepEqual(verdict(input([late, gone])), ['bad', 'place.late.other']);
  assert.deepEqual(verdict(input([gone, full])), ['bad', 'absent.one']);
  assert.deepEqual(verdict(input([full, hot])), ['bad', 'nearlyFull']);
  assert.deepEqual(verdict({ ...input([hot, {}]), loss: { offline_added: 0, under_min_isr_added: 3 } as never }), ['bad', 'place.atStake.other']);
  assert.deepEqual(verdict(input([hot, {}])), ['warn', 'tooMuch']);
  assert.deepEqual(verdict(input()), ['ok', 'place.fair']);
});

test('a place too loaded is told by the measure, and stops freely only when that was read', () => {
  const rack = { cells: { leaders: cell(9, { uneven: true, out: 'over', times: 2 }) } };
  const head = placeTopline(input([{}, {}], {}, rack))!.verdict;
  assert.deepEqual([head.niveau, head.nom], ['warn', 'times.leaders|2']);
  assert.match(head.texte, /place\.canStop\.rack$/);
  assert.doesNotMatch(placeTopline({ ...input([{}, {}], {}, rack), loss: undefined })!.verdict.texte, /canStop/);
});

test('the verdict is never graver than the state served: the gap of a broker is then said without colour', () => {
  const head = (state: 'ok' | 'warn', ...a: Parameters<typeof input>) => placeTopline({ ...input(...a), state })!.verdict;
  const odd = head('ok', [hot, {}]);
  assert.deepEqual([odd.niveau, odd.nom], ['ok', 'place.canStopSaid']);
  assert.match(odd.texte, /^tooMuch\|1, place\.times\.bytes_in\|3$/);
  assert.deepEqual([head('ok', [full, {}]).niveau, head('ok', [full, {}]).texte.split('|')[0]], ['ok', 'nearlyFull']);
  assert.equal(head('warn', [full, {}]).niveau, 'warn');
  assert.equal(placeTopline({ ...input([hot, {}]), state: 'ok', loss: undefined })!.verdict.nom, 'state.ok');
  assert.equal(head('ok').nom.split('|')[0], 'place.fair');
});

test('a broker « works too much » for a flow only: for leaders or disk it holds more than the others', () => {
  for (const [measure, nom] of [['bytes_out', 'tooMuch'], ['leaders', 'holdsMore'], ['disk', 'holdsMore']]) {
    const b: B = { cells: { bytes_in: cell(10), [measure]: cell(measure === 'disk' ? 0.3 : 30, { uneven: true, out: 'over', times: 2 }) } };
    assert.equal(verdict(input([b, {}]))[1], nom, measure);
  }
});

test('five figures; the machine ends on its fullest disk; an unknown figure is a dash', () => {
  const rack = placeTopline(input())!.items;
  assert.deepEqual(rack.map((i) => i.testid), ['summary-brokers', 'summary-leaders', 'summary-produced', 'summary-read', 'summary-storage']);
  assert.match(rack[0].libelle, /controller\|1/);
  const machine = placeTopline(input([{ map: { disk_usable: 10 } }, {}], {}, { kind: 'machine' }))!.items.at(-1)!;
  assert.deepEqual([machine.valeur, machine.niveau], ['90 %', 'warn']);
  const blind = placeTopline(input([{ cells: {}, map: { disk_total: -1 } }, { cells: {}, map: { disk_total: -1 } }]))!;
  assert.deepEqual(blind.items.slice(2).map((i) => [i.valeur, i.indisponible]), [['–', true], ['–', true], ['–', true]]);
  assert.equal(blind.verdict.niveau, 'mute');
});

test('the tile of the disk follows the objective of the cluster: amber from it, red from 95 %', () => {
  const tile = (usable: number, objective: number) => placeTopline(input([{ map: { disk_usable: usable } }, {}], {}, { kind: 'machine', objective }))!.items.at(-1)!;
  assert.deepEqual([tile(28, 0.7).valeur, tile(28, 0.7).niveau, tile(28, 0.85).niveau], ['72 %', 'warn', undefined]);
  assert.equal(tile(5, 0.7).niveau, 'bad');
});

test('a place that is off says the leaders that moved only when they are known', () => {
  const ids = (b: B) => placeTopline(input([b, b]))!.items.map((i) => i.testid);
  assert.deepEqual(ids({ map: { lost: true, led_before: 4 }, cells: {} }), ['summary-brokers', 'summary-leaders', 'summary-replicas']);
  assert.deepEqual(ids(gone), ['summary-brokers', 'summary-replicas']);
});

test('the touched topics: those the stop hurts first, five then the rest', () => {
  const topic = (name: string, under: number, offline = 0) => ({ name, partitions: 12, offline_added: offline, under_min_isr_added: 0, under_replicated: under });
  const of = (topics: object[], more: object = {}) => ({ offline_added: 0, under_min_isr_added: 0, topics, topics_total: topics.length, ...more }) as never;
  const short = touched(of([1, 2, 3, 4, 5, 6].map((n) => topic(`t${n}`, n)), { topics_total: 130 }), false)!;
  assert.deepEqual([short.what, short.rows[0].name, short.rows.length, short.total, short.rest], ['short', 't6', 5, 130, 125]);
  const hurt = touched(of([topic('a', 9), topic('b', 1, 1)], { offline_added: 1 }), true)!;
  assert.deepEqual([hurt.what, hurt.rows.map((r) => r.name), hurt.total], ['offline', ['b'], 1]);
  assert.equal(touched(of([]), false), null);
});

test('every word used is in the catalogue', () => {
  for (const key of used) assert.ok(key in fr, key);
});

test('the gestures of the place: the election for who may, no consumer group', () => {
  const words = { t: (k: string, v?: object) => `${k} ${JSON.stringify(v ?? {})}`, tn: (k: string, n: number) => `${k} ${n}` };
  const issues = [
    { kind: 'leaders_not_preferred', counts: { partitions: 4 }, total: 4 },
    { kind: 'stopped_with_lag', counts: {}, total: 1, items: [{ name: 'a', verdict: 'stopped' }] },
  ] as unknown as Parameters<typeof placeGestures>[0];
  assert.deepEqual(placeGestures(issues, true, words), { leaders: 'issue.leaders_not_preferred 4' });
  assert.deepEqual(placeGestures(issues, false, words), {});
});
