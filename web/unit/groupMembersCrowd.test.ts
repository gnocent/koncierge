// The geometry of the Members tab of a large consumer group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GroupModel, Machine, Member, Row } from '../src/lib/groupModel.ts';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { crowdGeometry, hit } = await import('../src/pages/group/members/crowd.ts');

interface Shape { machines: number; members: number; partitions: number; brokers: number; racks: number; late?: number; idle?: number }
function model(o: Shape): GroupModel {
  const racks = Array.from({ length: o.racks }, (_, i) => `r${i}`);
  const brokers = Array.from({ length: o.brokers }, (_, i) => ({ id: i + 1, rack: racks[i % o.racks], partitions: 0 }));
  const members = Array.from({ length: o.members }, (_, i) => {
    const holds = i < o.members - (o.idle ?? 0);
    const active = o.members - (o.idle ?? 0);
    const rows = holds ? Array.from({ length: Math.floor(o.partitions / active) + (i < o.partitions % active ? 1 : 0) }, (_, j) => ({ leader: 1 + ((i + j) % o.brokers), late: i < (o.late ?? 0), produced: 2, lag: 5 }) as Row) : [];
    for (const r of rows) brokers[r.leader! - 1].partitions++;
    const late = i < (o.late ?? 0) ? rows.length : 0;
    return { id: `m${i}`, label: `app-${i}`, leads: i === 0, rows, partitions: rows.length, late, lag: late * 5, produced: rows.length * 2, read: late ? rows.length : rows.length * 2 } as Member;
  });
  const machines: Machine[] = Array.from({ length: o.machines }, (_, h) => {
    const of = members.filter((_, i) => i % o.machines === h);
    const add = (f: (m: Member) => number) => of.reduce((a, m) => a + f(m), 0);
    return { host: `10.0.0.${h}`, rack: racks[h % o.racks], members: of, partitions: add((m) => m.partitions), late: add((m) => m.late), lag: add((m) => m.lag!), produced: add((m) => m.produced!), read: add((m) => m.read!) } as Machine;
  });
  return { racks, members, machines, brokers, total: { produced: members.reduce((a, m) => a + m.produced!, 0) } } as unknown as GroupModel;
}
const text = (m: Member) => `${m.produced}`;
const draw = (o: Shape, w = 1100, h = 600, m = model(o)) => crowdGeometry({ model: m, whole: m, base: 'messages', w, h, text });
const lakehouse: Shape = { machines: 10, members: 50, partitions: 3000, brokers: 12, racks: 3, late: 0 };

test('a band per rack, its machines side by side, a line per member on one scale', () => {
  const c = draw(lakehouse);
  assert.equal(c.bands.length, 3);
  assert.equal(c.panels.length, 10);
  assert.equal(c.lines.length, 50);
  assert.equal(new Set(c.lines.map((l) => l.size)).size, 1);
  assert.equal(c.fair, 120);
  assert.ok(c.panels.filter((p) => p.y === c.panels[0].y).length > 1);
});

test('the machine at fault comes first in its band', () => {
  const m = model(lakehouse);
  Object.assign(m.machines[7], { late: 3, lag: 100 });
  const c = draw(lakehouse, 1100, 600, m);
  const rack = m.machines[7].rack;
  assert.equal(c.panels.filter((p) => p.machine.rack === rack)[0].machine, m.machines[7]);
  assert.equal(c.panels.filter((p) => p.bad).length, 1);
});

test('a machine of one member is a line, in columns', () => {
  const c = draw({ machines: 50, members: 50, partitions: 200, brokers: 12, racks: 3 });
  assert.ok(c.single);
  assert.ok(c.panels.every((p) => !p.head));
  assert.ok(new Set(c.lines.map((l) => l.x)).size > 1);
});

test('members without partition are listed when they hold, and are one box only when they do not', () => {
  const shape = { machines: 10, members: 50, partitions: 2000, brokers: 12, racks: 3, idle: 48 };
  assert.equal(draw(shape).waiting, null);
  assert.equal(draw(shape).lines.length, 50);
  const c = draw(shape, 1100, 300);
  assert.deepEqual(c.bands.map((b) => b.members), [20, 15]);
  assert.equal(c.waiting?.members, 48);
  assert.equal(c.waiting?.machines, 8);
  assert.equal(c.lines.length, 2);
});

test('beyond 14 brokers a rack is one box; one ribbon path per paint', () => {
  const c = draw({ ...lakehouse, brokers: 30, late: 5 });
  assert.deepEqual(c.racks.map((r) => r.boxes.length), [1, 1, 1]);
  assert.ok(c.ribbons.plain && c.ribbons.late && c.lines.some((l) => l.unread));
});

test('the object under a point', () => {
  const c = draw(lakehouse);
  const l = c.lines[0];
  assert.deepEqual([hit(c, l.x + 30, l.cy)?.kind, hit(c, l.x + 30, l.cy)?.key], ['member', l.member.id]);
  assert.equal(hit(c, c.panels[0].x + 30, c.panels[0].y + 5)?.kind, 'host');
  assert.equal(hit(c, 0, 0), null);
});

test('every size holds: nothing outside the drawing, nothing negative', () => {
  for (const [w, h] of [[900, 420], [1131, 600], [1600, 800]])
    for (const machines of [1, 3, 10, 50])
      for (const members of [1, 5, 50, 200])
        for (const [partitions, brokers, racks] of [[49, 1, 1], [200, 12, 3], [5000, 200, 9]]) {
          if (members < machines) continue;
          const c = draw({ machines, members, partitions, brokers, racks, late: 1 }, w, h);
          const at = `${w}x${h} ${machines}/${members}/${partitions}/${brokers}/${racks}`;
          assert.ok(c.bw > 0, at);
          for (const p of c.picks) assert.ok(p.w > 0 && p.h > 0 && p.x >= 0 && p.y >= 0 && p.x + p.w <= w + 1 && p.y + p.h <= c.h + 1, `${at} ${p.kind} ${p.x},${p.y} ${p.w}x${p.h}`);
          for (const r of c.racks) assert.ok(r.boxes.every((b) => b.y1 > b.y0), at);
          assert.doesNotMatch(Object.values(c.bars).join('') + c.ribbons.plain, /NaN|Infinity/, at);
        }
});

test('the time of the geometry on 3 000 partitions', () => {
  const m = model({ ...lakehouse, late: 5 });
  const t0 = performance.now();
  draw(lakehouse, 1100, 600, m);
  console.log(`crowd geometry, 3000 partitions: ${(performance.now() - t0).toFixed(1)} ms`);
});
