import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { LanesRead } from '../src/lib/api/chronicle';
import type { LaneWords } from '../src/pages/events/data.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { lanesData, operationName, signsOf } = await import('../src/pages/events/data.ts');

const words = {
  t: (k: string) => k,
  tn: (k: string, n: number) => `${k}:${n}`,
  tk: (_k: string, _p: unknown, own: string) => own,
} as unknown as LaneWords;

const H = 3_600_000;
const answer: LanesRead = {
  from: 0,
  to: 24 * H,
  step_ms: H,
  focus: { from: 10 * H, to: 12 * H, step_ms: 60_000 },
  gaps: [],
  events: {
    total: 5,
    severities: {},
    told: [],
    kinds: [
      { kind: 'brokers', total: 2, cells: [[H, 2, 0, 0, 1]] },
      { kind: 'groups', total: 3, cells: [[H, 3, 1, 1, 0]], inner: [[11 * H, 1, 0, 0, 0]] },
    ],
  },
  moment: { from: 10 * H, to: 12 * H, at: 11 * H, level: 'severe', kind: 'brokers', brokers: [7], episodes: [1], alerts: 1, still_open: 1 },
  alerts: [
    { id: 1, alert: 'broker_lost', kind: 'broker_lost', severity: 'severe', object: { kind: 'broker', name: '7' }, from: 11 * H },
    { id: 2, alert: 'rule_crossed:late', kind: 'rule_crossed', severity: 'warn', object: { kind: 'group', name: 'g' }, from: 11 * H, to: 12 * H, follows: { episode: 1, how: 'time' } },
    { id: 3, alert: 'disk_full', kind: 'disk_full', severity: 'warn', object: { kind: 'broker', name: '1' }, from: H },
  ],
  operations: [{ id: 's7-1', source: 'seen', state: 'done', from: 11 * H, to: 12 * H, brokers: [7] }],
};

test('the columns of the kinds add up, and what opened on the cause hangs from it', () => {
  const d = lanesData(answer, 24 * H, false, words);
  assert.deepEqual(d.lanes.events.cells, [{ at: H, step: H, n: 5, expected: 1, warn: 1, bad: 1 }]);
  assert.equal(d.lanes.events.inner?.[0].step, 60_000);
  assert.deepEqual(d.lanes.alerts.items.map((m) => m.tie), ['established', 'time', undefined]);
  assert.match(d.lanes.alerts.items[1].text, /^late/);
  assert.equal(d.lanes.operations.items[0].look, 'seen');
  assert.equal(d.focus?.title, 'broker 7');
});

test('a job has the name of the action it carries out, and a code without words is not written', () => {
  const asked: string[] = [];
  const name = (o: { source: string; kind?: string }) => operationName(o, { ...words, tk: ((k: string, _p: unknown, own: string) => (asked.push(k), own)) as never });
  assert.deepEqual([name({ source: 'job', kind: 'placement.move' }), name({ source: 'declared', kind: 'x' }), name({ source: 'seen' })], ['marks.kind.job', 'marks.kind.operation', 'evb.seen']);
  assert.deepEqual(asked, ['journal.action.placement.move', 'operation.kind.x']);
});

test('a reader is told the actions are closed, and keeps the annotations', () => {
  const d = lanesData({ ...answer, notes: [{ id: 4, cluster: 'c', author: 'a', text: 'x', from: H, to: H, created: H, updated: H, nature: 'note', scope: 'cluster', name: '', ref: '' }] }, 24 * H, false, words);
  assert.equal(d.lanes.gestures.total, null);
  assert.equal(d.lanes.gestures.why, 'evb.gestures.reserved');
  assert.equal(d.lanes.gestures.items.length, 1);
});

test('the legend names the signs the frieze draws, and no other', () => {
  const mark = { id: 'a', at: 1, tone: 'bad', text: 'a' } as const;
  const draw = (alerts: object[], gestures: object[]) => ({ lanes: { alerts: { items: alerts }, gestures: { items: gestures } } }) as never;
  assert.deepEqual(signsOf(draw([], []), undefined), []);
  assert.deepEqual(signsOf(draw([], [{ ...mark, note: true }]), { kind: 'brokers', at: 5 } as never), []);
  assert.deepEqual(signsOf(draw([{ ...mark, tie: 'time' }], [mark]), { kind: 'brokers', at: 5, partitions: 3 } as never), ['established', 'time', 'gesture']);
  assert.deepEqual(signsOf(draw([], []), { kind: 'brokers', at: 5, groups: ['g'] } as never), ['time']);
  // Without a cause on the screen nothing hangs from anything.
  assert.deepEqual(signsOf(draw([], []), { kind: 'span', partitions: 3, groups: ['g'] } as never), []);
});

test('the box of an alert stands on the row of its object, on the alerts when it has none', () => {
  const row = (object: { kind: string; name: string }) =>
    lanesData({ ...answer, moment: { from: 10 * H, to: 12 * H, at: 11 * H, level: 'warn', kind: 'alert', episodes: [9], alerts: 1, still_open: 1 }, alerts: [{ id: 9, alert: 'growing_lag', kind: 'growing_lag', severity: 'warn', object, from: 11 * H }] }, 24 * H, false, words).focus?.row;
  assert.equal(row({ kind: 'group', name: 'g' }), 'groups');
  assert.equal(row({ kind: 'machine', name: 'm' }), 'brokers');
  // No row for the topics in this answer, and a cluster has none at all.
  assert.equal(row({ kind: 'topic', name: 't' }), 'alerts');
  assert.equal(row({ kind: 'cluster', name: '' }), 'alerts');
  assert.equal(lanesData(answer, 24 * H, false, words).focus?.row, undefined);
});
