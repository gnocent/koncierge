import assert from 'node:assert/strict';
import { test } from 'node:test';
import { band } from '../src/pages/notes/scene.ts';

test('two are drawn, more are one and a count', () => {
  assert.deepEqual(band([]), { shown: [], more: 0 });
  assert.deepEqual(band(['a', 'b']), { shown: ['a', 'b'], more: 0 });
  assert.deepEqual(band(['a', 'b', 'c', 'd']), { shown: ['a'], more: 3 });
});
