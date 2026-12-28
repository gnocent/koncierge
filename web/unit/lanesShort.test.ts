import assert from 'node:assert/strict';
import { test } from 'node:test';
import { heights, TOP, UNDER } from '../src/components/lanes/layout.ts';
import type { LanesData } from '../src/components/lanes/types.ts';

const none = { total: 0, items: [] };
const data = { lanes: { alerts: none, events: none, operations: none, gestures: none } } as unknown as LanesData;

test('a low window gives the room of the thin lanes to the open one, the hours kept', () => {
  const tall = heights(data, 'events', 390, TOP);
  const short = heights(data, 'events', 390, TOP, true);
  assert.ok(short.events.h > tall.events.h);
  assert.equal(short.gestures.y + short.gestures.h, 390 - UNDER);
  assert.deepEqual(heights(data, 'events', 700, TOP, true), heights(data, 'events', 700, TOP));
});
