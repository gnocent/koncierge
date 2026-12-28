// Unit tests of the chain of the lag of a consumer group (Lag): `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { GroupDetail } from '../src/lib/api/groups.ts';
import { axes, chain, explains } from '../src/lib/groupLagChain.ts';
import { groupModel } from '../src/lib/groupModel.ts';

const range = (n: number) => Array.from({ length: n }, (_, i) => i);

/** `n` partitions on 4 members over 2 machines, led by 3 brokers; `late`: the partitions 600 s behind. */
function model(n: number, late: number[] = []) {
  const members = range(4).map((i) => ({ id: `m${i}`, client_id: `c${i}`, client_host: `10.0.0.${(i % 2) + 1}` }));
  const positions = range(n).map((p) => ({ topic: 't', partition: p, member: `m${p % 4}`, leader: (p % 3) + 1, lag: late.includes(p) ? 900 : 1, rate: 4, produced: p + 1, behind: late.includes(p) ? 600_000 : 0 }));
  const detail = { at: 1_000_000_000, summary: { name: 'g' }, group: { name: 'g', state: 'Stable', members }, positions, positions_total: n, topics: [{ topic: 't', partitions: n, lag: 0 }], brokers: range(3).map((i) => ({ id: i + 1, rack: `r${i}` })), roles: {} } as unknown as GroupDetail;
  return groupModel({ detail, grids: {}, at: 1_000_000_000 });
}

test('each axis: its values, those late, unusable under two', () => {
  const list = axes(model(8, [0, 4]));
  assert.deepEqual(list.map((a) => a.code), ['host', 'member', 'client_rack', 'broker', 'broker_rack', 'subnet', 'topic']);
  assert.deepEqual(list.find((a) => a.code === 'member'), { code: 'member', values: 4, late: 1, unusable: false });
  assert.deepEqual(list.find((a) => a.code === 'client_rack'), { code: 'client_rack', values: 0, late: 0, unusable: true });
  assert.deepEqual(list.find((a) => a.code === 'subnet'), { code: 'subnet', values: 1, late: 1, unusable: true });
});

test('a value is at fault only when the late partitions meet on fewer values than there are, and than late partitions', () => {
  assert.equal(explains(model(8, [0, 4]), 'member'), true); // one member of 4 for 2 late
  assert.equal(explains(model(8, [0]), 'member'), false); // as many values as late partitions
  assert.equal(explains(model(8, [0, 1, 2, 3]), 'member'), false); // on every value
  assert.equal(explains(model(8), 'member'), false);
});

test('values by lag then size, late rows first in each, and a stable order', () => {
  const m = model(8, [5]);
  const c = chain(m, 'host', 600, 38);
  assert.deepEqual(c.values.map((v) => v.key), ['10.0.0.2', '10.0.0.1']);
  assert.deepEqual(c.values[0].lines.map((l) => l.row.partition), [5, 1, 3, 7]);
  assert.ok(c.values[0].lines[0].h > c.values[0].lines[1].h);
  assert.deepEqual([c.side, c.guilty, c.values[0].y0, c.values[0].lag, c.values[0].late], ['client', false, 38, 903, 1]);
  const again = chain({ ...m, rows: [...m.rows].reverse() }, 'host', 600, 38);
  assert.deepEqual(again.values.map((v) => v.lines.map((l) => l.row.key)), c.values.map((v) => v.lines.map((l) => l.row.key)));
});

test('the last line holds in the height given, and the ribbons have a width', () => {
  for (const h of [300, 535, 792])
    for (const n of [1, 6, 24, 48])
      for (const late of [[], [0], range(n)])
        for (const axis of ['host', 'member', 'broker'] as const) {
          const c = chain(model(n, late), axis, h, 38);
          const lines = c.values.flatMap((v) => v.lines);
          assert.equal(lines.length, n);
          assert.ok(lines.every((l) => l.h >= 0 && l.w >= 1.2 && l.y >= 38));
          assert.ok(Math.max(...lines.map((l) => l.y + l.h)) <= h - 28 + 1e-6, `${h} ${n} ${late.length} ${axis}`);
          assert.equal(c.values.at(-1)!.y1, c.bottom);
        }
});

test('a manual group: who reads is unknown to Kafka, the axes of the readers say so and are off', () => {
  const positions = range(6).map((p) => ({ topic: 't', partition: p, leader: (p % 3) + 1, lag: p ? 1 : 900, rate: 4, produced: 5, behind: p ? 0 : 600_000 }));
  const detail = { at: 1_000_000_000, summary: { name: 'g', coordination: 'manual', active: 'active' }, group: { name: 'g', state: 'Empty', members: [] }, positions, positions_total: 6, topics: [{ topic: 't', partitions: 6, lag: 0 }], brokers: range(3).map((i) => ({ id: i + 1, rack: `r${i}` })), roles: {} } as unknown as GroupDetail;
  const list = axes(groupModel({ detail, grids: {}, at: 1_000_000_000 }));
  assert.deepEqual(list.filter((a) => a.unknown).map((a) => [a.code, a.values, a.unusable]), ['host', 'member', 'client_rack', 'subnet'].map((c) => [c, 0, true]));
  assert.equal(list.find((a) => a.code === 'broker')!.values, 3);
});
