// The value of an object of a problem, in the unit of its kind. `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

// What `issues.ts` takes and `itemValue` does not use is left out: each of these pulls the screens and their runes.
const OUT: Record<string, string[]> = {
  './actions': ['pauseReason', 'replayReason'],
  './departure': ['departureKey'],
  './lagtrend': ['ARROWS'],
  './lagtrendText': ['netPct'],
  './reading.svelte': ['eachBroker'],
  './flow': ['windowHelp'],
  './rules': ['isShippedRule', 'relativeReading', 'ruleCondition', 'ruleFact', 'ruleHost', 'ruleScope', 'ruleSubject'],
  './topologyText': ['factorWords'],
};
const code = (source: string) => `data:text/javascript,${encodeURIComponent(source)}`;
registerHooks({
  resolve: (specifier, context, next) => {
    // The preferences are runes, which node cannot read: French and UTC.
    if (specifier.endsWith('/prefs.svelte')) return { url: code("export const prefs = { lang: 'fr', zone: 'utc' };"), shortCircuit: true };
    const out = context.parentURL?.endsWith('/lib/issues.ts') ? OUT[specifier] : undefined;
    if (out) return { url: code(out.map((name) => `export const ${name} = undefined;`).join('')), shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/web/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { itemValue } = await import('../src/lib/issues.ts');
const of = (kind: string, v?: number) => itemValue({ kind } as never, v).replace(/\s/g, ' ');

test('a value takes the unit of the kind of its problem', () => {
  assert.equal(of('group_no_position', 1), '1 topic');
  assert.equal(of('under_min_isr', 3), '3 partitions');
  assert.equal(of('disk_full', 92), '92 %');
});

test('no value, or a kind without a unit, says nothing', () => {
  assert.equal(of('disk_full'), '');
  assert.equal(of('connector_failed', 4), '');
  assert.equal(of('under_min_isr', 0), '0 partition');
});

const { factsBeyondItems } = await import('../src/lib/issues.ts');
const facts = (i: object) => factsBeyondItems({ focus: {}, counts: {}, ...i } as never).map((f) => f.text.replace(/\s/g, ' '));

test('the facts above the list of objects do not name the objects again', () => {
  assert.deepEqual(facts({ kind: 'disk_full', total: 1, items: [{ name: '2', value: 92 }] }), []);
  assert.deepEqual(facts({ kind: 'collection_partial', total: 6, items: [{ name: 'commits: x' }] }), []);
  assert.deepEqual(facts({ kind: 'group_emptied', total: 3, items: [{ name: 'a' }, { name: 'b' }, { name: 'c' }] }), []);
  assert.equal(facts({ kind: 'group_late', total: 1, counts: { lag: 40 }, items: [{ name: 'a' }] }).length, 1);
  assert.deepEqual(facts({ kind: 'group_no_position', total: 1, items: [{ name: 'a', topics: ['t1'] }] }), ['t1']);
  // Nothing listed: the facts are all there is.
  assert.equal(facts({ kind: 'group_emptied', total: 1 }).length, 1);
  assert.equal(facts({ kind: 'under_min_isr', total: 2, items: [{ name: 't' }] }).length, 1);
});

const { issueTitle } = await import('../src/lib/issues.ts');

test('« caught by the retention » is said once a partition was overrun, « threatened » before', () => {
  const title = (items: object[]) => issueTitle({ kind: 'retention_risk', total: items.length, items, counts: {} } as never);
  assert.equal(title([{ name: 'a', overrun: 3 }]), '1 consumer group rattrapé par la rétention');
  assert.equal(title([{ name: 'a' }, { name: 'b' }]), '2 consumer groups menacés par la rétention');
  // One of the two has lost nothing: « caught » would be false of it.
  assert.equal(title([{ name: 'a', overrun: 3 }, { name: 'b' }]), '2 consumer groups menacés par la rétention');
});
