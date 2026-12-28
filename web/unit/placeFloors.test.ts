// What the map and the pages of a place say when a figure is a floor or the reading is short: `npm run test:unit`.
// The words are echoed: key, then values.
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
const top = await import('../src/pages/place/map/top.ts');
const place = await import('../src/pages/place/board/placeTop.ts');
const { facts } = await import('../src/pages/place/board/facts.ts');
const loss = await import('../src/pages/place/board/loss.ts');
const { keptConstats } = await import('../src/pages/place/map/constats.ts');
const { fr, en } = await import('../src/lib/i18n/placeBoard.ts');

const said = (key: string, vars: Record<string, string | number> = {}) => [key.slice(3), ...Object.values(vars)].join('|');
const words = { t: said, tn: (key: string, n: number, vars = {}) => said(`${key}.${n <= 1 ? 'one' : 'other'}`, vars) };
const counts = { brokers: 3, topics: 13, partitions: 189, replicas: 567, offline: 0, under_replicated: 0, under_min_isr: 0, groups: 4 };
const cell = (value: number, more: object = {}) => ({ value, estimated: false, uneven: false, ...more });
const whole = { bytes_in: cell(10), bytes_out: cell(20) };
const floor = { bytes_in: cell(30, { partial: true, uneven: true, out: 'over', times: 3 }), bytes_out: cell(20) };

interface B { map?: object; cells?: object }
function read(brokers: B[]) {
  const map = { racks: [{ name: 'a', machines: [{ name: 'm', brokers: brokers.map((b, i) => ({ id: i + 1, lost: false, replicas: 6, leaders: 2, out_of_isr: 0, disk_total: 100, disk_usable: 60, ...b.map })) }] }] } as never;
  const lot = { broker: { measures: [{ id: 'bytes_in', median: 10 }], brokers: brokers.map((b, i) => ({ id: i + 1, cells: b.cells ?? whole })) } } as never;
  return facts(map, lot);
}
const mapHead = (brokers: B[], more: Partial<typeof counts> = {}, incomplete?: string) =>
  top.topline({ facts: read(brokers), counts: { ...counts, ...more }, messages: null, narrow: false, incomplete, words });

test('a floor makes its sum « at least » and gives no part of the cluster', () => {
  const f = read([{ cells: floor }, {}]);
  assert.deepEqual(top.rateOf(f.brokers, 'bytes_in'), { v: 40, floor: true, unread: 0 });
  assert.deepEqual(top.rateOf(f.brokers, 'bytes_out'), { v: 40, floor: false, unread: 0 });
  const head = mapHead([{ cells: floor }, {}, {}]);
  assert.match(head.items[2].valeur, /^atLeast\|/);
  assert.doesNotMatch(head.verdict.texte, /ofFlow/);
  const own = place.placeTopline({ facts: f, kind: 'rack', name: 'a', counts, words })!;
  assert.match(own.items[2].valeur, /^atLeast\|/);
  assert.doesNotMatch(own.verdict.nom, /ofClusterFlow|fair/);
});

test('a disk not measured: floors and no part', () => {
  const dirs = [{ dir: '/d1', used: 40, total: 100 }, { dir: '/d2', used: 0, total: -1, offline: true }];
  const short = top.diskSaid(read([{ map: { dirs } }]).brokers, words.t)!;
  assert.match(short.used, /^atLeast\|/);
  assert.match(short.total, /^atLeast\|/);
  assert.equal(short.share, null);
  assert.equal(top.diskSaid(read([{}]).brokers, words.t)!.share, 0.4);
});

test('a reading that lacks topics is never « all up to date »', () => {
  const tile = mapHead([{}, {}, {}], {}, 'short').items[0];
  assert.match(tile.valeur, /^atLeast\|topics/);
  assert.doesNotMatch(tile.libelle, /allFresh/);
  assert.match(tile.libelle, /^atLeast\|partitions/);
});

test('the page of a place says the lost quorum and the short reading as the map does', () => {
  const safe = { offline_added: 0, under_min_isr_added: 0 } as never;
  const input = { facts: read([{}, {}]), kind: 'rack' as const, name: 'a', counts, loss: safe, words };
  const verdict = (more: object) => { const v = place.placeTopline({ ...input, ...more })!.verdict; return [v.niveau, v.nom]; };
  assert.deepEqual(verdict({ quorum: 'lost' }), ['bad', 'lost']);
  assert.deepEqual(verdict({ incomplete: 'short' }), ['warn', 'short']);
  const items = [{ kind: 'controller_lost', severity: 'severe' }, { kind: 'reading_incomplete', severity: 'warn' }];
  assert.deepEqual(top.wholeCluster(items as never), { quorum: items[0], incomplete: items[1] });
});

test('the problems are those of the cluster, the object shown included', () => {
  assert.equal(fr['pb.elsewhere'], 'sur le cluster');
  assert.equal(en['pb.elsewhere'], 'on the cluster');
});

test('the brokers not read of a place with no effect of a stop are its own', () => {
  const brokers = [{ id: 1, lost: false, stale: false }, { id: 7, lost: false, stale: true }];
  assert.equal(loss.unreadIn(brokers, undefined, [1]), 0);
  assert.equal(loss.unreadIn(brokers, undefined, [7]), 1);
  assert.equal(loss.unreadIn(brokers, { brokers: [7] }, [1]), 1);
});

test('the text copied is that of the problem as it is now, of this cluster and date', () => {
  const kept = keptConstats((now: () => { id: string; total: number }) => ({ now }));
  const at4 = { id: 'cluster_changed', total: 4 };
  let list = [at4];
  const first = kept(['a', 0], at4, () => list);
  list = [{ id: 'cluster_changed', total: 4 }];
  assert.equal(kept(['a', 0], list[0], () => list), first);
  list = [{ id: 'cluster_changed', total: 40 }];
  assert.equal(first.now().total, 40);
  assert.notEqual(kept(['a', 0], list[0], () => list), first);
  assert.notEqual(kept(['b', 0], at4, () => [at4]), first);
  assert.notEqual(kept(['a', 1000], at4, () => [at4]), first);
});

const full: B = { cells: { ...whole, disk: cell(0.96) } };

test('a lost quorum closes the gestures', () => {
  assert.equal(top.gesturesOpen(true, undefined), true);
  assert.equal(top.gesturesOpen(true, 'lost'), false);
  assert.equal(top.gesturesOpen(false, undefined), false);
});

test('every red comes before any amber, on the map and on the page of a place', () => {
  const nearly = mapHead([{ cells: floor }, full, {}]).verdict;
  assert.deepEqual([nearly.niveau, nearly.nom.split('|')[0]], ['bad', 'nearlyFull']);
  const filling: B = { cells: { ...whole, disk: cell(0.86) } };
  const stop = { offline_added: 4, under_min_isr_added: 0 } as never;
  const own = place.placeTopline({ facts: read([filling, {}]), kind: 'rack', name: 'a', counts, loss: stop, words })!.verdict;
  assert.deepEqual([own.niveau, own.nom.split('|')[0]], ['bad', 'place.atStake.other']);
});

test('the count of the cluster is never given as that of a place when the rates were not read', () => {
  const v = place.placeTopline({ facts: read([{}, {}]), kind: 'rack', name: 'a', counts: { ...counts, under_replicated: 12 }, ratesOld: { at: null }, words })!.verdict;
  assert.equal(v.nom, 'ratesNotRead');
});

test('a map of another date says nothing of the problems, and elects nothing', () => {
  const items = [{ severity: 'severe' }, { severity: 'warn' }, { severity: 'info' }];
  assert.deepEqual(top.elsewhereOf(items, 2, false), [{ key: 'severe', n: 1 }, { key: 'warn', n: 1 }, { key: 'ops', n: 2 }]);
  assert.deepEqual(top.elsewhereOf(items, 2, true), []);
});

test('a floor without a stand-out broker keeps the level of the place, with no part', () => {
  const partial: B = { cells: { bytes_in: cell(30, { partial: true }), bytes_out: cell(20) } };
  const safe = { offline_added: 0, under_min_isr_added: 0 } as never;
  const v = place.placeTopline({ facts: read([partial, {}]), kind: 'rack', name: 'a', counts, loss: safe, words })!.verdict;
  assert.deepEqual([v.niveau, v.nom], ['ok', 'spread']);
});

test('a floor is marked on the broker, in the table too, and gives no percentage', async () => {
  const brokers = read([{ cells: floor }, {}]).brokers;
  assert.deepEqual(brokers.map((b) => top.floorSign(b, 'bytes_in')), ['≥ ', '']);
  assert.equal(top.shareIn(brokers, brokers[1]), null);
  assert.equal(top.shareIn(read([{}, {}]).brokers, brokers[1]), 0.5);
  const { tableRows } = await import('../src/pages/place/map/table.ts');
  const rows = tableRows({ brokers } as never, null, null, 'bytes');
  assert.deepEqual(rows.map((r) => [r.inFloor, r.outFloor]), [[true, false], [false, false]]);
});

test('an amber verdict keeps its name and its advice when the rates are old', () => {
  const map = { racks: [{ name: 'a', machines: [{ name: 'm', brokers: [1, 2, 3].map((id) => ({ id, lost: false, replicas: 6, disk_total: 100, disk_usable: 60 })) }] }] } as never;
  const lot = { broker: { measures: [{ id: 'bytes_in', median: 10 }], brokers: [1, 2, 3].map((id) => ({ id, cells: id === 1 ? { ...whole, disk: cell(0.86) } : whole })) } } as never;
  const input = { facts: facts(map, lot), counts, messages: null, narrow: false, words };
  const now = top.topline(input);
  const old = top.topline({ ...input, ratesOld: { at: 0 } });
  assert.equal(now.verdict.niveau, 'warn');
  assert.equal(old.verdict.nom, now.verdict.nom);
  assert.equal(old.verdict.texte, `ratesOf|00:00 ; ${now.verdict.texte}`);
  assert.equal(old.about, 1);
});

test('the tile of the consumer groups says how many are stopped, only when some are', () => {
  const tileOf = (groupsStopped?: number) => top.topline({ facts: read([{}, {}, {}]), counts, groupsStopped, messages: null, narrow: false, words }).items[1];
  assert.equal(tileOf(4).libelle, 'groupsStopped.other|4');
  assert.equal(tileOf(1).libelle, 'groupsStopped.one|1');
  assert.equal(tileOf(0).libelle, 'groups');
  assert.equal(tileOf().libelle, 'groups');
  assert.equal((fr as Record<string, string>)['pb.groupsStopped.other'], 'consumer groups, {n} arrêtés');
  assert.ok((en as Record<string, string>)['pb.groupsStopped.one']);
});
