import assert from 'node:assert/strict';
import { test } from 'node:test';
import { airMachine, brokerDisks, hostFacts, machineRoom, wholeMachine } from '../src/pages/place/machine/disks.ts';

const broker = (more: object) => ({ id: 1, lost: false, disk_total: 100, disk_usable: 40, ...more }) as Parameters<typeof brokerDisks>[0];

test('one disk per log directory, else the disk of the broker; unknown is not 0', () => {
  assert.deepEqual(brokerDisks(broker({})).map((d) => d.v), [0.6]);
  const two = brokerDisks(broker({ dirs: [{ dir: '/data/kafka-1', total: 10, used: 5 }, { dir: '/data/kafka-2', total: 0, used: 0, offline: true }] }));
  assert.deepEqual(two.map((d) => [d.name, d.v, d.offline]), [['kafka-1', 0.5, false], ['kafka-2', null, true]]);
  assert.equal(brokerDisks(broker({ disk_total: 0 }))[0].v, null);
  assert.equal(brokerDisks(broker({ lost: true }))[0].v, null);
});

test('tiles, disks and the panel stay in the machine, at any width and number', () => {
  for (const [w, n] of [[1200, 4], [1200, 12], [330, 4], [330, 12]]) {
    const m = { name: 'm', x: 10, y: 20, w, h: 620, head: 28, tiles: Array.from({ length: n }, (_, id) => ({ id, x: 0, y: 0, w: 0, h: 0 })) };
    const r = machineRoom(m);
    for (const b of [...r.tiles, ...r.disks, r.panel]) {
      assert.ok(b.w > 0 && b.h > 0 && b.x >= m.x && b.x + b.w <= m.x + m.w + 0.5 && b.y + b.h <= m.y + m.h + 0.5, `${w}/${n} ${JSON.stringify(b)}`);
    }
  }
});

test('the agent: none, mute, and the system disk apart from the log directories', () => {
  assert.equal(hostFacts(null, []).agent, 'none');
  assert.equal(hostFacts(null, []).cpu, null);
  assert.equal(hostFacts({ state: { ok: false }, items: [] }, []).agent, 'mute');
  const items = [{ metric: 'fs_used_ratio', item: '/data', value: 0.9 }, { metric: 'fs_used_ratio', item: '/var', value: 0.2 }, { metric: 'cpu_cores', value: 16 }];
  const f = hostFacts({ state: { ok: true }, items }, ['/data/kafka-1']);
  assert.deepEqual([f.agent, f.cores, f.system?.mount], ['ok', 16, '/var']);
});

test('a machine with room: its brokers at their size, their disks under them, the machine beside, all centred', () => {
  const near = airMachine('a', { name: 'm', brokers: [1, 2] }, { width: 1131, top: 14, bottom: 552 })!;
  const { rack, room } = near;
  assert.ok(room.tiles.every((t) => t.w <= 420 && t.h <= 250));
  assert.ok(Math.abs(rack.x - (1131 - rack.x - rack.w)) < 1);
  for (const b of [...room.tiles, ...room.disks, room.panel]) assert.ok(b.x >= rack.x && b.x + b.w <= rack.x + rack.w && b.y + b.h <= rack.y + rack.h, JSON.stringify(b));
});

test('a narrow screen or a crowded machine fills its room', () => {
  assert.equal(airMachine('a', { name: 'm', brokers: [1, 2] }, { width: 362, top: 14, bottom: 760 }), null);
  assert.equal(airMachine('a', { name: 'm', brokers: Array.from({ length: 12 }, (_, i) => i) }, { width: 1131, top: 14, bottom: 552 }), null);
});

test('a machine of one broker that does not fit at its size keeps the whole frame: nothing is drawn negative or outside', () => {
  for (const [width, height] of [[362, 790], [1131, 400], [1131, 440]]) {
    const frame = { width, top: 14, bottom: height - 30 };
    const rack = wholeMachine('a', { name: 'm', brokers: [1] }, frame);
    assert.deepEqual([rack.y, rack.y + rack.h], [frame.top, frame.bottom]);
    const m = rack.machines[0];
    const r = machineRoom(m);
    for (const b of [...r.tiles, ...r.disks, r.panel]) assert.ok(b.w > 0 && b.h > 0 && b.x >= m.x && b.x + b.w <= m.x + m.w + 0.5 && b.y + b.h <= m.y + m.h + 0.5, `${width}x${height} ${JSON.stringify(b)}`);
  }
});
