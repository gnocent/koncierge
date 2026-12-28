import assert from 'node:assert/strict';
import { test } from 'node:test';

const { columns, fold, grid, inside, rows, shorten, split, told } = await import('../src/pages/fleet/crowd.ts');

const many = (n: number, envs = 3, ill = 2) => Array.from({ length: n }, (_, i) => ({ id: `c${i}`, environment: `e${i % envs}`, ill: i < ill }));
const all = (c: ReturnType<typeof split>) => [...c.cards, ...c.tiles.flatMap((g) => g.clusters)].map((x) => x.id).sort();

test('up to nine clusters, one card each', () => {
  for (const n of [6, 9]) assert.deepEqual([split(many(n), 3).cards.length, split(many(n), 3).tiles], [n, []]);
});

test('from ten on the sick ones are cards, one line at least and two at most, and none is lost', () => {
  assert.equal(split(many(10), 3).cards.length, 3);
  assert.equal(split(many(40, 3, 5), 3).cards.length, 5);
  assert.equal(split(many(40, 3, 20), 4).cards.length, 8);
  for (const list of [many(10), many(40), many(61, 7, 30)]) assert.deepEqual(all(split(list, 3)), list.map((c) => c.id).sort());
  assert.equal(split(many(61, 7), 3).tiles.length, 7);
});

test('the columns go to the environment that would be the tallest', () => {
  assert.deepEqual(columns([20, 4, 4], 9), [7, 1, 1]);
  assert.deepEqual(columns([1, 1, 1, 1, 1, 1, 1], 9), [1, 1, 1, 1, 1, 1, 1]);
  assert.deepEqual(columns([1, 3, 1], 12), [1, 3, 1]);
});

test('what every name starts with is cut at a separator', () => {
  assert.deepEqual(shorten(['kafka-prod-par1', 'kafka-prod-ams1']), ['par1', 'ams1']);
  assert.deepEqual(shorten(['kafka-dev', 'kafka']), ['kafka-dev', 'kafka']);
  assert.deepEqual(shorten(['alone']), ['alone']);
});

// The drawing of a 1440 × 900 window: about 1130 px wide and 570 px high.
const tiled = (n: number, w = 1130, h = 570) => {
  const c = split(many(n, 3, 5), 3);
  const sizes = c.tiles.map((g) => g.clusters.length);
  return { c, sizes, at: grid(c.cards.length, sizes, w, h) };
};
const bottom = (at: ReturnType<typeof grid>) => at.top + 30 + at.deep * at.tileH;

test('thirteen clusters fill the height: tall cards, and tiles on more rows rather than a void', () => {
  const { at, sizes } = tiled(13);
  assert.equal(at.cardH, 190);
  assert.ok(at.deep > 1 && at.tileH >= 56 && at.tileH <= 74);
  assert.ok(570 - bottom(at) <= 8 && at.needs <= 570);
  assert.ok(sizes.every((n, i) => Math.ceil(n / at.cols[i]) <= at.deep));
});

test('forty clusters: all fits in the height, and below it the least heights are kept and the card scrolls', () => {
  const { at, sizes } = tiled(40);
  assert.deepEqual([at.cardH, at.tileH], [140, 56]);
  assert.ok(at.needs <= 570 && bottom(at) <= 570);
  assert.ok(sizes.every((n, i) => Math.ceil(n / at.cols[i]) <= at.deep));
  const low = tiled(40, 1130, 400).at;
  assert.deepEqual([low.cardH, low.tileH], [122, 56]);
  assert.ok(low.needs > 400 && bottom(low) <= low.needs);
});

test('six and nine clusters: the cards share the height, from 122 to 190 px', () => {
  assert.equal(grid(6, [], 1130, 570).cardH, 190);
  const nine = grid(9, [], 1130, 570);
  assert.ok(nine.cardH > 175 && 8 + 3 * nine.cardH + 18 <= 570);
  assert.equal(grid(9, [], 1130, 200).cardH, 122);
});

test('a card holds its drawing on the left and its words on the right', () => {
  for (const [w, h] of [[365, 122], [305, 190], [285, 122]]) {
    const b = inside(0, 0, w, h);
    assert.ok(b.xIn < b.xTopo && b.xOut < b.xEnd && b.xEnd < b.textX && b.textW >= 100 && b.textX + b.textW < w);
    assert.ok(b.textY + b.room - b.line < h - 15 && b.mid + b.height / 2 < h - 15);
  }
});

test('a phrase takes two lines at most, cut at the end of the second', () => {
  const wide = (s: string) => s.length;
  assert.deepEqual(fold('one two three', 20, 2, wide), ['one two three']);
  assert.deepEqual(fold('one two three', 7, 2, wide), ['one two', 'three']);
  assert.deepEqual(fold('one two three four', 7, 2, wide), ['one two', 'three…']);
});

test('the last line of a card is kept for the rate or for what is not written', () => {
  // 17 px a line, 3 px between two points.
  assert.equal(told(20, [1], false), 1);
  assert.equal(told(60, [1, 2], true), 1);
  assert.equal(told(77, [1, 2], true), 2);
  assert.equal(told(50, [1, 2], false), 1);
  assert.equal(told(57, [1, 1, 1], false), 2);
  assert.equal(told(10, [1], true), 0);
});

test('a tall drawing takes one more line of sick clusters, and only when every card keeps its full height', () => {
  const list = many(13, 3, 12);
  assert.equal(rows(list, 1130, 570), 2);
  assert.equal(rows(list, 1600, 750), 3);
  // Two lines hold all the sick ones, or the tiles would have no room left.
  assert.equal(rows(many(40, 3, 8), 1600, 2000), 2);
  assert.equal(rows(many(61, 7, 61), 1600, 660), 2);
});
