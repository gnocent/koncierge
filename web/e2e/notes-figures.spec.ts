import { test, expect } from '@playwright/test';
import { notesFigures, NOTES_PERIOD_DAYS } from '../src/lib/notesFigures';
import type { NoteItem } from '../src/lib/api';

// v34 O4.14: the figures of the band of Notes, outside the browser (pure function, the instant a parameter).
const DAY = 86_400;
const NOW = 1_000 * DAY;
const note = (id: number, keywords: string[], created: number, updated: number, extra: Partial<NoteItem> = {}): NoteItem => ({ id, title: `n${id}`, keywords, author: 'a', created, updated, ...extra });

const notes = [
  note(1, ['ops', 'kafka'], NOW - 40 * DAY, NOW - 40 * DAY),
  note(2, ['kafka'], NOW - 20 * DAY, NOW - 2 * DAY, { team: 'sales' }),
  note(3, [], NOW - 3 * DAY, NOW - 3 * DAY, { cluster: 'wide' }),
  note(4, ['ops', 'ops', ''], NOW - 9 * DAY, NOW - 1, { team: 'data' }),
];

test.describe('the figures of the band of Notes', () => {
  test('the notes, the keywords, the subjects and those with no keyword', () => {
    const f = notesFigures(notes, NOW);
    expect(f).toMatchObject({ count: 4, keywords: 2, general: 1, team: 2, cluster: 1, withoutKeyword: 1 });
  });

  test('saved over the period: a bar per day, the last one is the day of the instant', () => {
    const f = notesFigures(notes, NOW).modified;
    expect(f.count).toBe(3);
    expect(f.bars).toHaveLength(NOTES_PERIOD_DAYS);
    expect(f.bars[NOTES_PERIOD_DAYS - 1]).toBe(1);
    expect(f.bars[NOTES_PERIOD_DAYS - 2]).toBe(1);
    expect(f.bars[NOTES_PERIOD_DAYS - 3]).toBe(1);
    expect(f.bars.reduce((a, b) => a + b, 0)).toBe(3);
    expect(f.from).toBe(NOW - NOTES_PERIOD_DAYS * DAY);
  });

  test('a note written since 7 days ago raises the arrow; with none, it is flat', () => {
    expect(notesFigures(notes, NOW).trend).toBe('up');
    expect(notesFigures(notes.slice(0, 2), NOW).trend).toBe('flat');
  });

  test('no note, no figure, and a note saved in the future is not counted', () => {
    expect(notesFigures([], NOW)).toMatchObject({ count: 0, keywords: 0, trend: 'flat', modified: { count: 0 } });
    expect(notesFigures([note(1, [], NOW, NOW + 5 * DAY)], NOW).modified.count).toBe(0);
  });
});
