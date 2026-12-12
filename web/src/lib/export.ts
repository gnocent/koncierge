// Export of what a screen shows, as a file: the lists (CSV and JSON), the curves (CSV and JSON,
// the images are in lib/curveImage.ts), the map and the flow (JSON). Same envelope, same button.
//
// A list is read again in full from the API, page by page, with the filters of the screen: the
// page on screen is never the export. Nothing is written until the last page is in, so a file is
// never a truncated list taken for a complete one; a page that fails stops the reading, which
// goes on from that very page when asked to. No dependency.
//
// A live list is read as the screen shows it, page by page, and each page says the date of the reading it comes from (`at`).
// A collection landing between two pages changes it: what was read is dropped and the list is read again from its first
// page, twice at most, then the export fails ("the list changed"), with no file. The file carries the date common to all
// the pages. A list with no date (the security) has its `total` watched instead: a total that changes between two pages
// stops the reading, with no file; "Resume" then starts again from the first page. A list at a past date is frozen and is
// read as it is.
//
// JSON: { cluster, view, at, filters, items }. `at` is the date of the view in ms (for a live view, the
// date of its reading, else the moment of the click), `filters` what was sent to the API, `items` what the API returned:
// the lines of a list, the points of a curve, and for the map and the flow the answer itself.
//
// The messages of a reading are not read page by page: the server chains the pages and answers once (`messagesJob`), the file
// says where it stopped. JSON: the same envelope plus `stopped` and `next`. CSV: one line per message (offset, date, key, value,
// headers as JSON in one cell) and, when the export stopped at the cap or at the 2 minutes, a `# stopped=… next=…` comment line
// after `at` and `filters`: the offset to go on from.
//
// CSV: two comment lines (`# at=<ISO date>`, `# filters=<JSON>`), one line of headers, one line per
// item, lines ended by CRLF and cells quoted as in RFC 4180. The columns are the keys of the
// items, in the order they first appear; a nested value (object, array) is written as JSON in its
// cell; a missing value is an empty cell. A text that begins with `=`, `+`, `-`, `@`, a tab or a
// carriage return is written with a `'` in front, which a spreadsheet takes for a text and not for a
// formula: the CSV then differs from the API by this one character on those cells (the JSON never
// does, and a number stays a number, `-1` included).

import type { Message, MessageExportPage, ShownValue } from './api';
import { t, tn } from './i18n';

export type Format = 'csv' | 'json' | 'svg' | 'png';

/** A list that changed while it was read: what was read is dropped, the reading starts again from its first page. */
export class ListChanged extends Error {}

export interface Envelope {
  cluster: string;
  view: string;
  at: number;
  filters: Record<string, unknown>;
  items: unknown;
  /** The export of messages: why it stopped (`end`, `until`, `cap`, `time`) and the offset to go on from. */
  stopped?: string;
  next?: number;
}

/** Where a reading stands, said before each page is asked for. */
export interface Progress {
  /** The page being read, from 1. */
  page: number;
  /** How many there will be, when the API tells the total. */
  pages?: number;
  /** The lines already read. */
  rows: number;
  total?: number;
}

/** A file ready to be saved. */
export interface Made {
  name: string;
  blob: Blob;
  /** The lines it holds, for what is a list. */
  rows?: number;
  /** In place of the lines: what the box says of the file (the count of messages, then what was applied). */
  said?: string[];
  /** The file holds the start of what was asked: where it stopped and the offset to go on from. */
  cut?: { stopped: 'cap' | 'time'; next: number };
}

/** What produces one file. It can be run again after a failure: a list goes on from the page that failed. */
export interface Job {
  /** The reading of a list, page by page, which the box tells: the other files are made at once and say nothing of it. */
  reading?: boolean;
  /** One request, which says nothing of its progress: the box says "in progress", and a failure is tried again as a whole. */
  once?: boolean;
  run(signal: AbortSignal, progress: (p: Progress) => void): Promise<Made>;
}

/** The lines asked for at once: the API gives up to 10,000, a longer page only stays longer in the air. */
export const EXPORT_PAGE = 500;

/** The filters worth saying: what is empty is not a filter. */
export function filtersOf(f: Record<string, unknown>): Record<string, unknown> {
  return Object.fromEntries(Object.entries(f).filter(([, v]) => v !== undefined && v !== null && v !== '' && v !== false));
}

/** koncierge-<cluster>-<view>-<date>.<ext>, the date being that of the view. */
export function exportName(cluster: string, view: string, at: number, format: Format): string {
  const safe = (s: string) => s.replace(/[^A-Za-z0-9._-]+/g, '_');
  return `koncierge-${safe(cluster)}-${safe(view)}-${new Date(at).toISOString().slice(0, 10)}.${format}`;
}

export const toJSON = (e: Envelope): string =>
  JSON.stringify({ cluster: e.cluster, view: e.view, at: e.at, filters: e.filters, items: e.items, ...(e.stopped !== undefined ? { stopped: e.stopped, next: e.next } : {}) }, null, 2);

function cell(v: unknown): string {
  if (v === undefined || v === null) return '';
  let s = typeof v === 'object' ? JSON.stringify(v) : String(v);
  if (typeof v === 'string' && /^[=+\-@\t\r]/.test(v)) s = `'${s}`;
  return /[",\r\n]/.test(s) ? `"${s.replaceAll('"', '""')}"` : s;
}

export function toCSV(e: Envelope): string {
  const rows = (e.items ?? []) as Record<string, unknown>[];
  const keys: string[] = [];
  const seen = new Set<string>();
  for (const r of rows)
    for (const k of Object.keys(r))
      if (!seen.has(k)) {
        seen.add(k);
        keys.push(k);
      }
  const lines = [`# at=${new Date(e.at).toISOString()}`, `# filters=${JSON.stringify(e.filters)}`];
  if (e.stopped === 'cap' || e.stopped === 'time') lines.push(`# stopped=${e.stopped} next=${e.next}`);
  if (keys.length) lines.push(keys.map(cell).join(','));
  for (const r of rows) lines.push(keys.map((k) => cell(r[k])).join(','));
  return lines.join('\r\n') + '\r\n';
}

/** What the text of a key or a value does not say: its real size, its format, and whether it is cut or left in hexadecimal. */
function aboutShown(name: 'key' | 'value', v: ShownValue): Record<string, unknown> {
  return {
    [`${name}_size`]: v.size,
    [`${name}_format`]: v.format || undefined,
    [`${name}_truncated`]: v.truncated || undefined,
    [`${name}_undecoded`]: v.undecoded || undefined,
  };
}

/**
 * The messages as the lines of the CSV: what the screen shows of them (masked as it is), the headers in one cell, then the
 * size, the format and the cut of the key and of the value, so that a line that is not whole is known without the JSON.
 */
export function messageRows(items: Message[]): Record<string, unknown>[] {
  return items.map((m) => ({
    offset: m.offset,
    date: new Date(m.timestamp).toISOString(),
    key: m.key.text,
    value: m.value.text,
    headers: m.headers && Object.keys(m.headers).length ? m.headers : undefined,
    ...aboutShown('key', m.key),
    ...aboutShown('value', m.value),
  }));
}

/**
 * The messages of a selection (or of the page on screen) as the lines of a CSV: the partition, what messageRows says, and the fields that the table of the screen
 * has: the size of the message, whether its key or its value is null, the identifier of its schema, where its JSON stops being JSON, and how its
 * batch was written. A field that a message does not have is an empty cell.
 */
export function selectionRows(items: Message[]): Record<string, unknown>[] {
  return messageRows(items).map((row, i) => {
    const m = items[i];
    return {
      // A selection may hold messages of several partitions, which an offset alone does not tell apart.
      partition: m.partition,
      ...row,
      size: m.size,
      key_null: m.key_null || undefined,
      value_null: m.value_null || undefined,
      schema_id: m.schema_id,
      invalid_json_line: m.invalid_json?.line,
      invalid_json_column: m.invalid_json?.column,
      invalid_json_char: m.invalid_json?.char,
      producer_id: m.meta?.producer_id,
      producer_epoch: m.meta?.producer_epoch,
      leader_epoch: m.meta?.leader_epoch,
      compression: m.meta?.compression,
      timestamp_type: m.meta?.timestamp_type,
    };
  });
}

/**
 * The messages of a selection as the JSON of the file: the fields that the export of the server gives of a message, not the two that the screen holds
 * for its views (`raw`, the bytes of the RAW view, and `cells`, the columns of the table).
 */
export function selectionMessages(items: Message[]): Omit<Message, 'raw' | 'cells'>[] {
  return items.map(({ raw: _raw, cells: _cells, ...m }) => m);
}

/**
 * The messages of a reading, in one request to the server, which reads them to the end of the window or to its cap. `filters` says
 * the partition, the window and the four filters; `facts` is what the box tells of the file once it is saved (the masking applied...).
 * A failure writes nothing: the box offers to ask again.
 */
export function messagesJob(o: {
  cluster: string;
  view: string;
  at: number;
  filters: Record<string, unknown>;
  format: 'csv' | 'json';
  read: (signal: AbortSignal) => Promise<MessageExportPage>;
  facts: string[];
}): Job {
  return {
    once: true,
    async run(signal) {
      const r = await o.read(signal);
      const items = (r.items ?? []) as Message[];
      const e: Envelope = { cluster: o.cluster, view: o.view, at: o.at, filters: filtersOf(o.filters), items: o.format === 'csv' ? messageRows(items) : items, stopped: r.stopped, next: r.next };
      return {
        name: exportName(o.cluster, o.view, o.at, o.format),
        blob: new Blob([o.format === 'csv' ? toCSV(e) : toJSON(e)], { type: o.format === 'csv' ? 'text/csv;charset=utf-8' : 'application/json' }),
        rows: items.length,
        said: [tn('export.exported', items.length), ...o.facts],
        cut: r.stopped === 'cap' || r.stopped === 'time' ? { stopped: r.stopped, next: r.next } : undefined,
      };
    },
  };
}

/** One page of a list: its lines, the cursor of the next page (none at the end), the total when the API says it. */
export interface PageRead<C> {
  items: unknown[] | null;
  next?: C;
  total?: number;
  /** The date of the reading the page comes from, when the API says it (a live list). */
  at?: number;
}

/** A page of an API that pages by offset, as the cursor of a list; `at` is the date to read at, none for the live. */
export function offsetPages<T>(fetchPage: (offset: number, at: number | undefined, signal: AbortSignal) => Promise<{ items: T[] | null; total: number; at?: number }>) {
  return async (offset: number, signal: AbortSignal, at?: number): Promise<PageRead<number>> => {
    const p = await fetchPage(offset, at, signal);
    const items = p.items ?? [];
    const end = offset + items.length;
    // An empty page ends the list whatever the total says: the list shrank meanwhile.
    return { items, total: p.total, at: p.at, next: items.length && end < p.total ? end : undefined };
  };
}

/** How many times a live list is read again from its first page when it changes during the reading. */
const REREADS = 2;

/**
 * The reading of a whole list, page by page, then its file (csv or json). `at` dates the file. With `live` (the view has
 * no date) every page is read live, as the screen shows it, and says the date of the reading it comes from: the pages
 * must all say the first one's.
 */
export function listJob<C>(o: {
  cluster: string;
  view: string;
  at: number;
  live?: boolean;
  filters: Record<string, unknown>;
  format: 'csv' | 'json';
  first: C;
  read: (cursor: C, signal: AbortSignal, at: number | undefined) => Promise<PageRead<C>>;
}): Job {
  const items: unknown[] = [];
  let cursor: C | undefined = o.first;
  let page = 1;
  let pages: number | undefined;
  let total: number | undefined;
  // The total of the first page: the others must say the same, or the list moved under the reading.
  let firstTotal: number | undefined;
  // The date of the first page of a live list, which the others must say too.
  let readAt: number | undefined;
  let rereads = 0;
  // What was read is dropped: the lines of before and after a change do not make one list.
  const restart = () => {
    items.length = 0;
    [cursor, page, pages, total, firstTotal, readAt] = [o.first, 1, undefined, undefined, undefined, undefined];
  };
  return {
    reading: true,
    async run(signal, progress) {
      while (cursor !== undefined) {
        signal.throwIfAborted();
        progress({ page, pages, rows: items.length, total });
        const r = await o.read(cursor, signal, o.live ? undefined : o.at);
        const got = r.items ?? [];
        if (r.total !== undefined) {
          firstTotal ??= r.total;
          if (r.total !== firstTotal) {
            restart();
            progress({ page, rows: 0 });
            throw new ListChanged(t('export.changed'));
          }
        }
        if (o.live && r.at !== undefined) {
          readAt ??= r.at;
          if (r.at !== readAt) {
            // A collection landed between two pages: the live list is another one, read it again from its first page.
            restart();
            progress({ page: 1, rows: 0 });
            if (++rereads > REREADS) throw new ListChanged(t('export.changed'));
            continue;
          }
        }
        // The size of the first page gives the count of pages, whatever size the server kept to.
        if (page === 1 && r.total !== undefined) pages = Math.max(1, Math.ceil(r.total / Math.max(1, got.length)));
        total = r.total ?? total;
        items.push(...got);
        cursor = r.next;
        page++;
      }
      const dated = readAt ?? o.at;
      const e: Envelope = { cluster: o.cluster, view: o.view, at: dated, filters: filtersOf(o.filters), items };
      return {
        name: exportName(o.cluster, o.view, dated, o.format),
        blob: new Blob([o.format === 'csv' ? toCSV(e) : toJSON(e)], { type: o.format === 'csv' ? 'text/csv;charset=utf-8' : 'application/json' }),
        rows: items.length,
      };
    },
  };
}

/** A file made at once from what the screen already holds: the points of a curve, the map, the flow. `items` is read when the file is made. */
export function snapshotJob(o: { cluster: string; view: string; at: number; filters: Record<string, unknown>; format: 'csv' | 'json'; items: () => unknown }): Job {
  return {
    async run() {
      const items = o.items();
      const e: Envelope = { cluster: o.cluster, view: o.view, at: o.at, filters: filtersOf(o.filters), items };
      return {
        name: exportName(o.cluster, o.view, o.at, o.format),
        blob: new Blob([o.format === 'csv' ? toCSV(e) : toJSON(e)], { type: o.format === 'csv' ? 'text/csv;charset=utf-8' : 'application/json' }),
        rows: Array.isArray(items) ? items.length : undefined,
      };
    },
  };
}

/** Hands the file to the browser, which saves it. */
export function save(m: Made) {
  const url = URL.createObjectURL(m.blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = m.name;
  a.rel = 'noopener';
  document.body.append(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 10_000);
}
