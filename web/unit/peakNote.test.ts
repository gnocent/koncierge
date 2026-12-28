// The note on the peak of the lag of the flow lane: the age the server serves at that column, never the lag over a rate; "—"
// where no age is served. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { peakNote } from '../src/lib/fil.ts';

const span = (s: number) => `${s} s`;

test('the note says the age served at the column of the peak', () => {
  assert.equal(peakNote('lag max 125k', [2, 16721, 3], 1, '17:00', span), 'lag max 125k · 16721 s · 17:00');
  assert.equal(peakNote('lag max 125k', [0], 0, '17:00', span), 'lag max 125k · 0 s · 17:00');
});

test('an age that is not served is unknown, not nothing', () => {
  for (const behind of [[], [5, null]]) assert.equal(peakNote('lag max 125k', behind, 1, '17:00', span), 'lag max 125k · — · 17:00');
  assert.equal(peakNote('lag max 125k', undefined, 1, '17:00', span), 'lag max 125k · 17:00');
});
