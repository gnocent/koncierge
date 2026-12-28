// The right column of the Activity tab of a broker: `npm run test:unit`.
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
const { brokerSide, diskSide, groupSide, machineSide, muteSide, shareSide, topicSide } = await import('../src/pages/through/side.ts');
const { fr, en } = await import('../src/lib/i18n/through.ts');

const words = (catalogue: Record<string, string>) => {
  const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? key);
  return { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;
};
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');
const said = (d: { rows: { label: string; value: string }[] }) => d.rows.map((r) => `${r.label} : ${plain(r.value)}`);

const TO = Date.UTC(2026, 11, 23, 12);
const FROM = TO - 4 * 3_600_000;
const K = 1024;
const answer = (o: object = {}) => ({ at: TO, live: true, from: FROM, to: TO, cols: 4, flow: { written: [K, K, K, K], copied: [], estimated: false }, ...o }) as never;
const ways = { partitions: (n: string) => `p:${n}`, topic: (n: string) => `t:${n}`, family: (n: string) => `f:${n}`, group: (n: string) => `g:${n}`, growth: 'growth', history: 'history', silent: 'rules', alert: (m: string) => `a:${m}` };
const input = (o: object = {}) => ({ answer: answer(), ways, words: words(fr), ...o }) as never;

test('a topic: what is written and read here, its hot partition, the ways; a reader has no alert and a past date no pin', () => {
  const row = { key: 'a', kind: 'topic', led: 16, partitions: 48, written: [K, K, K, 2 * K], usual: [K, K, K, K], read: [K, K, K, K], hot: { partition: 0, rate: 731, share: 0.38 } };
  const d = topicSide(input(), row as never);
  assert.deepEqual(said(d), ['Écrit ici : 2 Kio/s', 'D’habitude : 1 Kio/s', 'Lu ici : 1 Kio/s', 'Partitions menées : 16 sur 48', 'Sur p0 seule : ≈ 778 o/s', 'Sa part du topic ici : 38 %']);
  assert.deepEqual(d.links.map((l) => l.href), ['p:a', 't:a', 'a:topic.produced']);
  assert.equal(d.pin!.measure, 'topic_rate');
  const past = topicSide(input({ answer: answer({ live: false }), ways: { ...ways, alert: undefined } }), { ...row, read: undefined } as never);
  assert.equal(said(past)[2], 'Lu ici : inconnu');
  assert.deepEqual([past.links.length, past.pin], [2, undefined]);
});

test('a consumer group: late, never « à jour » beside an unknown rate, and a stopped one says what it read', () => {
  const late = groupSide(input(), { name: 'g', late: true, behind_ms: 6_060_000, read: [K, K, K, K], wanted: [2 * K, 2 * K, 2 * K, 2 * K], unread: 12, topics: 1 } as never);
  assert.deepEqual(said(late), ['Retard : 1 h 41', 'Lit ici : 1 Kio/s', 'Écrit pour lui : 2 Kio/s', 'Non lus ici : 12', 'Topics lus : 1']);
  const blind = groupSide(input(), { name: 'g', behind_ms: 0, read: [null, null, null, null] } as never);
  assert.deepEqual(said(blind), ['Retard : inconnu', 'Lit ici : inconnu']);
  const stopped = groupSide(input(), { name: 'g', stopped_at: FROM + 2 * 3_600_000, read: [K, 3 * K, 0, 0] } as never);
  assert.deepEqual(said(stopped), ['Arrêté : 10:00', 'Lit ici : rien', 'Lisait : 3 Kio/s']);
});

test('the disk and the silent broker; English says the same', () => {
  const disk = diskSide(input(), { id: 3, cells: [K, K, K, 3 * K], now: 3 * K, total: 10 * K, fullAt: TO + 86_400_000 }, 3);
  assert.deepEqual(said(disk), ['Libre : 7 Kio sur 10 Kio', 'Pris en 4 h : +2 Kio', 'Plein dès le : 24/12']);
  const mute = muteSide(input({ answer: answer({ flow: { written: [null, null, null, null], copied: [], estimated: true } }) }), { since: TO - 3_600_000, leaders: 16, outOfIsr: 0, requests: false });
  assert.deepEqual(said(mute).slice(1), ['Hors ISR : aucun réplica', 'Partitions menées : 16', 'Débits : pas collecté', 'Requêtes : pas collecté']);
  assert.deepEqual(mute.links.map((l) => l.href), ['history', 'rules']);
  const english = topicSide(input({ words: words(en) }), { key: 'a', kind: 'topic', written: [K, K, K, K] } as never);
  assert.deepEqual(said(english), ['Written here : 1 Kio/s', 'Read here : unknown']);
});

test('a broker of several disks: the one that fills is named', () => {
  const disk = diskSide(input(), { id: 3, cells: [K, K, K, 3 * K], now: 3 * K, total: 10 * K, fullAt: TO + 86_400_000, fullDir: 'data2' }, 3);
  assert.equal(said(disk).at(-1), 'data2 plein dès le : 24/12');
});

const brokers = [
  { id: 1, machine: 'm-a', leaders: 10, written: [K, K, K, 3 * K], read: [K, K, K, K], usual: [K, K, K, K], top: { topic: 'a', share: 0.99 } },
  { id: 2, machine: 'm-b', leaders: 30, written: [K, K, K, K], read: [K, K, K, K] },
];
const ofPlace = { broker: (id: number) => `b:${id}`, machine: (n: string) => `m:${n}`, exchanges: 'exchanges', leaders: 80 };
const inPlace = (o: object = {}) => input({ answer: answer({ brokers, ...o }) });

test('a broker of a place: its figures, against its neighbours, its alert and its pin; a lost one says nothing moves', () => {
  const d = brokerSide(inPlace(), brokers[0] as never, { scope: 'machine', times: 8.97, gone: false, health: 'health', ways: ofPlace });
  assert.deepEqual(d.rows.map((r) => plain(r.value)), ['3 Kio/s', '1 Kio/s', '1 Kio/s', '75 %', '8 fois', '99 %', '10 sur 40']);
  assert.deepEqual(d.links.map((l) => l.href), ['b:1', 'health', 'a:broker.bytes_in']);
  assert.deepEqual(d.pin, { object: 'broker', measure: 'broker_in', name: '1' });
  const gone = brokerSide(inPlace(), brokers[1] as never, { scope: 'rack', gone: true, health: 'health', ways: ofPlace });
  assert.equal(said(gone)[0], `${fr['through.side.writtenHere']} : rien`);
  assert.deepEqual(gone.links.map((l) => l.href), ['b:2', 'a:broker.bytes_in']);
});

test('a machine of a rack has no alert nor pin; the part of a rack leads to the exchanges and its busiest broker', () => {
  const m = machineSide(inPlace(), 'm-a', ofPlace);
  assert.deepEqual(m.rows.map((r) => plain(r.value)), ['3 Kio/s', '1 Kio/s', '75 %', '10']);
  assert.deepEqual([m.links.map((l) => l.href), m.pin], [['m:m-a'], undefined]);
  const racks = { state: 'ok', expected: 0.33, rows: [{ name: 'r-a', share: [0.7, 0.7, 0.7, 0.7] }] };
  const s = shareSide(inPlace({ racks }), 'r-a', 40, ofPlace);
  assert.deepEqual(s.rows.map((r) => [plain(r.value), r.tone]).slice(0, 2), [['70 %', 'warn'], ['33 %', undefined]]);
  assert.equal(plain(s.rows.at(-1)!.value), '40 sur 80');
  // The range is that of what was measured, not of the period asked.
  const over = (part: (number | null)[], more = {}) => shareSide(inPlace({ ...more, racks: { ...racks, rows: [{ name: 'r-a', share: part }] } }), 'r-a', 40, ofPlace).rows.find((r) => r.value === 'toujours 70 %')!.label;
  assert.notEqual(over([null, null, null, 0.7]), over([0.7, 0.7, 0.7, 0.7]));
  // A cluster just followed: since its first capture, not since the start of its column.
  assert.match(plain(over([null, null, null, 0.7], { began: TO - 23 * 60_000 })), /23 min/);
  assert.deepEqual(s.links.map((l) => l.href), ['exchanges', 'b:1']);
  assert.deepEqual(s.pin, { object: 'rack', measure: 'rack_in', name: 'r-a' });
  const then = shareSide(input({ answer: answer({ live: false, racks }) }), 'r-a', 40, ofPlace);
  // At a past date the last column is not now.
  assert.deepEqual([s.rows[0].label, then.rows[0].label, then.pin], ['Maintenant', 'À cette date', undefined]);
});
