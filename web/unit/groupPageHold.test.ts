// What the page of a consumer group keeps on screen: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { shownFor, unsurePill } from '../src/pages/group/hold.ts';

test('another date or cluster shows nothing of the reading held', () => {
  const held = { key: 'c|g|', value: 1 };
  assert.equal(shownFor(held, 'c|g|'), 1);
  assert.equal(shownFor(held, 'c|g|1000'), null);
  assert.equal(shownFor(held, 'd|g|'), null);
});

test('a reading that could not be renewed is never green, and keeps its warning', () => {
  assert.equal(unsurePill({ niveau: 'ok', texte: 'Stable' }).niveau, 'mute');
  assert.equal(unsurePill({ niveau: 'bad', texte: 'Stopped' }).niveau, 'bad');
});
