import { test, expect } from '@playwright/test';
import { freshnessDays, keywordGroups, subjectGroups } from '../src/lib/notesGroups';
import type { NoteItem } from '../src/lib/api';

// v34 O4.5: the groups of the notes, outside the browser (pure functions, the instant a parameter).
const note = (id: number, title: string, keywords: string[], extra: Partial<NoteItem> = {}): NoteItem => ({ id, title, keywords, author: 'a', created: 0, updated: id * 100, ...extra });

const notes = [
  note(1, 'Runbook', ['ops', 'kafka']),
  note(2, 'Quotas', ['kafka']),
  note(3, 'Bare', []),
  note(4, 'Twice', ['ops', 'ops'], { team: 'sales' }),
  note(5, 'Wide note', ['kafka'], { cluster: 'wide' }),
  note(6, 'Other team', [], { team: 'data' }),
];

test.describe('the groups of the notes', () => {
  test('a note stands under each of its keywords once, the notes with none last, the largest group first', () => {
    const g = keywordGroups(notes);
    expect(g.map((x) => [x.keyword, x.notes.map((n) => n.id)])).toEqual([
      ['kafka', [5, 2, 1]],
      ['ops', [4, 1]],
      ['', [6, 3]],
    ]);
  });

  test('no note, no group', () => {
    expect(keywordGroups([])).toEqual([]);
    expect(subjectGroups([])).toEqual({ general: [], teams: [], clusters: [] });
  });

  test('by subject: the general notes, each team, each cluster', () => {
    const g = subjectGroups(notes);
    expect(g.general.map((n) => n.id)).toEqual([3, 2, 1]);
    expect(g.teams.map((x) => [x.team, x.notes.map((n) => n.id)])).toEqual([
      ['data', [6]],
      ['sales', [4]],
    ]);
    expect(g.clusters.map((x) => [x.cluster, x.notes.map((n) => n.id)])).toEqual([['wide', [5]]]);
  });

  test('the freshness in whole days at the instant given, never negative', () => {
    const n = note(1, 'x', [], { updated: 1000 });
    expect(freshnessDays(n, 1000)).toBe(0);
    expect(freshnessDays(n, 1000 + 86400 * 3 + 5)).toBe(3);
    expect(freshnessDays(n, 500)).toBe(0);
  });
});
