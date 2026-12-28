// What the column at the right says of the chosen message: its fields, and whether one of them can start a filter. Pure: no Svelte, no
// DOM. A value hidden by the masking is never the start of a filter, and one hidden whole gives no field.
import type { Message } from '../../../lib/api/messages';
import type { Facts } from './facts.ts';
import { blindOf, cellOf } from './rows.ts';
import { fromBase64, isText } from '../../../lib/messages/bytes.ts';

/** The longest value of a filter (`LIMITS.value` of the filters). */
const VALUE_MAX = 256;

export interface Field {
  name: string;
  text: string;
  kind: 'value' | 'masked' | 'absent';
  rule?: string;
  category?: string;
  /** Why « Filtrer sur » and « Exclure » are off; absent: they are on. */
  off?: 'masked' | 'cut' | 'long';
  /** No button at all: nothing to compare with (absent, a list, an empty object, null). */
  bare: boolean;
}

/** The paths of the fields in the order the value writes them, which is that of its schema: the cells come as a map, sorted by name. */
function writtenOrder(text: string): Map<string, number> {
  const order = new Map<string, number>();
  const walk = (prefix: string, o: unknown) => {
    for (const [k, v] of Object.entries(o as object)) {
      if (v && typeof v === 'object' && !Array.isArray(v) && Object.keys(v).length) walk(`${prefix}${k}.`, v);
      else order.set(prefix + k, order.size);
    }
  };
  try {
    walk('', JSON.parse(text));
  } catch {
    /* not JSON: the fields stay as they come */
  }
  return order;
}

/** The fields of the message, then those that the others of its topic have and it has not. None for a value hidden, unreadable or without fields. */
export function fieldsOf(m: Message, facts: Facts): Field[] {
  if (blindOf(m) || m.value_null || !m.cells) return [];
  const lack = facts.lacks.find((l) => l.shape === m.shape)?.fields ?? [];
  const order = writtenOrder(m.value.text);
  const at = (name: string) => order.get(name) ?? order.size;
  const cells = Object.entries(m.cells).sort(([a], [b]) => at(a) - at(b));
  const out = cells.map(([name, c]): Field => {
    const cell = cellOf(m, name);
    const text = cell.kind === 'text' || cell.kind === 'number' || cell.kind === 'masked' ? cell.text : '';
    const bare = c.kind === 'array' || c.kind === 'object' || c.kind === 'null';
    if (cell.kind === 'masked') return { name, text, kind: 'masked', rule: cell.rule, category: cell.category, off: 'masked', bare };
    const off = c.truncated ? 'cut' : text.length > VALUE_MAX ? 'long' : undefined;
    return { name, text, kind: 'value', ...(off ? { off } : {}), bare };
  });
  for (const name of lack) if (!m.cells[name]) out.push({ name, text: '', kind: 'absent', bare: true });
  return out;
}

/** Whether a message read can start a new one: its value and its key are those written, none hidden, cut or unreadable. */
export const copiable = (m: Message): boolean => !blindOf(m) && !m.value_null && !m.masked?.length && !m.shape_masked?.length && !m.value.truncated && !m.key.truncated && m.value.format !== 'binary' && m.key.format !== 'binary' && !m.value.undecoded && !m.key.undecoded;

/** The field that the column opens: the first that a filter can start from; '' for none. */
export const firstFilterable = (fields: Field[]): string => fields.find((f) => !f.off && !f.bare)?.name ?? '';

export const found = (fields: Field[], query: string): Field[] => {
  const q = query.trim().toLowerCase();
  return q ? fields.filter((f) => f.name.toLowerCase().includes(q)) : fields;
};

export const headerBytes = (m: Message): number => Object.entries(m.headers ?? {}).reduce((n, [k, v]) => n + new TextEncoder().encode(k + v).length, 0);

/** The bytes of a header that is not text (a hash, a counter); undefined for text, or when the bytes are not given. */
export function binaryHeader(m: Message, name: string): Uint8Array | undefined {
  const r = m.raw?.headers?.[name];
  if (!r || r.truncated) return undefined;
  const b = fromBase64(r.base64);
  return isText(b) ? undefined : b;
}

/** « Copier le message »: where it is, its headers, its key and its value, as the screen has them (masked where a rule hides them). */
export function wholeText(cluster: string, topic: string, m: Message): string {
  let value: unknown = m.value.text;
  if (m.value.format === 'json' && !m.value.truncated) {
    try {
      value = JSON.parse(m.value.text);
    } catch {
      /* copied as text */
    }
  }
  return JSON.stringify({ cluster, topic, partition: m.partition, offset: m.offset, timestamp: new Date(m.timestamp).toISOString(), headers: m.headers ?? {}, key: m.key_null ? null : m.key.text, value: m.value_null ? null : value }, null, 2);
}
