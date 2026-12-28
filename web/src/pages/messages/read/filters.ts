// What the export of a reading asks again: its place and its conditions, and how it was decoded. Pure.
import type { ReadRequest } from '../../../lib/messages/reader.svelte';

export function exportFilters(r: ReadRequest) {
  // The reading of the last messages and the one around an offset are a place of their own.
  const place = r.last !== undefined ? { last: r.last } : r.around !== undefined ? { around: r.around, before: r.before, after: r.after } : { offset: r.offset, from: r.from, until: r.until, until_offset: r.untilOffset };
  return { ...place, key: r.key || undefined, value: r.value || undefined, header: r.header || undefined, field: r.field || undefined, decoded: r.decoded || undefined, where: r.where || undefined, key_as: r.keyAs || undefined, value_as: r.valueAs || undefined, schema_context: r.schemaContext || undefined };
}

const CONDITIONS = ['key', 'value', 'header', 'field', 'decoded', 'where'] as const;
type Conditions = Partial<Record<(typeof CONDITIONS)[number], string>>;

type Asked = Conditions & Partial<ReadRequest>;

/** Where a reading is made; a span counted back from now is compared as written, not by the date it gave. */
function placeOf(r: Asked, span: boolean): string {
  const at = r.last !== undefined ? [r.last] : r.around !== undefined ? [r.around, r.before, r.after] : [r.offset, span ? r.span : r.from, r.until, r.untilOffset, r.limit];
  return JSON.stringify([r.parts ?? r.partition, ...at]);
}

/** The place or the conditions of the sentence are no longer those of the reading shown: « Lire » has to read again. */
export const toReadAgain = (said: Asked, read: Asked): boolean => placeOf(said, !!said.span) !== placeOf(read, !!said.span) || CONDITIONS.some((k) => (said[k] ?? '') !== (read[k] ?? ''));

/** Whether what is shown was read under a condition. */
export const readFiltered = (read: Conditions): boolean => CONDITIONS.some((k) => !!read[k]);

/** What is said of a list is of the reading made; before any, of the sentence. */
export const judgedFiltered = (read: Conditions | undefined, said: boolean): boolean => (read ? readFiltered(read) : said);
