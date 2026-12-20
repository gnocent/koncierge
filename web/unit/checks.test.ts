// Unit tests of the logic of the checks screen and of the line of the home: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { ageText, bands, brokerGrid, familyGroups, findingLines, midCut, retentionText, capPoints, configLine, nothingJudged, allClear, readingAge, retentionPosition, sortFindings, tiles, triadGroups, triadWidth, TRIAD_MIN_WIDTH, unjudgedCount, CHECK_IDS, whyUnjudged, defaultCheck } from '../src/lib/checks.ts';
import { fr } from '../src/lib/i18n/checks.ts';
import type { CheckFinding, CheckId, ChecksReport, MorningCluster } from '../src/lib/api/checks.ts';
import type { Tr } from '../src/lib/fleetSummary.ts';

const cat = fr as Record<string, string>;
const fill = (s: string, v: Record<string, string | number> = {}) => s.replace(/\{(\w+)\}/g, (_, k) => String(v[k]));
const tr: Tr = {
  t: (k, v) => fill(cat[k], v),
  tn: (k, n, v) => fill(cat[`${k}.${n <= 1 ? 'one' : 'other'}`], { ...v, n }),
};
const finding = (check: CheckId, severity: CheckFinding['severity'], total = 1, o: Partial<CheckFinding> = {}): CheckFinding =>
  ({ check, severity, scope: 'topic', objects: [], total, expected: '', found: '', ...o }) as CheckFinding;
const cluster = (state: MorningCluster['state'], config?: MorningCluster['config']): MorningCluster => ({ id: 'c', name: 'c', environment: '', state, config });

test('the six tiles carry the gravest level and the count of their findings', () => {
  const t = tiles({ findings: [finding('family_outlier', 'info'), finding('family_outlier', 'warn'), finding('min_isr_one', 'severe')], skipped: [] });
  assert.deepEqual(t.map((x) => x.check), CHECK_IDS);
  assert.deepEqual(t.find((x) => x.check === 'family_outlier'), { check: 'family_outlier', count: 2, level: 'warn' });
  assert.equal(t.find((x) => x.check === 'min_isr_one')?.level, 'severe');
  assert.equal(t.find((x) => x.check === 'listeners_differ')?.level, 'ok');
});

test('a skipped check is not judged, never sound; a skipped check that found something keeps its findings', () => {
  const t = tiles({ findings: [finding('family_outlier', 'warn')], skipped: [{ check: 'auto_create', reason: 'config_unread' }, { check: 'family_outlier', reason: 'no_majority' }] });
  assert.equal(t.find((x) => x.check === 'auto_create')?.level, 'unjudged');
  assert.equal(t.find((x) => x.check === 'family_outlier')?.level, 'warn');
  assert.equal(unjudgedCount(t), 1);
  assert.equal(allClear(t), false);
});

test('without a broker read, the two checks of the brokers are not judged', () => {
  const t = tiles({ findings: [], skipped: [] }, { brokersRead: false });
  assert.deepEqual(t.filter((x) => x.level === 'unjudged').map((x) => x.check), ['broker_config_differs', 'listeners_differ']);
  assert.equal(allClear(tiles({ findings: [], skipped: [] })), true);
  const none = tiles({ findings: [], skipped: CHECK_IDS.map((check) => ({ check, reason: 'no_broker_read' as const })) });
  assert.equal(nothingJudged(none), true);
});

test('findings are sorted by gravity, then by number of objects, without touching the input', () => {
  const input = [finding('auto_create', 'info', 9), finding('family_outlier', 'warn', 2), finding('min_isr_one', 'warn', 5), finding('unclean_election', 'severe', 1)];
  const out = sortFindings(input);
  assert.deepEqual(out.map((f) => f.check), ['unclean_election', 'min_isr_one', 'family_outlier', 'auto_create']);
  assert.equal(input[0].check, 'auto_create');
});

test('the retention axis is logarithmic and the absence of limit stops at the right end', () => {
  const day = 86_400_000;
  const [d1, d3, d7, d30] = [1, 3, 7, 30].map((d) => retentionPosition(d * day));
  assert.ok(0 < d1 && d1 < d3 && d3 < d7 && d7 < d30 && d30 < 1);
  assert.ok(Math.abs(d3 - d1 - (retentionPosition(9 * day) - d3)) < 1e-9, 'equal ratios, equal distances');
  assert.equal(retentionPosition(undefined), 1);
  assert.equal(retentionPosition(null), 1);
  assert.ok(retentionPosition(10_000 * day) < 1, 'a very long retention is not « sans limite »');
  assert.equal(retentionPosition(0), 0);
});

test('bands: the majority first, the outliers by number, the rest folded into others', () => {
  const f = { majority_value: 'delete', majority_count: 7, values: [{ value: 'compact', objects: ['a'], total: 1 }, { value: 'x', objects: ['b', 'c'], total: 2 }, { value: '', absent: true, objects: ['d'], total: 1 }] };
  const b = bands(f, 10);
  assert.deepEqual(b.bands.map((x) => [x.value, x.majority, x.count]), [['delete', true, 7], ['x', false, 2], ['', false, 1], ['compact', false, 1]]);
  assert.equal(b.bands[2].absent, true);
  assert.equal(b.others, null);
  const c = bands(f, 2);
  assert.equal(c.bands.length, 2);
  assert.deepEqual(c.others, { values: 2, objects: 2 });
  assert.equal(bands({ values: [{ value: 'a', objects: [], total: 3 }], majority_count: 0 }).bands[0].majority, false, 'a tie has no majority band');
});

test('points beyond the cap are counted, not drawn', () => {
  const names = Array.from({ length: 50 }, (_, i) => `t${i}`);
  assert.deepEqual([capPoints(names, 212).shown.length, capPoints(names, 212).hidden], [30, 182]);
  assert.equal(capPoints(['a', 'b'], 2).hidden, 0);
});

test('the age of a reading is taken on the answer, in words', () => {
  assert.equal(readingAge(10_000_000, 4_000_000), 6_000_000);
  assert.equal(readingAge(1, 5), 0, 'a reading never comes from the future');
  assert.equal(ageText(9 * 3_600_000, tr), '9 heures');
  assert.equal(ageText(60 * 3_600_000, tr), '2 jours');
  assert.equal(ageText(1000, tr), '1 minute');
  assert.equal(ageText(25 * 60_000, tr), '25 minutes');
});

test('the line of the home: an icon per finding up to 8, a number beyond, the gravest level first', () => {
  const at = 1_000_000_000;
  const l = configLine(cluster('ok', { at: at - 60_000, severe: 0, warn: 8, info: 9, unjudged: 0 }), at);
  assert.deepEqual(l.rows, [{ level: 'warn', count: 8, mode: 'icons' }, { level: 'info', count: 9, mode: 'number' }]);
  assert.equal(l.clear, false);
  assert.equal(l.stale, false);
  const calm = configLine(cluster('ok', { at, severe: 0, warn: 0, info: 0, unjudged: 0 }), at);
  assert.equal(calm.clear, true);
});

test('a card without finding is not « all judged » when checks were not judged, nor when nothing was read', () => {
  const at = 1_000_000_000;
  const part = configLine(cluster('ok', { at, severe: 0, warn: 0, info: 0, unjudged: 2 }), at);
  assert.equal(part.clear, false);
  assert.equal(part.unjudged, 2);
  const none = configLine(cluster('ok'), at);
  assert.equal(none.unread, true);
  assert.equal(none.clear, false);
  assert.equal(none.unjudged, 6);
});

test('the counts of a cluster that is lost, or of a reading long past, are an old reading with its age', () => {
  const at = 1_000_000_000;
  const lost = configLine(cluster('unreachable', { at: at - 9 * 3_600_000, severe: 1, warn: 0, info: 0, unjudged: 0 }), at);
  assert.equal(lost.stale, true);
  assert.equal(lost.ageMs, 9 * 3_600_000);
  assert.equal(configLine(cluster('ok', { at: at - 2 * 3_600_000, severe: 0, warn: 1, info: 0, unjudged: 0 }), at).stale, true);
});

const fam = (family: string, key: string, value: string, objects: string[], o: Partial<CheckFinding> = {}): CheckFinding =>
  finding('family_outlier', 'warn', objects.length, { scope: 'family', family, key, objects, values: [{ value, objects, total: objects.length }], majority_value: '604800000', majority_count: 7, of: 8, declared: true, ...o });

test('family findings are grouped by family and setting, the outliers by number of topics', () => {
  const g = familyGroups([
    fam('billing', 'retention.ms', '259200000', ['billing.refunds'], { value_ms: 259_200_000, majority_ms: 604_800_000, excluded: ['billing.x.dlq'], excluded_total: 3 }),
    fam('billing', 'retention.ms', '86400000', ['a', 'b'], { value_ms: 86_400_000, majority_ms: 604_800_000 }),
    fam('billing', 'cleanup.policy', 'compact', ['c'], { severity: 'info' }),
    finding('min_isr_one', 'warn'),
  ]);
  assert.equal(g.length, 2);
  assert.deepEqual(g[0].outliers.map((o) => o.total), [2, 1]);
  assert.equal(g[0].majority.ms, 604_800_000);
  assert.deepEqual([g[0].excluded, g[0].excludedTotal], [['billing.x.dlq'], 3]);
  assert.equal(g[1].key, 'cleanup.policy');
});

test('a retention without limit has no ms and says « sans limite »; days, then hours, then minutes', () => {
  const g = familyGroups([fam('f', 'retention.ms', '-1', ['x'])]);
  assert.equal(g[0].outliers[0].ms, null);
  assert.equal(retentionText(null, tr), 'sans limite');
  assert.equal(retentionText(3 * 86_400_000, tr), '3 jours');
  assert.equal(retentionText(86_400_000, tr), '1 jour');
  assert.equal(retentionText(7_200_000, tr), '2 heures');
  assert.equal(retentionText(90 * 60_000, tr), '90 minutes');
});

test('a long name is cut in the middle, head and tail kept, and stays whole when it fits', () => {
  const n = 'eu.west.logistics.warehouse.inventory-reconciliation';
  const c = midCut(n, 24);
  assert.equal(c.length, 24);
  assert.ok(c.startsWith('eu.west') && c.endsWith('reconciliation'.slice(-11)) && c.includes('…'));
  assert.equal(midCut('billing', 24), 'billing');
});

const bf = (key: string, value: string, objects: string[], o: Partial<CheckFinding> = {}): CheckFinding =>
  finding('broker_config_differs', 'warn', objects.length, { scope: 'broker', key, objects, values: [{ value, objects, total: objects.length }], majority_value: '168', majority_count: 3, of: 4, ...o });

test('the grid lays the brokers by rack, the departing value in its cell, the majority elsewhere, an unread broker without cell', () => {
  const m = brokerGrid([bf('log.retention.hours', '72', ['2'])], [{ rack: 'a', brokers: [1, 2] }, { rack: 'b', brokers: [3, 4] }], [1, 2, 3], 14);
  assert.deepEqual(m.racks.map((r) => [r.rack, r.columns.map((c) => c.id)]), [['a', [1, 2]], ['b', [3, 4]]]);
  assert.equal(m.rows[0].cells[2].kind, 'outlier');
  assert.equal(m.rows[0].cells[2].value, '72');
  assert.deepEqual([m.rows[0].cells[1].kind, m.rows[0].cells[1].value], ['majority', '168']);
  assert.equal(m.rows[0].cells[4], undefined);
  assert.deepEqual(m.unread, [4]);
  assert.equal(m.read, 3);
  assert.equal(m.identical, 13);
});

test('the findings of one key make one row; a tie has no majority cell and is said as a tie', () => {
  const m = brokerGrid([bf('k', '16', ['1']), bf('k', '32', ['2'])], [{ rack: '', brokers: [1, 2, 3] }], [1, 2, 3]);
  assert.equal(m.rows.length, 1);
  assert.equal(m.rows[0].cells[3].kind, 'majority');
  const tie = brokerGrid([bf('t', '168', ['1', '2', '3'], { tie: true, majority_count: 0, values: [{ value: '168', objects: ['1', '2', '3'], total: 3 }, { value: '72', objects: ['4', '5', '6'], total: 3 }] })], [{ rack: '', brokers: [1, 2, 3, 4, 5, 6] }], [1, 2, 3, 4, 5, 6]);
  assert.equal(tie.rows[0].tie, true);
  assert.deepEqual([1, 2, 3, 4, 5, 6].map((i) => tie.rows[0].cells[i].kind), Array(6).fill('tie'));
  assert.equal(tie.identical, 0);
});

test('a broker the map does not know still gets a column, under no rack', () => {
  const m = brokerGrid([bf('k', '1', ['9'])], [{ rack: 'a', brokers: [1] }], [1, 9]);
  assert.deepEqual(m.racks.map((r) => r.rack), ['a', '']);
  assert.deepEqual(m.racks[1].columns.map((c) => c.id), [9]);
});

test('sixteen brokers: every one gets a column, in the order of the racks, the unread ones flagged', () => {
  const ids = Array.from({ length: 16 }, (_, i) => i + 1);
  const m = brokerGrid([bf('k', '1', ['5'])], [{ rack: 'a', brokers: ids.slice(0, 8) }, { rack: 'b', brokers: ids.slice(8) }], ids.filter((i) => i !== 12), 3);
  assert.equal(m.racks.flatMap((r) => r.columns).length, 16);
  assert.deepEqual(m.unread, [12]);
  assert.equal(m.read, 15);
  assert.equal(m.rows[0].cells[12], undefined);
  assert.equal(m.rows[0].cells[5].kind, 'outlier');
});

test('triad widths follow the partitions, with a readable minimum', () => {
  assert.equal(triadWidth(50, 50), 100);
  assert.equal(triadWidth(25, 50), 50);
  assert.equal(triadWidth(1, 50), TRIAD_MIN_WIDTH);
  assert.equal(triadWidth(0, 0), TRIAD_MIN_WIDTH);
});

test('triads: the widest topic first, the cap counts the rest, a topic without partitions keeps the minimum', () => {
  const f = finding('min_isr_one', 'warn', 40, { objects: ['small', 'big', 'unknown'], object_partitions: { small: 3, big: 50 } });
  const [g] = triadGroups([f, finding('family_outlier', 'warn')]);
  assert.deepEqual(g.blocks.map((b) => [b.name, b.width]), [['big', 100], ['small', TRIAD_MIN_WIDTH], ['unknown', TRIAD_MIN_WIDTH]]);
  assert.equal(g.hidden, 37);
  assert.equal(g.partitions, 53);
  const capped = triadGroups([finding('min_isr_one', 'warn', 5, { objects: ['a', 'b', 'c', 'd', 'e'], object_partitions: { a: 1, b: 1, c: 1, d: 1, e: 1 } })], 2);
  assert.equal(capped[0].blocks.length, 2);
  assert.equal(capped[0].hidden, 3);
});

test('the lines of a finding are composed from its fields, in the language of the interface', () => {
  const f = finding('family_outlier', 'info', 2, {
    scope: 'family', key: 'cleanup.policy', family: 'logistics.events', of: 12, majority_value: 'delete', majority_count: 10,
    values: [{ value: 'compact', objects: ['a', 'b'], total: 2 }], expected: 'cleanup.policy=delete (10 of 12 topics of logistics.events)', found: 'cleanup.policy=compact (2 of 12)',
  });
  assert.deepEqual(findingLines(f, tr), { key: 'cleanup.policy', expected: 'delete · 10 topics sur 12 de logistics.events', found: 'compact · 2 topics sur 12' });
  const one = findingLines({ ...f, values: [{ value: '', absent: true, objects: ['a'], total: 1 }] }, tr);
  assert.equal(one.found, 'absent · 1 topic sur 12');
  const b = findingLines(finding('broker_config_differs', 'warn', 1, { scope: 'broker', key: 'x', of: 3, majority_value: '1', majority_count: 2, values: [{ value: '2', objects: ['3'], total: 1 }] }), tr);
  assert.equal(b.expected, '1 · 2 brokers sur 3');
});

test('a finding without structured fields, or a tie, keeps the server text', () => {
  const bare = finding('min_isr_one', 'warn', 1, { key: 'min.insync.replicas', expected: 'min.insync.replicas>=2', found: 'min.insync.replicas=1' });
  assert.deepEqual(findingLines(bare, tr), { key: 'min.insync.replicas', expected: 'min.insync.replicas>=2', found: 'min.insync.replicas=1' });
  const tie = finding('broker_config_differs', 'warn', 1, { key: 'k', of: 2, tie: true, majority_count: 1, values: [{ value: 'a', objects: ['1'], total: 1 }], expected: 'E', found: 'F' });
  assert.equal(findingLines(tie, tr).expected, 'E');
});

test('a family without a majority is no check left unjudged', () => {
  const t = tiles({ findings: [], skipped: [{ check: 'family_outlier', reason: 'no_majority', detail: 'a retention.ms' }, { check: 'auto_create', reason: 'no_majority', detail: 'x' }] });
  assert.equal(unjudgedCount(t), 0);
  assert.equal(allClear(t), true);
});

test('the reason of a check not judged follows its skipped entries', () => {
  const sk = [
    { check: 'unclean_election', reason: 'config_unread', detail: '3 topics' },
    { check: 'unclean_election', reason: 'config_unread', detail: 'unclean.leader.election.enable' },
    { check: 'min_isr_one', reason: 'replication_unread', detail: 'replication.factor' },
    { check: 'auto_create', reason: 'config_unread', detail: 'auto.create.topics.enable' },
    { check: 'family_outlier', reason: 'no_majority', detail: 'a retention.ms' },
  ] as ChecksReport['skipped'];
  assert.equal(whyUnjudged('unclean_election', sk, true, tr), '3 topics n’ont pas pu être lus, réglage absent des brokers lus');
  assert.equal(whyUnjudged('min_isr_one', sk, true, tr), 'le facteur de réplication n’a pas pu être lu');
  assert.equal(whyUnjudged('auto_create', sk, true, tr), 'réglage absent des brokers lus');
  assert.equal(whyUnjudged('family_outlier', sk, true, tr), 'réglage absent des brokers lus');
  assert.equal(whyUnjudged('listeners_differ', sk, false, tr), 'aucun broker lu');
  assert.equal(whyUnjudged('unclean_election', [{ check: 'unclean_election', reason: 'config_unread', detail: '1 topics' }] as ChecksReport['skipped'], true, tr), '1 topic n’a pas pu être lu');
});

test('the check opened by default is the one with the gravest findings', () => {
  const t = (fs: CheckFinding[]) => tiles({ findings: fs, skipped: [] });
  assert.equal(defaultCheck(t([finding('listeners_differ', 'warn'), finding('min_isr_one', 'severe')])), 'min_isr_one');
  assert.equal(defaultCheck(t([finding('auto_create', 'info'), finding('min_isr_one', 'warn'), finding('family_outlier', 'warn')])), 'min_isr_one');
  assert.equal(defaultCheck(t([])), 'broker_config_differs');
});

test('the listeners are composed as expected and found, with their counts', () => {
  const f = finding('listeners_differ', 'warn', 1, { scope: 'broker', objects: ['4'], key: 'listeners', majority_value: 'PLAIN', majority_count: 3, of: 4, values: [{ value: 'PLAIN,SSL', objects: ['4'], total: 1 }], expected: 'listeners PLAIN', found: 'listeners PLAIN,SSL' });
  assert.deepEqual(findingLines(f, tr), { key: 'listeners', expected: 'PLAIN · 3 brokers sur 4', found: 'PLAIN,SSL · 1 broker sur 4' });
});
