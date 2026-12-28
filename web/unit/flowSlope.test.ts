// The slope of a lag as the Flux screen says it: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { slopeSay } from '../src/pages/flow/slope.ts';

const t = ((k: string, v: Record<string, unknown> = {}) => [k, ...Object.values(v)].join(' ')) as never;

test('a rising lag says its share, a falling one that it empties, never a negative share', () => {
  assert.equal(slopeSay({ trend: 'rising', net_pct: 13.1 }, t), 'flowp.slope.up 13');
  assert.equal(slopeSay({ trend: 'rising' }, t), '↗');
  assert.equal(slopeSay({ trend: 'falling', net_pct: -20 }, t), 'flowp.slope.down');
  assert.equal(slopeSay({ trend: 'stable' }, t), '→');
  assert.equal(slopeSay(undefined, t), null);
});
