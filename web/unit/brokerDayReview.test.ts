// What the morning's review found on the screens of a broker: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { compareSaid, tickOf } from '../src/pages/broker/settings/top.ts';
import { besideReader, noneRead, staleOf } from '../src/pages/broker/read.ts';
import { toCopyOf } from '../src/pages/broker/replicas/facts.ts';
import { topline, valuesAtOf, type Words } from '../src/pages/broker/replicas/top.ts';

const said = (key: string, a?: unknown, b?: unknown) => `${key} ${JSON.stringify(typeof a === 'number' ? b : (a ?? {}))}`;
const words = { t: said, tn: said, num: String, bytes: (n: number) => `${n}B`, pct: (n: number) => `${n}%`, time: String } as unknown as Words;

test('a broker gone stays said gone when the reading fails, and its values are not dated by it', () => {
  const summary = { replicas: 4, topics: 2, leaders: 1, late: 0, moving: 0, bytes: 50, bytes_unknown: 0 } as never;
  const top = topline({ data: { at: 1, state: 'lost', since: 2, then: 0, summary, topics: [] } as never, s: summary, cmp: null, words, failedAt: 5 });
  assert.equal(top.verdict.niveau, 'bad');
  assert.match(top.verdict.nom, /lostSince/);
  assert.match(top.verdict.texte!, /unreadWhy/);
  assert.equal(valuesAtOf('lost', true, 5, 2), undefined);
});

test('what there is to copy again is a floor when a size is missing', () => {
  assert.equal(toCopyOf({ bytes: 60, bytes_unknown: 2 } as never, String), '≥ 60');
  assert.equal(toCopyOf({ bytes: 60, bytes_unknown: 0 } as never, String), '60');
  assert.equal(toCopyOf({ bytes: 0, bytes_unknown: 2 } as never, String), undefined);
});

const gaps = (compared: number[]) => ({ at: 9, live: true, tracked: 30, brokers: compared.length, compared, gaps: [] }) as never;

test('a broker not read: not « nothing », not « on every broker », and no « nothing to compare »', () => {
  const six = [1, 2, 3, 4, 5, 6];
  const got = compareSaid({ id: 3, gaps: gaps([1, 2, 3, 4, 6]), onMap: six });
  assert.deepEqual([got.compared, got.whole, got.tag, got.kept], [true, false, '—', 'bset.kept.titleRead']);
  const all = compareSaid({ id: 3, gaps: gaps(six), onMap: six });
  assert.deepEqual([all.whole, all.tag, all.kept], [true, 'bset.axis.none', 'bset.kept.title']);
  assert.equal(compareSaid({ id: 3, gaps: gaps([3]), onMap: six }).alone, false);
  assert.equal(compareSaid({ id: 3, gaps: gaps([3]), onMap: [3] }).alone, true);
});

test('under an old reading: no tick and no « nothing »', () => {
  assert.equal(compareSaid({ id: 3, gaps: gaps([1, 3]), onMap: [1, 3], stale: true }).tag, '—');
  assert.equal(tickOf({ compared: true }, false, true), '');
  assert.equal(tickOf({ compared: true }, false, false), '✓');
  assert.equal(tickOf({ compared: true }, true, false), '≠');
  assert.equal(tickOf({ compared: false }, false, false), '—');
});

const tick = () => new Promise((r) => setImmediate(r));

test('the writes are read beside the replicas: nothing waits for them, one at a time, a failure says nothing', async () => {
  const read = besideReader<number>();
  const got: (number | null)[] = [];
  let asked = 0;
  let fail = () => {};
  const slow = () => (asked++, new Promise<number>((_, no) => (fail = () => no(new Error('late')))));
  assert.equal(read(slow, (v) => got.push(v)), undefined);
  read(slow, (v) => got.push(v));
  assert.equal(asked, 1);
  fail();
  await tick();
  read(() => Promise.resolve(7), (v) => got.push(v));
  await tick();
  assert.deepEqual(got, [null, 7]);
});

const ok = (value?: unknown): PromiseSettledResult<unknown> => ({ status: 'fulfilled', value });
const ko: PromiseSettledResult<unknown> = { status: 'rejected', reason: new Error('x') };

test('every reading refused: the last one stays, with its hour', () => {
  assert.equal(noneRead([ko, ko]), true);
  assert.equal(noneRead([ok(), ko, ok()]), true);
  assert.equal(noneRead([ok(1), ko]), false);
  assert.equal(noneRead([ok(), ok()]), false);
  assert.equal(staleOf(true, 'failed', 5), 5);
  assert.equal(staleOf(true, 'notfound', 5), 5);
  assert.equal(staleOf(false, 'failed', 5), undefined);
  assert.equal(staleOf(true, 'ok', 5), undefined);
});
