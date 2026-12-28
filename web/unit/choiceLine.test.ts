// Unit tests of what the line of choice draws: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { choiceHalves, type Forme } from '../src/lib/choiceLine.ts';

const views = (...formes: Forme[]) => formes.map((forme) => ({ forme }));

test('the views keep the order Drawing, Time, Table', () => {
  const given = views('table', 'drawing', 'time');
  assert.deepEqual(choiceHalves([], given).views, views('drawing', 'time', 'table'));
  assert.deepEqual(given, views('table', 'drawing', 'time'));
});

test('a half with a single choice is not drawn', () => {
  assert.deepEqual(choiceHalves(['host'], views('drawing', 'table')), { axes: [], views: views('drawing', 'table') });
  assert.deepEqual(choiceHalves(['host', 'rack'], views('table')), { axes: ['host', 'rack'], views: [] });
});

test('under two axes and two views nothing is left to draw', () => {
  assert.deepEqual(choiceHalves(['host'], views('drawing')), { axes: [], views: [] });
  assert.deepEqual(choiceHalves(), { axes: [], views: [] });
});
