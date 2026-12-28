// Unit tests of the options a group of the filter drawer draws: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { drawnOptions } from '../src/lib/filterOptions.ts';

const many = (n: number) => Array.from({ length: n }, (_, i) => ({ titre: `Topic-${String(i).padStart(4, '0')}` }));
const none = () => false;

test('fifty options are drawn whole, the fifty first is counted apart', () => {
  assert.deepEqual(drawnOptions(many(50), none), { drawn: many(50), more: 0 });
  assert.deepEqual(drawnOptions(many(51), none), { drawn: many(50), more: 1 });
});

test('what is typed narrows the options, in any case', () => {
  assert.deepEqual(drawnOptions(many(2000), none, ' topic-19 '), { drawn: many(2000).slice(1900, 1950), more: 50 });
  assert.deepEqual(drawnOptions(many(2000), none, '1234'), { drawn: [{ titre: 'Topic-1234' }], more: 0 });
});

test('a taken option stays drawn, past the cut or out of the query', () => {
  const taken = (o: { titre: string }) => o.titre === 'Topic-1999';
  const { drawn, more } = drawnOptions(many(2000), taken);
  assert.equal(drawn.length, 50);
  assert.equal(drawn.at(-1)?.titre, 'Topic-1999');
  assert.equal(more, 1950);
  assert.deepEqual(drawnOptions(many(2000), taken, '0007').drawn, [{ titre: 'Topic-0007' }, { titre: 'Topic-1999' }]);
});
