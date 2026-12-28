// The parts of the form of a cluster: `npm run test:unit`.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { FORM_PARTS, REST_PARTS } from '../src/pages/settings/facts.ts';

const source = readFileSync(new URL('../src/lib/clusterForm.ts', import.meta.url), 'utf8');
const known = source.slice(source.indexOf('export const CLUSTER_KNOWN'), source.indexOf('/** The families of'));
// The client TLS of the three REST APIs is spread from a function: their parents stand for them.
const keys = [...known.matchAll(/'\[\]\.([^']+)'|clientTls\('\[\]\.([^']+)'\)/g)].map((m) => m[1] ?? m[2]);

test('every key the form knows stands in one part of it, and one only', () => {
  assert.ok(keys.length > 40);
  for (const key of keys) {
    const held = Object.entries(FORM_PARTS).filter(([, under]) => under.some((u) => key === u || key.startsWith(`${u}.`) || key.startsWith(`${u}[]`)));
    assert.equal(held.length, 1, key);
  }
});

test('the rest to open comes in the order of the mockup, identity apart from the connection', () => {
  assert.deepEqual(REST_PARTS, ['identity', 'connection', 'agents', 'registry', 'connect']);
});
