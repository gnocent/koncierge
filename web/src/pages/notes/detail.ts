// The figures of the right column of Notes: of the object chosen, or of a note. Pure: no DOM.
import type { Note } from '../../lib/api';
import { sinceClock } from '../../lib/format.ts';
import { count, date, DASH } from '../../lib/groupSay.ts';
import type { GridObject } from './grid.ts';
import type { Words } from './top.ts';

export interface Row {
  label: string;
  value: string;
  tone?: 'warn' | 'bad';
  testid?: string;
}

const written = (note: Note, t: Words['t']): Row[] => [
  { label: t('fi.det.author'), value: note.author, testid: 'note-by' },
  { label: t('fi.det.created'), value: t('fi.missing.onDay', { date: date(note.created) }) },
  { label: t('fi.det.updated'), value: t('fi.missing.onDay', { date: date(note.updated) }) },
];

/** `now` and `goneAt` in ms; `note` is the one opened. */
export function objectFigures(o: GridObject, { note, goneAt, now, t }: { note?: Note | null; goneAt?: number; now: number; t: Words['t'] }): Row[] {
  const notes: Row = { label: t('fi.det.notes'), value: o.notes?.length ? count(o.notes.length) : t('fi.det.none'), tone: o.notes?.length ? undefined : 'bad' };
  const own = note ? written(note, t) : [];
  if (o.kind === 'gone') return [{ label: t('fi.det.goneAt'), value: goneAt === undefined ? DASH : t('fi.missing.onDay', { date: date(goneAt / 1000) }) }, notes, ...own];
  return [
    { label: t('fi.missing.team'), value: o.team ?? t('fi.det.noTeam'), tone: o.team ? undefined : 'warn' },
    ...(o.level === 'alert' ? [{ label: t('fi.det.alertSince'), value: o.since === undefined ? DASH : sinceClock(o.since, now), tone: o.since === undefined ? undefined : ('bad' as const) }] : []),
    { label: t('fi.det.critical'), value: t(o.critical ? 'fi.det.yes' : 'fi.det.no') },
    notes,
    ...own,
  ];
}

export function noteFigures(note: Note, about: string, t: Words['t']): Row[] {
  return [
    { label: t('fi.det.subject'), value: about, testid: 'note-about' },
    ...written(note, t),
    { label: t('fi.det.keywords'), value: note.keywords.join(', ') || t('notes.noKeyword') },
  ];
}
