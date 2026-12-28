// Shares, lost brokers and sums that are a minimum, on the Activity tab of a machine and a rack: `npm run test:unit`.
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
const { drawing, tight } = await import('../src/pages/through/bands.ts');
const { fr } = await import('../src/lib/i18n/through.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? key);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');
const { topline } = await import('../src/pages/through/top.ts');
const { brokerSide, machineSide, topicSide } = await import('../src/pages/through/side.ts');

const TO = Date.UTC(2026, 11, 23, 12);
const FROM = TO - 4 * 3_600_000;
const K = 1024;
const answer = (o: object = {}, flow: object = {}) => ({ at: TO, live: true, from: FROM, to: TO, cols: 4, flow: { written: [K, K, K, K], read: [K, K, K, K], copied: [], estimated: false, ...flow }, ...o }) as never;
const draw = (o: object) => drawing({ scope: 'machine', name: 'm', at: null, words, answer: answer(), ...o } as never);
const broker = (id: number, v: number | null, more: object = {}) => ({ id, machine: 'm', leaders: 1, written: [v, v, v, v], read: [v, v, v, v], estimated: false, ...more });
const lanes = (d: ReturnType<typeof draw>, id: string) => d.bands.find((b) => b.id === id)!.lanes!.map((l) => l.cells!.map((c) => plain(c.words)));
const tones = (d: ReturnType<typeof draw>, id: string) => d.bands.find((b) => b.id === id)!.lanes!.map((l) => l.cells![0].tone);
const ways = { broker: () => '', machine: () => '', exchanges: '' };

test('a present broker with no value leaves no share nor amber, and the sum is a minimum', () => {
  const brokers = [broker(1, K), broker(2, null)];
  const d = draw({ answer: answer({ brokers }) });
  assert.deepEqual(lanes(d, 'brokers').map((c) => c[0]), ['–', '–']);
  assert.deepEqual(tones(d, 'brokers'), [undefined, undefined]);
  const rack = draw({ scope: 'rack', name: 'r', answer: answer({ brokers: [broker(1, K, { machine: 'a' }), broker(2, null, { machine: 'a' }), broker(3, K, { machine: 'b' })] }) });
  assert.equal(lanes(rack, 'machines')[0][1], 'au moins 1 Kio');
  const top = topline({ scope: 'machine', name: 'm', words, answer: answer({ brokers }) } as never);
  assert.equal(top.items.find((i) => i.id === 'broker')!.valeur, '–');
  const side = machineSide({ answer: answer({ brokers }), words, ways: {} } as never, 'm', ways);
  assert.equal(plain(side.rows[0].value), 'au moins 1 Kio/s');
  assert.ok(!side.rows.some((r) => r.label === 'Sa part du rack'));
});

test('a broker of partial sum makes a minimum, a silent one that is estimated does not', () => {
  const short = draw({ scope: 'rack', name: 'r', answer: answer({ brokers: [broker(1, K, { machine: 'a', partial: true }), broker(2, K, { machine: 'a' }), broker(3, K, { machine: 'b', mute_since: 1 }), broker(4, K, { machine: 'b' })] }) });
  assert.deepEqual(lanes(short, 'machines').map((c) => c[1]), ['au moins 2 Kio', '2 Kio']);
});

test('the expected share of a line is that of its living brokers', () => {
  const rack = [1, 2, 3, 4, 5].map((i) => broker(i, K, { machine: 'a' })).concat(broker(6, K, { machine: 'b' }), broker(7, K, { machine: 'c' }));
  assert.equal(tones(draw({ scope: 'rack', name: 'r', answer: answer({ brokers: rack }) }), 'machines')[0], undefined);
  const gone = new Map([[2, null]]);
  const brokers = [broker(1, K), broker(2, null)];
  const d = draw({ answer: answer({ brokers }), gone });
  assert.deepEqual([lanes(d, 'brokers')[0][0], tones(d, 'brokers')[0]], ['100 %', undefined]);
  const top = topline({ scope: 'machine', name: 'm', words, answer: answer({ brokers }, { usual: { written: [K, K, K, K] }, ratio: 1 }), gone } as never);
  const tile = top.items.find((i) => i.id === 'broker')!;
  assert.deepEqual([tile.niveau, plain(tile.libelle), top.verdict.texte.includes('inégaux')], [undefined, 'et 100 % à parts égales', false]);
});

test('a line of lost brokers is cut from the last departure', () => {
  const brokers = [broker(1, null, { machine: 'a' }), broker(2, null, { machine: 'a' }), broker(3, K, { machine: 'b' })];
  const d = draw({ scope: 'rack', name: 'r', answer: answer({ brokers }), gone: new Map([[1, FROM + 1000], [2, FROM + 5000]]) });
  assert.equal(d.lines['machine:a'].lostAt, FROM + 5000);
});

test('a lost machine says nothing is written; its brokers give no part to a column; a topic of a place has no way to partitions', () => {
  const brokers = [broker(1, null, { machine: 'a' }), broker(2, K, { machine: 'b' })];
  const input = { answer: answer({ brokers }), words, gone: new Map([[1, null]]), ways: { topic: () => '/t', family: () => '' } } as never;
  assert.equal(machineSide(input, 'a', ways).rows[0].value, 'rien');
  assert.equal(plain(brokerSide(input, brokers[1] as never, { scope: 'rack', gone: false, ways }).rows.find((r) => r.label === 'Sa part du rack')?.value), '100 %');
  const links = topicSide(input, { key: 'a', kind: 'topic', written: [K] } as never).links.map((l) => l.href);
  assert.deepEqual(links, ['/t']);
});

test('what is received is a minimum when the copies are, what is sent when the server says so', () => {
  const racks = { state: 'ok', expected: 0.5, rows: [{ name: 'r', share: [0.5] }, { name: 's', share: [0.5] }] };
  const crossing = { sent: [K, K, K, K], received: [K, K, K, K], sent_partial: true, by: [{ rack: 's', sent: K, received: K }] };
  const a = answer({ brokers: [broker(1, K)], racks, crossing }, { copied_partial: true, copied: [K, K, K, K] });
  const d = draw({ scope: 'rack', name: 'r', answer: a });
  assert.deepEqual(lanes(d, 'crossing'), [['au moins 1 Kio'], ['au moins 1 Kio']]);
  assert.equal(plain(topline({ scope: 'rack', name: 'r', words, answer: a } as never).items.find((i) => i.id === 'copies')!.valeur), 'au moins 1 Kio/s');
});

test('an estimate that is a minimum is « ≥ », and the legend of the copies of the flow is not that of the exchanges', () => {
  const past = draw({ answer: { ...(answer({ brokers: [broker(1, K, { partial: true })] }) as object), live: false } });
  assert.equal(lanes(past, 'brokers')[0][1], '≥ 1 Kio');
  const racks = { state: 'ok', expected: 0.5, rows: [{ name: 'r', share: [0.5] }, { name: 's', share: [0.5] }] };
  const d = draw({ scope: 'rack', name: 'r', answer: answer({ brokers: [broker(1, K)], racks, crossing: { sent: [K], received: [K] } }, { copied: [K, K, K, K] }) });
  assert.ok(d.signs.includes('copied') && d.signs.includes('crossing'));
});
