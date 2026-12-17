// The placement of the named markers of a thread. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { placePins } from '../src/lib/filPins.ts';

const win = { from: 1000, step: 10, cols: 100 };
const at = (s: number) => (1000 + s) * 1000;

test('a pin is placed at its hour and keeps its name', () => {
  const [p] = placePins([{ at: at(500), label: 'Rebalance' }], win, 1000);
  assert.equal(p.x, 500);
  assert.equal(p.notch, false);
});

test('a pin outside the window is left out', () => {
  assert.equal(placePins([{ at: at(-5), label: 'a' }, { at: at(2000), label: 'b' }], win, 1000).length, 0);
});

test('two close pins: the second folds into a notch, a distant third is named again', () => {
  const r = placePins([{ at: at(300), label: 'Rebalance' }, { at: at(310), label: 'Rebalance' }, { at: at(800), label: 'Rebalance' }], win, 1000);
  assert.deepEqual(r.map((p) => p.notch), [false, true, false]);
});

test('a name that would run past the right edge turns to the left of its line', () => {
  const [p] = placePins([{ at: at(995), label: 'Rebalance' }], win, 1000);
  assert.deepEqual([p.notch, p.flip], [false, true]);
});
