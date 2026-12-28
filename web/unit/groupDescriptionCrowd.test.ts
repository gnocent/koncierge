import assert from 'node:assert/strict';
import test from 'node:test';
import type { GroupModel, Machine, Member, Row, Topic } from '../src/lib/groupModel.ts';
import { crowd, under, type CrowdWords, type Show } from '../src/pages/group/description/crowd.ts';

const words: CrowdWords = {
  reads: (m) => (m.late ? '4,7 M non lus' : m.partitions ? 'lit 593 msg/s' : 'ne lit rien'), member: () => 'lit 43,7 sur 110', count: () => '58 sur 60 en retard',
  age: () => '1 h 59', num: String, otherFamilies: (n) => `${n} autres`, otherTopics: (n) => `${n} autres topics`, otherMembers: (n) => `${n} autres`,
  noRack: 'rack non déclaré', rack: (r) => `rack ${r}`, topics: 'topics', late: 'retard', oldest: 'âge',
};

function model({ topics = 2000, partitions = 3000, members = 50, machines = 10, racks = 3, idle = 0, late = 286, families = 25, unknown = false }): GroupModel {
  const names = Array.from({ length: racks }, (_, i) => `par1-${'abcdefghi'[i]}`);
  const rows: Row[] = Array.from({ length: partitions }, (_, i) => {
    const t = i % topics, m = members ? i % Math.max(1, members - idle) : -1;
    return {
      key: `${i}`, topic: `cdc.f${t % families}.t${String(t).padStart(4, '0')}`, partition: Math.floor(i / topics), member: m < 0 ? null : `id-${m}`, host: m < 0 ? null : `10.0.0.${100 + (m % machines)}`,
      hostRack: m < 0 ? null : names[(m % machines) % racks], rack: unknown && i % 7 === 0 ? null : names[i % racks], late: i < late, behind: i < late ? 7100 : 0, lag: 1, produced: 1, read: 1,
    } as Row;
  });
  const sums = (of: Row[]) => ({ rows: of, partitions: of.length, late: of.filter((r) => r.late).length, lag: of.length, read: 1, produced: of.length, behind: 0 });
  const by = (key: (r: Row) => string | null) => {
    const out = new Map<string, Row[]>();
    for (const r of rows) {
      const k = key(r);
      if (k !== null) out.set(k, [...(out.get(k) ?? []), r]);
    }
    return out;
  };
  const own = by((r) => r.member), ofHost = by((r) => r.host);
  const all = Array.from({ length: members }, (_, m) => ({ ...sums(own.get(`id-${m}`) ?? []), id: `id-${m}`, client: `sink-${m}`, host: `10.0.0.${100 + (m % machines)}`, rack: names[(m % machines) % racks], leads: m === 0 }) as unknown as Member);
  const hosts = [...new Set(all.map((m) => m.host))].map((host) => {
    const of = all.filter((m) => m.host === host);
    return { ...sums(ofHost.get(host) ?? []), host, rack: of[0].rack, members: of } as unknown as Machine;
  });
  const list = [...by((r) => r.topic)].map(([name, of]) => ({ ...sums(of), name, family: name.split('.').slice(0, 2).join('.') }) as unknown as Topic);
  return { name: 'lakehouse-sink', racks: names, rows, members: all, machines: hosts, topics: list } as GroupModel;
}

const run = (m: GroupModel, w = 1131, h = 800, show: Show = null) => crowd({ model: m, w, h, chosen: null, show, coordinator: true, words });

function sound(p: ReturnType<typeof run>, what: string) {
  for (const r of p.rects) assert.ok(r.x1 >= r.x0 && r.y1 >= r.y0 && r.x0 >= 0 && r.x1 <= p.w + 0.5 && r.y0 >= 0 && r.y1 <= p.h + 0.5, `${what}: ${r.kind} outside ${JSON.stringify(r)}`);
  const boxes = p.labels.map((l) => ({ l, x0: l.end ? l.x - l.w : l.x, x1: l.end ? l.x : l.x + l.w, y0: l.y - l.size + 3, y1: l.y + 2 }));
  for (const [i, a] of boxes.entries()) {
    assert.ok(a.x0 >= 0 && a.x1 <= p.w + 0.5 && a.y0 >= 0 && a.y1 <= p.h + 0.5, `${what}: text outside ${a.l.text}`);
    for (const b of boxes.slice(i + 1)) assert.ok(!(a.x0 < b.x1 - 0.5 && b.x0 < a.x1 - 0.5 && a.y0 < b.y1 - 0.5 && b.y0 < a.y1 - 0.5), `${what}: « ${a.l.text} » over « ${b.l.text} »`);
  }
  for (const g of p.grids) assert.ok(g.x >= 0 && g.x + g.per * g.w <= p.w + g.w && g.y + Math.ceil(Math.ceil(g.rows.length / g.of) / g.per) * g.h <= p.h + 4, `${what}: squares outside`);
  for (const d of [...p.ribbons.map((r) => r.d), ...Object.values(p.paths)]) assert.doesNotMatch(d, /NaN|Infinity/, what);
}

test('a large group: a line by family, a lane by rack, the machines by rack with the late one marked', () => {
  const p = run(model({}));
  assert.equal(p.by, 'family');
  assert.equal(p.stem, 'cdc.');
  assert.equal(p.rects.filter((r) => r.kind === 'lane').length, 3);
  assert.equal(p.rects.filter((r) => r.kind === 'machine').length, 10);
  assert.ok(p.rects.some((r) => r.late));
  assert.equal(p.u.of, 1);
  assert.ok(Object.keys(p.paths).length <= 12);
  assert.ok(p.rects.length + p.labels.length + p.ribbons.length + p.pics.length + Object.keys(p.paths).length <= 300);
  sound(p, 'sink');
});

test('one topic, idle members, no member, all up to date, unknown rack', () => {
  const one = run(model({ topics: 1, partitions: 200, machines: 50, late: 4 }));
  assert.equal(one.rows.length, 1);
  assert.equal(one.how, 'pod');
  sound(one, 'one topic');
  const idle = run(model({ idle: 48, late: 0 }));
  assert.equal(idle.rects.filter((r) => r.kind === 'idle').length, 48);
  assert.equal(idle.lateAt, null);
  sound(idle, 'idle');
  const none = run(model({ members: 0 }));
  assert.ok(none.nobody);
  sound(none, 'no member');
  const unknown = run(model({ unknown: true }));
  assert.equal(unknown.core.cross, null);
  sound(unknown, 'unknown rack');
});

test('the filter of the foot sets the rest aside', () => {
  const late = run(model({}), 1131, 800, 'late');
  assert.ok(Object.keys(late.paths).filter((k) => k.startsWith('r')).every((k) => k.endsWith('-d')));
  assert.ok(Object.keys(late.paths).filter((k) => k.startsWith('a')).every((k) => !k.endsWith('-d')));
});

test('a point gives its partition, else its named object', () => {
  const p = run(model({}));
  const g = p.grids[0];
  assert.equal(under(p, g.x + 1, g.y + 1)?.row, g.rows[0]);
  const s = p.stops[0];
  assert.deepEqual(under(p, s.x0 + 1, s.y0 + 1), s.chosen);
  assert.equal(under(p, p.w / 2, p.h - 1), null);
});

test('it holds at every size', () => {
  for (const [w, h] of [[900, 420], [971, 620], [1131, 800], [1611, 1000]])
    for (const shape of [{}, { machines: 1, members: 1 }, { machines: 50, members: 200 }, { topics: 1, partitions: 49, members: 3, machines: 3, late: 49 }, { topics: 5000, partitions: 5000, racks: 9, machines: 14, members: 200, families: 1 }, { topics: 30, partitions: 45, members: 45 }])
      sound(run(model(shape), w, h), `${w}x${h} ${JSON.stringify(shape)}`);
});

test('its time on 3 000 partitions', () => {
  const m = model({});
  const t = performance.now();
  run(m);
  console.log(`crowd: ${(performance.now() - t).toFixed(1)} ms`);
});

test('the late partitions are told under the lines of the group, a leader not known included', () => {
  const at = (said: number) => crowd({ model: model({}), w: 1131, h: 800, chosen: null, show: null, coordinator: true, words, said });
  assert.equal(at(2).lateAt!.y - at(0).lateAt!.y, 34);
  assert.equal(at(2).core.waist[0] - at(0).core.waist[0], 34);
});
