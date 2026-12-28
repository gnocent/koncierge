import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { AuditEntry } from '../src/lib/api/audit.ts';
import { objectOf } from '../src/lib/audit.ts';

const gesture = (action: string, family: string) => ({ id: 1, ts: 1_000_000, actor: 'ops', action, family, target: 'orders' }) as unknown as AuditEntry;

test('the link of a gesture shows its object as it stood a minute after, or the present when that minute is not over', () => {
  const e = gesture('action.topic.create', 'topics');
  assert.deepEqual(objectOf(e, 'orders', '/c/a', 1_000_000 + 3_600_000)?.extra, { at: '1060000' });
  assert.equal(objectOf(e, 'orders', '/c/a', 1_000_000 + 30_000)?.extra, undefined);
  assert.equal(objectOf(gesture('action.topic.delete', 'topics'), 'orders', '/c/a', 9_000_000)?.path, undefined);
});
