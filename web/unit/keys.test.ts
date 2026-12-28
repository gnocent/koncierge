import assert from 'node:assert/strict';
import { test } from 'node:test';
import { closeNearest, heldDown } from '../src/lib/keys.ts';

const press = (key = 'Escape') => {
  const e = { key, defaultPrevented: false, preventDefault: () => (e.defaultPrevented = true), stopPropagation: () => {} };
  return e as unknown as KeyboardEvent;
};

test('one press of Escape closes one thing, the nearest', () => {
  const open = ['bubble', 'older panel', 'panel', 'band'];
  const holds = (name: string) => () => {
    const at = open.indexOf(name);
    if (at >= 0) open.splice(at, 1);
    return at >= 0;
  };
  const tiers = [[holds('bubble')], [holds('older panel'), holds('panel')], [holds('band')]];
  for (const left of [['older panel', 'panel', 'band'], ['older panel', 'band'], ['band'], []]) {
    const e = press();
    assert.equal(closeNearest(e, tiers), true);
    assert.equal(e.defaultPrevented, true);
    assert.deepEqual(open, left);
  }
  const free = press();
  assert.equal(closeNearest(free, tiers), false);
  assert.equal(free.defaultPrevented, false);
  assert.equal(closeNearest(press('a'), [[() => true]]), false);
});

test('a held Enter or Space does nothing more on a drawing', () => {
  assert.equal(heldDown('Enter', true, true), true);
  assert.equal(heldDown(' ', true, true), true);
  assert.equal(heldDown('Enter', false, true), false);
  assert.equal(heldDown('Enter', true, false), false);
  assert.equal(heldDown('ArrowLeft', true, true), false);
});
