import assert from 'node:assert/strict';
import { test } from 'node:test';
import { openElsewhere } from '../src/pages/messages/produce/closed.ts';

test('only open trial clusters that the person operates are proposed, three at most', () => {
  const c = (id: string, environment: string, more = {}) => ({ id, environment, actions: true, actions_produce: true, ...more });
  const all = [c('here', 'development'), c('prod', 'production'), c('none', ''), c('shut', 'development', { actions_produce: false }), c('other', 'qualification'), c('a', 'preproduction'), c('b', 'integration'), c('d', 'development'), c('e', 'development')];
  assert.deepEqual(openElsewhere(all as never, 'here', (id) => id !== 'other').map((x) => x.id), ['a', 'b', 'd']);
});
