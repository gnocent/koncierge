// The period of the history of the alerts: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import './alertsWords.ts';

const { periodOf, withOlder } = await import('../src/pages/alerts/past/data.ts');

const NOW = Date.UTC(2026, 11, 23, 6, 0);
const DAY = 86_400_000;

test('the pill, else the bounds of the address, else the window ending at the date of the frieze', () => {
  assert.deepEqual(periodOf({ since: 'yesterday' }, DAY, undefined, NOW, 0, true), { from: Date.UTC(2026, 11, 22, 18), to: NOW });
  assert.deepEqual(periodOf({ since: 'visit' }, 3_600_000, undefined, NOW, NOW - 5000, true), { from: NOW - 5000, to: NOW });
  assert.deepEqual(periodOf({ range: { from: 1, to: 2 } }, DAY, NOW, NOW, 0, true), { from: 1, to: 2 });
  assert.deepEqual(periodOf({}, 3_600_000, NOW - DAY, NOW, 0, true), { from: NOW - DAY - 3_600_000, to: NOW - DAY });
});

test('a further page: each episode once, the summary of the first reading', () => {
  const page = (ids: number[], more: object) => ({ episodes: ids.map((id) => ({ id })), ...more }) as never;
  const all = withOlder(page([3, 2], { summary: 's', truncated: true, next: 9 }), page([2, 1], { truncated: false }));
  assert.deepEqual([all.episodes!.map((e) => e.id), (all as never as { summary: string }).summary, all.truncated, all.next], [[3, 2, 1], 's', false, undefined]);
});
