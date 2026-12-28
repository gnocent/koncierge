// The recurrences of one connector: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { ConnectRecurrence } from '../src/lib/api/ecosystem.ts';
import type { RecurrenceCalendarDay } from '../src/lib/connectHistory.ts';
import { habit } from '../src/pages/connector/habit.ts';

const DAY = 86_400_000;
// Monday 2026-09-28 to Wednesday 2026-12-23.
const calendar = (dates: Record<string, number>, since: string): RecurrenceCalendarDay[][] => {
  const weeks: RecurrenceCalendarDay[][] = [];
  for (let at = Date.parse('2026-09-28T00:00:00Z'), i = 0; at <= Date.parse('2026-12-23T00:00:00Z'); at += DAY, i++) {
    const key = new Date(at).toISOString().slice(0, 10);
    if (i % 7 === 0) weeks.push([]);
    weeks.at(-1)!.push({ key, at, n: dates[key] ?? 0, gap: false, off: key < since });
  }
  return weeks;
};
const words = { t: ((k: string, v?: Record<string, unknown>) => (v ? `${k} ${JSON.stringify(v)}` : k)) as never, tn: ((k: string, n: number) => `${k} ${n}`) as never };
const make = (dates: Record<string, number>, since: string, more: Partial<ConnectRecurrence>) =>
  habit({ recurrence: { weeks: 13, cells: [], dates: Object.entries(dates).map(([date, n]) => ({ date, n })), journal_from_date: since, kept_days: 2, strongest: null, ...more } as ConnectRecurrence, weeks: calendar(dates, since), words });

test('one failure: too early to tell, and the days not followed are not « none »', () => {
  const h = make({ '2026-12-22': 1 }, '2026-12-22', { cells: [{ day: 2, hour: 3, n: 1, weeks: 1, at: [1], more: 0 }] });
  assert.equal(h.words[0], 'csheet.habit.early');
  assert.match(h.words[1], /"date":"22\/12","time":"03:00"/);
  assert.equal(h.weeks.length, 13);
  assert.deepEqual([h.weeks[0].head, h.weeks.at(-1)!.head], ['28/09', '21/12']);
  assert.deepEqual(h.weeks.at(-1)!.days.map((d) => d?.state ?? null), ['unseen', 'fail', 'none', null, null, null, null]);
});

test('9 weeks of 13: the day, the hour, and when to expect the next', () => {
  const h = make({ '2026-12-14': 11 }, '2026-09-28', { strongest: { day: 1, hour: 3 }, cells: [{ day: 1, hour: 3, n: 11, weeks: 9, at: [], more: 11 }] });
  assert.match(h.words[0], /^csheet\.habit\.at .*"time":"03:00"/);
  assert.match(h.words[1], /^csheet\.habit\.weeks 9, csheet\.habit\.failures 11$/);
  assert.match(h.words[2], /"date":"28\/12"/);
  assert.equal(h.words[3], 'csheet.habit.known 2', 'a journal that does not hold the thirteen weeks says how many days it knows');
});

test('no failure', () => {
  assert.equal(make({}, '2026-12-01', {}).words[0], 'csheet.habit.none');
});
