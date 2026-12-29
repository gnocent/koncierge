// The words of the shipped rules, one of each for every kind of the catalogue and every language: `npm run test:unit`.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import type { RuleStateName } from '../src/lib/api/alerts.ts';
import * as board from '../src/lib/i18n/rulesBoard.ts';
import { counted, familySays, goodKey, pillKey, ringsKey } from '../src/pages/alerts/rules/words.ts';

// The catalogue of the server: the problems of rules/shipped.go and the thresholds of rules/shipped_thresholds.go.
const source = (file: string) => readFileSync(new URL(`../../internal/rules/${file}`, import.meta.url), 'utf8');
const listed = [...source('shipped.go').matchAll(/(?:shipped\(Family\w+, |range \[\]string\{)([^)}]*)/g)].flatMap((m) => [...m[1].matchAll(/"(\w+)"/g)].map((n) => n[1]));
const thresholds = [...source('shipped_thresholds.go').matchAll(/^\s*(?:ProduceFailures|FetchFailures|FileDescriptors|BrokerRestarts|WritesThrottled|SlowWrites)\s*=\s*"(\w+)"/gm)].map((m) => m[1]);
const kinds = [...listed, ...thresholds];

const BANNED = { fr: /(^|[^\p{L}])(aucune?|pas|sans|perdue?s?|échecs?|retard|pause)($|[^\p{L}])/iu, en: /\b(no|not|without|lost|failed|lag|paused)\b/i };

test('every kind has its threshold, what goes well and when it rings', () => {
  assert.equal(thresholds.length, 6);
  assert.equal(kinds.length, 67);
  for (const lang of ['fr', 'en'] as const) {
    const all: Record<string, string> = board[lang];
    for (const kind of kinds) {
      const [pill, good, rings] = [pillKey(kind), goodKey(kind), ringsKey(kind)];
      const text = (key: typeof pill) => all[counted(key) ? `${key}.other` : key];
      for (const key of [pill, good, rings]) {
        assert.ok(text(key) && !key.endsWith('.unknown'), `${lang} ${kind}: ${key}`);
        // The window of the count of restarts is the name of the measure, not a setting.
        assert.doesNotMatch(text(key).replace('24 h', ''), /\d/, `${lang} ${key}`);
      }
      // One sentence of the reviewed words is longer than the others.
      assert.ok(text(pill).length <= (kind === 'group_member_lagging' ? 33 : 30), `${lang} ${kind}: ${text(pill)}`);
      assert.doesNotMatch(text(good), BANNED[lang]);
      assert.match(text(rings), lang === 'fr' ? /^sonne / : /^rings /);
    }
  }
});

test('an unknown kind, or a number nobody gave, is still said', () => {
  for (const lang of ['fr', 'en'] as const) {
    const all: Record<string, string> = board[lang];
    for (const key of [pillKey('new_kind'), goodKey('new_kind'), ringsKey('new_kind'), pillKey('disk_saturation', false)]) {
      assert.ok(key.endsWith('.unknown') && all[key] && !all[key].includes('{'), `${lang} ${key}`);
    }
  }
  assert.equal(pillKey('broker_fenced', false), 'rboard.pill.broker_fenced');
});

const rule = (state: RuleStateName, kind = 'k', active = true) => ({ kind, state, active });

test('a family says its sentence only when nothing keeps it from it', () => {
  assert.deepEqual(familySays('replication', [rule('calm'), rule('idle'), rule('crossed', 'k', false)]), [{ key: 'rboard.family.replication', vars: undefined }]);
  for (const state of ['covered', 'unmeasured', 'unknown'] as const) {
    assert.deepEqual(familySays('replication', [rule('calm'), rule(state)]), [{ stem: 'rboard.family.calm', n: 1 }, { stem: 'rboard.family.unknown', n: 1 }]);
  }
  assert.deepEqual(familySays('topics', [rule('calm'), rule('past')]), [{ stem: 'rboard.top.past', n: 1 }, { stem: 'rboard.family.calm', n: 1 }]);
  assert.deepEqual(familySays('topics', [rule('calm'), rule('crossed')]), [{ stem: 'rboard.top.ringing', n: 1 }, { stem: 'rboard.family.calm', n: 1 }]);
  assert.deepEqual(familySays('topics', [rule('idle')]), [{ key: 'rboard.family.idle' }]);
  assert.deepEqual(familySays('topics', [rule('calm', 'k', false)]), [{ key: 'rboard.top.cutOrExcluded' }]);
});

test('the figures and the two answers of a family', () => {
  assert.deepEqual(familySays('brokers', [rule('calm')], { brokers: 3 }), [{ stem: 'rboard.family.brokers', n: 3 }]);
  assert.deepEqual(familySays('disk', [rule('calm')]), [{ stem: 'rboard.family.calm', n: 1 }]);
  const eco = (connect: RuleStateName, registry: RuleStateName) => familySays('ecosystem', [rule(connect, 'connect_unreachable'), rule(registry, 'registry_unreachable')])[0];
  assert.deepEqual(eco('calm', 'calm'), { key: 'rboard.family.ecosystem', vars: undefined });
  assert.deepEqual(eco('calm', 'idle'), { key: 'rboard.good.connect_unreachable', vars: undefined });
  assert.deepEqual(eco('idle', 'calm'), { key: 'rboard.good.registry_unreachable', vars: undefined });
});

test('every family of the catalogue has its sentence in every language', () => {
  const families = [...source('shipped.go').matchAll(/Family\w+\s*=\s*"(\w+)"/g)].map((m) => m[1]);
  assert.equal(families.length, 8);
  for (const family of families) {
    const [part] = familySays(family, [rule('calm', 'connect_unreachable'), rule('calm', 'registry_unreachable')], { brokers: 3, worst: 'x' });
    for (const lang of ['fr', 'en'] as const) assert.ok('key' in part ? board[lang][part.key] : `${part.stem}.other` in board[lang], `${lang} ${family}`);
  }
});
