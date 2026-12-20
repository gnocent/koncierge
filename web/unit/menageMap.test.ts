// Unit tests of the placement of the map of the cleanup screen: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { colorKey, daysSince, MAP_H, MAP_W, bytesByReason, fitChars, nameMode, partitionsByReason, placeCells, proportion, selKey } from '../src/lib/menageMap.ts';
import type { Cell } from '../src/lib/menage.ts';

const GIB = 1024 ** 3;
const cell = (name: string, gib: number, o: Partial<Cell> = {}): Cell => ({ name, bytes: gib * GIB, partitions: 3, candidate: false, ...o });

test('the tiles stay inside the map and their areas follow the bytes', () => {
  const tiles = placeCells([cell('big', 96), cell('a', 38), cell('b', 12, { candidate: true, reason: 'idle' })]);
  assert.equal(tiles.length, 3);
  for (const p of tiles) {
    assert.ok(p.x >= 0 && p.y >= 0 && p.x + p.w <= MAP_W && p.y + p.h <= MAP_H);
  }
  const area = (n: string) => {
    const p = tiles.find((t) => t.cell.name === n)!;
    return (p.w + 2) * (p.h + 2);
  };
  assert.ok(Math.abs(area('big') / area('a') - 96 / 38) < 0.01);
});

test('a topic without bytes is not placed, and an empty map has no tile', () => {
  assert.equal(placeCells([cell('zero', 0)]).length, 0);
  assert.deepEqual(placeCells([]), []);
});

test('the name of a tile is allowed what its width holds; a small tile has no name', () => {
  const [big, tiny] = placeCells([cell('pricing.promo-campaigns-2027-q4', 90), cell('x', 0.5)]);
  assert.equal(big.fit, fitChars(big.w));
  assert.ok(big.fit > 20);
  assert.equal(tiny.fit, 0);
  assert.equal(tiny.showSize, false);
});

test('the reason and the last write are shown for the candidates only, when there is room', () => {
  const [kept, cand] = placeCells([cell('kept', 50), cell('cand', 50, { candidate: true, reason: 'idle' })]);
  assert.equal(kept.showReason, false);
  assert.equal(cand.showReason, true);
  assert.equal(cand.showSince, true);
});

test('the days since a sign of life are whole, never negative, and absent without a date', () => {
  const at = Date.parse('2026-12-19T08:12:00Z');
  assert.equal(daysSince(at, at - 62.5 * 86_400_000), 62);
  assert.equal(daysSince(at, at + 1000), 0);
  assert.equal(daysSince(at, undefined), undefined);
  assert.equal(colorKey(undefined), 'sert');
  assert.equal(colorKey('no_reader'), 'noreader');
});

test('the keys of a selection tell a topic from a group of the same name', () => {
  assert.notEqual(selKey('topic', 'a'), selKey('group', 'a'));
});

test('bytes and partitions by reason count the candidates, the asides included for the partitions', () => {
  const m = {
    cells: [cell('a', 2, { candidate: true, reason: 'idle', partitions: 4 }), cell('b', 3, { candidate: true, reason: 'idle', partitions: 1 }), cell('k', 9)],
    noBytes: [{ name: 'z', partitions: 2, candidate: true, reason: 'never_written' as const, bytes: 0 }],
    unread: [{ name: 'u', partitions: 5, candidate: true, reason: 'empty' as const }],
  };
  assert.deepEqual(bytesByReason(m), { idle: 5 * GIB });
  assert.deepEqual(partitionsByReason(m), { idle: 5, never_written: 2, empty: 5 });
});

test('a proportion draws one mark per thing under the cap, and keeps every part visible above it', () => {
  assert.deepEqual(proportion(4, 10, [['idle', 1]]), ['idle', 'keep', 'keep', 'keep']);
  const big = proportion(1000, 10, [['idle', 3], ['empty', 400]]);
  assert.equal(big.length, 10);
  assert.ok(big.includes('idle') && big.includes('empty') && big.includes('keep'));
  assert.deepEqual(proportion(0, 10, []), []);
});

test('a name is written across when the tile is wide enough, downwards when it is only high, and not at all when it is small both ways', () => {
  assert.equal(nameMode(200, 40).mode, 'across');
  assert.deepEqual(nameMode(20, 200), { mode: 'down', chars: Math.floor((200 - 16 - 22) / 6.4) });
  assert.equal(nameMode(20, 40).mode, 'none');
  assert.equal(nameMode(10, 300).mode, 'none'); // a sliver: no room for a line of text
  assert.equal(nameMode(60, 15).mode, 'none');
});

test('a tall narrow candidate gets a vertical name, never both', () => {
  const tiles = placeCells([cell('huge', 52), cell('thin', 0.9, { candidate: true, reason: 'idle' })]);
  const thin = tiles.find((p) => p.cell.name === 'thin')!;
  assert.ok(thin.fit === 0 || thin.vfit === 0);
  for (const p of tiles) assert.ok(p.fit === 0 || p.vfit === 0);
});
