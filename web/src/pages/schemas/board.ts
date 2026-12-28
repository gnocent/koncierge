// The layout of the list of subjects: which drawing, and where each subject stands on it. Pure: no Svelte, no DOM, no clock, no word.
import type { SchemaItem } from '../../lib/api/ecosystem';
import { familyOf } from '../../lib/schemas/blocks.ts';

export type Axis = 'changed' | 'name' | 'versions';

export interface Box { x: number; y: number; w: number; h: number }
export interface Cell extends Box { item: SchemaItem }
/** The head of a part: what it is, or the name of a family. */
export interface Title { y: number; kind: 'changed' | 'unchanged' | 'none_changed' | 'families' | 'family' | 'stale'; name?: string; n: number }
export interface Zone extends Box { family: string; count: number; squares: { x: number; y: number; size: number; item: SchemaItem }[] }

export interface Board {
  /** `sheets`: each subject with its fields; `cards`: the changed ones field by field, the others as tiles. */
  kind: 'sheets' | 'cards' | 'tiles' | 'crowd';
  titles: Title[];
  cards: Cell[];
  sheets: Cell[];
  tiles: Cell[];
  zones: Zone[];
  /** The box that stands for the subjects not drawn as tiles. */
  more?: Box & { n: number };
  /** The subjects the page did not ask for, and those it has. */
  beyond: number;
  loaded: number;
}

export interface BoardInput {
  items: SchemaItem[];
  total: number;
  /** The start of the period, ms. */
  since: number;
  axis: Axis;
  width: number;
  height: number;
  /** The registry does not answer: what is drawn is what was read, changed or not. */
  stale?: boolean;
}

const EDGE = 15, GAP = 12, COLS = 4, ROW_GAP = 8;
/** The lowest and the highest tile. */
const LOW = 46, HIGH = 92;
const TOP = 78;
/** Under the drawing: the legend. */
const FOOT = 42;
const SHEETS_MAX = 8, CARDS_MAX = 4, HOT_TILES = 12;

/** The version the last one is compared with: the one before it that was not deleted; absent with a single version, or without the log. */
export function previousVersion(s: SchemaItem): number | undefined {
  return s.log?.filter((v) => !v.deleted && v.version < (s.version ?? 0)).at(-1)?.version;
}

export const changedSince = (s: SchemaItem, since: number): boolean => !!s.changed_at && s.changed_at >= since;

/** Those drawn as cards when the latest changes are the axis: none past four. */
export function cardSubjects(items: SchemaItem[], since: number): SchemaItem[] {
  const hot = items.filter((s) => changedSince(s, since));
  return hot.length <= CARDS_MAX ? latest(hot) : [];
}

/** Those drawn as sheets: a few subjects of which none changed. */
export const sheetSubjects = (items: SchemaItem[], since: number): SchemaItem[] => (items.length <= SHEETS_MAX && !items.some((s) => changedSince(s, since)) ? items : []);

/** In red: it no longer reads and changed on the period, as the verdict counts. */
export const isRed = (s: SchemaItem, since: number): boolean => !!s.broken && changedSince(s, since);

/** The first subject in red, the latest change first. */
export const firstBroken = (items: SchemaItem[], since: number): SchemaItem | undefined => latest(items.filter((s) => isRed(s, since)))[0];

const by = <T>(l: T[], key: (v: T) => number) => [...l].sort((a, b) => key(b) - key(a));
const latest = (l: SchemaItem[]) => by(l, (s) => s.changed_at ?? 0);

/** Four columns; `i` counts the cells from `y`. */
function cell(width: number, y: number, h: number, i: number): Box {
  const w = (width - 2 * EDGE - GAP * (COLS - 1)) / COLS;
  return { x: EDGE + (i % COLS) * (w + GAP), y: y + Math.floor(i / COLS) * (h + ROW_GAP), w, h };
}
const rowsOf = (n: number) => Math.ceil(n / COLS);
/** The height of a tile when `rows` of them share `room`. */
const tall = (room: number, rows: number) => Math.min(HIGH, (room + ROW_GAP) / rows - ROW_GAP);
const grid = (l: SchemaItem[], width: number, y: number, h: number): Cell[] => l.map((item, i) => ({ ...cell(width, y, h, i), item }));

export function board({ items, total, since, axis, width, height, stale }: BoardInput): Board {
  const out: Board = { kind: 'tiles', titles: [], cards: [], sheets: [], tiles: [], zones: [], beyond: Math.max(0, total - items.length), loaded: items.length };
  if (!items.length) return out;
  if (axis === 'name') return byFamily(out, items, since, width, height);
  if (axis === 'versions') return byVersions(out, items, width, height);

  const changed = (s: SchemaItem) => changedSince(s, since);
  const hot = latest(items.filter(changed));
  const cold = latest(items.filter((s) => !changed(s)));
  const end = height - FOOT;

  if (stale) {
    const h = tall(end - TOP, rowsOf(items.length));
    if (h >= LOW) {
      out.titles.push({ y: TOP - 12, kind: 'stale', n: items.length });
      out.tiles = grid(latest(items), width, TOP, h);
    } else {
      out.kind = 'crowd';
      out.titles.push({ y: TOP - 12, kind: 'stale', n: items.length });
      squares(out, items, TOP + 34, width, height);
    }
    return out;
  }

  if (sheetSubjects(items, since).length) {
    const h = (height - TOP - FOOT - GAP) / 2;
    out.kind = 'sheets';
    out.titles.push({ y: TOP - 12, kind: 'none_changed', n: items.length });
    out.sheets = cold.map((item, i) => ({ ...cell(width, TOP, h, i), y: TOP + Math.floor(i / COLS) * (h + GAP), item }));
    return out;
  }

  if (hot.length && hot.length <= CARDS_MAX) {
    const h = Math.round((height - 118) * 0.415);
    const y = TOP + h + 38;
    const low = cold.length ? tall(end - y, rowsOf(cold.length)) : LOW;
    if (low >= LOW) {
      out.kind = 'cards';
      out.titles.push({ y: TOP - 12, kind: 'changed', n: hot.length });
      out.cards = grid(hot, width, TOP, h);
      if (cold.length) {
        out.titles.push({ y: y - 12, kind: 'unchanged', n: cold.length });
        out.tiles = grid(cold, width, y, low);
      }
      return out;
    }
  }

  // Two blocks of tiles of one height.
  const blocks = [hot, cold].filter((l) => l.length);
  const second = 38 * (blocks.length - 1);
  const rows = blocks.reduce((a, l) => a + rowsOf(l.length), 0);
  const h = tall(end - TOP - second - ROW_GAP * (blocks.length - 1), rows);
  if (h >= LOW) {
    let y = TOP;
    if (!hot.length) out.titles.push({ y: TOP - 12, kind: 'none_changed', n: cold.length });
    for (const l of blocks) {
      const kind = l === hot ? 'changed' : 'unchanged';
      if (hot.length) out.titles.push({ y: y - 12, kind, n: l.length });
      out.tiles.push(...grid(l, width, y, h));
      y += rowsOf(l.length) * (h + ROW_GAP) + 38;
    }
    return out;
  }

  // Too many: the latest changes as tiles, then every subject as a square of its family.
  out.kind = 'crowd';
  out.titles.push({ y: TOP - 12, kind: hot.length ? 'changed' : 'none_changed', n: hot.length });
  const shown = hot.length > HOT_TILES ? hot.slice(0, HOT_TILES - 1) : hot;
  out.tiles = grid(shown, width, TOP, LOW);
  if (hot.length > shown.length) out.more = { ...cell(width, TOP, LOW, shown.length), n: hot.length - shown.length };
  const y = hot.length ? TOP + rowsOf(Math.min(hot.length, HOT_TILES)) * (LOW + ROW_GAP) + 34 : TOP;
  squares(out, items, y, width, height);
  return out;
}

function familiesOf(items: SchemaItem[]): [string, SchemaItem[]][] {
  const map = new Map<string, SchemaItem[]>();
  for (const s of items) {
    const f = familyOf(s.subject);
    map.get(f)?.push(s) ?? map.set(f, [s]);
  }
  return [...map].sort(([a], [b]) => a.localeCompare(b)).map(([f, l]) => [f, latest(l)]);
}

/** Tiles under the name of their family when all fit, else squares on the whole height. */
function byFamily(out: Board, items: SchemaItem[], since: number, width: number, height: number): Board {
  const families = familiesOf(items);
  const head = 22;
  const top = TOP - 26;
  const rows = families.reduce((a, [, l]) => a + rowsOf(l.length), 0);
  const h = Math.min(HIGH, (height - FOOT - top - families.length * head) / rows - ROW_GAP);
  if (h < LOW) {
    out.kind = 'crowd';
    squares(out, items, TOP, width, height);
    return out;
  }
  let y = top;
  for (const [name, l] of families) {
    out.titles.push({ y: y + 14, kind: 'family', name, n: l.length });
    out.tiles.push(...grid(l, width, y + head, h));
    y += head + rowsOf(l.length) * (h + ROW_GAP);
  }
  return out;
}

/** The fullest first; what does not fit is counted in the last box. */
function byVersions(out: Board, items: SchemaItem[], width: number, height: number): Board {
  const sorted = by(items, (s) => s.versions ?? 0);
  const room = height - FOOT - TOP;
  const fit = Math.floor((room + ROW_GAP) / (LOW + ROW_GAP)) * COLS;
  const shown = sorted.length > fit ? sorted.slice(0, fit - 1) : sorted;
  const h = tall(room, rowsOf(Math.min(sorted.length, fit)));
  out.tiles = grid(shown, width, TOP, h);
  if (sorted.length > shown.length) out.more = { ...cell(width, TOP, h, shown.length), n: sorted.length - shown.length };
  return out;
}

/** The estimated width of a letter of a family name, and what a zone adds around it and its count. */
const LETTER = 7.6, AROUND = 54;
const PITCH_LOW = 6, PITCH_HIGH = 24, ZONE_HEAD = 34;

/** One zone a family, a square a subject. When the names do not all fit, the smallest families share a last zone without a name. */
function squares(out: Board, items: SchemaItem[], y0: number, width: number, height: number): void {
  const all = familiesOf(items);
  const room = height - 40 - y0;
  const wide = width - 2 * EDGE;
  const bySize = by(all, ([, l]) => l.length).map(([f]) => f);
  out.titles.push({ y: y0 - 12, kind: 'families', n: all.length });

  for (let named = all.length; named >= 0; named = named > 32 ? Math.floor(named * 0.75) : named - 1) {
    const kept = new Set(bySize.slice(0, named));
    const rest = latest(all.filter(([f]) => !kept.has(f)).flatMap(([, l]) => l));
    const families: [string, SchemaItem[]][] = [...all.filter(([f]) => kept.has(f)), ...(rest.length ? [['', rest] as [string, SchemaItem[]]] : [])];
    let best: { pitch: number; per: number; h: number; widths: number[]; rows: number[][] } | undefined;
    for (let lines = 1; lines <= 4; lines++) {
      const h = (room - ROW_GAP * (lines - 1)) / lines;
      for (let per = 2; per <= (h - ZONE_HEAD) / PITCH_LOW; per++) {
        const pitch = Math.min(PITCH_HIGH, (h - ZONE_HEAD) / per);
        if (best && pitch <= best.pitch) continue;
        const widths = families.map(([f, l]) => Math.max(Math.ceil(l.length / per) * pitch + 20, f.length * LETTER + AROUND));
        const rows: number[][] = [[]];
        let used = 0;
        widths.forEach((w, i) => {
          if (used + w > wide && used) { rows.push([]); used = 0; }
          rows.at(-1)!.push(i);
          used += w + ROW_GAP;
        });
        if (rows.length <= lines && widths.every((w) => w <= wide)) best = { pitch, per, h, widths, rows };
      }
    }
    if (!best) continue;
    const { pitch, per, h, widths, rows } = best;
    rows.forEach((row, r) => {
      const spare = (wide - row.reduce((a, i) => a + widths[i] + ROW_GAP, -ROW_GAP)) / row.length;
      let x = EDGE;
      for (const i of row) {
        const [family, l] = families[i];
        // The last line is not stretched across the drawing.
        const w = widths[i] + (r < rows.length - 1 ? spare : Math.min(spare, 26));
        const y = y0 + r * (h + ROW_GAP);
        out.zones.push({ x, y, w, h, family, count: l.length, squares: l.map((item, k) => ({ x: x + 12 + Math.floor(k / per) * pitch, y: y + 28 + (k % per) * pitch, size: pitch - 3, item })) });
        x += w + ROW_GAP;
      }
    });
    return;
  }
}
