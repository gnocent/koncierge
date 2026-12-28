// Unit tests of the rows of the table of the readers of a topic: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { TopicReaderPlace } from '../src/lib/api/topics.ts';

registerHooks({
  resolve: (specifier, context, next) => {
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { readerFacts } = await import('../src/pages/topic/readers/facts.ts');
const { readerRows, readOnly } = await import('../src/pages/topic/readers/table.ts');

const group = (name: string, over: Partial<TopicReaderPlace> = {}): TopicReaderPlace => ({ group: name, state: 'Stable', members: 1, rate: 10, lag: 0, ...over });
const facts = readerFacts(
  {
    at: 1_798_114_267_000,
    live: true,
    items: [
      group('late', { lag: 5, rate: 20, behind: { lo: 600_000, age: 600_000 }, retention_left: { ms: 1000 } }),
      group('share', { type: 'share', rate: 0, rate_unknown: true, lag: undefined, team: 'Pay' }),
      group('gone', { lag: 9, members: 0, behind: { lo: 900_000, age: 900_000 }, retention_left: { lost: true } }),
      group('fine', { coordination: 'manual', active: 'active' }),
    ],
  },
  undefined,
);
const names = (o: Parameters<typeof readerRows>[0]) => readerRows(o).map((r) => r.g.group);

test('the ranking by default, the unknown last both ways', () => {
  assert.deepEqual(names({ facts }), ['late', 'share', 'gone', 'fine']);
  assert.deepEqual(names({ facts, sort: 'rate' }), ['gone', 'fine', 'late', 'share']);
  assert.deepEqual(names({ facts, sort: 'rate', down: true }), ['late', 'gone', 'fine', 'share']);
  assert.deepEqual(names({ facts, sort: 'left' }), ['gone', 'late', 'share', 'fine']);
});

test('what is not measured is not a figure', () => {
  const [late, share, , manual] = readerRows({ facts, produced: 40 });
  assert.deepEqual([late.share, share.share, share.rate, manual.members], [0.5, null, null, null]);
});

test('the filters', () => {
  assert.deepEqual(names({ facts, q: 'pay' }), ['share']);
  assert.deepEqual(names({ facts, q: 'GO' }), ['gone']);
  assert.deepEqual(names({ facts, only: readOnly('stopped') }), ['gone']);
  assert.deepEqual(names({ facts, only: readOnly('unknown') }), ['share']);
  assert.equal(readOnly('nope'), undefined);
});
