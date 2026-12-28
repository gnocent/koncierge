// Every verdict of the contract is said by the interface: its word, its sentence for an empty filter, its place in the order, in
// both languages. A verdict added to the server alone fails here. `npm run test:unit`.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import * as flow from '../src/lib/i18n/flow.ts';
import * as groups from '../src/lib/i18n/groups.ts';

type Cat = Record<string, string>;
const read = (path: string) => readFileSync(new URL(path, import.meta.url), 'utf8');
const list = (text: string, re: RegExp) => [...text.match(re)![1].matchAll(/\w+/g)].map((m) => m[0]);

// The contract lists them from the worst to the best.
const contract = list(read('../../internal/api/openapi/domains/groups.yaml'), /name: \{type: string, enum: \[(retention[^\]]*)\]/);
const source = read('../src/lib/verdict.ts');

test('the type and the list of the interface hold the verdicts of the contract, in its order', () => {
  assert.deepEqual(list(read('../src/lib/api/groups.ts'), /export type VerdictName =([^;]*);/), contract);
  assert.deepEqual(list(source, /VERDICTS: VerdictName\[\] = \[([^\]]*)\]/), contract);
});

test('every verdict has its word and its empty filter in both languages', () => {
  for (const lang of ['fr', 'en'] as const) {
    for (const name of contract) {
      assert.ok((groups[lang] as Cat)[`verdict.${name}`], `${lang} verdict.${name}`);
      assert.ok((flow[lang] as Cat)[`filter.none.verdict.${name}`], `${lang} filter.none.verdict.${name}`);
    }
  }
});

// The colour of a verdict is the level served for its group (lib/level.ts), not a table by name. What is listed by name is who is in trouble.
test('the proofs of an unsettled consumer group have their sentence in both languages', () => {
  for (const lang of ['fr', 'en'] as const) {
    for (const key of ['verdict.p.rebalancingOften', 'verdict.p.memberLagging', 'verdict.p.unread']) {
      for (const form of ['one', 'other']) assert.ok((groups[lang] as Cat)[`${key}.${form}`], `${lang} ${key}.${form}`);
    }
    for (const code of ['rebalancing_often', 'member_lagging']) assert.match(source, new RegExp(`case '${code}':`));
  }
});

test('the proof of an old unread message has its sentences in both languages', () => {
  for (const lang of ['fr', 'en'] as const) {
    for (const key of ['oldest', 'oldestShrinking', 'oldestShrinkingBase', 'oldestSteady', 'oldestSteadyBase']) {
      assert.ok((groups[lang] as Cat)[`verdict.p.${key}`], `${lang} verdict.p.${key}`);
    }
  }
  assert.match(source, /case 'oldest_unread':/);
});
