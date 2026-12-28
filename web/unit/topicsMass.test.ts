// The smallest topics of a big map, drawn together: nothing is lost, and the pointer finds each of them.
import { test } from 'node:test';
import assert from 'node:assert/strict';
import { EACH, cellAt, outline, split, together, type Cell } from '../src/pages/topics/mass.ts';

const cell = (over: Partial<Cell> = {}): Cell => ({ x: 0, y: 0, w: 5, h: 5, rx: 1.25, ground: '', wash: { flat: 'blue', k: 0.2 }, edge: 'plain', width: 0.6, ...over });
const grid = (n: number, over: (i: number) => Partial<Cell> = () => ({})) => Array.from({ length: n }, (_, i) => cell({ x: (i % 100) * 6, y: Math.floor(i / 100) * 6, ...over(i) }));
const shapes = (d: string) => (d.match(/M/g) ?? []).length;

test('up to the count of those that are an element each, nothing is drawn together', () => {
  const cells = grid(EACH);
  assert.deepEqual(split(cells, () => false), { big: cells, small: [] });
  assert.deepEqual(together([]), []);
});

test('the biggest keep an element, in their order, and none is lost', () => {
  const cells = grid(EACH + 200, (i) => (i % 50 === 0 ? { w: 40, h: 40 } : {}));
  const { big, small } = split(cells, () => false);
  assert.equal(big.length, EACH);
  assert.equal(small.length, 200);
  assert.ok(cells.filter((c) => c.w === 40).every((c) => big.includes(c)));
  assert.deepEqual([...big].sort((a, b) => cells.indexOf(a) - cells.indexOf(b)), big);
  assert.equal(new Set([...big, ...small]).size, cells.length);
  // One that writes its name stays an element, however small.
  const last = small[small.length - 1];
  assert.ok(split(cells, (c) => c === last).big.includes(last));
});

test('each tile is in one ground, one wash if it has one, and one edge', () => {
  const cells = [cell(), cell({ x: 6, wash: { flat: 'blue', k: 0.201 } }), cell({ x: 12, edge: 'bad', ground: 'sick', width: 1 }), cell({ x: 18, wash: null, edge: 'hatched', ground: 'hatched' }), cell({ x: 24, edge: 'dashed', dash: '3 2' })];
  const layers = together(cells);
  const count = (of: (l: (typeof layers)[number]) => boolean) => layers.filter(of).reduce((n, l) => n + shapes(l.d), 0);
  assert.equal(count((l) => l.kind.startsWith('cell')), 5);
  assert.equal(count((l) => l.fill !== undefined), 4);
  assert.equal(count((l) => l.kind.startsWith('edge')), 5);
  // Two rates that look the same are one path; the grounds are under the washes, the edges over them.
  assert.equal(layers.filter((l) => l.fill === 'blue').length, 1);
  assert.deepEqual(layers.map((l) => (l.kind.startsWith('cell') ? 0 : l.fill !== undefined ? 1 : 2)), [0, 0, 0, 1, 2, 2, 2, 2]);
  assert.equal(new Set(layers.map((l) => l.key)).size, layers.length);
  assert.equal(layers.find((l) => l.kind === 'edge dashed')?.dash, '3 2');
});

test('an outline closes on the box it was given, its corners round when they can be seen', () => {
  assert.equal(outline({ x: 1, y: 2, w: 3, h: 4, rx: 0.75 }), 'M1 2h3v4h-3z');
  const d = outline({ x: 10, y: 20, w: 12, h: 8, rx: 2 });
  assert.equal(d, 'M12 20h8q2 0 2 2v4q0 2 -2 2h-8q-2 0 -2 -2v-4q0 -2 2 -2z');
  assert.ok(!/NaN|undefined/.test(together(grid(3)).map((l) => l.d).join('')));
});

test('the pointer finds the tile under it, and nothing between two', () => {
  const cells = grid(1000);
  assert.equal(cellAt(cells, cells[523].x + 2, cells[523].y + 2), cells[523]);
  assert.equal(cellAt(cells, 5.5, 5.5), undefined);
});
