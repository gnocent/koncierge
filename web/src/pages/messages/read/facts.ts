// What a page of messages says of itself: the forms, what is the same everywhere, what the odd ones have in common, the sizes,
// the keys and who read them. Pure: no Svelte, no DOM, no clock. Sizes and schemas are those of the messages judged.
import type { Message, MessagePage, ReadBy, ShapeGenre, Structure, TableCell } from '../../../lib/api/messages.ts';

/** Under this share of the messages, a form that lacks a field of the majority one is to look at. */
const MINORITY = 0.1;

export interface Lack {
  /** The index of the form in `structure.shapes`. */
  shape: number;
  messages: number;
  /** The fields that the majority form always has and this one has not, the outermost only. */
  fields: string[];
  partitions: number[];
  /** Set when all of them come from the same producer. */
  producer?: number;
}

/** A field seen with more than one type, the most frequent type first. */
export interface Retyped {
  field: string;
  types: { genre: ShapeGenre; n: number }[];
}

export interface Reader {
  group: string;
  /** The messages of the page whose position is known, and those of them not read. */
  known: number;
  unread: number;
  /** The date (ms) of the oldest message not read; null: none. */
  since: number | null;
}

export interface Readers {
  at: number;
  /** All the consumer groups of the topic, `list` may hold only the first. */
  total: number;
  /** The most behind first. */
  list: Reader[];
}

export interface Facts {
  count: number;
  /** The messages judged, kept or not. */
  judged: number;
  stopped: MessagePage['stopped'];
  failed: number[];
  unreadPartitions: number;
  /** The dates (ms) of the newest and of the oldest message judged; null: none. */
  newest: number | null;
  oldest: number | null;
  size: { median: number; most: number; sketch: boolean } | null;
  /** 0: no message has a form (no structure, text, or all hidden). */
  shapes: number;
  /** Documents of no common shape (see `noCommonShape`): no form is the right one, so none is to look at. */
  variable: boolean;
  /** Too many forms for the server to keep any: there is none to count. */
  tooMany: boolean;
  schemas: number[];
  schemasMasked: boolean;
  /** Fields that every message says the same, when there are several. */
  same: { name: string; text: string }[];
  lacks: Lack[];
  retyped: Retyped[];
  unreadable: Message[];
  /** Values that begin like JSON and stop being it. */
  broken: Message[];
  /** The messages that have a form. */
  shaped: number;
  /** Readable messages shown as text among others that have fields; the broken ones are counted apart. */
  plain: number;
  /** Judged, kept or not, and not JSON: a condition on a field fits none of them. */
  notJson: number;
  /** « Les derniers » over more partitions than asked: one message from the end of each, not the N newest. */
  onePerPartition: boolean;
  /** The messages whose value is hidden as a whole. */
  hiddenWhole: number;
  /** Unreadable, broken or of a minority form. */
  toLook: number;
  masked: { field: string; rule: string }[];
  keys: { distinct: number; masked: boolean };
  /** Null: who reads is not known, which is not the same as nobody. */
  readers: Readers | null;
  /** The partition that holds the most messages of the page, with how many. */
  heaviest: { partition: number; messages: number } | null;
}

export const isUnreadable = (m: Message): boolean => !!m.value.undecoded || m.value.reason === 'undecodable';

const hiddenWhole = (m: Message): boolean => !!m.shape_masked?.includes('value') || !!m.masked?.some((f) => f.path === 'value');

const said = (c: TableCell): string => c.text ?? (c.kind === 'null' ? 'null' : c.kind === 'array' ? `[${c.count ?? 0}]` : '{}');

/** The fields of a form as dotted paths; the elements of a list are not fields of their own. */
function paths(s: Structure, shape: number): Set<string> {
  const out = new Set<string>();
  for (const i of s.shapes[shape] ?? []) {
    const path = s.fields[i]?.path;
    if (path?.length && !path.includes('[]')) out.add(path.join('.'));
  }
  return out;
}

function lacksOf(items: Message[], structure: Structure | undefined): Lack[] {
  if (!structure) return [];
  const by = new Map<number, Message[]>();
  for (const m of items) if (m.shape !== undefined && !isUnreadable(m)) by.set(m.shape, [...(by.get(m.shape) ?? []), m]);
  const order = [...by].sort((a, b) => b[1].length - a[1].length || a[0] - b[0]);
  if (order.length < 2) return [];
  const usual = [...paths(structure, order[0][0])];
  const out: Lack[] = [];
  for (const [shape, list] of order.slice(1)) {
    if (list.length >= items.length * MINORITY) continue;
    const own = paths(structure, shape);
    const gone = usual.filter((p) => !own.has(p));
    const fields = gone.filter((p) => !gone.some((q) => p.startsWith(`${q}.`)));
    if (!fields.length) continue;
    const producers = new Set(list.map((m) => m.meta?.producer_id ?? -1));
    const [producer] = producers;
    out.push({
      shape, messages: list.length, fields, partitions: [...new Set(list.map((m) => m.partition))].sort((a, b) => a - b),
      ...(producers.size === 1 && producer >= 0 ? { producer } : {}),
    });
  }
  return out;
}

function retypedOf(items: Message[], structure: Structure | undefined): Retyped[] {
  if (!structure) return [];
  const by = new Map<string, Map<ShapeGenre, number>>();
  for (const m of items) {
    if (m.shape === undefined || isUnreadable(m)) continue;
    for (const i of structure.shapes[m.shape] ?? []) {
      const f = structure.fields[i];
      if (!f?.path?.length) continue;
      const field = f.path.join('.');
      const types = by.get(field) ?? new Map<ShapeGenre, number>();
      by.set(field, types.set(f.genre, (types.get(f.genre) ?? 0) + 1));
    }
  }
  return [...by]
    .filter(([, types]) => types.size > 1)
    .map(([field, types]) => ({ field, types: [...types].map(([genre, n]) => ({ genre, n })).sort((a, b) => b.n - a.n || a.genre.localeCompare(b.genre)) }))
    .sort((a, b) => a.field.localeCompare(b.field));
}

/** Whether a consumer group has read a message; null: its position is not known. */
export function hasRead(by: ReadBy, group: number, m: { partition: number; offset: number }): boolean | null {
  const commit = by.positions.find((p) => p.partition === m.partition)?.commits[group];
  return commit === null || commit === undefined ? null : commit > m.offset;
}

function readersOf(items: Message[], by: ReadBy | undefined): Readers | null {
  if (!by) return null;
  const list = by.groups.map((group, i): Reader => {
    const r: Reader = { group, known: 0, unread: 0, since: null };
    for (const m of items) {
      const read = hasRead(by, i, m);
      if (read === null) continue;
      r.known++;
      if (read) continue;
      r.unread++;
      r.since = r.since === null ? m.timestamp : Math.min(r.since, m.timestamp);
    }
    return r;
  });
  list.sort((a, b) => (a.since ?? Infinity) - (b.since ?? Infinity) || b.unread - a.unread || a.group.localeCompare(b.group));
  return { at: by.at, total: by.groups_total, list };
}

/** No common shape: too many forms to count, or the most frequent one holding less than half of the messages that have a form. */
export function noCommonShape(items: Message[], tooMany: boolean): boolean {
  if (tooMany) return true;
  const per = new Map<number, number>();
  for (const m of items) if (m.shape !== undefined && !isUnreadable(m)) per.set(m.shape, (per.get(m.shape) ?? 0) + 1);
  const counts = [...per.values()];
  return counts.length > 0 && Math.max(...counts) * 2 < counts.reduce((a, b) => a + b, 0);
}

/** Read as JSON text when nobody has chosen: no schema, and documents of no common shape. */
export function jsonByDefault(items: Message[], facts: Pick<Facts, 'schemas' | 'tooMany'>): boolean {
  if (facts.schemas.length || items.some((m) => m.value.schema || m.schema_id !== undefined)) return false;
  return noCommonShape(items, facts.tooMany);
}

export function factsOf(page: MessagePage): Facts {
  const items = page.items ?? [];
  const dates = items.map((m) => m.timestamp);
  const sizes = items.flatMap((m) => (m.size ? [m.size] : [])).sort((a, b) => a - b);
  const whole = items.filter((m) => m.cells);
  const same: Facts['same'] = [];
  if (whole.length > 1) {
    for (const [name, cell] of Object.entries(whole[0].cells!)) {
      const text = said(cell);
      if (!cell.truncated && whole.every((m) => m.cells![name] && said(m.cells![name]) === text)) same.push({ name, text });
    }
  }
  const variable = noCommonShape(items, !!page.structure?.too_many);
  const lacks = variable ? [] : lacksOf(items, page.structure);
  const unreadable = items.filter(isUnreadable);
  const broken = items.filter((m) => m.invalid_json && !isUnreadable(m));
  const masked = new Map<string, string>();
  for (const m of items) for (const f of m.masked ?? []) masked.set(f.path, f.rule);
  const per = new Map<number, number>();
  for (const m of items) per.set(m.partition, (per.get(m.partition) ?? 0) + 1);
  const [heavy] = [...per].sort((a, b) => b[1] - a[1] || a[0] - b[0]);
  return {
    count: items.length,
    judged: page.scanned,
    stopped: page.stopped,
    failed: (page.partitions_failed ?? []).map((f) => f.partition),
    unreadPartitions: page.last?.unread ?? 0,
    newest: page.scanned_last ?? (dates.length ? Math.max(...dates) : null),
    oldest: page.scanned_first ?? (dates.length ? Math.min(...dates) : null),
    size: page.stats?.sizes.count
      ? { median: page.stats.sizes.median, most: page.stats.sizes.max, sketch: true }
      : sizes.length ? { median: sizes[sizes.length >> 1], most: sizes[sizes.length - 1], sketch: false } : null,
    shapes: new Set(items.flatMap((m) => (m.shape === undefined || isUnreadable(m) ? [] : [m.shape]))).size,
    variable,
    tooMany: !!page.structure?.too_many,
    schemas: (page.stats?.schemas?.ids ?? []).map((s) => s.id),
    schemasMasked: !!page.stats?.schemas_masked,
    same,
    lacks,
    retyped: retypedOf(items, page.structure),
    unreadable,
    hiddenWhole: items.filter(hiddenWhole).length,
    broken,
    shaped: items.filter((m) => m.shape !== undefined && !isUnreadable(m)).length,
    plain: whole.length ? items.filter((m) => !m.value_null && !m.cells && m.value.format !== 'json' && !m.invalid_json && !isUnreadable(m) && !hiddenWhole(m)).length : 0,
    notJson: page.not_json ?? 0,
    onePerPartition: !!page.last?.one_per_partition,
    toLook: unreadable.length + broken.length + lacks.reduce((n, l) => n + l.messages, 0),
    masked: [...masked].map(([field, rule]) => ({ field: field.replace(/^value\./, ''), rule })),
    keys: {
      distinct: new Set(items.filter((m) => !m.key_null).map((m) => m.key.text)).size,
      masked: items.some((m) => m.masked?.some((f) => f.path === 'key')),
    },
    readers: readersOf(items, page.read_by),
    heaviest: heavy ? { partition: heavy[0], messages: heavy[1] } : null,
  };
}
