// Unit tests of the layout of the form parallel: `npm run test:unit`. The data is written here; no DOM, no clock.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { hitParallel, layoutParallel, parallelMode, readingParallel, type ParallelSize } from '../src/lib/dashboardParallel.ts';

type Row = { name: string; rack?: string; empty?: boolean; values: (number | null)[]; leads?: number[] };
const data = (maxes: number[], rows: Row[]) => ({
  axes: maxes.map((max, i) => ({ measure: `measure number ${i}`, unit: 'u', max })),
  rows: rows.map((r) => ({ rack: '', empty: false, leads: [] as number[], ...r })),
});
const MINI: ParallelSize = { w: 380, h: 190, cols: 5, rows: 3 };
const DEFAULT: ParallelSize = { w: 470, h: 210, cols: 6, rows: 3 };
const MAXI: ParallelSize = { w: 960, h: 390, cols: 12, rows: 5 };

test('mode from the cells of the block', () => {
  assert.equal(parallelMode(5, 3), 'mini');
  assert.equal(parallelMode(6, 3), 'default');
  assert.equal(parallelMode(12, 5), 'maxi');
});

test('no object or no axis: empty', () => {
  assert.equal(layoutParallel(undefined, DEFAULT).empty, true);
  assert.equal(layoutParallel(data([1, 1, 1], []), DEFAULT).empty, true);
  assert.equal(layoutParallel(data([], [{ name: 'a', values: [] }]), DEFAULT).empty, true);
});

test('three sizes, three and six axes: axes evenly spaced inside, from zero to the largest, headers on two lines at most', () => {
  for (const size of [MINI, DEFAULT, MAXI]) {
    for (const n of [3, 6]) {
      const maxes = Array.from({ length: n }, () => 10);
      const l = layoutParallel(data(maxes, [{ name: 'a', values: maxes }, { name: 'b', values: maxes.map(() => 0) }]), size);
      assert.equal(l.axes.length, n);
      const gaps = l.axes.slice(1).map((a, i) => a.x - l.axes[i].x);
      assert.ok(Math.max(...gaps) - Math.min(...gaps) < 0.2);
      assert.ok(l.axes[0].x > 0 && l.axes[n - 1].x < size.w);
      assert.ok(l.top > 0 && l.bottom < size.h && l.zeroY <= size.h);
      // the lines take most of the height
      assert.ok(l.bottom - l.top >= 0.6 * size.h);
      for (const a of l.axes) assert.ok(a.lines.length >= 1 && a.lines.length <= 2 && a.lines.every((t) => t.y > 0 && t.y < l.maxY));
      const [a, b] = l.rows;
      assert.ok(a.points.every((p) => p.y === l.top));
      assert.ok(b.points.every((p) => p.y === l.bottom));
    }
  }
});

test('a header takes two lines between two words when narrow, one when wide, and says when it is cut', () => {
  const d = data([1, 1, 1, 1, 1, 1], [{ name: 'a', values: [1, 1, 1, 1, 1, 1] }]);
  const narrow = layoutParallel(d, DEFAULT).axes[0];
  assert.deepEqual(narrow.lines.map((t) => t.text), ['measure', 'number 0']);
  assert.equal(narrow.cut, false);
  assert.deepEqual(layoutParallel(d, MAXI).axes[0].lines.map((t) => t.text), ['measure number 0']);
  const tight = layoutParallel(d, { ...MINI, w: 240 }).axes[0];
  assert.equal(tight.cut, true);
  assert.equal(tight.title, 'measure number 0');
});

test('an axis at zero puts every object at the bottom', () => {
  const l = layoutParallel(data([0, 5, 5], [{ name: 'a', values: [0, 5, 1] }, { name: 'b', values: [0, 1, 5] }]), DEFAULT);
  assert.equal(l.axes[0].zero, true);
  assert.equal(l.axes[1].zero, false);
  assert.ok(l.rows.every((r) => r.points[0].y === l.bottom));
});

test('a missing value cuts the line; a lone point stays', () => {
  const l = layoutParallel(
    data([9, 9, 9, 9, 9], [
      { name: 'start', values: [null, 1, 2, 3, 4] },
      { name: 'middle', values: [1, 2, null, 3, 4] },
      { name: 'end', values: [1, 2, 3, 4, null] },
      { name: 'lone', values: [null, 5, null, 6, 7] },
    ]),
    DEFAULT,
  );
  const by = (name: string) => l.rows.find((r) => r.name === name)!;
  assert.equal(by('start').paths.length, 1);
  assert.equal(by('start').points[0].axis, 1);
  assert.equal(by('middle').paths.length, 2);
  assert.equal(by('end').paths.length, 1);
  assert.equal(by('end').points.length, 4);
  assert.equal(by('lone').paths.length, 1);
  assert.deepEqual(by('lone').points.map((p) => p.alone), [true, false, false]);
});

test('leaders drawn last; only them and an empty broker are named, right of their first axis, under the line, apart from each other', () => {
  const l = layoutParallel(
    data([9, 9, 9], [
      { name: '3', values: [9, 9, 1], leads: [0, 1] },
      { name: '1', values: [2, 2, 2], leads: [2] },
      { name: '5', values: [9, 8, 9], leads: [0, 2] },
      { name: '7', values: [null, 0, 0], empty: true },
    ]),
    DEFAULT,
  );
  assert.deepEqual(l.rows.map((r) => r.name), ['1', '7', '3', '5']);
  assert.deepEqual(l.rows.map((r) => r.lead), [false, false, true, true]);
  assert.deepEqual(l.names.map((n) => n.name).sort(), ['3', '5', '7']);
  const n = (name: string) => l.names.find((x) => x.name === name)!;
  // same height on the first axis
  assert.ok(Math.abs(n('3').y - n('5').y) >= 14);
  assert.ok(n('3').x > l.axes[0].x && n('3').anchor === 'start');
  assert.ok(n('7').x > l.axes[1].x && n('7').x < l.axes[2].x);
  // 14 px at least under the largest values written at the head of the axes
  assert.ok(l.names.every((x) => x.y >= l.maxY + 14));
  assert.equal(l.rows[n('7').row].name, '7');
});

test('thirty objects: every line drawn, names inside the axes without overlap, a long one cut', () => {
  const rows = Array.from({ length: 30 }, (_, i) => ({ name: `a.very.long.topic.name.number.${i}`, values: [0, 0, 0], empty: true }));
  const l = layoutParallel(data([0, 0, 0], rows), MINI);
  assert.equal(l.rows.length, 30);
  assert.ok(l.names.length > 1 && l.names.length < 30);
  const ys = l.names.map((n) => n.y).sort((a, b) => a - b);
  assert.ok(ys.every((y, i) => i === 0 || y - ys[i - 1] >= 14));
  assert.ok(ys[0] >= l.top && ys[ys.length - 1] <= l.bottom + 4);
  assert.ok(l.names.every((n) => n.cut && n.text !== n.name));
});

test('a name is measured in its own weight: it starts inside a narrow block', () => {
  const wide = (s: string, strong = false) => s.length * (strong ? 8 : 7);
  const d = data([10, 10, 10], [{ name: 'clickstream', values: [10, 10, 1], leads: [0, 1] }, { name: 'orders', values: [2, 3, 10], leads: [2] }]);
  const l = layoutParallel(d, { ...MINI, w: 420 }, { width: wide, cut: (s, avail, strong) => (wide(s, strong) <= avail ? s : '…') });
  assert.deepEqual(l.names.map((n) => n.text), ['clickstream']);
  assert.ok(l.names[0].x + wide('clickstream', true) <= 420);
  // in its own weight it ends before the next axis (not only inside the block)
  assert.ok(l.names[0].x + wide('clickstream', true) <= l.axes[1].x);
  // 285 px leave 83 to a name: the plain weight (77) would fit, the bold one (88) does not, so it is cut
  const narrow = layoutParallel(d, { ...MINI, w: 285 }, { width: wide, cut: (s, avail, strong) => (wide(s, strong) <= avail ? s : '…') });
  assert.ok(wide('clickstream') <= 83 && wide('clickstream', true) > 83);
  assert.deepEqual(narrow.names.map((n) => [n.text, n.cut]), [['…', true]]);
});

test('six headers stay whole on a phone, next to a first axis with a name', () => {
  const heads = ['Disque utilisé', 'Réplicas portés', 'Partitions menées', 'Entrée', 'Sortie', 'CPU du broker'];
  // As measured at 12 px in the browser.
  const px: Record<string, number> = { Disque: 42, utilisé: 35, Réplicas: 50, portés: 39, Partitions: 54, menées: 49, Entrée: 38, Sortie: 35, 'CPU du': 42, broker: 38, '7 vide': 33 };
  const wide = (s: string) => px[s] ?? s.length * 7;
  const d = data([1, 1, 1, 1, 1, 1], [{ name: '7 vide', empty: true, values: [0, 0, 0, 0, 0, 0] }]);
  const l = layoutParallel(d, { w: 367, h: 230, cols: 6, rows: 3 }, { label: (m) => heads[Number(m.slice(-1))], width: wide, cut: (s, avail) => (wide(s) < avail - 1 ? s : '…') });
  assert.deepEqual(l.axes.map((x) => x.lines.map((t) => t.text).join(' ')), heads);
  assert.ok(l.axes.every((x) => !x.cut));
  // The widest two are neighbours: they do not touch.
  assert.ok(l.axes[2].x - l.axes[1].x >= (px.Partitions + px.Réplicas) / 2 + 4);
});

test('the pointer takes the closest line, none away from the drawing', () => {
  const l = layoutParallel(data([10, 10, 10], [{ name: 'high', values: [10, 10, 10] }, { name: 'low', values: [0, 0, 0] }, { name: 'near', values: [9, 9, 9] }]), DEFAULT);
  const at = (name: string) => l.rows.findIndex((r) => r.name === name);
  const mid = (l.axes[0].x + l.axes[1].x) / 2;
  const high = l.rows[at('high')].points[0].y;
  const near = l.rows[at('near')].points[0].y;
  assert.equal(hitParallel(l, mid, high + 2), at('high'));
  assert.equal(hitParallel(l, mid, near - 2), at('near'));
  assert.equal(hitParallel(l, mid, (l.top + l.bottom) / 2), null);
  assert.equal(hitParallel(l, mid, l.bottom + 40), null);
  assert.equal(hitParallel(l, 0, high), null);
});

test('the pointer follows the curve, not its chord', () => {
  const l = layoutParallel(data([10, 10], [{ name: 'a', values: [0, 10] }]), DEFAULT);
  const [a, b] = l.rows[0].points;
  // a quarter of the way the curve is still low, far from the straight line
  const t = 0.25;
  const x = (1 - t) ** 3 * a.x + 3 * (1 - t) * t * ((a.x + b.x) / 2) + t ** 3 * b.x;
  const y = a.y + (b.y - a.y) * (3 * (1 - t) * t * t + t ** 3);
  assert.equal(hitParallel(l, x, y), 0);
});

test('what is written for an object may say more than its name', () => {
  const l = layoutParallel(data([1, 1, 1], [{ name: '7', empty: true, values: [0, 0, 0] }]), MAXI, { name: (r) => `${r.name} empty` });
  assert.equal(l.names[0].text, '7 empty');
  assert.equal(l.names[0].title, '7 empty');
  assert.equal(l.names[0].cut, false);
});

test('the values of an object: next to their points, inside the block, none over another; the largest of an axis is left to its head', () => {
  const l = layoutParallel(data([10, 10, 10], [{ name: 'a', values: [5, 0, 5] }, { name: 'b', values: [10, 1, 10] }]), DEFAULT);
  const [a, b] = ['a', 'b'].map((n) => l.rows.findIndex((r) => r.name === n));
  const out = readingParallel(l, a, DEFAULT.w, (v) => `v ${v}`);
  assert.deepEqual(out.map((v) => v.text), ['v 5', 'v 0', 'v 5']);
  // the first axis keeps its right for the names: its value goes to the left
  assert.equal(out[0].anchor, 'end');
  assert.equal(out[1].anchor, 'start');
  assert.equal(out[0].y, l.rows[a].points[0].y + 4);
  assert.deepEqual(readingParallel(l, b, DEFAULT.w, (v) => `v ${v}`).map((v) => [v.axis, v.text]), [[1, 'v 1']]);
  // too wide to stand at the right of the last axis: at its left
  const wide = readingParallel(l, a, DEFAULT.w, () => 'x'.repeat(15));
  assert.equal(wide[2].anchor, 'end');
  // wider than the gap between two axes, on one level: no two cover each other
  const flat = layoutParallel(data([10, 10, 10, 10, 10, 10], [{ name: 'a', values: [9, 9, 9, 9, 9, 9] }]), MINI);
  const boxes = readingParallel(flat, 0, MINI.w, () => 'x'.repeat(12)).map((v) => ({ x0: v.anchor === 'start' ? v.x : v.x - 90, x1: v.anchor === 'start' ? v.x + 90 : v.x, y: v.y }));
  boxes.forEach((a, i) => boxes.slice(i + 1).forEach((b) => assert.ok(a.x1 <= b.x0 || b.x1 <= a.x0 || Math.abs(a.y - b.y) >= 14)));
  for (const b of boxes) assert.ok(b.x0 >= 0 && b.x1 <= MINI.w);
});

test('a name at the last axis stands at its left; a short title is taken only when the whole one does not fit', () => {
  const d = data([9, 9, 9], [{ name: 'z', empty: true, values: [null, null, 0] }]);
  const l = layoutParallel(d, DEFAULT);
  assert.equal(l.names[0].anchor, 'end');
  assert.ok(l.names[0].x < l.axes[2].x);
  const e = data([1, 1, 1], [{ name: 'a', values: [1, 1, 1] }]);
  const short = (m: string) => (m === 'measure number 0' ? 'Short' : undefined);
  const roomy = layoutParallel(e, MAXI, { short }).axes[0];
  assert.deepEqual(roomy.lines.map((t) => t.text), ['measure number 0']);
  assert.equal(roomy.cut, false);
  const tight = layoutParallel(e, { ...MINI, w: 150 }, { short }).axes[0];
  assert.deepEqual(tight.lines.map((t) => t.text), ['Short']);
  assert.equal(tight.cut, true);
  assert.equal(tight.title, 'measure number 0');
});
