import { test, expect } from '@playwright/test';
import { connectFigures, silentClusters } from '../src/lib/connectSummary';
import { connectTile, middleCut } from '../src/lib/connectTiles';
import { connectWorkers } from '../src/lib/connectWorkers';

// v34 C4b.2: the figures of the strip of the list of Connect, outside the browser (pure function, the list alone).
const up = { reachable: true };
const down = { reachable: false };
const counts = { ALL: 10, FAILED: 2, PAUSED: 1, RUNNING: 6, OTHER: 1 };
const by = (list: Parameters<typeof connectFigures>[0]) => Object.fromEntries(connectFigures(list).map((f) => [f.id, f]));

test.describe('the figures of the list of Connect', () => {
  test('six tiles in order, the counts and the parts of the total', () => {
    const f = connectFigures({ counts, clusters: [up, down] });
    expect(f.map((x) => x.id)).toEqual(['clusters', 'total', 'failed', 'paused', 'running', 'other']);
    const m = by({ counts, clusters: [up, down] });
    expect([m.clusters.value, m.clusters.down, m.total.value]).toEqual([2, 1, 10]);
    expect([m.failed.value, m.failed.share, m.failed.state]).toEqual([2, 20, 'FAILED']);
    expect([m.paused.share, m.running.share, m.other.share]).toEqual([10, 60, 10]);
    expect(m.clusters.share).toBeUndefined();
    expect(m.total.state).toBeUndefined();
  });
  test('the level says the trouble: failures and silent clusters are bad, a pause is a warning, calm is ok', () => {
    const m = by({ counts, clusters: [up, down] });
    expect([m.clusters.niveau, m.failed.niveau, m.paused.niveau, m.running.niveau, m.other.niveau, m.total.niveau]).toEqual(['bad', 'bad', 'warn', 'ok', 'warn', 'ok']);
    const calm = by({ counts: { ALL: 3, RUNNING: 3 }, clusters: [up] });
    expect([calm.clusters.niveau, calm.failed.niveau, calm.paused.niveau, calm.other.niveau]).toEqual(['ok', 'ok', 'ok', 'ok']);
  });
  test('no connector, no cluster: no part, a mute level, no division by zero', () => {
    const m = by({ counts: {}, clusters: [] });
    expect([m.clusters.niveau, m.total.niveau, m.running.niveau]).toEqual(['mute', 'mute', 'mute']);
    expect(m.failed.share).toBeUndefined();
    expect(m.total.value).toBe(0);
  });
  test('a cluster never read is not counted as silent', () => {
    expect(silentClusters([up, down, { reachable: false, reading: true }])).toEqual([down]);
  });
  test('the total is the sum of the states when the list does not give it', () => {
    expect(by({ counts: { FAILED: 1, RUNNING: 2 }, clusters: [up] }).total.value).toBe(3);
  });
});

// v34 C4b.10: what a tile of a connector shows, outside the browser (pure function, the connector of the list alone).
test.describe('the tile of a connector', () => {
  const item = (health: string, task_states: Record<string, number>, name = 'orders-source') => ({ name, type: 'source' as const, health: health as 'FAILED', task_states });
  test('the level follows the health: failed is bad, running is ok, the rest a warning', () => {
    expect([item('FAILED', {}), item('RUNNING', {}), item('PAUSED', {}), item('OTHER', {})].map((c) => connectTile(c).niveau)).toEqual(['bad', 'ok', 'warn', 'warn']);
  });
  test('the segments carry the tasks by state, the trouble first, without the empty states', () => {
    const t = connectTile(item('FAILED', { RUNNING: 2, PAUSED: 0, FAILED: 1, ODD: 3, UNASSIGNED: 1 }));
    expect(t.segments).toEqual([{ state: 'FAILED', count: 1 }, { state: 'UNASSIGNED', count: 1 }, { state: 'RUNNING', count: 2 }, { state: 'ODD', count: 3 }]);
    expect(connectTile(item('OTHER', {})).segments).toEqual([]);
  });
  test('the type is kept, and a long name is cut in the middle so that its end stays', () => {
    expect(connectTile({ ...item('RUNNING', {}), type: 'sink' }).type).toBe('sink');
    expect(connectTile(item('RUNNING', {})).name).toEqual({ text: 'orders-source', cut: false });
    const long = 'clickstream-archive-eu-west-3-s3-sink-v12';
    const cut = middleCut(long, 15);
    expect(cut.cut).toBe(true);
    expect([...cut.text].length).toBe(15);
    expect(cut.text.startsWith('clickst')).toBe(true);
    expect(cut.text.endsWith('ink-v12')).toBe(true);
    expect(cut.text).toContain('…');
    expect(middleCut('abcdef', 6)).toEqual({ text: 'abcdef', cut: false });
  });
});

test.describe('the columns of « Par worker »', () => {
  const w = (id: string, tasks: Record<string, number>, held: { name: string; tasks?: Record<string, number> }[] = [], extra: { connectors?: number; held_more?: number } = {}) => ({ id, tasks, connectors: extra.connectors ?? held.length, held, held_more: extra.held_more });

  test('one column per worker: tasks by state (trouble first), share of the load, gap to the busiest', () => {
    const cols = connectWorkers([w('b:8083', { RUNNING: 3, FAILED: 1 }), w('a:8083', { RUNNING: 4 }), w('c:8083', { RUNNING: 2, PAUSED: 0 })]);
    expect(cols.map((c) => c.id)).toEqual(['a:8083', 'b:8083', 'c:8083']);
    const b = cols[1];
    expect(b.segments).toEqual([{ state: 'FAILED', count: 1 }, { state: 'RUNNING', count: 3 }]);
    expect(b.tasks).toBe(4);
    expect(cols.map((c) => c.share)).toEqual([0.4, 0.4, 0.2]);
    expect(cols.map((c) => c.gap)).toEqual([0, 0, 2]);
  });

  test('a worker without task: share 0, no connector, no segment', () => {
    const [busy, idle] = connectWorkers([w('idle:1', {}), w('busy:1', { RUNNING: 2 }, [{ name: 'x', tasks: { RUNNING: 2 } }])]);
    expect(idle.share).toBe(0);
    expect(idle.held).toEqual([]);
    expect(idle.more).toBe(0);
    expect(idle.segments).toEqual([]);
    expect(idle.gap).toBe(2);
    expect(busy.share).toBe(1);
  });

  test('a cluster without worker, a total of zero, equal loads', () => {
    expect(connectWorkers([])).toEqual([]);
    const zero = connectWorkers([w('a:1', {}), w('b:1', {})]);
    expect(zero.every((c) => c.share === 0 && c.gap === 0 && Number.isFinite(c.share))).toBe(true);
    const equal = connectWorkers([w('a:1', { RUNNING: 3 }), w('b:1', { RUNNING: 3 })]);
    expect(equal.map((c) => c.gap)).toEqual([0, 0]);
    expect(equal.map((c) => c.share)).toEqual([0.5, 0.5]);
  });

  test('more than 20 connectors: the first 20 by name are kept, the others are counted', () => {
    const held = Array.from({ length: 23 }, (_, i) => ({ name: `conn-${String(22 - i).padStart(2, '0')}`, tasks: { RUNNING: 1 } }));
    const [c] = connectWorkers([w('a:1', { RUNNING: 23 }, held)]);
    expect(c.held).toHaveLength(20);
    expect(c.held[0].name).toBe('conn-00');
    expect(c.held[19].name).toBe('conn-19');
    expect(c.more).toBe(3);
    // The route already cut at 20: the rest comes from held_more.
    const [d] = connectWorkers([w('a:1', { RUNNING: 30 }, held.slice(0, 20), { connectors: 30, held_more: 10 })]);
    expect(d.held).toHaveLength(20);
    expect(d.more).toBe(10);
  });
});
