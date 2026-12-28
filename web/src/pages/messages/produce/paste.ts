// « Coller du JSON » and « Partir d'un message lu »: from a JSON text to the messages of the form. Each value is kept as it was written,
// never parsed and written again: a long number keeps all its digits. Pure.
import type { ShownSchema } from '../../../lib/api/messages';
import type { Side } from '../../../lib/produce';
import { jsonOf, type Field, type Values } from './fields.ts';

/** The index after the JSON value that starts at `i`, in a text already known to parse. */
function after(text: string, i: number): number {
  let depth = 0;
  for (; i < text.length; i++) {
    const c = text[i];
    if (c === '"') {
      while (text[++i] !== '"') if (text[i] === '\\') i++;
    } else if (c === '{' || c === '[') depth++;
    else if (c === '}' || c === ']') {
      if (depth === 0) return i;
      depth--;
    } else if (c === ',' && depth === 0) return i;
  }
  return i;
}

/** The members of an object or the items of a list, as their source text. */
function parts(text: string): string[] {
  const t = text.trim();
  const out: string[] = [];
  for (let i = 1; i < t.length - 1; i = after(t, i) + 1) {
    const part = t.slice(i, after(t, i)).trim();
    if (part) out.push(part);
  }
  return out;
}

const parses = (text: string) => {
  try {
    JSON.parse(text);
    return true;
  } catch {
    return false;
  }
};

export type Pasted = { values: string[]; more: number } | { fault: 'empty' | 'json'; line?: number };

/** One value, a list (each item a message) or one value a line; `most` at most, `more` counts those left out. */
export function pasted(text: string, most: number): Pasted {
  const t = text.trim();
  if (!t) return { fault: 'empty' };
  let all: string[];
  if (parses(t)) all = t.startsWith('[') ? parts(t) : [t];
  else {
    const lines = t.split('\n').map((l) => l.trim());
    const bad = lines.findIndex((l) => l !== '' && !parses(l));
    if (bad >= 0) return { fault: 'json', line: bad + 1 };
    all = lines.filter(Boolean);
  }
  if (!all.length) return { fault: 'empty' };
  return { values: all.slice(0, most), more: Math.max(0, all.length - most) };
}

/** What the lines of a schema show of a JSON value. What has no line is left to the value itself, which is sent as it is. */
export function valuesFrom(fields: Field[], value: string): Values {
  const out: Values = {};
  if (!parses(value)) return out;
  const read = (text: string, path: string) => {
    if (!text.trim().startsWith('{')) return;
    for (const member of parts(text)) {
      const colon = afterName(member);
      const at = (path ? `${path}.` : '') + (JSON.parse(member.slice(0, colon)) as string);
      const raw = member.slice(member.indexOf(':', colon) + 1).trim();
      const f = fields.find((x) => x.path === at);
      if (!f) continue;
      if (raw === 'null') out[at] = null;
      else if (f.kind === 'group') read(raw, at);
      else out[at] = raw.startsWith('"') ? (JSON.parse(raw) as string) : raw;
    }
  };
  read(value, '');
  return out;
}

/** Why a value is not shown on the lines: not a JSON object, members that have no line, or members a line would write otherwise. */
export type Why = { kind: 'json' } | { kind: 'unknown' | 'other'; paths: string[] };

/** A JSON text without its spacing, numbers kept as written. */
function canon(text: string): string {
  const t = text.trim();
  if (t.startsWith('{')) return `{${parts(t).map((m) => `${canon(m.slice(0, afterName(m)))}:${canon(m.slice(m.indexOf(':', afterName(m)) + 1))}`).sort().join(',')}}`;
  if (t.startsWith('[')) return `[${parts(t).map(canon).join(',')}]`;
  return t.startsWith('"') ? JSON.stringify(JSON.parse(t)) : t;
}

const members = (text: string) => new Map(parts(text).map((m) => [JSON.parse(m.slice(0, afterName(m))) as string, m.slice(m.indexOf(':', afterName(m)) + 1).trim()]));

/** What the lines would lose of a value as soon as one of them is typed; null: nothing, they can show it. */
export function keptAsText(fields: Field[], value: string): Why | null {
  if (!value.trim()) return null;
  if (!parses(value) || !value.trim().startsWith('{')) return { kind: 'json' };
  const unknown: string[] = [];
  const other: string[] = [];
  const compare = (given: string, made: string, path: string) => {
    const after = members(made);
    for (const [name, raw] of members(given)) {
      const at = path ? `${path}.${name}` : name;
      const f = fields.find((x) => x.path === at);
      const got = after.get(name);
      if (!f) unknown.push(at);
      else if (f.kind === 'group' && raw.startsWith('{') && got?.startsWith('{')) compare(raw, got, at);
      else if (got === undefined || canon(got) !== canon(raw)) other.push(at);
    }
  };
  compare(value, jsonOf(fields, valuesFrom(fields, value)), '');
  return unknown.length ? { kind: 'unknown', paths: unknown } : other.length ? { kind: 'other', paths: other } : null;
}

/** A message on the lines of a schema that has just arrived: from its value, which is never changed here. */
export function onLines<D extends { value: string; values: Values; asText?: boolean; spread?: boolean }>(fields: Field[], d: D): D {
  const asText = keptAsText(fields, d.value) !== null;
  return { ...d, spread: false, asText, values: asText ? {} : valuesFrom(fields, d.value) };
}

/** A key or headers alone, on the lines of a schema: the value is what the empty lines write, for the server to judge. */
export function sentValue<D extends { key: string; value: string; headers: string; values: Values; asText?: boolean }>(fields: Field[] | null, d: D): D {
  return fields && !d.asText && !d.value && (d.key || d.headers) ? { ...d, value: jsonOf(fields, d.values) } : d;
}

/** What a message copied from one read was encoded with. */
export interface Needs {
  value?: ShownSchema;
  key?: ShownSchema;
}

/** The first side of a copied message that the form would not encode as it was read; null: none. */
export function encodingLacking(drafts: { needs?: Needs }[], value: Side, key: Side): { role: 'value' | 'key'; schema: ShownSchema } | null {
  for (const d of drafts) {
    for (const [role, side] of [['value', value], ['key', key]] as const) {
      const schema = d.needs?.[role];
      if (!schema) continue;
      const format = schema.type === 'AVRO' ? 'avro' : schema.type === 'JSON' ? 'jsonschema' : 'protobuf';
      if (side.format !== format || !side.schema || (schema.subject && side.schema.subject !== schema.subject)) return { role, schema };
    }
  }
  return null;
}

/** The side whose format is written through the registry and has no schema yet: what is typed would leave as a plain text. */
export function schemaUnsaid(value: Side, key: Side): 'value' | 'key' | null {
  for (const [role, side] of [['value', value], ['key', key]] as const) if (side.format !== 'text' && side.format !== 'json' && !side.schema) return role;
  return null;
}

/** The index after the string that opens `text`. */
function afterName(text: string): number {
  let i = 0;
  while (text[++i] !== '"') if (text[i] === '\\') i++;
  return i + 1;
}
