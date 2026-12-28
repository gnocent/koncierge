// The number of members to add, on the cases that the server reads too (internal/diag/members_need.go).
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { readFileSync } from 'node:fs';
import { advice, LATE_MS } from '../src/lib/groupFacts.ts';
import type { GroupDetail } from '../src/lib/api/groups.ts';

const cases: { written: number; read: number; members: number; partitions: number; need: number; capped: boolean; cap?: number; by?: string; topics?: number[]; tasks?: number; assignor?: string }[] = JSON.parse(
  readFileSync(new URL('../../internal/diag/testdata/members_need.json', import.meta.url), 'utf8'),
);

test('the group page says the members the server counts, in the sentence of what bounds them', () => {
  for (const raw of cases) {
    const c = { ...raw, partitions: raw.partitions ?? (raw.topics ?? []).reduce((a, b) => a + b, 0) };
    const members = Array.from({ length: c.members }, (_, i) => ({ id: `m${i}`, client_id: `c${i}`, client_host: `h${i}`, assigned: {} }));
    const positions = Array.from({ length: c.partitions }, (_, i) => ({
      topic: 't', partition: i, member: `m${i % c.members}`, rate: c.read / c.partitions, produced: c.written / c.partitions, behind: LATE_MS,
    }));
    // The server counts (the same cases as its own test): the page relays need and what bounds it.
    const cap = c.cap ?? c.partitions;
    const by = c.by ?? 'partitions';
    const d = {
      members_need: { members: c.members, need: c.need, cap, by, capped: c.capped || undefined, percent: Math.round((100 * c.read) / c.written) },
      summary: { name: 'g', state: 'Stable', members: c.members },
      group: { name: 'g', state: 'Stable', members },
      positions,
      positions_total: c.partitions,
      topics: [{ topic: 't', partitions: c.partitions, lag: 0 }],
      balance: { state: 'balanced' },
    } as unknown as GroupDetail;
    const said = advice(d).find((a) => a.code.startsWith('addMembers'));
    assert.ok(said, JSON.stringify(c));
    assert.equal(said.values.need, c.need, JSON.stringify(c));
    assert.equal(said.code.startsWith('addMembersCapped'), c.capped, JSON.stringify(c));
    if (c.capped) assert.equal(said.code, { partitions: 'addMembersCapped', widest_topic: 'addMembersCappedWidest', tasks: 'addMembersCappedTasks' }[by], JSON.stringify(c));
  }
});
