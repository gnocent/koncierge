// The rows of the table: the notes, those to read again first; the objects, the most pressing first. Pure: no DOM.
import type { BoardNote, NoteLevel, NoteTold } from '../../lib/api/flow';
import type { GridObject } from './grid';

export const noteRows = (notes: BoardNote[]): BoardNote[] => [...notes].sort((a, b) => Number(!!b.stale) - Number(!!a.stale) || b.updated - a.updated);

const LEVEL: Record<GridObject['level'], number> = { alert: 0, critical: 1, unread: 2, calm: 3 };
const TOLD: Record<NoteTold, number> = { none: 0, stale: 1, ok: 2 };

/** The level and the state of the cell of the drawing the table comes from; null: all. */
export const objectRows = (objects: GridObject[], level: GridObject['level'] | null, told: NoteTold | null): GridObject[] =>
  objects
    .filter((o) => (!level || o.level === level) && (!told || o.told === told))
    .sort((a, b) => LEVEL[a.level] - LEVEL[b.level] || TOLD[a.told] - TOLD[b.told] || a.name.localeCompare(b.name));

/** Sorted on what `value` reads; the rows without one stay last, both ways. */
export function sortRows<R>(rows: R[], value: (r: R) => string | number | undefined, down: boolean): R[] {
  return [...rows].sort((a, b) => {
    const [x, y] = [value(a), value(b)];
    if (x === undefined || y === undefined) return Number(x === undefined) - Number(y === undefined);
    return (typeof x === 'number' ? x - (y as number) : x.localeCompare(y as string)) * (down ? -1 : 1);
  });
}
