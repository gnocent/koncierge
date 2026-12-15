import { test, expect } from '@playwright/test';
import type { Flow, FlowLink, FlowNode } from '../src/lib/api/flow';
import { PARTS_MAX, around, calqueWeights, linkKey, linkState, panelOf, shortcutOf, topicFlowColumns, type PanelCtx } from '../src/lib/topics/flow';

// v34 D2 (b20): the columns and the links of S-1 "Qui écrit, qui lit" of a topic, outside the browser (pure functions).
const node = (id: string, kind: FlowNode['kind'], name: string, rate = 0, o: Partial<FlowNode> = {}): FlowNode => ({ id, kind, name, count: 1, rate, pairs: 0, trouble: 0, readers: 0, ...o });
const link = (source: string, target: string, kind: FlowLink['kind'], rate: number, o: Partial<FlowLink> = {}): FlowLink => ({ source, target, kind, rate, lag: 0, state: '', pairs: 0, trouble: 0, ...o });

/** The answer of `flow?topic=orders`: `n` partitions, the given measured rates (evenly when absent), the groups reading each partition. */
function answer(n: number, rates: number[] | null, groups: Record<string, { state?: 'ok' | 'warn' | 'bad'; rate: number }>, o: Partial<Flow> = {}): Flow {
  const total = rates ? rates.reduce((a, b) => a + b, 0) : 100;
  const share = (i: number) => (rates ? rates[i] : total / n);
  const parts = Array.from({ length: n }, (_, i) => node(`pa:orders/${i}`, 'partition', String(i), share(i)));
  const links: FlowLink[] = [link('p:t:orders', 't:orders', 'produced', total), ...parts.map((p, i) => link('t:orders', p.id, 'partition', share(i)))];
  for (const [g, v] of Object.entries(groups))
    parts.forEach((p, i) => links.push(link(p.id, `g:${g}`, 'read', (v.rate * share(i)) / total, { state: v.state ?? 'ok', lag: 10, delay: i })));
  return {
    level: 'topic',
    name: 'orders',
    view: 'logical',
    producers: [node('p:t:orders', 'producers', 'orders', total, { uncounted: true })],
    scope: null,
    topics: [node('t:orders', 'topic', 'orders', total, { partitions: n })],
    brokers: parts,
    members: null,
    groups: Object.entries(groups).map(([g, v]) => node(`g:${g}`, 'group', g, v.rate, { state: v.state })),
    links,
    topics_total: 1,
    brokers_total: 3,
    groups_total: Object.keys(groups).length,
    replication: 0,
    rack_aware: false,
    copies: { leader: 0, rack: 0, rack_any: 0, cross_rack: 0 },
    producer_window: 300,
    ...o,
  } as Flow;
}

test.describe('the columns of S-1', () => {
  test('up to PARTS_MAX partitions the middle column draws them, in numeric order, and the producer link is split by their measured rates', () => {
    const rates = [10, 30, 60, 0];
    const c = topicFlowColumns(answer(4, rates, { billing: { rate: 50 } }))!;
    expect(c.folded).toBe(false);
    expect(c.middle.map((n) => n.name)).toEqual(['0', '1', '2', '3']);
    const prod = c.links.filter((l) => l.kind === 'produced');
    expect(prod.map((l) => l.rate)).toEqual([10, 30, 60, 0]);
    expect(prod.every((l) => l.prorata)).toBe(true);
    expect(prod[3].stopped).toBe(true);
    expect(Math.max(...c.links.map((l) => l.weight))).toBe(1);
  });
  test('without a measured partition the share is even; partitions sort as numbers, not as text', () => {
    // Partitions named up to 11 whatever PARTS_MAX is (6 since 0.38, 12 before): as text, 10 and 11 would come before 6.
    const a = answer(PARTS_MAX, null, { a: { rate: 12 } });
    a.brokers = a.brokers!.map((n, i) => ({ ...n, name: String(i + 12 - PARTS_MAX) }));
    const c = topicFlowColumns(a)!;
    expect(c.middle.map((n) => n.name).slice(-2)).toEqual(['10', '11']);
    const prod = c.links.filter((l) => l.kind === 'produced');
    expect(prod).toHaveLength(PARTS_MAX);
    expect(new Set(prod.map((l) => l.rate)).size).toBe(1);
    const reads = c.links.filter((l) => l.kind === 'read');
    expect(reads.reduce((s, l) => s + l.rate, 0)).toBeCloseTo(12);
  });
  test('beyond PARTS_MAX partitions the topic node stands in the middle, producers write to it and the reads are added up by group', () => {
    const c = topicFlowColumns(answer(PARTS_MAX + 1, null, { a: { rate: 13, state: 'ok' }, b: { rate: 26, state: 'bad' } }))!;
    expect(c.folded).toBe(true);
    expect(c.partitions).toBe(PARTS_MAX + 1);
    expect(c.middle.map((n) => [n.id, n.kind, n.partitions])).toEqual([['t:orders', 'topic', PARTS_MAX + 1]]);
    expect(c.links.map((l) => `${l.source}>${l.target}`).sort()).toEqual(['p:t:orders>t:orders', 't:orders>g:a', 't:orders>g:b']);
    expect(c.links.some((l) => l.prorata)).toBe(false);
    const b = c.links.find((l) => l.target === 'g:b')!;
    expect(b.rate).toBeCloseTo(26);
    expect(b.state).toBe('bad');
    expect(b.lag).toBe(10 * (PARTS_MAX + 1));
    expect(b.delay).toBe(PARTS_MAX);
  });
  test('the groups in trouble come first, then the busiest', () => {
    const c = topicFlowColumns(answer(2, null, { calm: { rate: 90 }, slow: { rate: 5, state: 'warn' }, stuck: { rate: 1, state: 'bad' }, busy: { rate: 40 } }))!;
    expect(c.groups.map((g) => g.name)).toEqual(['stuck', 'slow', 'calm', 'busy']);
  });
  test('the curves of the nodes are given by id, the producers taking those of the topic', () => {
    const cells = [1, null, 3];
    const c = topicFlowColumns(
      answer(2, null, { a: { rate: 5 } }, { series_from: 1000, series_step: 60, produced_series: { 't:orders': { cells }, 'pa:orders/1': { na: 'old' } }, read_series: { 'g:a': { cells: [2, 2, 2] } }, lag_series: { 'g:a': { cells: [0, 1, 2] } } }),
    )!;
    expect([c.from, c.step]).toEqual([1000, 60]);
    expect(c.producers[0].series.produced?.cells).toEqual(cells);
    expect(c.middle[1].series.produced?.na).toBe('old');
    expect(c.middle[0].series.produced).toBeUndefined();
    expect(c.groups[0].series.read?.cells).toEqual([2, 2, 2]);
    expect(c.groups[0].series.lag?.cells).toEqual([0, 1, 2]);
    expect(topicFlowColumns(answer(2, null, { a: { rate: 5 } }, { series_unavailable: true }))!.seriesUnavailable).toBe(true);
  });
  test('nothing flows: no answer, another level, the physical view or no link give no columns', () => {
    expect(topicFlowColumns(null)).toBeNull();
    expect(topicFlowColumns(answer(2, null, {}, { level: 'topics' }))).toBeNull();
    expect(topicFlowColumns(answer(2, null, {}, { view: 'physical' }))).toBeNull();
    expect(topicFlowColumns(answer(2, null, {}, { links: [] }))).toBeNull();
  });
});

test.describe('the layers, the state of the links and the chosen node', () => {
  const c = () => topicFlowColumns(answer(3, [10, 30, 60], { fast: { rate: 80 }, slow: { rate: 20, state: 'warn' } }, { series_from: 1000, series_step: 60, read_series: { 'g:slow': { cells: [1, 2] } }, lag_series: { 'g:slow': { cells: [3, 4] } }, produced_series: { 'pa:orders/0': { cells: [5, 6] } } }))!;
  test('a link is stopped, approached, or has the state of its pairs; a stopped one comes first', () => {
    expect(linkState({ stopped: true, approx: true, state: 'bad' })).toBe('stopped');
    expect(linkState({ stopped: false, approx: true, state: 'bad' })).toBe('approx');
    expect(linkState({ stopped: false, approx: false, state: 'warn' })).toBe('warn');
    expect(linkState({ stopped: false, approx: false, state: '' })).toBe('ok');
  });
  test('the layer of the lag widens the ribbons by their lag, that of the messages by their rate', () => {
    const cols = c();
    const lag = calqueWeights(cols, 'lag');
    const msg = calqueWeights(cols, 'messages');
    for (const l of cols.links) {
      expect(msg.get(linkKey(l))).toBe(l.weight);
      expect(lag.get(linkKey(l))).toBe(l.kind === 'read' ? 1 : 0);
    }
  });
  test('around lights the path of a node up to the producers and down to the groups, and nothing beside', () => {
    const cols = c();
    const g = around(cols, 'g:slow');
    expect([...g.nodes].sort()).toEqual(['g:slow', 'p:t:orders', 'pa:orders/0', 'pa:orders/1', 'pa:orders/2'].sort());
    expect(g.links.has('pa:orders/1>g:fast')).toBe(false);
    const p = around(cols, 'pa:orders/1');
    expect([...p.nodes].sort()).toEqual(['g:fast', 'g:slow', 'p:t:orders', 'pa:orders/1']);
    expect(p.links.has('pa:orders/0>g:slow')).toBe(false);
    expect(p.links.has('p:t:orders>pa:orders/1')).toBe(true);
    expect([...around(cols, 'nobody').links]).toEqual([]);
  });
  test('the panel of a group has its lag then its read curve, that of a partition its produced curve; the ways out lead to the group and to the topic', () => {
    const cols = c();
    const ctx: PanelCtx = { href: (p, e) => p + (e ? '?' + new URLSearchParams(e as Record<string, string>) : ''), t: (k, v) => k + (v ? JSON.stringify(v) : ''), rate: (v) => `${v}/s`, lag: (v) => `${v} msg` };
    const slow = panelOf(cols.groups.find((n) => n.id === 'g:slow')!, cols, ctx);
    expect(slow.title).toBe('slow');
    expect(slow.curves.map((x) => [x.key, x.cells, x.from, x.step])).toEqual([['lag', [3, 4], 1000, 60], ['read', [1, 2], 1000, 60]]);
    expect(slow.exits.map((x) => x.href)).toEqual(['/g/slow', '/g/slow?view=topics']);
    const part = panelOf(cols.middle[0], cols, ctx);
    expect(part.title).toBe('donnees.flow.partName{"name":"0"}');
    expect(part.curves.map((x) => x.key)).toEqual(['produced']);
    expect(part.exits.map((x) => x.href)).toEqual(['/t/orders?tab=activity&view=curves&partition=0', '/messages?topic=orders&partition=0']);
    expect(part.node.id).toBe('pa:orders/0');
    expect(shortcutOf(cols.producers[0])).toEqual({ key: 'topic', path: '/t/orders' });
    expect(shortcutOf(cols.groups[0])).toEqual({ key: 'group', path: `/g/${cols.groups[0].name}` });
    expect(panelOf(cols.middle[1], { ...cols, from: undefined }, ctx).curves).toEqual([]);
  });
});
