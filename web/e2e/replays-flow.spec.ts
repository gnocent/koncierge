import { test, expect } from '@playwright/test';
import { advance, jobLevel, replaysFiltered, replaysFlowOf, targetKey, worstLevel } from '../src/lib/replaysFlow';
import type { ReplayJob } from '../src/lib/api';

// v34 E3a.1: the flow of the replays, outside the browser (pure function).
const job = (id: number, o: Partial<ReplayJob> = {}): ReplayJob => ({
  id,
  cluster: 'demo',
  actor: 'claire',
  source: 'orders',
  target: 'orders.again',
  spec: { keep_partitions: true },
  state: 'running',
  created: 0,
  updated: 0,
  partitions: 4,
  partitions_done: 1,
  messages: 1000,
  bytes: 0,
  done_messages: 400,
  done_bytes: 0,
  lost: 0,
  ...o,
});

test.describe('the flow of the replays', () => {
  test('nothing: three empty columns, no ribbon', () => {
    expect(replaysFlowOf([])).toEqual({ sources: [], jobs: [], targets: [], links: [] });
  });
  test('two ribbons for each replay: to replay from the source, produced on the target', () => {
    const f = replaysFlowOf([job(7)]);
    expect(f.sources.map((n) => n.id)).toEqual(['s:orders']);
    expect(f.jobs.map((n) => n.id)).toEqual(['j:7']);
    expect(f.targets.map((n) => n.id)).toEqual(['t:|orders.again']);
    expect(f.links.map((l) => [l.kind, l.source, l.target, l.messages])).toEqual([
      ['plan', 's:orders', 'j:7', 1000],
      ['made', 'j:7', 't:|orders.again', 400],
    ]);
    expect(advance(f.jobs[0])).toBe(40);
  });
  test('replays of one topic share its node, and the sums are those of its replays', () => {
    const f = replaysFlowOf([job(1), job(2, { target: 'orders.audit', messages: 500, done_messages: 500, state: 'done' })]);
    expect(f.sources).toHaveLength(1);
    expect(f.sources[0]).toMatchObject({ jobs: [1, 2], messages: 1500, done: 900 });
    expect(f.targets.map((n) => n.name)).toEqual(['orders.again', 'orders.audit']);
  });
  test('the cluster of the target is in its key: the same topic on two clusters is two nodes', () => {
    const f = replaysFlowOf([job(1, { target: 'orders' }), job(2, { target: 'orders', target_cluster: 'recette' })]);
    expect(f.targets.map((n) => n.id)).toEqual(['t:|orders', 't:recette|orders']);
    expect(f.targets[1].cluster).toBe('recette');
    expect(targetKey(job(2, { target: 'orders', target_cluster: 'recette' }))).toBe('recette|orders');
  });
  test('a topic that is the source of one replay and the target of another is two nodes, one for each column', () => {
    const f = replaysFlowOf([job(1, { source: 'a', target: 'b' }), job(2, { source: 'b', target: 'c' })]);
    expect(f.sources.map((n) => n.id)).toEqual(['s:a', 's:b']);
    expect(f.targets.map((n) => n.id)).toEqual(['t:|b', 't:|c']);
  });
  test('the level: an error stops, a pause or lost offsets warn, a cancel is muted', () => {
    expect(jobLevel(job(1))).toBe('ok');
    expect(jobLevel(job(1, { state: 'paused', reason: 'error:TOPIC_AUTHORIZATION_FAILED' }))).toBe('bad');
    expect(jobLevel(job(1, { state: 'paused', reason: 'operator' }))).toBe('warn');
    expect(jobLevel(job(1, { state: 'done', lost: 312 }))).toBe('warn');
    expect(jobLevel(job(1, { state: 'cancelled', lost: 5 }))).toBe('mute');
    expect(worstLevel(['ok', 'bad', 'warn'])).toBe('bad');
    expect(worstLevel(['mute', 'mute'])).toBe('mute');
    expect(worstLevel(['mute', 'ok'])).toBe('ok');
    const f = replaysFlowOf([job(1, { state: 'paused', reason: 'operator' }), job(2)]);
    expect(f.sources[0].level).toBe('warn');
  });
  test('a replay with nothing to replay is whole; the share never goes over 100', () => {
    expect(advance({ messages: 0, done: 0 })).toBe(100);
    expect(advance({ messages: 10, done: 12 })).toBe(100);
  });
  test('the filters: states, who launched, where it goes; none chosen lets all through', () => {
    const l = [job(1), job(2, { state: 'paused', actor: 'marc' }), job(3, { state: 'done', target_cluster: 'recette' })];
    const ids = (x: ReplayJob[]) => x.map((j) => j.id);
    expect(ids(replaysFiltered(l, {}, 'claire'))).toEqual([1, 2, 3]);
    expect(ids(replaysFiltered(l, { states: ['paused', 'done'] }, 'claire'))).toEqual([2, 3]);
    expect(ids(replaysFiltered(l, { who: ['mine'] }, 'claire'))).toEqual([1, 3]);
    expect(ids(replaysFiltered(l, { who: ['others'] }, 'claire'))).toEqual([2]);
    expect(ids(replaysFiltered(l, { where: ['elsewhere'] }, 'claire'))).toEqual([3]);
    expect(ids(replaysFiltered(l, { where: ['here'], states: ['running'] }, 'claire'))).toEqual([1]);
  });
});
