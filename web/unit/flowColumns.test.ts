// Unit tests of the two-column flow (topics, groups): `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { flowColumns, placeColumns } from '../src/lib/flowColumns.ts';
import type { Flow, FlowLink, FlowNode } from '../src/lib/api/flow.ts';

const node = (id: string, kind: FlowNode['kind'], rate: number): FlowNode => ({ id, kind, name: id.slice(2), count: 1, rate }) as FlowNode;
const link = (source: string, target: string, rate: number, x: Partial<FlowLink> = {}): FlowLink =>
  ({ source, target, kind: 'read', rate, lag: 0, state: '', pairs: 1, trouble: 0, ...x }) as FlowLink;
const flow = (x: Partial<Flow>) => ({ topics: null, groups: null, links: null, ...x }) as Flow;

test('two topics, three groups, one topic without reader', () => {
  const f = flow({
    topics: [node('t:a', 'topic', 10), node('t:b', 'topic', 5), node('t:idle', 'topic', 0)],
    groups: [node('g:x', 'group', 10), node('g:y', 'group', 4), node('g:z', 'group', 1)],
    links: [link('t:a', 'g:x', 10), link('t:a', 'g:y', 4, { state: 'warn' }), link('t:b', 'g:z', 1, { state: 'bad' }), link('t:b', 'g:y', 2, { state: 'ok' }), link('t:a', 't:b', 3, { kind: 'produced' })],
  });
  const c = flowColumns(f);
  assert.deepEqual(c.topics.map((n) => n.id), ['t:a', 't:b', 't:idle']);
  assert.equal(c.links.length, 4);
  assert.ok(c.links.every((l) => l.source.startsWith('t:') && l.target.startsWith('g:')));
  const p = placeColumns(c, 300, 0, 200);
  assert.equal(p.nodes.length, 6);
  assert.equal(p.ribbons.length, 4);
  const w = (s: string, t: string) => p.ribbons.find((r) => r.source === s && r.target === t)?.width as number;
  assert.ok(w('t:a', 'g:x') > w('t:a', 'g:y'));
  assert.ok(p.nodes.every((n) => n.y + n.h <= 300.001));
});

test('a link through the middle stage shares its rate between its topics; the worst state wins', () => {
  const c = flowColumns(
    flow({
      topics: [node('t:a', 'topic', 1), node('t:b', 'topic', 1)],
      groups: [node('g:x', 'group', 1)],
      links: [link('b:1', 'g:x', 8, { topics: ['t:a', 't:b'], state: 'warn' }), link('t:a', 'g:x', 2, { state: 'bad' })],
    }),
  );
  const ab = (id: string) => c.links.find((l) => l.source === id);
  assert.equal(ab('t:b')?.rate, 4);
  assert.equal(ab('t:a')?.rate, 6);
  assert.equal(ab('t:a')?.state, 'bad');
});

test('an empty flow gives empty columns and no ribbon', () => {
  const c = flowColumns(flow({}));
  assert.deepEqual(c, { topics: [], groups: [], links: [] });
  const p = placeColumns(c, 100, 0, 100);
  assert.deepEqual(p, { nodes: [], ribbons: [] });
});

test('the nodes never go past the height given, and fill it when few', () => {
  const ts = Array.from({ length: 10 }, (_, i) => node(`t:${i}`, 'topic', 10 - i));
  const gs = Array.from({ length: 6 }, (_, i) => node(`g:${i}`, 'group', 6 - i));
  const links = ts.map((t, i) => link(t.id, gs[i % 6].id, t.rate));
  const p = placeColumns(flowColumns(flow({ topics: ts, groups: gs, links })), 200, 0, 100);
  for (const side of ['topic', 'group']) {
    const col = p.nodes.filter((n) => n.side === side);
    const last = col[col.length - 1];
    assert.ok(last.y + last.h <= 200.001, `${side} ends at ${last.y + last.h}`);
  }
  const q = placeColumns(flowColumns(flow({ topics: [node('t:a', 'topic', 5), node('t:b', 'topic', 5)], groups: [node('g:x', 'group', 10)], links: [link('t:a', 'g:x', 5), link('t:b', 'g:x', 5)] })), 500, 0, 100);
  const top = q.nodes.filter((n) => n.side === 'topic');
  const end = top[top.length - 1];
  assert.ok(end.y + end.h > 450 && end.y + end.h <= 500.001);
});

test('label column widens to the longest figures within 35 %, figures and legend shrink to fit', async () => {
  const { labelColumn, fitFigure, legendLevel } = await import('../src/lib/flowColumns.ts');
  assert.equal(labelColumn(1000, []), 200);
  assert.equal(labelColumn(500, []), 120);
  const long = 'retard 43 270 msg · 24 min';
  assert.ok(labelColumn(600, [long]) > 120);
  assert.ok(labelColumn(300, [long]) === 120);
  assert.equal(fitFigure(long, 'retard 43 270 msg', 400), long);
  assert.equal(fitFigure(long, 'retard 43 270 msg', 130), 'retard 43 270 msg');
  assert.ok(fitFigure(long, 'retard 43 270 msg', 60).endsWith('…'));
  const words = ['faible', 'avertissement', 'critique'];
  assert.equal(legendLevel(900, 'épaisseur = débit lu (msg/s) · couleur = retard du groupe :', words), 0);
  assert.equal(legendLevel(340, 'épaisseur = débit lu (msg/s) · couleur = retard du groupe :', words), 1);
  assert.equal(legendLevel(100, 'épaisseur = débit lu (msg/s) · couleur = retard du groupe :', words), 2);
});

test('planLabels: a full column spreads its labels, keeps the biggest nodes and counts the others', async () => {
  const { planLabels } = await import('../src/lib/flowColumns.ts');
  const nodes = Array.from({ length: 40 }, (_, i) => ({ node: node(`t:${i}`, 'topic', 1), side: 'topic' as const, y: i * 3, h: i === 7 ? 9 : 1 }));
  const p = planLabels(nodes, (n) => n.y + n.h / 2, 120);
  const ys = [...p.y.values()].sort((a, b) => a - b);
  assert.ok(p.more > 0 && p.more + p.y.size === 40);
  assert.ok(p.y.has('t:7'));
  for (let i = 1; i < ys.length; i++) assert.ok(ys[i] - ys[i - 1] >= 12 - 1e-9);
  assert.ok(ys[0] >= 6 && ys[ys.length - 1] <= p.moreY - 12 + 1e-9 && p.moreY <= 114);
});

test('planLabels: a column that fits keeps every label', async () => {
  const { planLabels } = await import('../src/lib/flowColumns.ts');
  const nodes = [0, 1, 2].map((i) => ({ node: node(`t:${i}`, 'topic', 1), side: 'topic' as const, y: i * 40, h: 20 }));
  const p = planLabels(nodes, (n) => n.y + n.h / 2, 200);
  assert.equal(p.more, 0);
  assert.equal(p.y.size, 3);
});

test('a tiny ribbon next to a big one keeps 4 px, and a node is its bar plus its ribbons', () => {
  const f = flow({
    topics: [node('t:a', 'topic', 1000), node('t:b', 'topic', 1)],
    groups: [node('g:x', 'group', 1000), node('g:y', 'group', 1)],
    links: [link('t:a', 'g:x', 1000), link('t:a', 'g:y', 1), link('t:b', 'g:x', 2), link('t:b', 'g:y', 0)],
  });
  const p = placeColumns(flowColumns(f), 300, 0, 200);
  const w = (s: string, t: string) => p.ribbons.find((r) => r.source === s && r.target === t)?.width as number;
  assert.ok(w('t:a', 'g:y') >= 4 - 1e-9 && w('t:b', 'g:y') >= 4 - 1e-9);
  assert.ok(w('t:a', 'g:x') > w('t:b', 'g:x') && w('t:b', 'g:x') >= w('t:a', 'g:y'), 'the order of the thicknesses is kept');
  for (const n of p.nodes) {
    const mine = p.ribbons.filter((r) => (n.side === 'topic' ? r.source : r.target) === n.node.id).reduce((s, r) => s + r.width, 0);
    const bar = n.h - mine;
    assert.ok(bar >= 1 - 1e-9 && bar <= 6 + 1e-9, `${n.node.id}: bar ${bar}`);
  }
  assert.ok(p.nodes.every((n) => n.y + n.h <= 300 + 1e-6));
});

test('little room and many ribbons: the floor shrinks and nothing goes past the height', () => {
  const ts = Array.from({ length: 6 }, (_, i) => node(`t:${i}`, 'topic', 100 - i));
  const gs = Array.from({ length: 6 }, (_, i) => node(`g:${i}`, 'group', 50 - i));
  const links = ts.flatMap((t, i) => gs.map((g, j) => link(t.id, g.id, i === 0 && j === 0 ? 5000 : 1 + j)));
  for (const height of [60, 100, 160]) {
    const p = placeColumns(flowColumns(flow({ topics: ts, groups: gs, links })), height, 0, 200);
    assert.equal(p.ribbons.length, 36);
    assert.ok(p.ribbons.every((r) => r.width > 0));
    for (const side of ['topic', 'group']) {
      const col = p.nodes.filter((n) => n.side === side);
      const last = col[col.length - 1];
      assert.ok(last.y + last.h <= height + 1e-6, `${side} at ${height}: ${last.y + last.h}`);
    }
  }
});

test('legend: a fourth pastille « à l\'arrêt » only when a group of the flow is stopped', async () => {
  const { groupStopped, legendChips, legendLevel } = await import('../src/lib/flowColumns.ts');
  const words = ['faible', 'avertissement', 'critique'];
  const live = { ...node('g:a', 'group', 5), group_state: 'Stable', members: 3 };
  const empty = { ...node('g:b', 'group', 0), group_state: 'Empty' };
  const noMember = { ...node('g:c', 'group', 0), group_state: 'PreparingRebalance' };
  assert.equal(groupStopped(live), false);
  assert.equal(groupStopped(empty), true);
  assert.equal(groupStopped(noMember), true);
  assert.equal(groupStopped({ ...node('g:d', 'group', 0), group_state: 'Dead', members: 2 }), true);
  assert.equal(groupStopped(node('f:x', 'group', 0)), false); // no state of Kafka: not said stopped
  assert.deepEqual(legendChips(words, "à l'arrêt", [live]), words);
  assert.deepEqual(legendChips(words, "à l'arrêt", [live, empty]), [...words, "à l'arrêt"]);
  const text = 'épaisseur = débit lu (msg/s) · couleur = retard du groupe :';
  assert.ok(legendLevel(400, text, [...words, "à l'arrêt"]) >= legendLevel(400, text, words));
  assert.equal(legendLevel(900, text, [...words, "à l'arrêt"]), 0);
});
