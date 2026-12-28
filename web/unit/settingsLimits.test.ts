import assert from 'node:assert/strict';
import { test } from 'node:test';
import { changed, diskFacts, parts, span, type Limit, type LimitCluster } from '../src/pages/settings/limitsFacts.ts';
import { limitsAdvice } from '../src/pages/settings/adviceLimits.ts';

const limit = (over: Partial<Limit> = {}): Limit => ({
  key: 'disk_full', value: 0.85, unit: 'ratio', default: 0.85, past_unit: 'broker', rings: true, apply: 'hot',
  clusters: [
    { id: 'a', state: 'calm' },
    { id: 'b', state: 'past', objects: 2 },
    { id: 'c', state: 'unknown' },
    { id: 'd', state: 'past', objects: 6 },
  ],
  ...over,
});

test('a threshold parts its clusters: past, the fullest first, calm, not measured', () => {
  const p = parts(limit());
  assert.deepEqual(p.past.map((c) => c.id), ['d', 'b']);
  assert.equal(p.calm.length, 1);
  assert.deepEqual(p.unknown.map((c) => c.id), ['c']);
});

test('a length is said in the largest unit that holds it whole', () => {
  assert.deepEqual(span(2_592_000), { n: 30, unit: 'd' });
  assert.deepEqual(span(3600), { n: 1, unit: 'h' });
  assert.deepEqual(span(120), { n: 2, unit: 'min' });
  assert.deepEqual(span(90), { n: 90, unit: 's' });
});

test('a threshold is changed by its value or by a cluster of its own', () => {
  assert.equal(changed([limit()]), 0);
  assert.equal(changed([limit({ value: 0.8 })]), 1);
  assert.equal(changed([limit({ clusters: [{ id: 'a', state: 'calm', value: 0.7 }] })]), 1);
});

const say = (key: string, params: Record<string, string | number> = {}) => `${key} ${Object.values(params).join(' ')}`.trim();

test('the advice of the thresholds names what is past the one chosen; raising helps the disks only', () => {
  const overview = (seen: unknown) => ({ seen }) as never;
  assert.equal(limitsAdvice(overview(undefined), say), null);
  const disk = limitsAdvice(overview({ section: 'alerts', key: 'disk_full', cluster: 'prod', what: '6 brokers', limit: '85 %', others: 0 }), say)!;
  assert.equal(disk.niveau, 'ok');
  assert.equal(disk.conseils[0].texte, 'settingsLimits.advice.disk 6 brokers prod 85 % settingsLimits.advice.raise');
  const topics = limitsAdvice(overview({ section: 'alerts', key: 'producer_silent', cluster: 'prod', what: '2 topics', limit: '1 h', others: 1 }), say)!;
  assert.ok(!topics.conseils[0].texte.includes('raise'));
});

test('the advice of the teams names those nothing reaches', () => {
  const at = (mute: string[]) => limitsAdvice({ seen: { section: 'teams', mute } } as never, say);
  assert.equal(at([]), null);
  assert.equal(at(['A', 'B', 'C'])!.conseils[0].texte, 'settingsLimits.advice.mute A, B settingsLimits.and C');
  assert.equal(at(['A'])!.conseils[0].texte, 'settingsLimits.advice.mute.one A');
});

test('a cluster with an objective of its own is told with it; a total over several objectives names none', () => {
  const disk = (clusters: LimitCluster[]) => ({ key: 'disk_full', value: 0.85, default: 0.85, unit: 'ratio', past_unit: 'broker', rings: true, apply: 'hot', clusters }) as Limit;
  const one = diskFacts(disk([{ id: 'a', state: 'past', objects: 2 }, { id: 'b', state: 'calm' }]));
  assert.deepEqual(one, { shared: 85, over: 2, own: [], apart: false });
  const two = diskFacts(disk([{ id: 'a', state: 'past', objects: 2 }, { id: 'b', state: 'past', objects: 1, value: 0.7 }, { id: 'c', state: 'unknown', value: 0.6 }]));
  assert.deepEqual(two, { shared: undefined, over: 3, own: [{ id: 'b', pct: 70, objects: 1, unread: false }, { id: 'c', pct: 60, objects: 0, unread: true }], apart: true });
});

test('the others of the advice are not “likewise” when they are past another objective', () => {
  const say = (key: string) => key;
  const seen = { section: 'alerts', key: 'disk_full', cluster: 'a', what: '2 brokers', limit: '85 %', others: 1, apart: true };
  const a = limitsAdvice({ seen } as never, say as never, '', {} as never);
  assert.match(a!.conseils[0].texte, /settingsLimits\.advice\.others\.own\.one/);
});
