// The columns of the lines of a result that a person keeps, in this browser. The offset, the key and the value are always there; the
// partition comes with a reading of every partition. Nothing is sent to the server: another browser has its own choice.
import { duration } from '../format';

export type ColumnId = 'date' | 'age' | 'size' | 'schema' | 'origin';
export const COLUMN_IDS: ColumnId[] = ['date', 'age', 'size', 'schema', 'origin'];
const STORE = 'koncierge.messages.columns';
const DEFAULTS: Record<ColumnId, boolean> = { date: true, age: false, size: true, schema: true, origin: false };

function load(): Record<ColumnId, boolean> {
  try {
    const kept = JSON.parse(localStorage.getItem(STORE) ?? '{}');
    return { ...DEFAULTS, ...Object.fromEntries(COLUMN_IDS.filter((id) => typeof kept?.[id] === 'boolean').map((id) => [id, kept[id]])) };
  } catch {
    return { ...DEFAULTS };
  }
}

export const columns = $state<Record<ColumnId, boolean>>(load());

export function toggleColumn(id: ColumnId) {
  columns[id] = !columns[id];
  try {
    localStorage.setItem(STORE, JSON.stringify({ ...columns }));
  } catch {
    /* the browser keeps nothing: the choice lasts until the page is closed */
  }
}

// The headers of the page read that a person keeps as columns, by topic (six at most), in this browser.
export const HEADER_MAX = 6;
const HSTORE = 'koncierge.messages.headerColumns';
function loadHeaders(): Record<string, string[]> {
  try {
    const kept = JSON.parse(localStorage.getItem(HSTORE) ?? '{}');
    return kept && typeof kept === 'object' && !Array.isArray(kept) ? kept : {};
  } catch {
    return {};
  }
}
const headerKept = $state<Record<string, string[]>>(loadHeaders());
const topicKey = (cluster: string, topic: string) => `${cluster}/${topic}`;

export function headerColumns(cluster: string, topic: string): string[] {
  const v = headerKept[topicKey(cluster, topic)];
  return Array.isArray(v) ? v.filter((n) => typeof n === 'string').slice(0, HEADER_MAX) : [];
}

export function toggleHeaderColumn(cluster: string, topic: string, name: string) {
  const now = headerColumns(cluster, topic);
  const next = now.includes(name) ? now.filter((n) => n !== name) : now.length < HEADER_MAX ? [...now, name] : now;
  headerKept[topicKey(cluster, topic)] = next;
  try {
    localStorage.setItem(HSTORE, JSON.stringify({ ...headerKept }));
  } catch {
    /* the browser keeps nothing: the choice lasts until the page is closed */
  }
}

/** The header names of the messages, sorted, once each. */
export function headerNamesOf(items: { headers?: Record<string, string> | null }[]): string[] {
  const names = new Set<string>();
  for (const m of items) for (const n of Object.keys(m.headers ?? {})) names.add(n);
  return [...names].sort((a, b) => a.localeCompare(b));
}

// What a message says of where it comes from, in this order. `traceparent` is a trace, not an origin.
export const ORIGIN_HEADERS = ['source-app', 'application', 'producer', 'client.id'];

/** The name of the header that gives the origin of a message and its value; none when no such header is there. */
export function originOf(headers: Record<string, string> | null | undefined): { header: string; value: string } | undefined {
  if (!headers) return undefined;
  const names = Object.keys(headers);
  for (const want of ORIGIN_HEADERS) {
    const header = names.find((n) => n.toLowerCase() === want);
    if (header !== undefined) return { header, value: headers[header] };
  }
  return undefined;
}

/** The grid of a line (and of the heads above): what the columns kept make of it, and the headers taken as columns. */
export function gridOf(withPartition: boolean, headers = 0): string {
  return ['1rem', withPartition && '3.4rem', '5.5rem', columns.date && '11.5rem', columns.age && '4.6rem', '7rem', columns.size && '4.8rem', columns.schema && '5.2rem', columns.origin && '8rem', ...Array<string>(headers).fill('7rem'), 'minmax(0, 1fr)'].filter(Boolean).join(' ');
}

/** How long before the reading a message was written: 9 s, 3 min 02 s, then the usual lengths. */
export function ageOf(timestamp: number, readAt: number | undefined): string {
  if (!readAt) return '';
  const s = Math.max(0, Math.round((readAt - timestamp) / 1000));
  if (s < 60) return `${s} s`;
  if (s < 3600) return `${Math.floor(s / 60)} min ${String(s % 60).padStart(2, '0')} s`;
  return duration(s * 1000);
}

// The fields a person keeps as columns in the reader, by topic; no choice: the reader takes what its width holds.
const FSTORE = 'koncierge.messages.fieldColumns';
function loadFields(): Record<string, string[]> {
  try {
    const kept = JSON.parse(localStorage.getItem(FSTORE) ?? '{}');
    return kept && typeof kept === 'object' && !Array.isArray(kept) ? kept : {};
  } catch {
    return {};
  }
}
const fieldKept = $state<Record<string, string[]>>(loadFields());

export function fieldColumns(cluster: string, topic: string): string[] | null {
  const v = fieldKept[topicKey(cluster, topic)];
  return Array.isArray(v) && v.length ? v : null;
}

export function setFieldColumns(cluster: string, topic: string, names: string[]) {
  fieldKept[topicKey(cluster, topic)] = names;
  try {
    localStorage.setItem(FSTORE, JSON.stringify({ ...fieldKept }));
  } catch {
    /* the browser keeps nothing: the choice lasts until the page is closed */
  }
}

// Columns or JSON text, by topic, when a person has chosen; no choice: the reader decides from what it read.
export type ReadView = 'columns' | 'json';
const VSTORE = 'koncierge.messages.readView';
function loadViews(): Record<string, ReadView> {
  try {
    const kept = JSON.parse(localStorage.getItem(VSTORE) ?? '{}');
    return kept && typeof kept === 'object' && !Array.isArray(kept) ? kept : {};
  } catch {
    return {};
  }
}
const viewKept = $state<Record<string, ReadView>>(loadViews());

export function readView(cluster: string, topic: string): ReadView | null {
  const v = viewKept[topicKey(cluster, topic)];
  return v === 'columns' || v === 'json' ? v : null;
}

export function setReadView(cluster: string, topic: string, view: ReadView) {
  viewKept[topicKey(cluster, topic)] = view;
  try {
    localStorage.setItem(VSTORE, JSON.stringify({ ...viewKept }));
  } catch {
    /* the browser keeps nothing: the choice lasts until the page is closed */
  }
}
