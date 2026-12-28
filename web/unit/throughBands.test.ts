// The bands of the Activity tab of a broker, a machine and a rack: `npm run test:unit`.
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
const { drawing, reach, tight } = await import('../src/pages/through/bands.ts');
const { fr } = await import('../src/lib/i18n/through.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? key);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');

const TO = Date.UTC(2026, 11, 23, 12);
const FROM = TO - 4 * 3_600_000;
const K = 1024;
const answer = (o: object = {}, flow: object = {}) => ({ at: TO, live: true, from: FROM, to: TO, cols: 4, flow: { written: [K, K, K, 2 * K], read: [K, K, K, K], copied: [0, 0, 0, 0], estimated: false, ...flow }, ...o }) as never;
const draw = (o: object) => drawing({ scope: 'broker', name: '3', at: null, words, answer: answer(), ...o } as never);
const band = (d: ReturnType<typeof draw>, id: string) => d.bands.find((b) => b.id === id)!;
const cells = (d: ReturnType<typeof draw>, id: string, lane: number) => band(d, id).lanes![lane].cells!.map((c) => plain(c.words));
const topic = (key: string, more: object = {}) => ({ key, kind: 'topic', led: 2, share: 0.5, written: [K, K, K, K], ...more });

test('a flow with nothing else: no usual is said, nothing unknown is 0', () => {
  const d = draw({ answer: answer({}, { read: undefined, read_unknown: 'rack_aware' }) });
  const flow = band(d, 'flow');
  assert.equal(flow.sub, 'pas encore d’habitude');
  assert.deepEqual(flow.rows.map((r) => r.values.map(plain)), [['2 Kio', 'inconnu']]);
  assert.ok(flow.tip!.includes('leur rack'));
});

test('topics: a partial sum is « au moins », the first says its hot partition, the others are counted', () => {
  const rows = [topic('a', { led: 16, hot: { partition: 0, share: 0.38 } }), topic('b', { partial: true, led: 1 })];
  const d = draw({ answer: answer({ topics: { total: 3, rows, others: { n: 1, written: [0, 0, 0, 0] } } }) });
  assert.equal(band(d, 'topics').name, 'Les 3 topics qu’il mène');
  // Back from a stop without a leader: the period has what it led, it leads none of them.
  const before = draw({ answer: answer({ topics: { total: 3, rows: rows.map((r) => ({ ...r, led: 0 })) } }) });
  assert.equal(band(before, 'topics').name, 'Les 3 topics menés avant');
  assert.equal(plain(band(d, 'topics').lanes![0].sub), '16 partitions, 38 % sur p0');
  assert.equal(cells(d, 'topics', 1)[1], 'au moins 1 Kio');
  assert.equal(cells(d, 'topics', 1)[2], 'inconnu');
  assert.equal(band(d, 'topics').lanes![2].name, 'et 1 autre topic');
  assert.deepEqual(cells(d, 'topics', 2), ['0 %', 'rien', 'rien']);
  assert.equal(d.lines['others-topics'].quiet, 'rien d’écrit sur la période');
});

test('groups: late, stopped, and the mark of the stop; a topic out of its usual takes the mark', () => {
  const groups = { total: 9, late: 2, stopped: 1, rows: [{ name: 'g', late: true, behind_ms: 3_600_000, read: [1, 1, 0, 0], wanted: [1, 1, 1, 1], stopped_at: FROM + 2 * 3_600_000 }], others: { n: 8, late: 1, read: [K, K, K, K] } };
  const d = draw({ answer: answer({ groups }) });
  assert.equal(band(d, 'groups').name, 'Ses 9 consumer groups');
  assert.deepEqual(cells(d, 'groups', 0), ['1 h 00', 'arrêté']);
  assert.deepEqual(cells(d, 'groups', 1), ['1 en retard', '1 Kio']);
  assert.deepEqual(d.marks.map((m) => m.words), ['g s’arrête à 10:00']);
  assert.ok(d.signs.includes('unread') && d.signs.includes('stopped'));
  const odd = draw({ answer: answer({ groups, topics: { total: 1, rows: [topic('a', { odd_since: TO - 3_600_000, ratio: 6.2 })] } }) });
  assert.equal(band(odd, 'topics').lanes![0].sub, '6 fois son habitude');
  assert.deepEqual(odd.marks.map((m) => m.words), ['a s’emballe à 11:00']);
});

test('a hole at the start says since when; a loss before the window says so, with no hatch of measure', () => {
  const d = draw({ answer: answer({}, { written: [null, null, K, K], age_days: 0 }) });
  assert.deepEqual(d.holes.map((h) => h.words), ['collecté depuis le 23/12']);
  const lost = draw({ answer: answer({}, { written: [null, null, null, null] }), lost: { since: FROM - 1000 } });
  assert.deepEqual([lost.holes.length, lost.marks.length, lost.lostFrom], [0, 0, FROM - 1000]);
  assert.ok(lost.before!.startsWith('perdu à'));
});

test('a machine: its brokers on one scale, the biggest first, the silent one named; a rack of two machines: a line each', () => {
  const broker = (id: number, machine: string, v: number, more: object = {}) => ({ id, machine, leaders: id, written: [v, v, v, v], read: [v, v, v, v], estimated: false, ...more });
  const brokers = [broker(1, 'm1', K), broker(2, 'm1', 3 * K, { mute_since: TO - 1000 })];
  const d = draw({ scope: 'machine', name: 'm1', answer: answer({ brokers }) });
  assert.deepEqual(band(d, 'brokers').lanes!.map((l) => l.name), ['broker 2, muet', 'broker 1']);
  assert.deepEqual(cells(d, 'brokers', 0).slice(0, 2), ['75 %', '3 Kio']);
  assert.ok(band(d, 'brokers').section!.common && d.marks[0].words!.startsWith('le broker 2 ne répond plus'));
  const rack = draw({ scope: 'rack', name: 'r', answer: answer({ brokers: [broker(1, 'm1', K), broker(2, 'm2', K), broker(3, 'm2', K)] }) });
  assert.equal(band(rack, 'machines').name, 'Ses 2 machines');
  assert.equal(rack.lines['machine:m2'].layers!.length, 2);
});

test('requests and disk of a broker: the queue, what it gained, the date it is full', () => {
  const d = draw({ requests: { written: [1, 1, 1, 5], read: [null, null, null, null], queue: [0, 0, 0, 0] }, disks: [{ id: 3, cells: [K, null, K, 3 * K], now: 3 * K, total: 10 * K, fullAt: TO + 86_400_000 }] });
  assert.deepEqual(band(d, 'requests').rows.map((r) => plain(r.values[0])), ['5/s', 'inconnue', 'vide sur la période']);
  assert.deepEqual(band(d, 'disk').rows.map((r) => plain(r.values[0])), ['+2 Kio', '30 % de 10 Kio', '24/12']);
  assert.deepEqual(d.lines.disk.gained, [0, null, 0, 2 * K]);
});

test('a stop and a return inside the window are marked, one before it is not; a loss says it alone', () => {
  const runs = [{ left_at: FROM + 3_600_000, back_at: FROM + 2 * 3_600_000 }, { left_at: FROM - 3_600_000 }];
  assert.deepEqual(draw({ runs }).marks.map((m) => plain(m.words)), ['arrêté à 09:00', 'de retour à 10:00']);
  assert.deepEqual(draw({ runs, lost: { since: FROM + 3_600_000 } }).marks.map((m) => plain(m.words)), ['perdu à 09:00']);
});

test('a partial flow says « au moins » once, as the name of its row', () => {
  const [row] = band(draw({ answer: answer({}, { partial: true }) }), 'flow').rows;
  assert.deepEqual([row.name, ...row.values.map(plain)], ['au moins', '2 Kio', '1 Kio']);
});

test('a copied sum that leaves something out says « ≥ »', () => {
  const d = draw({ answer: answer({}, { copied: [K, K, K, K], copied_partial: true }) });
  assert.equal(plain(band(d, 'flow').rows.at(-1)!.values[0]), '≥ 1 Kio');
});

test('others with nothing measured have no share', () => {
  const d = draw({ answer: answer({ topics: { total: 9, rows: [], others: { n: 9, written: [null, null, null, null] } } }) });
  assert.deepEqual(cells(d, 'topics', 0), ['–', 'inconnu', 'inconnu']);
});

test('a read that is not measured says no lag either: never « à jour » beside an unknown rate', () => {
  const groups = { total: 3, late: 0, stopped: 0, rows: [{ name: 'g', read: [null, null, null, null], behind_ms: 0 }], others: { n: 2, late: 0, read: [null, null, null, null] } };
  const d = draw({ answer: answer({ groups }) });
  assert.deepEqual(cells(d, 'groups', 0), ['inconnu', 'inconnu']);
  assert.deepEqual(cells(d, 'groups', 1), ['inconnu', 'inconnu']);
});

test('what is not measured is said once, in the flow; a line that has its values is not hatched', () => {
  const none = [null, null, null, null];
  const rows = [topic('a')];
  const d = draw({ answer: answer({ topics: { total: 1, rows } }, { written: none }), mute: FROM - 1000 });
  assert.deepEqual(d.holes.map((h) => [h.words, h.bands]), [['pas mesuré', ['flow']]]);
  assert.ok(!d.signs.includes('missing'));
  const blind = draw({ answer: answer({ topics: { total: 1, rows: [topic('a', { written: none })] } }, { written: none }) });
  assert.deepEqual(blind.holes.map((h) => [h.words, h.bands]), [['pas mesuré', ['flow']], [undefined, ['topics']]]);
});

test('the disk of a silent broker is an estimate; a narrow column says « ≥ » for « au moins »', () => {
  const d = draw({ mute: FROM - 1000, disks: [{ id: 3, cells: [K, K, K, 2 * K], now: 2 * K, total: 10 * K }] });
  assert.equal(band(d, 'disk').sub, 'estimé, depuis 4 h');
  const partial = draw({ answer: answer({ topics: { total: 1, rows: [topic('a', { partial: true })] } }) });
  const shortened = tight(partial.bands, words.t).find((b) => b.id === 'topics')!;
  assert.equal(plain(shortened.lanes![0].cells![1].words), '≥ 1 Kio');
});

test('a lost broker writes « rien » now, and its loss is not said as a lack of measure; no « ≥ inconnu »', () => {
  const written = [K, K, null, null];
  const d = draw({ answer: answer({ topics: { total: 1, rows: [topic('a', { written })] } }, { written, copied: [null, null, null, null], copied_partial: true }), lost: { since: FROM + 2.5 * 3_600_000 } });
  assert.deepEqual(d.holes, []);
  assert.equal(cells(d, 'topics', 0)[1], 'rien');
  assert.equal(band(d, 'flow').rows[0].values[0], 'rien');
});

test('at a past date a minimum says « ≥ » alone in a narrow column', () => {
  const d = draw({ answer: answer({ live: false, topics: { total: 1, rows: [topic('a', { partial: true })] } }) });
  assert.equal(plain(tight(d.bands, words.t).find((b) => b.id === 'topics')!.lanes![0].cells![1].words), '≥ 1 Kio');
});

test('a crowd: the others say their topics, what took off among them and those that stopped', () => {
  const family = (key: string, n: number) => topic(key, { kind: 'family', topics: n, share: 0.2 });
  const others = { n: 22, written: [K, K, K, K], ratio: 2.4 };
  const d = draw({ answer: answer({ topics: { total: 216, families: 24, rows: [family('a', 1), family('b', 15)], others } }) });
  const last = band(d, 'topics').lanes!.at(-1)!;
  assert.equal(plain(last.name), 'et 22 autres familles, 200 topics');
  assert.equal(plain(last.sub), '2,4 fois leur habitude');
  assert.equal(last.warn, true);
});

test('a family opened or a search: the title counts what is there, and no share is made up for the others', () => {
  const rows = [topic('web.a', { share: 0.02 }), topic('web.b', { share: 0.01 })];
  const inFamily = { total: 216, rows, others: { n: 10, written: [K, K, K, K] } };
  const d = draw({ answer: answer({ topics: inFamily }), family: 'web' });
  assert.equal(plain(band(d, 'topics').name), 'web : ses 12 topics');
  assert.equal(cells(d, 'topics', 2)[0], '–');
  assert.equal(plain(band(draw({ answer: answer({ topics: inFamily }), family: 'web', q: 'a' }), 'topics').name), 'web');
  const none = draw({ answer: answer({ topics: { total: 216, families: 24, rows: [] } }), q: 'zzz' });
  assert.deepEqual(band(none, 'topics').lanes!.map((l) => l.name), ['Aucun résultat']);
});

test('a value of which a column leaves something out is a minimum, and so are the groups folded', () => {
  const rows = [topic('a', { partial_cols: [3] }), topic('b', { partial_cols: [0] })];
  const groups = { total: 9, late: 1, stopped: 2, rows: [{ name: 'g', read: [K, K, K, K] }], others: { n: 8, late: 1, partial: true, read: [K, K, K, K] } };
  const d = draw({ answer: answer({ topics: { total: 2, rows }, groups }) });
  assert.equal(cells(d, 'topics', 0)[1], 'au moins 1 Kio');
  assert.equal(cells(d, 'topics', 1)[1], '1 Kio');
  assert.equal(cells(d, 'groups', 1)[1], 'au moins 1 Kio');
  assert.equal(plain(band(d, 'groups').lanes![1].name), 'et 8 autres, dont 2 arrêtés');
});

test('at a past date the usual of the largest only is said so; a young history says how young', () => {
  const past = draw({ answer: answer({ live: false, topics: { total: 1, odd_partial: true, rows: [topic('a')] } }) });
  assert.equal(band(past, 'topics').section!.note, 'habitude jugée sur les plus gros débits seuls');
  assert.equal(band(draw({ answer: answer({}, { usual_missing: 'short_history', age_days: 2 }) }), 'flow').sub, 'pas encore d’habitude');
});

test('the groups folded with nothing read are not said « à jour »', () => {
  const groups = { total: 4, late: 0, stopped: 0, rows: [{ name: 'g' }], others: { n: 3, late: 0 } };
  assert.deepEqual(cells(draw({ answer: answer({ groups }) }), 'groups', 1), ['inconnu', 'inconnu']);
});

test('the others: nothing written is not said of a sum that leaves a size out, and what is read is said', () => {
  const rows = [topic('a'), topic('b')];
  const of = (others: object) => draw({ answer: answer({ topics: { total: 4, rows, others: { n: 2, written: [0, 0, 0, 0], ...others } } }) });
  assert.equal(cells(of({ partial: true }), 'topics', 2)[1], 'au moins 0 o');
  assert.equal(of({ partial: true }).lines['others-topics'].quiet, undefined);
  assert.deepEqual(cells(of({ read: [K, K, K, K] }), 'topics', 2), ['0 %', 'rien', '1 Kio']);
});

test('groups: « à jour » is not said of an age that is not known, nor of a stopped group', () => {
  const g = (more: object) => ({ name: 'g', read: [K, K, K, K], ...more });
  const lag = (more: object, others?: object) => {
    const d = draw({ answer: answer({ groups: { total: 9, late: 0, stopped: 1, rows: [g(more)], others } }) });
    return others ? cells(d, 'groups', 1)[0] : cells(d, 'groups', 0)[0];
  };
  assert.equal(lag({ unread: 12_000, lag_unknown: true }), 'inconnu');
  assert.equal(lag({ read: undefined }), 'inconnu');
  assert.equal(lag({ unread: 0 }), 'à jour');
  assert.equal(lag({ unread: 5, behind_ms: 1000, stopped_at: FROM + 3_600_000 }), '1 s');
  assert.equal(lag({ unread: 0, stopped: true }), 'inconnu');
  assert.equal(lag({ unread: 0 }, { n: 8, read: [K, K, K, K], partial: true }), 'inconnu');
});

test('only the first line of the topics keeps a second one, and the others say their topics on one', () => {
  const rows = [topic('a', { led: 3 }), { key: 'f', kind: 'family', topics: 4, led: 4, share: 0.2, written: [K, K, K, K] }];
  const d = draw({ answer: answer({ topics: { total: 190, families: 24, rows, others: { n: 21, written: [K, K, K, K] } } }) });
  const [, second, others] = band(d, 'topics').lanes!;
  assert.ok(second.most! < 33 && others.most! < 33);
  assert.equal(plain(others.name), 'et 21 autres familles, 186 topics');
});

test('a topic out of its usual since before the window has no dated mark', () => {
  const d = draw({ answer: answer({ topics: { total: 1, rows: [topic('a', { odd_since: FROM, odd: { n: 1 }, ratio: 6 })] } }) });
  assert.deepEqual(d.marks, []);
  assert.equal(d.before, 'a s’emballe déjà avant 08:00');
});

test('a hole at the start is « collecté depuis » only when the history starts there', () => {
  const holed = answer({}, { written: [null, null, K, K] });
  assert.deepEqual(draw({ answer: holed }).holes.map((h) => h.words), ['pas mesuré']);
  assert.deepEqual(draw({ answer: holed, runs: [{ back_at: TO - 2 * 3_600_000 }] }).holes.map((h) => h.words), ['arrêté jusqu’à 10:00']);
});

test('what is of now is bounded in time, not in columns', () => {
  const at = (hours: number, cols: number) => reach({ at: TO, to: TO, from: TO - hours * 3_600_000, cols });
  assert.deepEqual([at(1, 12), at(24, 96), at(7 * 24, 84), at(15 * 24, 90)], [3, 2, 1, 1]);
});

test('at a past date the bytes are about, the requests measured are not', () => {
  const past = draw({ answer: answer({ live: false }), requests: { written: [5, 5, 5, 5], read: [3, 3, 3, 3], queue: [0, 0, 0, 0] } });
  const said = (id: string) => past.bands.flatMap((b) => { const r = b.read?.(2, undefined, id === b.id ? undefined : id) ?? []; return (Array.isArray(r) ? r : r.lines).map((l) => ({ band: b.id, key: l.key, value: l.value })); });
  assert.ok(said('flow').some((l) => l.band === 'flow' && l.value?.startsWith('≈ ')));
  const requests = past.bands.find((b) => b.id === 'requests')!.read!(2, undefined, undefined);
  const lines = Array.isArray(requests) ? requests : requests.lines;
  assert.ok(lines.length && lines.every((l) => l.value !== null && !l.value.includes('≈')));
});
