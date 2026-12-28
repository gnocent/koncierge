import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { countedTurns } from '../src/lib/countedTurns.ts';

// The table is the one the server reads (internal/store/testdata/rebalance_counted.json): the server says `counted`, the screens count it.
test('a lone consumer that restarts once is one rebalance on every screen', () => {
  const cases = JSON.parse(readFileSync(new URL('../../internal/store/testdata/rebalance_counted.json', import.meta.url), 'utf8')) as { name: string; events: { at: number; counted: boolean }[] }[];
  for (const c of cases) {
    const evs = c.events.map((e, i) => ({ id: i + 1, type: 'group_rebalanced', ts_hi: e.at, details: { counted: e.counted } }));
    assert.equal(countedTurns(evs).length, c.events.filter((e) => e.counted).length, c.name);
  }
});
