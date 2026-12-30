import assert from 'node:assert/strict';
import { test } from 'node:test';
import { airMachine, brokerDisks, hostFacts, machineRoom, mountRows, wholeMachine } from '../src/pages/place/machine/disks.ts';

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

test('the agent: none, mute, and the mount points apart from the log directories', () => {
  assert.equal(hostFacts(null, []).agent, 'none');
  assert.equal(hostFacts(null, []).cpu, null);
  assert.equal(hostFacts({ state: { ok: false }, items: [] }, []).agent, 'mute');
  const items = [{ metric: 'fs_used_ratio', item: '/data', value: 0.9 }, { metric: 'fs_used_ratio', item: '/var', value: 0.2 }, { metric: 'cpu_cores', value: 16 }];
  const f = hostFacts({ state: { ok: true }, items }, ['/data/kafka-1']);
  assert.deepEqual([f.agent, f.cores, f.mounts.map((m) => m.mount), f.read], ['ok', 16, ['/var'], 2]);
});

const fs = (item: string, value: number, size = 1e11) => [{ metric: 'fs_used_ratio', item, value }, { metric: 'fs_size_bytes', item, value: size }];

test('the mount points: the fullest first, `/` always, the deepest mount of a directory is its own', () => {
  const items = [...fs('/', 0.3), ...fs('/data', 0.5), ...fs('/data/broker-1', 0.8), ...fs('/var', 0.6)];
  const f = hostFacts({ state: { ok: true }, items }, ['/data/broker-1']);
  assert.deepEqual(f.mounts.map((m) => m.mount), ['/var', '/data', '/']);
  assert.equal(f.mounts[0].size, 1e11);
  // A directory that is not drawn leaves its mount in the list; all drawn but `/`: `/` stays.
  assert.deepEqual(hostFacts({ state: { ok: true }, items }, []).mounts.map((m) => m.mount), ['/data/broker-1', '/var', '/data', '/']);
  const solo = hostFacts({ state: { ok: true }, items: [...fs('/', 0.3), ...fs('/data/b', 0.5)] }, ['/data/b/log']);
  assert.deepEqual([solo.mounts.map((m) => m.mount), solo.read], [['/'], 2]);
  assert.deepEqual([hostFacts({ state: { ok: true }, items: [{ metric: 'cpu_cores', value: 4 }] }, []).mounts.length, hostFacts({ state: { ok: true }, items: [{ metric: 'cpu_cores', value: 4 }] }, []).read], [0, 0]);
});

test('twelve mount points: lines for what fits, one for « and n others », one at least; a name of 80 characters is only a string', () => {
  assert.deepEqual(mountRows(12, 330), { shown: 4, rest: 8 });
  assert.deepEqual(mountRows(5, 330), { shown: 5, rest: 0 });
  assert.deepEqual(mountRows(12, 240), { shown: 1, rest: 11 });
  assert.deepEqual(mountRows(12, 100), { shown: 1, rest: 11 });
  assert.deepEqual(mountRows(0, 330), { shown: 0, rest: 0 });
  const long = `/${'a'.repeat(79)}`;
  assert.equal(hostFacts({ state: { ok: true }, items: fs(long, 0.5) }, []).mounts[0].mount, long);
});

test('a mute agent says since when, and nothing when the date is missing', () => {
  assert.equal(hostFacts({ state: { ok: false, since: 5 }, items: [] }, []).since, 5);
  assert.equal(hostFacts({ state: { ok: false, ok_at: 3 }, items: [] }, []).since, 3);
  assert.equal(hostFacts({ state: { ok: false }, items: [] }, []).since, null);
  assert.equal(hostFacts({ state: { ok: true }, items: fs('/', 0.2) }, []).since, null);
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

test('a mount point that holds a log directory is judged by the objective, the others by 85 %', async () => {
  const { level, mountDisk } = await import('../src/lib/limits.ts');
  const items = [{ metric: 'fs_used_ratio', item: '/', value: 0.78 }, { metric: 'fs_used_ratio', item: '/var', value: 0.78 }];
  const f = hostFacts({ state: { ok: true }, items }, ['/data/broker-1']);
  assert.deepEqual(f.mounts.map((m) => [m.mount, m.logs]), [['/', true], ['/var', false]]);
  const tone = (m: string) => { const x = f.mounts.find((r) => r.mount === m)!; return level(x.v, mountDisk(x.logs, 0.7)); };
  assert.equal(tone('/'), 'warn');
  assert.equal(tone('/var'), 'ok');
});

test('a broker in a container: its disk is found by size and share free, not by its path', () => {
  const GB = 1e9;
  const row = (metric: string, item: string, value: number) => ({ metric, item, value });
  const items = [
    row('fs_used_ratio', '/data/broker-3', 0.4), row('fs_size_bytes', '/data/broker-3', 500 * GB), row('fs_avail_bytes', '/data/broker-3', 300 * GB),
    row('fs_used_ratio', '/var', 0.3), row('fs_size_bytes', '/var', 100 * GB), row('fs_avail_bytes', '/var', 70 * GB),
    row('fs_used_ratio', '/', 0.2), row('fs_size_bytes', '/', 50 * GB), row('fs_avail_bytes', '/', 40 * GB),
  ];
  const dir = { dir: '/var/lib/kafka/data', total: 500 * GB, usable: 300.5 * GB };
  const f = hostFacts({ state: { ok: true }, items }, [dir]);
  // `/var` is on the path that the container names, but it is not the disk of the broker: 85 % judges it, as the alert does.
  assert.deepEqual(f.mounts.map((m) => [m.mount, m.logs]), [['/var', false], ['/', false]]);
  // Another share free on the same size: not the same disk.
  assert.deepEqual(hostFacts({ state: { ok: true }, items }, [{ ...dir, usable: 200 * GB }]).mounts.map((m) => m.mount), ['/data/broker-3', '/var', '/']);
  // A mute agent: the size is enough.
  assert.deepEqual(hostFacts({ state: { ok: false }, items }, [{ ...dir, usable: 200 * GB }]).mounts.map((m) => m.mount), ['/var', '/']);
  // The size not read: the path decides, as before.
  const bare = items.filter((r) => r.metric === 'fs_used_ratio');
  assert.deepEqual(hostFacts({ state: { ok: true }, items: bare }, [dir]).mounts.map((m) => m.mount), ['/data/broker-3', '/']);
  assert.deepEqual(hostFacts({ state: { ok: true }, items: bare }, [{ ...dir, dir: '/data/broker-3/logs' }]).mounts.map((m) => m.mount), ['/var', '/']);
});
