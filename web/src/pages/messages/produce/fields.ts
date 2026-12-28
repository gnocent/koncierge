// From the text of a schema to the lines of the form, and from the lines to the JSON that the server encodes. The JSON is written as
// text, so that a long number keeps all its digits. What the form cannot hold is written as JSON text instead. Pure.
import type { SchemaType } from '../../../lib/api/ecosystem.ts';

/** More lines than this and the message is written as text. */
export const MAX_FIELDS = 60;

/** `json`: typed as JSON (a list, a choice between values that are not texts). `group`: a record, whose fields follow. */
export type Kind = 'text' | 'integer' | 'number' | 'boolean' | 'enum' | 'json' | 'group';

export interface Field {
  name: string;
  /** As the server names it in a refusal: `customer.birth`. */
  path: string;
  depth: number;
  kind: Kind;
  /** What is shown beside the name. */
  type: string;
  /** Nothing is written in its place when it is left out. */
  required: boolean;
  nullable: boolean;
  options?: string[];
  /** The default of the schema, as JSON. */
  fallback?: string;
}

/** Why the form is JSON text. */
export type AsText = 'protobuf' | 'union' | 'map' | 'many' | 'root' | 'recursive' | 'reference' | 'unreadable';

export type Form = { fields: Field[] } | { asText: AsText };

/** What is typed, by path: absent leaves the field out, null writes null. */
export type Values = Record<string, string | null | undefined>;

class Refused extends Error {
  why: AsText;
  constructor(why: AsText) {
    super(why);
    this.why = why;
  }
}

type Json = null | boolean | number | string | Json[] | { [k: string]: Json };
type Obj = { [k: string]: Json };
const isObj = (v: Json | undefined): v is Obj => typeof v === 'object' && v !== null && !Array.isArray(v);

/** The lines, in the order of the schema, and the bound held while they come. */
function lines() {
  const out: Field[] = [];
  return {
    out,
    push(f: Field) {
      if (out.push(f) > MAX_FIELDS) throw new Refused('many');
    },
  };
}
type Lines = ReturnType<typeof lines>;

const join = (path: string, name: string) => (path ? `${path}.${name}` : name);

// ───── Avro

const PRIMITIVES = new Set(['null', 'boolean', 'int', 'long', 'float', 'double', 'bytes', 'string']);

function avro(schema: Json, out: Lines): void {
  const named = new Map<string, { node: Obj; space: string }>();
  const open = new Set<Obj>();

  const full = (name: string, space: string) => (name.includes('.') ? name : space ? `${space}.${name}` : name);

  /** A type as its node and the namespace it is read in; a name is followed. */
  function resolve(t: Json, space: string): { node: Obj | Json[]; space: string } {
    if (Array.isArray(t)) return { node: t, space };
    if (typeof t === 'string') {
      if (PRIMITIVES.has(t)) return { node: { type: t }, space };
      const known = named.get(full(t, space)) ?? named.get(t);
      if (!known) throw new Refused('reference');
      return known;
    }
    if (!isObj(t)) throw new Refused('unreadable');
    // `{"type": {…}}` and `{"type": "a.Name"}` are that type.
    if (typeof t.type !== 'string' || (!PRIMITIVES.has(t.type) && !['record', 'error', 'enum', 'fixed', 'array', 'map'].includes(t.type))) return resolve(t.type, space);
    let own = space;
    if (typeof t.name === 'string') {
      const name = full(t.name, typeof t.namespace === 'string' ? t.namespace : space);
      own = name.slice(0, Math.max(0, name.lastIndexOf('.')));
      named.set(name, { node: t, space: own });
    }
    return { node: t, space: own };
  }

  /** Names declared below a list are known to what follows; a map or a choice there needs no line. */
  function declare(t: Json, space: string): void {
    const { node, space: own } = resolve(t, space);
    if (Array.isArray(node)) return node.forEach((b) => declare(b, own));
    if (open.has(node)) return;
    open.add(node);
    if (Array.isArray(node.fields)) node.fields.forEach((f) => isObj(f) && declare(f.type, own));
    if (node.items !== undefined) declare(node.items, own);
    if (node.values !== undefined) declare(node.values, own);
    open.delete(node);
  }

  const label = (node: Obj, space: string): string => {
    if (typeof node.logicalType === 'string') return node.logicalType;
    if (node.type !== 'array') return String(node.type);
    const items = resolve(node.items, space);
    return Array.isArray(items.node) ? 'array' : `array<${label(items.node, items.space)}>`;
  };

  function field(name: string, path: string, depth: number, type: Json, space: string, fallback: Json | undefined): void {
    let at = resolve(type, space);
    let nullable = false;
    if (Array.isArray(at.node)) {
      const branches = at.node.map((b) => resolve(b, at.space));
      const other = branches.filter((b) => Array.isArray(b.node) || b.node.type !== 'null');
      if (other.length !== 1 || branches.length > 2) throw new Refused('union');
      nullable = branches.length === 2;
      at = other[0];
    }
    const node = at.node as Obj;
    const base: Field = {
      name, path, depth, kind: 'text', type: label(node, at.space), required: fallback === undefined, nullable,
      ...(fallback === undefined ? {} : { fallback: JSON.stringify(fallback) }),
    };
    switch (node.type) {
      case 'record':
      case 'error':
        out.push({ ...base, kind: 'group', type: 'record' });
        return record(node, at.space, path, depth + 1);
      case 'map':
        throw new Refused('map');
      case 'array':
        declare(node.items, at.space);
        return out.push({ ...base, kind: 'json' });
      case 'enum':
        return out.push({ ...base, kind: 'enum', options: (node.symbols as string[]) ?? [] });
      case 'boolean':
        return out.push({ ...base, kind: 'boolean' });
      case 'null':
        return out.push({ ...base, kind: 'json', required: false, nullable: true });
      case 'int':
      case 'long':
        // A date or a time is also taken as a text.
        return out.push({ ...base, kind: 'integer' });
      case 'float':
      case 'double':
        return out.push({ ...base, kind: 'number' });
      default:
        // string, bytes, fixed, and a decimal, which a text writes exactly.
        return out.push(base);
    }
  }

  function record(node: Obj, space: string, path: string, depth: number): void {
    if (open.has(node)) throw new Refused('recursive');
    open.add(node);
    if (!Array.isArray(node.fields)) throw new Refused('unreadable');
    for (const f of node.fields) {
      if (!isObj(f) || typeof f.name !== 'string') throw new Refused('unreadable');
      field(f.name, join(path, f.name), depth, f.type, space, f.default);
    }
    open.delete(node);
  }

  const root = resolve(schema, '');
  if (Array.isArray(root.node) || (root.node.type !== 'record' && root.node.type !== 'error')) throw new Refused('root');
  record(root.node, root.space, '', 0);
}

// ───── JSON Schema

function jsonSchema(schema: Json, out: Lines): void {
  const open = new Set<Obj>();

  /** A schema with its `$ref` followed, inside the document only. */
  function resolve(s: Json | undefined): Obj {
    const seen = new Set<string>();
    while (isObj(s) && typeof s.$ref === 'string') {
      const ref = s.$ref;
      if (!ref.startsWith('#')) throw new Refused('reference');
      if (seen.has(ref)) throw new Refused('recursive');
      seen.add(ref);
      let at: Json | undefined = schema;
      for (const step of ref.slice(1).split('/').filter(Boolean)) at = isObj(at) ? at[step.replaceAll('~1', '/').replaceAll('~0', '~')] : undefined;
      if (at === undefined) throw new Refused('reference');
      s = at;
    }
    if (s === true) return {};
    if (!isObj(s)) throw new Refused('unreadable');
    return s;
  }

  const isNull = (s: Obj) => s.type === 'null';

  function field(name: string, path: string, depth: number, given: Json, required: boolean): void {
    let s = resolve(given);
    let nullable = false;
    const choice = s.anyOf ?? s.oneOf;
    if (Array.isArray(choice)) {
      const branches = choice.map(resolve);
      const other = branches.filter((b) => !isNull(b));
      if (other.length !== 1) throw new Refused('union');
      nullable = other.length < branches.length;
      s = other[0];
    }
    if (s.allOf !== undefined) throw new Refused('union');
    let types = Array.isArray(s.type) ? (s.type as string[]) : typeof s.type === 'string' ? [s.type] : [];
    if (types.includes('null')) {
      nullable = true;
      types = types.filter((t) => t !== 'null');
    }
    if (types.length > 1) throw new Refused('union');
    const type = types[0] ?? (isObj(s.properties) ? 'object' : undefined);
    const base: Field = {
      name, path, depth, kind: 'json', type: typeof s.format === 'string' ? s.format : (type ?? 'json'), required, nullable,
      ...(s.default === undefined ? {} : { fallback: JSON.stringify(s.default) }),
    };
    const values = Array.isArray(s.enum) ? s.enum : undefined;
    if (values) {
      nullable ||= values.includes(null);
      const list = values.filter((v) => v !== null);
      if (list.every((v) => typeof v === 'string')) return out.push({ ...base, nullable, kind: 'enum', type: 'enum', options: list as string[] });
      const kind = type === 'integer' || type === 'number' || type === 'boolean' ? type : 'json';
      return out.push({ ...base, nullable, kind, options: list.map((v) => JSON.stringify(v)) });
    }
    if (type === 'object') {
      if (!isObj(s.properties)) {
        if (isObj(s.additionalProperties) || s.patternProperties !== undefined) throw new Refused('map');
        return out.push(base);
      }
      out.push({ ...base, kind: 'group' });
      return object(s, path, depth + 1);
    }
    const kind: Kind = type === 'string' ? 'text' : type === 'integer' || type === 'number' || type === 'boolean' ? type : 'json';
    if (type === 'array') {
      const items = isObj(s.items) && typeof s.items.type === 'string' ? `<${s.items.type}>` : '';
      return out.push({ ...base, type: `array${items}` });
    }
    out.push({ ...base, kind });
  }

  function object(s: Obj, path: string, depth: number): void {
    if (open.has(s)) throw new Refused('recursive');
    open.add(s);
    const required = Array.isArray(s.required) ? s.required : [];
    for (const [name, sub] of Object.entries(s.properties as Obj)) field(name, join(path, name), depth, sub, required.includes(name));
    open.delete(s);
  }

  const root = resolve(schema);
  if (!isObj(root.properties)) throw new Refused(isObj(root.additionalProperties) ? 'map' : 'root');
  if (root.anyOf ?? root.oneOf ?? root.allOf) throw new Refused('union');
  object(root, '', 0);
}

export function formOf(type: SchemaType, schema: string): Form {
  if (type === 'PROTOBUF') return { asText: 'protobuf' };
  const out = lines();
  try {
    const parsed = JSON.parse(schema) as Json;
    (type === 'AVRO' ? avro : jsonSchema)(parsed, out);
  } catch (e) {
    return { asText: e instanceof Refused ? e.why : 'unreadable' };
  }
  return { fields: out.out };
}

// ───── the JSON

const INTEGER = /^-?(0|[1-9]\d*)$/;
const NUMBER = /^-?(0|[1-9]\d*)(\.\d+)?([eE][+-]?\d+)?$/;

/** The text of one typed value; undefined leaves the field out. What does not fit its kind goes as a text, for the server to refuse. */
function written(f: Field, typed: string | null | undefined): string | undefined {
  if (typed === null) return 'null';
  if (typed === undefined) return undefined;
  // An empty box is an empty text where one must be written, and nothing elsewhere.
  if (typed === '') return f.kind === 'text' && f.required && !f.nullable ? '""' : undefined;
  const t = typed.trim();
  switch (f.kind) {
    case 'integer':
      return INTEGER.test(t) ? t : JSON.stringify(typed);
    case 'number':
      return NUMBER.test(t) ? t : JSON.stringify(typed);
    case 'boolean':
      return t === 'true' || t === 'false' ? t : JSON.stringify(typed);
    case 'json':
      // Kept as typed, never rewritten: a long number inside keeps its digits.
      try {
        JSON.parse(t);
        return t;
      } catch {
        return JSON.stringify(typed);
      }
    default:
      return JSON.stringify(typed);
  }
}

/** The message as JSON text, the fields in the order of the schema. */
export function jsonOf(fields: Field[], values: Values): string {
  let i = 0;
  /** The members of the group that starts at `i`, at `depth`. */
  const members = (depth: number): string[] => {
    const out: string[] = [];
    while (i < fields.length && fields[i].depth === depth) {
      const f = fields[i++];
      let text: string | undefined;
      if (f.kind === 'group') {
        const inner = members(depth + 1);
        // A group that must be there is written even empty: the server then names the fields it lacks.
        text = values[f.path] === null ? 'null' : inner.length || (f.required && !f.nullable) ? `{${inner.join(',')}}` : undefined;
      } else text = written(f, values[f.path]);
      if (text !== undefined) out.push(`${JSON.stringify(f.name)}:${text}`);
    }
    return out;
  };
  return `{${members(0).join(',')}}`;
}
