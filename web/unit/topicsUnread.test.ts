// « Topics sans lecteur » is what the server says (`no_reader`), not a count of readers. `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { bandUnread } from '../src/lib/topics/state.ts';

const row = (name: string, extra: Record<string, unknown>) => ({ name, internal: false, never_written: false, ...extra }) as never;

test('the band gives no figure where the server does not know (a past date), not 0', () => {
  const none = { total: 0, items: [] };
  assert.equal(bandUnread(none, { items: [row('a', {})] }), undefined);
  assert.deepEqual(bandUnread(none, { items: [row('a', { no_reader: false })] }), { total: 0, names: [] });
  assert.deepEqual(bandUnread({ total: 3, items: [row('b', {}), row('c', {}), row('d', {})] }, { items: [] }), { total: 3, names: ['b', 'c'] });
  assert.equal(bandUnread(undefined, undefined), undefined);
});
