// The fields of a schema, and its versions, as the drawings write and place them. Pure: the words are given, no Svelte, no DOM.
import type { SchemaShape } from '../../lib/api/ecosystem';
import type { SchemaField, SchemaRow } from '../../lib/api/schemas';
import type { Words } from './top.ts';

/** A type in a word or two, where the whole one is in the bubble: « string ou vide », « array », « Address », « timestamp ». */
export function typeWord({ type, kind, nullable }: SchemaField, { t }: Words): string {
  const bare = type.split(' | ').filter((x) => x !== 'null');
  let word = type;
  if (kind === 'record') word = bare.join(' | ').split('.').at(-1)!;
  else if (kind && kind !== 'union') word = kind.replace(/-(millis|micros|nanos)$/, '');
  else if (nullable && bare.length) word = bare.join(' | ');
  return nullable && kind !== 'null' ? t('sch.type.orEmpty', { type: word }) : word;
}

/** Past this many fields, or when a line would be too low to read, what does not change is folded. */
const ROLL_PAST = 40;
const HEAD = 34, ROW_MIN = 20, ROW_MAX = 34, ROW_ROLLED = 25, CAUSE = 20, FOLD = 23, MORE = 32;

export interface Span { y: number; h: number }
/** One line across the two columns: a field in one version, the other or both, or the fields folded. `y` counts from the top of the column. */
export interface Line { row?: SchemaRow; fold?: number; old?: Span; new?: Span }
export interface Sides {
  rolled: boolean;
  lines: Line[];
  /** The height of a column: the longer of the two, both alike. */
  tall: number;
  /** The changes that are under the last line drawn. */
  below: number;
  /** The first line to give as `from` to draw what is under; absent when the end is drawn. */
  next?: number;
  /** Where the changes are in the whole schema, and what is drawn of it; only when folded. */
  map?: { marks: { y: number; state: SchemaRow['state'] }[]; window: Span };
}

/** The two versions face to face in `height` px. `fault`: the rows whose cause is written under them. `from`: the first line drawn. */
export function sides(rows: SchemaRow[], { height, from = 0, fault = (r: SchemaRow) => !!r.why?.length, whole = false }: { height: number; from?: number; fault?: (r: SchemaRow) => boolean; /** Nothing is folded: there is a single version. */ whole?: boolean }): Sides {
  const union = Math.max(1, rows.filter((r) => r.old).length, rows.filter((r) => r.new).length);
  const free = height - HEAD - 6 - rows.filter(fault).length * CAUSE;
  const rolled = union > ROLL_PAST || free / union < ROW_MIN;
  const r = rolled ? ROW_ROLLED : Math.min(ROW_MAX, free / union);

  const items: { row?: SchemaRow; fold?: number; at: number; count: number }[] = [];
  rows.forEach((row, at) => {
    const last = items.at(-1);
    if (!rolled || whole || row.state !== 'same' || fault(row)) items.push({ row, at, count: 1 });
    else if (last?.fold) { last.fold++; last.count++; }
    else items.push({ fold: 1, at, count: 1 });
  });

  // The cause is written on the newer side, or on the older one for a field that went out.
  const high = (row: SchemaRow | undefined, side: 'old' | 'new') => (!row ? FOLD : !row[side] ? 0 : r + (fault(row) && (side === 'new' || !row.new) ? CAUSE : 0));
  const sum = (side: 'old' | 'new') => items.reduce((a, i) => a + high(i.row, side), 0);
  const tall = rolled ? height : Math.min(height, HEAD + 8 + Math.max(sum('old'), sum('new')));
  const end = rolled ? height - MORE : height;

  const lines: Line[] = [];
  let a = HEAD, b = HEAD, i = from;
  for (; i < items.length; i++) {
    const { row, fold } = items[i];
    const ha = high(row, 'old'), hb = high(row, 'new');
    if ((a + ha > end || b + hb > end) && lines.length) break;
    lines.push({ row, fold, ...(ha ? { old: { y: a, h: ha } } : {}), ...(hb ? { new: { y: b, h: hb } } : {}) });
    a += ha;
    b += hb;
  }
  const below = items.slice(i).filter((x) => x.row && x.row.state !== 'same').length;
  const out: Sides = { rolled, lines, tall, below, ...(i < items.length ? { next: i } : {}) };
  if (rolled && !whole && rows.length) {
    const k = (height - 6) / rows.length;
    const first = items[from]?.at ?? 0;
    const past = i < items.length ? items[i].at : rows.length;
    out.map = {
      marks: rows.flatMap((row, at) => (row.state === 'same' ? [] : [{ y: 3 + at * k, state: row.state }])),
      window: { y: 3 + first * k, h: (past - first) * k },
    };
  }
  return out;
}

/** Past this many versions the rail draws what came in above a line and what went out under it. */
const RAIL_MANY = 16;
const STEP_MAX = 170, BAR_MAX = 120, NAMED = 60;

export interface Bar {
  shape: SchemaShape;
  x: number;
  w: number;
  /** The whole bar; for many versions, the part above the line. */
  y: number;
  h: number;
  /** The fields that came in, at the top of the bar. */
  plus: number;
  /** The fields that went out, under the line; many versions only. */
  down: number;
  /** One of the two versions compared. */
  on: boolean;
  /** Its number is written. */
  named: boolean;
}
export interface Rail {
  many: boolean;
  bars: Bar[];
  /** The line between what came in and what went out. */
  axis?: number;
  /** Around the two versions compared and those between; many versions only. */
  selection?: { x: number; w: number };
}

/** The versions, the oldest first, in `width` × `height` px, the numbers under them. */
export function rail(log: SchemaShape[], { width, height, from, to }: { width: number; height: number; from?: number; to?: number }): Rail {
  if (!log.length) return { many: false, bars: [] };
  const many = log.length > RAIL_MANY;
  const picked = log.flatMap((v, i) => (v.version === from || v.version === to ? [i] : []));
  const every = (i: number) => picked.includes(i) || (i % 10 === 0 && !picked.some((q) => Math.abs(q - i) < 3));
  if (many) {
    const step = width / log.length;
    const top = Math.max(0, ...log.map((v) => v.added ?? 0));
    const low = Math.max(1, ...log.map((v) => v.removed ?? 0));
    const room = height - 24;
    const unit = room / (top + low);
    const axis = top * unit;
    return {
      many,
      axis,
      bars: log.map((shape, i) => {
        const up = (shape.added ?? 0) * unit;
        return { shape, x: i * step + 1, w: Math.max(1, step - 4), y: axis - up, h: up, plus: up, down: (shape.removed ?? 0) * unit, on: picked.includes(i), named: every(i) };
      }),
      ...(picked.length ? { selection: { x: picked[0] * step, w: (picked.at(-1)! - picked[0] + 1) * step } } : {}),
    };
  }
  const step = Math.min(STEP_MAX, width / log.length);
  const w = Math.min(step - (step > 40 ? 14 : 4), BAR_MAX);
  const base = height - 20;
  const size = sizes(log, base - 12, 6);
  return {
    many,
    bars: log.map((shape, i) => ({ shape, x: i * step, w, y: base - size[i].h, ...size[i], down: 0, on: picked.includes(i), named: step >= NAMED || every(i) })),
  };
}

/** A bar a version, as tall as it has fields, with what came in; a version not counted yet keeps the lowest one. */
export function sizes(log: SchemaShape[], height: number, low = 0): { h: number; plus: number }[] {
  const top = Math.max(1, ...log.map((v) => v.fields ?? 0));
  return log.map((v) => {
    const h = Math.max(low, (height * (v.fields ?? 0)) / top);
    return { h, plus: v.added ? Math.min(h, Math.max(3, (height * v.added) / top)) : 0 };
  });
}

/** The two versions compared and where the arrows of each lead; an end is absent. The older one stays under the newer. */
export interface Compared {
  to?: number;
  from?: number;
  newer: { prev?: number; next?: number };
  older: { prev?: number; next?: number };
}

/** `held`: the versions the registry holds, ascending; `latest`: the one shown when `v` is not asked or not there; `w`: the older one asked. */
export function compared(held: number[], latest: number | undefined, v?: number, w?: number, deleted: ReadonlySet<number> = new Set()): Compared {
  const to = v !== undefined && held.includes(v) ? v : latest;
  if (to === undefined) return { newer: {}, older: {} };
  const i = held.indexOf(to);
  // A live version is held to the live one before it, as the list and the registry do.
  const live = deleted.has(to) ? undefined : held.slice(0, i).filter((x) => !deleted.has(x)).at(-1);
  const from = w !== undefined && w !== to && held.includes(w) ? w : (live ?? held[i - 1]);
  const j = from === undefined ? -1 : held.indexOf(from);
  const under = held[j + 1];
  return {
    to,
    from,
    // The lowest version has nothing to be compared with: the newer side stops above it.
    newer: { prev: i > 1 ? held[i - 1] : undefined, next: held[i + 1] },
    older: { prev: held[j - 1], next: j >= 0 && under !== undefined && under < to ? under : undefined },
  };
}

/** The directions a level holds a version to; without one, the newer reading the older. */
export function held(level: string): ('backward' | 'forward')[] {
  const l = level.replace('_TRANSITIVE', '');
  return l === 'FULL' ? ['backward', 'forward'] : l === 'FORWARD' ? ['forward'] : ['backward'];
}

/** The causes of a row in the directions the level holds to. */
export const faults = (row: SchemaRow, level: string): string[] => (row.why ?? []).filter((w) => held(level).some((side) => w.startsWith(`${side}:`)));

/** A cause in a few words: « x sans défaut », « USD inconnu », « double ne tient pas dans float ». */
export function causeWords(row: SchemaRow, why: string, words: Words): string {
  const { t } = words;
  const [side, reason] = why.split(':');
  const x = (row.new ?? row.old)!.path;
  if (reason === 'field_without_default') return t(side === 'backward' ? 'sch.why.noDefault' : 'sch.why.missing', { x });
  if (reason === 'symbol_unknown') {
    const c = row.changes?.find((c) => c.kind === (side === 'backward' ? 'symbols_removed' : 'symbols_added'));
    const y = (side === 'backward' ? c?.old : c?.new) ?? x;
    return t(side === 'backward' ? 'sch.why.gone' : 'sch.why.unknown', { y });
  }
  if (reason === 'type_not_readable' && row.old && row.new) {
    // The writer's type does not fit the reader's: BACKWARD reads the older one with the newer, FORWARD the reverse.
    const [a, b] = side === 'backward' ? [row.old, row.new] : [row.new, row.old];
    return t('sch.why.type', { a: typeWord(a, words), b: typeWord(b, words) });
  }
  return t(reason === 'name_differs' ? 'sch.why.name' : reason === 'size_differs' ? 'sch.why.size' : reason === 'union_branch_unreadable' ? 'sch.why.union' : reason === 'constraints_differ' ? 'sch.why.constraints' : 'sch.why.other');
}

/** What the ribbon of a changed field says: « − USD », « float → double », « + défaut ». */
export function changeWord(row: SchemaRow, narrow: boolean, { t }: Words): string {
  const c = row.changes?.[0];
  if (!c) return '';
  const symbol = (sign: string, list = '') => {
    const all = list.split(/,\s*/).filter(Boolean);
    return all.length > 1 ? `${sign} ${all[0]} +${all.length - 1}` : `${sign} ${all[0] ?? ''}`;
  };
  if (c.kind === 'symbols_removed') return symbol('−', c.old);
  if (c.kind === 'symbols_added') return symbol('+', c.new);
  if (c.kind === 'type_changed') return narrow ? t('sch.change.type') : `${row.old ? typeWord(row.old, { t } as Words) : c.old} → ${row.new ? typeWord(row.new, { t } as Words) : c.new}`;
  return t(`sch.change.${c.kind === 'default_added' ? 'defaultIn' : c.kind === 'default_removed' ? 'defaultOut' : c.kind === 'default_changed' ? 'default' : c.kind === 'name_changed' ? 'name' : 'other'}`);
}

/** The row the screen speaks of: the field asked for when there is one, else the first at fault, else the first changed. */
export function chosenRow(rows: SchemaRow[], level: string, field?: string): SchemaRow | undefined {
  return rows.find((r) => (r.new ?? r.old)!.path === field) ?? rows.find((r) => !!field && r.old?.path === field) ?? rows.find((r) => faults(r, level).length) ?? rows.find((r) => r.state !== 'same');
}

/** How long what was written stays, over the topics of a subject: the longest; undefined when no retention was read. */
export function keptFor(topics: { retention_ms?: number; compacted?: boolean }[]): { forever: true } | { forever: false; ms: number } | undefined {
  if (topics.some((x) => x.compacted || x.retention_ms === -1)) return { forever: true };
  // One retention not read and the longest one is not known.
  const read = topics.flatMap((x) => (x.retention_ms === undefined ? [] : [x.retention_ms]));
  return read.length && read.length === topics.length ? { forever: false, ms: Math.max(...read) } : undefined;
}

/** The default a field has now: the one of the newer version; the older one only for a field that went out. */
export const defaultOf = (row: SchemaRow): string | undefined => (row.new ? row.new.default : row.old?.default);

/** The topic a subject is named after, without its context. */
export const topicOf = (subject: string): string => subject.replace(/^:\.[^:]*:/, '').replace(/-(key|value)$/, '');

/** Why a name that is not the one of a key or a value shows no topic: the key of its words; nothing when it has topics. */
export function topicless({ topics, no_topic }: { topics?: number; no_topic?: string }): 'sch.noTopic.unread' | 'sch.noTopic.byName' | undefined {
  if (topics) return undefined;
  if (no_topic === 'record_name') return 'sch.noTopic.byName';
  return no_topic === 'cluster_not_read' || topics === undefined ? 'sch.noTopic.unread' : 'sch.noTopic.byName';
}
