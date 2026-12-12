// The selection of the lines of a result, and the file that « Exporter » makes of it: the selected messages, or the whole reading that is on
// screen when none is selected. The file is made here, from the text the server gave (masked where a rule hides it); the server is only told,
// before the file is written, that an export is made (it goes to the audit trail): refused, nothing is written.
import type { Message } from '../api';
import { messagesApi } from '../api/messages';
import { exportName, save, selectionMessages, selectionRows, toCSV, toJSON, type Envelope } from '../export';

export const idOf = (m: { partition: number; offset: number }) => `${m.partition}:${m.offset}`;

/** The messages to export: those selected, in the order of the page, or all of the page when none is. */
export const toExport = (items: Message[], picked: ReadonlySet<string>): Message[] => (picked.size ? items.filter((m) => picked.has(idOf(m))) : items);

/** The most that one export holds, as the server's (a page holds at most 1,000). */
export const SELECTION_MAX = 10_000;

/**
 * Tells the server, then makes the file. The server's answer comes first: a refusal (no right, the masking not in force) throws, and no
 * file is written. `filters` says what the reading was made with, as the export of the server does.
 */
export async function exportSelection(o: { cluster: string; topic: string; items: Message[]; format: 'csv' | 'json'; filters: Record<string, unknown>; at: number }): Promise<number> {
  await messagesApi.exportSelection(o.cluster, o.topic, o.format, o.items.map((m) => ({ partition: m.partition, offset: m.offset })));
  const view = `messages-${o.topic}`;
  const envelope: Envelope = { cluster: o.cluster, view, at: o.at, filters: { ...o.filters, selection: true }, items: o.format === 'csv' ? selectionRows(o.items) : selectionMessages(o.items) };
  save({
    name: exportName(o.cluster, view, o.at, o.format),
    blob: new Blob([o.format === 'csv' ? toCSV(envelope) : toJSON(envelope)], { type: o.format === 'csv' ? 'text/csv;charset=utf-8' : 'application/json' }),
    rows: o.items.length,
  });
  return o.items.length;
}
