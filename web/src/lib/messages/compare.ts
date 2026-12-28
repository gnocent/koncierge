// Pairing of the fields of two messages and the verdict on their values (v33, lot C4a, decisions 5 and 6).
// Everything comes from the page already read: the shapes of `structure` and the `cells` of the messages. Nothing is read again.
// A value that the masking hides is neither equal nor different: "masked: not compared".
import type { Message, ShapeGenre, Structure, TableCell } from '../api/messages';

export type Verdict =
  | 'same' // same type, same JSON writing of a scalar
  | 'otherValue' // same type, another value
  | 'otherWriting' // a number written differently (1.0 and 1)
  | 'retyped'
  | 'appears'
  | 'disappears'
  | 'masked' // masked on at least one side: not compared
  | 'notCompared'; // list, cut cell, cut value, name with a dot, field beyond the columns: never "same"

export interface Row {
  path: string[];
  a?: ShapeGenre;
  b?: ShapeGenre;
  verdict: Verdict;
  /** The JSON writing of a scalar, when it is known and the side is not masked. */
  aText?: string;
  bText?: string;
  /** True when an ancestor of the path is retyped, appears or disappears: the row is told by the ancestor. */
  nested: boolean;
}

export interface MetaRow {
  side: 'key' | 'header';
  /** The name of a header; it is told for a masked one only when the page says it (`headers.<name>` of `shape_masked`), and never its value. */
  name?: string;
  verdict: 'same' | 'otherValue' | 'appears' | 'disappears' | 'masked' | 'notCompared';
  aText?: string;
  bText?: string;
}

export type Why = 'ok' | 'noStructure' | 'noShape' | 'maskedValue' | 'cutShape';

export interface Pairing {
  why: Why;
  rows: Row[];
  /** The sides that the masking hid whole on either message: key, header (without its name), value. */
  maskedSides: ('key' | 'header' | 'value')[];
  /** The key and the headers set side by side: present, equal, different, absent; a side the masking aims at is « masked » and never read. */
  meta: MetaRow[];
  /** The type of the whole document of each message, when it differs and neither is masked: « the root changes type ». */
  root?: { a: ShapeGenre; b: ShapeGenre };
}


const keyOf = (path: string[]) => JSON.stringify(path);

/** The fields of the shape of a message, by path. */
function fieldsOf(st: Structure, m: Message): Map<string, ShapeGenre> | null {
  if (m.shape === undefined) return null;
  const out = new Map<string, ShapeGenre>();
  for (const i of st.shapes[m.shape] ?? []) {
    const f = st.fields[i];
    // The root of the document has no path (the server writes null): it is not a field.
    if (f?.path?.length) out.set(keyOf(f.path), f.genre);
  }
  return out;
}

/** The genre of the root of the document (the field with no path), if the shape has one. */
function rootOf(st: Structure, m: Message): ShapeGenre | undefined {
  if (m.shape === undefined) return undefined;
  for (const i of st.shapes[m.shape] ?? []) if (!st.fields[i]?.path?.length) return st.fields[i]?.genre;
  return undefined;
}

/** The JSON writing of a scalar cell, or undefined when it is not one (or is cut). */
export function scalarText(c: TableCell | undefined): string | undefined {
  if (!c || c.truncated || c.text === undefined) return undefined;
  switch (c.kind) {
    case 'string':
      return JSON.stringify(c.text);
    case 'number':
    case 'bool':
      return c.text;
    case 'null':
      return 'null';
    default:
      return undefined;
  }
}

/** The two sides as they are written on a line: without the quotes of a text, kept when they alone tell a number from a text. */
export function sides<T extends string | null | undefined>(a: T, b: T): [T, T] {
  const bare = (x: T) => (typeof x === 'string' ? x.replace(/^"(.*)"$/, '$1') : x) as T;
  return a !== b && bare(a) === bare(b) ? [a, b] : [bare(a), bare(b)];
}

/** A number as a double when it is written with 15 digits or fewer: above, two writings are never said equal. */
function exactNumber(text: string): number | null {
  const digits = text.replace(/[-+.]|[eE][-+]?\d+$/g, '').replace(/^0+/, '');
  if (digits.length > 15) return null;
  const n = Number(text);
  return Number.isFinite(n) ? n : null;
}

function valueVerdict(path: string[], genre: ShapeGenre, a: Message, b: Message): { v: Verdict; at?: string; bt?: string } {
  // A list, a name with a dot (the cells are keyed by dotted path) or a field beyond the cells: not compared.
  if (genre === 'list' || path.some((s) => s.includes('.') || s === '[]')) return { v: 'notCompared' };
  const dotted = path.join('.');
  const ca = a.cells?.[dotted];
  const cb = b.cells?.[dotted];
  const at = scalarText(ca);
  const bt = scalarText(cb);
  if (at === undefined || bt === undefined || ca?.kind !== cb?.kind) return { v: 'notCompared', at, bt };
  if (at === bt) return { v: 'same', at, bt };
  if (ca?.kind === 'number') {
    const x = exactNumber(at);
    const y = exactNumber(bt);
    if (x !== null && y !== null && x === y) return { v: 'otherWriting', at, bt };
  }
  return { v: 'otherValue', at, bt };
}

/** The key and the headers of two messages. A key the masking changed in any way is not read: the side is told apart (`maskedSides`). */
function metaOf(a: Message, b: Message, keyMasked: boolean, maskedHeaders: string[]): MetaRow[] {
  const out: MetaRow[] = [];
  if (!keyMasked) {
    const ka = a.key_null ? undefined : a.key.text;
    const kb = b.key_null ? undefined : b.key.text;
    if (ka !== undefined || kb !== undefined) {
      const cut = !!a.key.truncated || !!b.key.truncated;
      out.push({ side: 'key', verdict: ka === undefined ? 'appears' : kb === undefined ? 'disappears' : cut ? 'notCompared' : ka === kb ? 'same' : 'otherValue', aText: ka, bText: kb });
    }
  }
  const names = new Set<string>([...Object.keys(a.headers ?? {}), ...Object.keys(b.headers ?? {})].filter((n) => !maskedHeaders.includes(n)));
  for (const name of [...names].sort()) {
    const ha = a.headers?.[name];
    const hb = b.headers?.[name];
    out.push({ side: 'header', name, verdict: ha === undefined ? 'appears' : hb === undefined ? 'disappears' : ha === hb ? 'same' : 'otherValue', aText: ha, bText: hb });
  }
  for (const name of maskedHeaders) out.push({ side: 'header', name, verdict: 'masked' });
  return out;
}

/** Pairs the fields of the shapes of two messages of a page. A message whose value has no shape, or whose shape was cut, gives no row. */
export function pair(st: Structure | undefined, a: Message, b: Message): Pairing {
  // The server says `key`, `value` and `headers.<name>`; a header whose name it does not say is `header`.
  const told = [...(a.shape_masked ?? []), ...(b.shape_masked ?? [])] as string[];
  const sides = new Set<string>(told);
  const maskedHeaders = [...new Set(told.filter((s) => s.startsWith('headers.')).map((s) => s.slice('headers.'.length)))];
  const maskedSides = (['key', 'header', 'value'] as const).filter((s) => sides.has(s));
  const meta = metaOf(a, b, sides.has('key'), maskedHeaders);
  if (!st) return { why: 'noStructure', rows: [], maskedSides, meta };
  if (sides.has('value')) return { why: 'maskedValue', rows: [], maskedSides, meta };
  const fa = fieldsOf(st, a);
  const fb = fieldsOf(st, b);
  if (!fa || !fb) return { why: 'noShape', rows: [], maskedSides, meta };
  const cut = new Set(st.cut_shapes ?? []);
  if ((a.shape !== undefined && cut.has(a.shape)) || (b.shape !== undefined && cut.has(b.shape))) return { why: 'cutShape', rows: [], maskedSides, meta };

  const order: string[] = [...fa.keys()];
  for (const k of fb.keys()) if (!fa.has(k)) order.push(k);
  const rows: Row[] = order.map((k) => {
    const path = JSON.parse(k) as string[];
    const ga = fa.get(k);
    const gb = fb.get(k);
    const row: Row = { path, a: ga, b: gb, verdict: 'same', nested: false };
    if (ga === undefined) row.verdict = 'appears';
    else if (gb === undefined) row.verdict = 'disappears';
    else if (ga === 'masked' || gb === 'masked') row.verdict = 'masked';
    else if (ga !== gb) row.verdict = 'retyped';
    else if (ga === 'object') row.verdict = 'same';
    else {
      const r = valueVerdict(path, ga, a, b);
      row.verdict = r.v;
      row.aText = r.at;
      row.bText = r.bt;
    }
    if (row.verdict !== 'masked') {
      if (ga && ga !== 'list' && ga !== 'object' && ga !== 'masked' && row.aText === undefined) row.aText = scalarText(a.cells?.[path.join('.')]);
      if (gb && gb !== 'list' && gb !== 'object' && gb !== 'masked' && row.bText === undefined) row.bText = scalarText(b.cells?.[path.join('.')]);
    }
    return row;
  });
  // A row under a path that is retyped, appears or disappears is retold by that path.
  const retold = new Set(rows.filter((r) => r.verdict === 'retyped' || r.verdict === 'appears' || r.verdict === 'disappears').map((r) => keyOf(r.path)));
  for (const r of rows) {
    for (let n = 1; n < r.path.length; n++) {
      if (retold.has(keyOf(r.path.slice(0, n)))) {
        r.nested = true;
        break;
      }
    }
  }
  const ra = rootOf(st, a);
  const rb = rootOf(st, b);
  const root = ra && rb && ra !== rb && ra !== 'masked' && rb !== 'masked' ? { a: ra, b: rb } : undefined;
  return { why: 'ok', rows, maskedSides, root, meta };
}

/** The rows that the view « Différences » draws: not the identical ones, not those told by an ancestor. */
export function differences(p: Pairing): Row[] {
  return p.rows.filter((r) => !r.nested && r.verdict !== 'same');
}


/** What the view « Différences » draws: the real differences, and the fields that could not be compared counted apart (folded in one line, never one line each). */
export function split(p: Pairing): { rows: Row[]; uncompared: number } {
  const d = differences(p);
  return { rows: d.filter((r) => r.verdict !== 'notCompared'), uncompared: d.filter((r) => r.verdict === 'notCompared').length };
}

/** How many times bigger the second message is than the first (at least 2 either way), or null. */
export function sizeRatio(a: Message, b: Message): { times: number; bigger: 'a' | 'b' } | null {
  const x = a.size ?? 0;
  const y = b.size ?? 0;
  if (!x || !y) return null;
  const hi = Math.max(x, y);
  const lo = Math.min(x, y);
  return hi / lo >= 2 ? { times: Math.round(hi / lo), bigger: y >= x ? 'b' : 'a' } : null;
}
