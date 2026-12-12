// The groups of the notes (v34, O4.5): by keyword, by subject, and how fresh each one is. Nothing is read here: no clock (the instant is
// a parameter, in the unit of `created` and `updated`, Unix seconds), no language, no request.
import type { NoteItem } from './api/flow';

const DAY = 86400;

export interface KeywordGroup {
  /** The keyword; empty for the notes that have none. */
  keyword: string;
  notes: NoteItem[];
}

export interface SubjectGroups {
  general: NoteItem[];
  /** One entry per team, by name. */
  teams: { team: string; notes: NoteItem[] }[];
  /** One entry per cluster, by name. */
  clusters: { cluster: string; notes: NoteItem[] }[];
}

/** The latest saved first, then by title: the order is a pure function of the notes. */
const byFreshness = (a: NoteItem, b: NoteItem) => b.updated - a.updated || a.title.localeCompare(b.title) || a.id - b.id;

/** A note stands under each of its keywords (repeats of one count once); the notes with none come last, under the empty keyword. Largest groups first. */
export function keywordGroups(notes: NoteItem[]): KeywordGroup[] {
  const map = new Map<string, NoteItem[]>();
  const none: NoteItem[] = [];
  for (const n of notes) {
    const own = [...new Set((n.keywords ?? []).filter((k) => k !== ''))];
    if (own.length === 0) none.push(n);
    for (const k of own) map.set(k, [...(map.get(k) ?? []), n]);
  }
  const groups = [...map].map(([keyword, ns]) => ({ keyword, notes: ns.sort(byFreshness) }));
  groups.sort((a, b) => b.notes.length - a.notes.length || a.keyword.localeCompare(b.keyword));
  if (none.length > 0) groups.push({ keyword: '', notes: none.sort(byFreshness) });
  return groups;
}

/** The general notes, then the notes of each team and of each cluster. A note names a team or a cluster, not both; a note that names a cluster stands under it. */
export function subjectGroups(notes: NoteItem[]): SubjectGroups {
  const general: NoteItem[] = [];
  const teams = new Map<string, NoteItem[]>();
  const clusters = new Map<string, NoteItem[]>();
  for (const n of notes) {
    if (n.cluster) clusters.set(n.cluster, [...(clusters.get(n.cluster) ?? []), n]);
    else if (n.team) teams.set(n.team, [...(teams.get(n.team) ?? []), n]);
    else general.push(n);
  }
  const sorted = <K extends string>(m: Map<string, NoteItem[]>, key: K) =>
    [...m].sort(([a], [b]) => a.localeCompare(b)).map(([name, ns]) => ({ [key]: name, notes: ns.sort(byFreshness) }));
  return {
    general: general.sort(byFreshness),
    teams: sorted(teams, 'team') as SubjectGroups['teams'],
    clusters: sorted(clusters, 'cluster') as SubjectGroups['clusters'],
  };
}

/** Whole days since the note was last saved at `now`; never negative (a clock a little behind the server's). */
export const freshnessDays = (n: Pick<NoteItem, 'updated'>, now: number): number => Math.max(0, Math.floor((now - n.updated) / DAY));
