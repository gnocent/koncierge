import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { curveLines, inkOf, MEASURE_INKS, objectLine, paintOf } from '../src/lib/dashboardInk.ts';

const go = readFileSync(new URL('../../internal/dashboard/catalogue.go', import.meta.url), 'utf8');
const growth = /const TopicGrowth = "(\w+)"/.exec(go)![1];
const measures = [...go.slice(go.indexOf('var Measures')).matchAll(/\{Name: (?:"(\w+)"|TopicGrowth), Object/g)].map((m) => m[1] ?? growth);

test('every measure of the catalogue has its ink, and no other', () => {
  assert.ok(measures.length > 50);
  assert.deepEqual(Object.keys(MEASURE_INKS).sort(), [...measures].sort());
});

test('a time behind is amber from a minute, red from five, slate below', () => {
  assert.equal(inkOf('group_delay'), 'late');
  assert.equal(paintOf('late', 59).line, 'var(--rack-n)');
  assert.equal(paintOf('late', 60).line, 'var(--warn)');
  assert.equal(paintOf('late', 300).line, 'var(--bad)');
  assert.equal(paintOf('late').line, 'var(--rack-n)');
});

test('curves: the first in the ink of the measure, the others say nothing else', () => {
  const lines = curveLines('topic_rate', [{ name: 'a' }, { name: 'b' }, { name: 'c' }, { name: 'd' }]);
  assert.equal(lines[0], 'var(--series-1)');
  assert.equal(new Set(lines).size, 4);
  for (const l of lines.slice(1)) assert.doesNotMatch(l, /series-2|bad|warn|ok/);
});

test('racks keep the colours of the physical view', () => {
  assert.equal(objectLine('rack_in', 'b', 1, ['a', 'b']), 'var(--rack-2)');
  assert.deepEqual(curveLines('rack_in', [{ name: 'b' }, { name: 'a' }]), ['var(--rack-2)', 'var(--rack-1)']);
});
