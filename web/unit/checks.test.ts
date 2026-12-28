// Unit tests of the line of the home and of the age of a reading: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { ageText, configLine, readingAge } from '../src/lib/checks.ts';
import { fr } from '../src/lib/i18n/checks.ts';
import type { MorningCluster } from '../src/lib/api/checks.ts';
import type { Tr } from '../src/lib/fleetSummary.ts';

const cat = fr as Record<string, string>;
const fill = (s: string, v: Record<string, string | number> = {}) => s.replace(/\{(\w+)\}/g, (_, k) => String(v[k]));
const tr: Tr = {
  t: (k, v) => fill(cat[k], v),
  tn: (k, n, v) => fill(cat[`${k}.${n <= 1 ? 'one' : 'other'}`], { ...v, n }),
};
const cluster = (state: MorningCluster['state'], config?: MorningCluster['config']): MorningCluster => ({ id: 'c', name: 'c', environment: '', state, config });

test('the age of a reading is taken on the answer, in words', () => {
  assert.equal(readingAge(10_000_000, 4_000_000), 6_000_000);
  assert.equal(readingAge(1, 5), 0, 'a reading never comes from the future');
  assert.equal(ageText(9 * 3_600_000, tr), '9 heures');
  assert.equal(ageText(60 * 3_600_000, tr), '2 jours');
  assert.equal(ageText(1000, tr), '1 minute');
  assert.equal(ageText(25 * 60_000, tr), '25 minutes');
});

test('the line of the home: an icon per finding up to 8, a number beyond, the gravest level first', () => {
  const at = 1_000_000_000;
  const l = configLine(cluster('ok', { at: at - 60_000, severe: 0, warn: 8, info: 9, unjudged: 0 }), at);
  assert.deepEqual(l.rows, [{ level: 'warn', count: 8, mode: 'icons' }, { level: 'info', count: 9, mode: 'number' }]);
  assert.equal(l.clear, false);
  assert.equal(l.stale, false);
  const calm = configLine(cluster('ok', { at, severe: 0, warn: 0, info: 0, unjudged: 0 }), at);
  assert.equal(calm.clear, true);
});

test('a card without finding is not « all judged » when checks were not judged, nor when nothing was read', () => {
  const at = 1_000_000_000;
  const part = configLine(cluster('ok', { at, severe: 0, warn: 0, info: 0, unjudged: 2 }), at);
  assert.equal(part.clear, false);
  assert.equal(part.unjudged, 2);
  const none = configLine(cluster('ok'), at);
  assert.equal(none.unread, true);
  assert.equal(none.clear, false);
  assert.equal(none.unjudged, 6);
});

test('the counts of a cluster that is lost, or of a reading long past, are an old reading with its age', () => {
  const at = 1_000_000_000;
  const lost = configLine(cluster('unreachable', { at: at - 9 * 3_600_000, severe: 1, warn: 0, info: 0, unjudged: 0 }), at);
  assert.equal(lost.stale, true);
  assert.equal(lost.ageMs, 9 * 3_600_000);
  assert.equal(configLine(cluster('ok', { at: at - 2 * 3_600_000, severe: 0, warn: 1, info: 0, unjudged: 0 }), at).stale, true);
});
