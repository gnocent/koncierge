// What a reading was, in a few words: where it started, in which partitions, with which filters. The line above a result says it, and so does
// each of the last readings that the screen keeps.
import type { MessagePage } from '../api';
import { dateTime, num, timeOfDay } from '../format';
import { t, tn, type Key } from '../i18n';
import type { ReadRequest } from './reader.svelte';

/** Where the reading started, as a phrase: the last N, around an offset, between dates, from a date or an offset. */
export function whatOf(r: ReadRequest, last: boolean, asked?: number): string {
  if (last) return t('messages.sum.last', { n: num(asked ?? r.last ?? 0) });
  if (r.around !== undefined) return t('messages.sum.around', { offset: num(r.around) });
  if (r.from !== undefined && r.until !== undefined) return t('messages.sum.window', { from: dateTime(r.from, true), until: dateTime(r.until, true) });
  if (r.from !== undefined) return t('messages.sum.from', { date: dateTime(r.from, true) });
  if (r.until !== undefined) return t('messages.sum.until', { date: dateTime(r.until, true) });
  if (r.offset !== undefined) return t('messages.sum.offset', { offset: num(r.offset) });
  return t('messages.sum.start');
}

/** The kinds of filter that a reading carried, in words. */
export const filterNamesOf = (r: ReadRequest): string[] =>
  ([['key', r.key], ['value', r.value], ['header', r.header], ['field', r.field], ['decoded', r.decoded], ['where', r.where]] as const).filter(([, v]) => !!v).map(([k]) => t(`messages.sum.${k}` as Key));

/** A reading in one line, for the button that brings it back: its time, where it started, its partitions, its filters and what it found. */
export function readingLabel(r: ReadRequest, page: MessagePage, at: number): string {
  const names = filterNamesOf(r);
  const where = r.partition === 'all' ? t('messages.sum.all') : t('messages.sum.partition', { p: r.partition });
  const found = page.last && page.stopped === 'bytes' ? '' : tn('messages.sel.found', page.items?.length ?? 0);
  return [timeOfDay(at), whatOf(r, !!page.last, page.last?.asked), where, names.length ? t('messages.sum.filters', { on: names.join(', ') }) : t('messages.lastReads.noFilter'), found].filter(Boolean).join(' · ');
}
