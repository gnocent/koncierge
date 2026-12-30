import { strict as assert } from 'node:assert';
import { test } from 'node:test';
import { gravity } from '../src/pages/fleet/gravity.ts';

test('a severe risk is to act on, a medium one is ahead, what is for information counts nowhere', () => {
  assert.equal(gravity('severe', true), 'act');
  assert.equal(gravity('severe', false), 'act');
  assert.equal(gravity('warn', false), 'watch');
  assert.equal(gravity('warn', true), 'ahead');
  assert.equal(gravity('info', false), null);
  assert.equal(gravity('info', true), null);
});
