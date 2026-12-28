import assert from 'node:assert/strict';
import { test } from 'node:test';
import { labelsShown } from '../src/lib/sliderLabels.ts';

const keep = ['0', '10', '100', '1 000', '10 000', '100 000', '1 000 000', '1 833 770'];
const total = ['2', '6', '10', '14', '18', '22', '26', '30', '34', '38', '42', '46', '48'];

/** No two labels shown stand on each other. */
function apart(texts: string[], width: number, shown: Set<number>) {
  const spans = [...shown].sort((a, b) => a - b).map((i) => [(i / (texts.length - 1)) * width, texts[i].length * 3]);
  for (let i = 1; i < spans.length; i++) assert.ok(spans[i][0] - spans[i][1] >= spans[i - 1][0] + spans[i - 1][1], `${[...shown]} at ${width}`);
}

test('the labels of a narrow track do not stand on each other, the ends and the chosen one stay', () => {
  for (const [texts, on] of [[keep, 3], [total, 3]] as const) {
    const shown = labelsShown(texts, 200, on);
    apart(texts, 200, shown);
    assert.ok(shown.has(on) && shown.has(texts.length - 1));
  }
});

test('a wide track names every notch, and past a dozen every other one', () => {
  assert.equal(labelsShown(keep, 600, null).size, keep.length);
  assert.deepEqual([...labelsShown(total, 600, null)].sort((a, b) => a - b), [0, 2, 4, 6, 8, 10, 12]);
  assert.equal(labelsShown(keep, 0, null).size, keep.length);
});
