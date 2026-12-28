import assert from 'node:assert/strict';
import { test } from 'node:test';
import { brokersFrame, brokersHeight, HEAD, numbered, onBroker, rackTotals } from '../src/pages/flow/brokers.ts';
import { TOP } from '../src/pages/flow/frame.ts';
import { REST_TOPICS } from '../src/pages/flow/model.ts';
import type { Flow, FlowBrokerLoad, FlowNode } from '../src/lib/api/flow.ts';

const node = (id: string, kind: FlowNode['kind'], name: string, rate = 10): FlowNode => ({ id, kind, name, count: 1, rate, pairs: 1, trouble: 0, readers: 1 });
const RACKS = ['a', 'b', 'c'];
const broker = (i: number, o: Partial<FlowBrokerLoad> = {}): FlowBrokerLoad => ({ id: i, rack: RACKS[i % 3], rate: 100, read: 50, replication: 200, partitions: 4, replicas: 12, coordinates: 0, down: false, uneven: false, ...o });

function flow(n: number, topics = 6, load = [...Array(n).keys()].map((i) => broker(i))): Flow {
  const ts = [...Array(topics).keys()].map((i) => node(`f:${i}`, 'family', `${i}`, 100 + i));
  return {
    broker_load: load,
    broker_median: 350,
    brokers: RACKS.map((r) => node(`r:${r}`, 'rack', r)),
    topics: ts,
    groups: [node('g:x', 'group', 'x')],
    links: [
      ...ts.flatMap((t) => RACKS.map((r) => ({ source: t.id, target: `r:${r}`, kind: 'leader' as const, rate: t.rate / 3, lag: 0, state: '' as const, pairs: 0, trouble: 0 }))),
      ...RACKS.map((r) => ({ source: `r:${r}`, target: 'g:x', kind: 'read' as const, rate: 30, lag: 0, state: '' as const, pairs: 1, trouble: 0 })),
    ],
  } as unknown as Flow;
}

test('lying bars up to 20 brokers, standing beyond; every bar stays in its rack and every rack in the drawing', () => {
  for (const n of [11, 20, 21, 36]) {
    const d = flow(n);
    const w = 1131;
    const h = Math.max(545, brokersHeight(d));
    const f = brokersFrame(d, null, w, h);
    assert.equal(f.standing, n > 20, `${n} brokers`);
    assert.equal(f.racks.reduce((a, r) => a + r.bars.length, 0), n);
    f.racks.forEach((r, i) => {
      assert.ok(r.y >= TOP && r.y + r.h <= h, `rack out, ${n}`);
      if (i) assert.ok(r.y >= f.racks[i - 1].y + f.racks[i - 1].h, `racks overlap, ${n}`);
      for (const b of r.bars) {
        for (const s of b.segments) {
          assert.ok(s.from >= (f.standing ? r.y + HEAD : r.bars[0].segments[0].from), `before the start, ${n}`);
          assert.ok(s.from + s.length <= (f.standing ? r.base : f.x.r1 - 40) + 0.001, `past the end, ${n}`);
        }
      }
    });
  }
});

test('an empty broker and a lost one have no segment; the median is placed only when it is measured', () => {
  const d = flow(3, 6, [broker(0, { replicas: 0, rate: 0, read: 0, replication: 0 }), broker(1, { down: true }), broker(2)]);
  const bars = brokersFrame(d, null, 1131, 545).racks.flatMap((r) => r.bars);
  assert.deepEqual(bars.map((b) => [b.state, b.segments.length]), [['empty', 0], ['down', 0], ['up', 3]]);
  assert.ok(brokersFrame(d, null, 1131, 545).racks[0].median !== null);
  delete d.broker_median;
  assert.equal(brokersFrame(d, null, 1131, 545).racks[0].median, null);
});

test('what does not fit in the column of topics is one line, the chosen one stays, and the ribbons follow', () => {
  const f = brokersFrame(flow(12, 30), { kind: 'family', name: '0' }, 1131, 400);
  assert.equal(f.topics.at(-1)!.id, REST_TOPICS);
  assert.equal(f.topics.reduce((a, t) => a + t.count, 0), 30);
  assert.ok(f.topics.some((t) => t.id === 'f:0'));
  assert.equal(f.into.filter((r) => r.from === REST_TOPICS).length, 3);
});

test('several brokers shown alone: what goes through them, each link once', () => {
  const link = (kind: 'leader' | 'read', source: string, target: string, rate: number) => ({ kind, source, target, rate });
  const d = { brokers: [node('b:1', 'broker', '1'), node('b:2', 'broker', '2')], topics: [node('t:a', 'topic', 'a'), node('t:b', 'topic', 'b')], groups: [node('g:x', 'group', 'x')], links: [link('leader', 't:a', 'b:1', 3), link('leader', 't:a', 'b:2', 4), link('leader', 't:b', 'b:3', 5), link('read', 'b:2', 'g:x', 2), link('read', 'b:3', 'g:x', 7)] } as unknown as Flow;
  const out = onBroker(d, ['1', '2']);
  assert.deepEqual(out.topics!.map((n) => [n.id, n.rate]), [['t:a', 7]]);
  assert.deepEqual(out.groups!.map((n) => n.rate), [2]);
});

test('an answer that does not hold the brokers asked yet is drawn as it is', () => {
  const link = { kind: 'leader' as const, source: 't:a', target: 'r:a', rate: 3 };
  const d = { topics: [node('t:a', 'topic', 'a')], groups: [], links: [link], brokers: [node('r:a', 'rack', 'a')], broker_load: [broker(1), broker(2)] } as unknown as Flow;
  assert.equal(onBroker(d, ['1', '2']), d);
  const narrowed = { ...d, brokers: [node('b:1', 'broker', '1')], broker_load: [broker(1)] } as Flow;
  assert.equal(onBroker(narrowed, ['5', '6']), narrowed);
});

test('some brokers shown alone are not stretched over the drawing: their racks stand in the middle', () => {
  const some = { ...flow(3, 2, [broker(0), broker(3)]), unreduced: flow(3) } as Flow;
  const [rack] = brokersFrame(some, null, 1131, 545).racks;
  assert.ok(rack.h <= HEAD + 2 * 45, String(rack.h));
  assert.ok(rack.y > 100 && rack.y + rack.h < 445, String(rack.y));
});

test('the numbers under standing bars never touch, and those that matter keep theirs', () => {
  const bars = Array.from({ length: 32 }, (_, i) => ({ id: i + 1, at: i * 12.7, rank: i === 12 ? 3 : i === 13 ? 1 : 0 }));
  const wide = (id: number) => String(id).length * 7;
  const shown = numbered(bars, wide);
  assert.ok(shown.has(13) && !shown.has(14));
  const at = bars.filter((b) => shown.has(b.id));
  for (let i = 1; i < at.length; i++) assert.ok(at[i].at - at[i - 1].at >= (wide(at[i].id) + wide(at[i - 1].id)) / 2 + 4);
  assert.equal(numbered(bars.map((b) => ({ ...b, at: b.at * 3 })), wide).size, 32);
});

test('the totals of a rack are those of its node, floors when a rate is not measured; none for a rack without node', () => {
  const flow = { brokers: [{ id: 'r:par1-a', kind: 'rack', rate: 2841, read: 2869, replication: 1287, rate_partial: true }] } as unknown as Flow;
  assert.deepEqual(rackTotals(flow, 'par1-a'), { produced: 2841, read: 2869, copied: 1287, partial: true });
  assert.equal(rackTotals(flow, 'par1-b'), null);
  assert.equal(rackTotals(flow, ''), null);
});
