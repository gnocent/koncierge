// A reading that found nothing: what of the day was judged, what was not, and where to go on. Pure: no Svelte, no DOM, no clock.
import type { MessagePage } from '../../../lib/api/messages.ts';
import type { Day } from './what.ts';

type Page = Pick<MessagePage, 'scanned' | 'stopped' | 'scanned_first' | 'scanned_last' | 'from' | 'next' | 'cursor'>;
/** Shares of the day, from its start (0) to its end (1). */
export type Span = [number, number];

const COMPLETE = new Set(['limit', 'end', 'until']);

export interface Nothing {
  judged: Span | null;
  unread: Span[];
  /** The date (ms) where the reading stopped; null: it went to the end of what was asked. */
  stopAt: number | null;
  /** The share of the messages asked that were judged; null: not known. */
  share: number | null;
}

/** `asked`: the place of the reading; without a start (date or offset), it went backwards from the newest. */
export function nothingOf(page: Page, day: Day | null, asked: { from?: number; until?: number; offset?: number; around?: number; last?: number; cursor?: string }): Nothing {
  const forward = asked.from !== undefined || asked.offset !== undefined;
  const incomplete = !COMPLETE.has(page.stopped);
  const stopAt = incomplete ? ((forward ? page.scanned_last : page.scanned_first) ?? null) : null;
  const length = day ? day.step * day.total.length : 0;
  if (!day || !length) return { judged: null, unread: [], stopAt, share: null };
  const at = (ms: number) => Math.min(1, Math.max(0, (ms - day.from) / length));
  const from = asked.from === undefined ? 0 : at(asked.from);
  const to = asked.until === undefined ? 1 : at(asked.until);
  const judged: Span | null = page.scanned_first === undefined || page.scanned_last === undefined ? null : [at(page.scanned_first), at(page.scanned_last)];
  const unread = !incomplete || !judged ? [] : ([[from, judged[0]], [judged[1], to]] as Span[]).filter(([a, b], i) => b > a && (i === 0 ? !forward : forward));
  const wanted = day.total.reduce<number>((s, v, k) => {
    const mid = (k + 0.5) / day.total.length;
    return mid >= from && mid <= to ? s + (v ?? 0) : s;
  }, 0);
  // A share is of what was asked: only a window of dates that the curve holds, read from its start, says how much that is.
  const known = asked.from !== undefined && asked.from >= day.from - day.step && [asked.offset, asked.around, asked.last, asked.cursor].every((x) => x === undefined);
  return { judged, unread, stopAt, share: known && wanted ? Math.min(1, page.scanned / wanted) : null };
}

/** What to write to read what follows; null: nothing follows, or the server does not say where. */
export function goOnOf(page: Page, partition: number | undefined): { cursor: string } | { offset: number } | null {
  if (page.cursor) return { cursor: page.cursor };
  // A connection not made yet has gone through nothing: the same place is asked again.
  const moved = page.next > page.from || page.stopped === 'connecting';
  return partition !== undefined && page.stopped !== 'end' && page.stopped !== 'until' && moved ? { offset: page.next } : null;
}

/** A filter that found nothing proves nothing further on when the reading did not cover what was asked: the last N are a window too. */
export const unprovenOf = (page: Pick<Page, 'stopped'>, asked: { last?: number }): boolean => asked.last !== undefined || (page.stopped !== 'end' && page.stopped !== 'until');

/** The partition where the key asked is written, when it is worth reading alone. */
export const keyAtOf = (keyPartition: number | undefined, read: number | undefined): number | null =>
  keyPartition === undefined || keyPartition === read ? null : keyPartition;
