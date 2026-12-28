// The address of the Notes screen: the axis, the view, the object and the note opened, the cell of the drawing the table is narrowed to,
// and the translation of the addresses of the screen it replaces. Pure: no DOM, no router, no clock.
import type { NoteLevel, NoteTold } from '../../lib/api/flow';

export type Axis = 'object' | 'subject' | 'keyword';
export type View = 'draw' | 'table';

export interface Lu {
  kind: 'topic' | 'group' | 'gone';
  name: string;
}

export interface Address {
  axis: Axis;
  view: View;
  /** The object chosen; null: the screen chooses. */
  lu: Lu | null;
  note: number | null;
  level: NoteLevel | 'unread' | null;
  told: NoteTold | null;
  /** What the notes are about (`general`, `team:x`, `cluster:x`) and a keyword; empty: all. */
  about: string;
  kw: string;
}

export function parseLu(v: string | null): Lu | null {
  const m = /^(topic|group|gone):(.+)$/.exec(v ?? '');
  return m ? { kind: m[1] as Lu['kind'], name: m[2] } : null;
}

export const luParam = (lu: Lu | null): string | null => (lu ? `${lu.kind}:${lu.name}` : null);

const among = <T extends string>(v: string | null, all: readonly T[]): T | null => (all.includes(v as T) ? (v as T) : null);

export function readAddress(q: URLSearchParams): Address {
  const note = Number(q.get('note'));
  return {
    axis: among(q.get('by'), ['subject', 'keyword']) ?? 'object',
    view: q.get('as') === 'table' ? 'table' : 'draw',
    lu: parseLu(q.get('lu')),
    note: Number.isInteger(note) && note > 0 ? note : null,
    level: among(q.get('level'), ['alert', 'critical', 'calm', 'unread']),
    told: among(q.get('told'), ['none', 'stale', 'ok']),
    about: q.get('about') ?? '',
    kw: q.get('kw') ?? '',
  };
}

/** What an old address changes to, to be set once when the screen opens; null when there is nothing to translate. */
export function translate(q: URLSearchParams): Record<string, string | null> | null {
  switch (q.get('as')) {
    case 'keywords':
      return { as: null, by: 'keyword' };
    case 'subjects':
      return { as: null, by: 'subject' };
    case 'list':
      return { as: 'table', by: 'subject' };
    default:
      return null;
  }
}

/** The date the ages of the board are counted from, ms: the date of the view, already in ms, else the reading just made. */
export const readDate = (at: number | undefined, now: number): number => at ?? now;
