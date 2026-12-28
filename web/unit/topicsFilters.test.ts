import { test } from 'node:test';
import assert from 'node:assert/strict';
import { filterTestids, topicGroups } from '../src/lib/topics/filters.ts';

const groups = (teams: string[], query = '') =>
  topicGroups({ query: new URLSearchParams(query), say: (k, p) => `${k}${p ? `:${p.name}` : ''}`, fmt: { bytes: String, num: String }, teams });

test('the teams offer also what no team owns, under its own words', () => {
  const team = groups(['sales']).find((g) => g.id === 'team');
  assert.deepEqual(team?.options, [{ id: 'sales', titre: 'donnees.filter.teamIs:sales' }, { id: '-', titre: 'team.none' }]);
  assert.equal(filterTestids(groups(['sales']))['team:-'], 'org-team-none');
});

test('with no team there is no group of teams, unless the address holds one', () => {
  assert.equal(groups([]).some((g) => g.id === 'team'), false);
  assert.deepEqual(groups([], 'team=-').find((g) => g.id === 'team')?.options, [{ id: '-', titre: 'team.none' }]);
});
