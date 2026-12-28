// The lines of the table of a share group: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GroupDetail } from '../src/lib/api/groups.ts';
import type { GroupModel } from '../src/lib/groupModel.ts';

registerHooks({
  resolve: (specifier, context, next) => next(specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/') ? `${specifier}.ts` : specifier, context),
});
const { membersUnknown, shareTable } = await import('../src/pages/group/share/table.ts');

const row = (partition: number, lag: number | null, behind: number | null) => ({ topic: 'mail', partition, lag, behind, open: false, produced: 5, end: 100, leader: 1, rack: 'r1' });
const model = { rows: [row(0, 10, 60), row(1, 90, 600), row(2, 500, 60), row(3, null, null)] } as unknown as GroupModel;
const group = { positions: [{ topic: 'mail', partition: 1, start_offset: 7 }], group: { members: [{ id: 'a', assigned: { mail: [1, 2] } }] } } as unknown as GroupDetail;

test('the oldest first, then the most loaded, the unknown last', () => {
  assert.deepEqual(shareTable(model, group, 'age', true).map((l) => l.partition), [1, 2, 0, 3]);
  assert.deepEqual(shareTable(model, group, 'age', false).map((l) => l.partition), [2, 0, 1, 3]);
});

test('who may read a line comes from the assignment of the members', () => {
  const [first] = shareTable(model, group, 'age', true);
  assert.deepEqual([first.start, first.readers], [7, ['a']]);
});

test('at a date long past, a line a topic', () => {
  const past = { topics: [{ topic: 'mail', lag: 12, behind: 90_000 }], group: { members: [] } } as unknown as GroupDetail;
  assert.deepEqual(shareTable({ rows: [] } as unknown as GroupModel, past, 'age', true).map((l) => [l.key, l.lag, l.age]), [['mail', 12, 90]]);
});

test('with the coordinator lost and no member, who reads is not known', () => {
  const of = (coord_lost: boolean, members: unknown[]) => membersUnknown({ coord_lost, group: { members } } as unknown as GroupDetail);
  assert.deepEqual([of(true, []), of(false, []), of(true, [{ id: 'a' }])], [true, false, false]);
});
