// The verdict and the figures of the map: `npm run test:unit`. The words are echoed: key, then values.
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
const { cpuSaid, readOnMap, severeDisks, topline } = await import('../src/pages/place/map/top.ts');
const { facts } = await import('../src/pages/place/board/facts.ts');
const { fr } = await import('../src/lib/i18n/placeBoard.ts');

const used = new Set<string>();
const said = (key: string, vars: Record<string, string | number> = {}) => (used.add(key), [key.slice(3), ...Object.values(vars)].join('|'));
const words = { t: said, tn: (key: string, n: number, vars = {}) => said(`${key}.${n <= 1 ? 'one' : 'other'}`, vars) };
const counts = { brokers: 3, topics: 13, partitions: 189, replicas: 567, offline: 0, under_replicated: 0, under_min_isr: 0, groups: 4 };
const cell = (value: number, more: object = {}) => ({ value, estimated: false, uneven: false, ...more });

interface B { map?: object; cells?: object }
function head(brokers: B[] = [{}, {}, {}], more: Partial<typeof counts> = {}, compared = true, quorum?: string, incomplete?: string, calm = false, disksSevere = false) {
  const map = { racks: [{ name: 'a', machines: [{ name: 'm', brokers: brokers.map((b, i) => ({ id: i + 1, lost: false, replicas: 6, disk_total: 100, disk_usable: 60, ...b.map })) }] }] } as never;
  const lot = { broker: { measures: [{ id: 'bytes_in', median: compared ? 10 : undefined }], brokers: brokers.map((b, i) => ({ id: i + 1, cells: b.cells ?? { bytes_in: cell(10), bytes_out: cell(20) } })) } } as never;
  return topline({ facts: facts(map, lot), counts: { ...counts, ...more }, messages: 100, narrow: false, quorum, incomplete, calm, disksSevere, words });
}
const name = (...a: Parameters<typeof head>) => { const v = head(...a).verdict; return [v.niveau, v.nom.split('|')[0]]; };

const hot: B = { cells: { bytes_in: cell(30, { uneven: true, out: 'over', times: 3 }) } };
const full: B = { cells: { bytes_in: cell(10), disk: cell(0.96) } };
const gone: B = { map: { lost: true }, cells: {} };

test('the verdicts, each before the next', () => {
  assert.deepEqual(name([gone, hot, full], { offline: 2 }), ['bad', 'offline.other']);
  assert.deepEqual(name([gone, full, full]), ['bad', 'absent.one']);
  assert.deepEqual(name([full, full, hot]), ['bad', 'manyFull.other']);
  assert.deepEqual(name([hot, full, {}]), ['bad', 'nearlyFull']);
  assert.deepEqual(name([hot, { cells: { bytes_in: cell(10), disk: cell(0.86) } }, {}]), ['warn', 'tooMuch']);
  assert.deepEqual(name([full, {}, {}]), ['bad', 'nearlyFull']);
  assert.deepEqual(name(), ['ok', 'spread']);
});

test('the verdict and the tab of the rates name the same broker: of those that stand out on what is written first, the one that takes the most', async () => {
  const { boardAxes } = await import('../src/pages/place/board/axes.ts');
  const { oddOf } = await import('../src/pages/place/board/facts.ts');
  const of = (id: number, cells: object, lost = false) => ({ id, lost, cells }) as never;
  // 1 reads 9 times more than its neighbours, 3 writes the most, 4 is gone.
  const brokers = [of(1, { bytes_in: cell(10), bytes_out: cell(90, { uneven: true, times: 9 }) }), of(2, { bytes_in: cell(30, { uneven: true, times: 3 }) }), of(3, { bytes_in: cell(40, { uneven: true, times: 2 }) }), of(4, { bytes_in: cell(99, { uneven: true, times: 8 }) }, true)];
  assert.deepEqual([oddOf(brokers, ['bytes_in', 'bytes_out'])?.broker.id, oddOf(brokers, ['bytes_out'])?.broker.id, oddOf(brokers, ['leaders'])], [3, 1, undefined]);
  assert.match(boardAxes(['flow'], brokers, null, false).find((a) => a.value === 'flow')!.tag!, /3$/);
});

test('most disks full: the fullest broker is the one whose advice is read', () => {
  assert.equal(head([full, { cells: { bytes_in: cell(10), disk: cell(0.98) } }, hot]).about, 2);
});

test('most disks filling up: amber, red once the server calls the disks severe', () => {
  const filling: B = { cells: { bytes_in: cell(10), disk: cell(0.86) } };
  assert.deepEqual(name([filling, filling, {}]), ['warn', 'manyFull.other']);
  assert.deepEqual(name([filling, filling, {}], {}, true, undefined, undefined, false, true), ['bad', 'manyFull.other']);
  assert.equal(severeDisks([{ kind: 'disk_saturation', severity: 'severe' }]), true);
  assert.equal(severeDisks([{ kind: 'disk_full', severity: 'warn' }, { kind: 'retention_risk', severity: 'severe' }]), false);
});

test('racks and machines all served good: what stands out on a broker is said without colour', () => {
  const top = head([hot, {}, {}], {}, true, undefined, undefined, true);
  assert.deepEqual([top.verdict.niveau, top.verdict.nom, top.about], ['ok', 'state.ok', undefined]);
  assert.match(top.verdict.texte, /^tooMuch\|1, /);
});

test('a lost controller quorum is said while every broker answers', () => {
  const { verdict } = head([{}, {}, {}], {}, true, 'lost');
  assert.deepEqual([verdict.niveau, verdict.nom], ['bad', 'lost']);
});

test('neutral and unknown: blue and grey', () => {
  assert.deepEqual(name([{}], {}, false), ['note', 'fewNeighbours']);
  assert.deepEqual(name([{ cells: {} }, { cells: {} }]), ['mute', 'unmeasured']);
  assert.deepEqual(name([{}, {}, {}], { under_min_isr: 3 }), ['bad', 'underIsr.other']);
});

test('the verdict names the measure', () => {
  const leads: B = { cells: { leaders: cell(9, { uneven: true, out: 'over', times: 2 }) } };
  assert.match(head([leads, {}, {}]).verdict.texte, /^times\.leaders\|2 ; /);
  assert.match(head([hot, {}, {}]).verdict.texte, /^ofFlow\|60 % ; /);
});

test('five figures, a dash for what is not measured', () => {
  assert.deepEqual(head().items.map((i) => i.testid), ['summary-topics', 'summary-groups', 'summary-produced', 'summary-read', 'summary-storage']);
  const blind = head([{ cells: {}, map: { disk_total: -1 } }]).items;
  assert.deepEqual(blind.slice(2).map((i) => [i.valeur, i.indisponible]), [['–', true], ['–', true], ['–', true]]);
});

test('without an agent, the messages of the whole cluster are said in the place of a dash', () => {
  const map = { racks: [{ name: 'a', machines: [{ name: 'm', brokers: [1, 2].map((id) => ({ id, lost: false, replicas: 6, disk_total: 100, disk_usable: 60 })) }] }] } as never;
  const of = (cells: object, more: object) => topline({ facts: facts(map, { broker: { measures: [], brokers: [1, 2].map((id) => ({ id, cells })) } } as never), counts, messages: null, narrow: false, words, ...more }).items.slice(2, 4);
  const all = { clusterRates: { produce: 61, read: 30, read_partial: true } };
  for (const unit of ['bytes', 'msgs'] as const) {
    const [wrote, read] = of({}, { unit, ...all });
    assert.deepEqual([wrote.valeur, wrote.libelle, wrote.indisponible], ['msgRate|61', 'produced', undefined]);
    assert.match(read.valeur, /^atLeast\|msgRate\|30/);
  }
  // Not measured yet: a dash, not « at least 0 »; the messages of the brokers stay beside it when they alone are known.
  for (const clusterRates of [undefined, { produce: 0, produce_partial: true }, { produce: 0, produce_partial: true, read: 0, read_partial: true }])
    assert.deepEqual(of({}, { unit: 'bytes', clusterRates }).map((i) => [i.valeur, i.indisponible]), [['–', true], ['–', true]]);
  assert.deepEqual(of({}, { unit: 'bytes', clusterRates: { produce: 0, read: 0 } }).map((i) => i.valeur), ['msgRate|0', 'msgRate|0']);
  assert.deepEqual(of({}, { unit: 'bytes', messages: 61 }).map((i) => [i.valeur, i.libelle]), [['–', 'producedMsgs|61'], ['–', 'read']]);
  // Measured by the brokers, each side keeps its own figure.
  const [wrote, read] = of({ bytes_in: cell(10) }, { unit: 'bytes', ...all, messages: 61 });
  assert.match(wrote.valeur, /^rate\|/);
  assert.match(wrote.libelle, /^producedMsgs\|61/);
  assert.match(read.valeur, /msgRate/);
});

test('every word used is in the catalogue', () => {
  for (const key of used) assert.ok(key in fr, key);
});

test('« spread, nothing missing » needs every copy, every broker read and the rates compared', () => {
  assert.deepEqual(name([{}, {}, {}], { under_replicated: 9 }), ['warn', 'underReplicated.other']);
  assert.deepEqual(name([{ map: { stale_since: 1 } }, {}, {}]), ['mute', 'brokersUnread.one']);
  const lot: B = { cells: { bytes_in: cell(10) } };
  assert.deepEqual(name([lot, {}, {}], {}, false), ['note', 'fewNeighbours']);
});

test('messages have their own count of brokers not read, and a partial storage is a floor', () => {
  const map = { racks: [{ name: 'a', machines: [{ name: 'm', brokers: [{ id: 1, lost: false, replicas: 6, disk_total: 100, disk_usable: 60 }, { id: 2, lost: false, replicas: 6, disk_total: 0, disk_usable: 0 }] }] }] } as never;
  const lot = { broker: { measures: [], brokers: [1, 2].map((id) => ({ id, cells: { bytes_in: cell(10), bytes_out: cell(20) } })) } } as never;
  const of = (unit: 'bytes' | 'msgs') => topline({ facts: facts(map, lot), counts, messages: 100, messagesRead: 50, messagesMissing: 1, messagesReadMissing: 1, unit, narrow: false, words }).items;
  const [, , produced, read, storage] = of('msgs');
  assert.match(produced!.valeur, /^atLeast\|msgRate/);
  assert.match(produced!.libelle, /brokersUnread\.one/);
  assert.match(read!.valeur, /^atLeast\|msgRate/);
  assert.match(of('bytes')[2]!.libelle, /producedMsgs\|atLeast/);
  assert.doesNotMatch(of('bytes')[2]!.valeur, /atLeast/);
  assert.match(storage!.valeur, /^atLeast\|/);
  assert.match(storage!.libelle, /brokersUnread\.one/);
});

test('an incomplete reading is never said as nothing missing', () => {
  const v = head([{}, {}, {}], {}, true, undefined, 'Lecture incomplète').verdict;
  assert.equal(v.niveau, 'warn');
  assert.equal(v.nom, 'Lecture incomplète');
});

test('« See the problem on the map », read on the map, says the problem or what the broker holds', () => {
  const say = { replicas: '/b/9?tab=replicas', generic: 'on the map', words: { issue: 'the problem', uneven: 'what it holds' } };
  const other = { texte: 'move p0', href: '/b/1' };
  const back = { texte: 'on the map', href: '/c' };
  assert.deepEqual(readOnMap([other, back], '/c', 'uneven', say), [other, { texte: 'what it holds', href: '/b/9?tab=replicas' }]);
  const issue = { href: '/c?focus=x', name: 'Disk full' };
  assert.deepEqual(readOnMap([back], '/c', 'disk', { ...say, issue }), [{ texte: 'the problem', href: '/c?focus=x', voir: { name: 'Disk full', icon: 'bell' } }]);
  assert.equal(readOnMap([{ texte: 'a remedy', href: '/c' }], '/c', 'disk', { ...say, issue })[0].texte, 'a remedy');
  assert.deepEqual(readOnMap([back], '/c', 'other', say), []);
});

test('most disks filling up: the figure of the storage is amber as the verdict is', () => {
  const filling: B = { cells: { bytes_in: cell(10), disk: cell(0.86) } };
  const storage = (severe: boolean) => head([filling, filling, {}], {}, true, undefined, undefined, false, severe).items.find((i) => i.id === 'storage')!.niveau;
  assert.deepEqual([storage(false), storage(true)], ['warn', 'bad']);
});

test('the bubble of the processor names whose each figure is: the broker, then its machine', () => {
  const bubble = (cpu: object | undefined) => cpuSaid({ id: 3, machine: 'kafka-a', cells: { cpu } } as never, said)?.replace(/[\u00a0\u202f]/g, ' ');
  assert.equal(bubble({ value: 0.05, machine: 0.26 }), 'cpu.own|3|5 %\ncpu.machine|kafka-a|26 %');
  assert.equal(bubble({ value: 0.05 }), 'cpu.own|3|5 %');
  assert.equal(bubble({ value: 0.26, of_machine: true, machine: 0.26 }), 'cpu.ofMachine');
  assert.equal(bubble(undefined), undefined);
});
