// Where the words of the curve of the Settings tab stand: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { place, thresholds, type Placed, type Word } from '../src/pages/group/settings/curve.ts';

const wide = (s: string) => s.length * 8;
const word = (id: string, at: number, prefer: 'left' | 'right', ...forms: string[][]): Word => ({ id, at, prefer, forms });
const clear = (l: Placed[]) => l.every((a, i) => l.slice(i + 1).every((b) => !(a.box.x0 < b.box.x1 && b.box.x0 < a.box.x1 && a.box.y0 < b.box.y1 && b.box.y0 < a.box.y1)));

test('a word stands on the side it prefers, and on the other where it would leave the drawing', () => {
  const [a, b] = place([word('began', 400, 'left', ['began']), word('told', 490, 'right', ['told at 09:59'])], { x0: 0, x1: 500, top: 0, wide });
  assert.deepEqual([a.side, a.x, b.side], ['left', 392, 'left']);
  assert.ok(clear([a, b]));
});

test('two close lines: their words never touch, and never cross a line', () => {
  const l = place(
    [word('began', 300, 'left', ['began around 06:58']), word('told', 310, 'right', ['told at 07:10'], ['told', 'at 07:10']), word('rises', 400, 'left', ['rises again around 07:30'], ['rises again', 'around 07:30'])],
    { x0: 0, x1: 520, top: 0, rules: [300, 310, 400], wide },
  );
  assert.ok(clear(l));
  assert.ok(l.every((p) => [300, 310, 400].every((x) => x + 2 <= p.box.x0 || x - 2 >= p.box.x1)));
});

test('two lines where one does not fit', () => {
  const [a] = place([word('told', 100, 'right', ['told at 09:59'], ['told', 'at 09:59'])], { x0: 30, x1: 180, top: 0, wide });
  assert.deepEqual([a.lines, a.side], [['told', 'at 09:59'], 'right']);
});

test('a threshold the scale holds is a line at its height, its label clear of the next; the others are not drawn', () => {
  const o = { x0: 40, base: 200, max: 1000, k: 0.1, label: (v: number) => `seuil ${v}`, wide: (text: string) => text.length * 7 };
  const got = thresholds([{ name: 'low', value: 500 }, { name: 'near', value: 450 }, { name: 'out', value: 1001 }, { name: 'rel', value: 50, vs: '1h' }], o);
  assert.deepEqual(got.map((t) => [t.name, t.y, t.x]), [['low', 150, 50], ['near', 155, 50 + 9 * 7 + 20]]);
});
