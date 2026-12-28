// The drawing of a block of the form marimekko (one column per topic, as wide as its size; in it, one cell per broker or rack), from
// what the server answers and the size of the body of the block. Pure: no DOM, no clock; the component gives the measure of a text.
import type { DashboardMarimekko } from './api/dashboard';

export const FONT_SIZE = 12;
const COL_GAP = 3;
const RACK_GAP = 6;
const MIN_W = 30; // a column under this width joins the others
const FLAT_W = 90; // a column under this width has its name alone, without its size
const HEAD = 34; // the name and the size, one above the other
const NAME_MIN = 40; // under this room a name cut says nothing: it is only in the tip
const PAD_R = 4;
const PAD_B = 4;
const LABEL_MIN = 40;
const LABEL_MAX = 96;
const LABEL_GAP = 8; // between a rack label and the first column
const LINE = 14; // a line of a rack label
const CELL_H = 15; // a cell under this height has no text
const CELL_PAD = 7;
const TEXT_GAP = 12; // between the broker and its percentage: closer, "1 9 %" reads "19 %"

/** `mini`: no text in the cells, no share of the racks. */
export type MarimekkoMode = 'mini' | 'default' | 'maxi';

export type MarimekkoSize = { w: number; h: number };

export type MarimekkoOptions = {
  /** The width of a text at FONT_SIZE. Default: an estimate of the monospaced face. */
  measure?: (text: string) => number;
  /** The text of a percentage, from a share of 0 to 1. */
  pctText?: (share: number) => string;
  /** The line of a rack label that names its parts with no replica, so that the labels get its room. */
  emptyText?: (names: string[]) => string;
};

export type MarimekkoCell = {
  /** The index in `data.parts`. */
  part: number;
  /** The broker, or the rack when the parts are racks. */
  name: string;
  rack: string;
  bytes: number;
  /** The share of the part in the column, 0 to 1. */
  share: number;
  hot: boolean;
  /** For a hot broker, its bytes over the equal share of its rack; null when a broker of the rack holds nothing of the topic,
   * for the replicas may then be too few to reach them all. */
  times: number | null;
  x: number;
  y: number;
  w: number;
  /** The whole share of the column height: the component leaves a hair of it between two cells. */
  h: number;
  showName: boolean;
  /** The percentage to write; empty when it does not fit, or in a column with a gap. Brokers: a column writes it in all its cells
   * tall enough for a text or in none. */
  pct: string;
};

export type MarimekkoColumn = {
  /** The topic; empty for the column of the others. */
  name: string;
  /** The topics gathered in this column, biggest first; empty for a topic of its own. */
  others: string[];
  bytes: number;
  gap: '' | 'missing' | 'kept';
  x: number;
  w: number;
  /** The head: the name centred at nameX, the size under it; a narrow column has its name alone, where the size would be. */
  narrow: boolean;
  nameX: number;
  nameY: number;
  /** The room of the name, for `fitMiddle` or `fitEnd`; 0: no room, the name is only in the tip. */
  nameWidth: number;
  cells: MarimekkoCell[];
};

export type MarimekkoRack = {
  /** Empty: the parts with no rack. */
  name: string;
  /** Its share of the size of all the topics, 0 to 1; null in the mini, and when a size is missing, for it would count as zero. */
  share: number | null;
  /** The middle of its label, which has `lines` lines of 14 px. */
  y: number;
  lines: number;
  /** The parts of the rack with no replica at all. */
  empty: string[];
};

export type MarimekkoLayout = {
  mode: MarimekkoMode;
  columns: MarimekkoColumn[];
  racks: MarimekkoRack[];
  /** The right end of the rack labels (text anchored at its end), and their room. */
  labelX: number;
  labelWidth: number;
  /** The box of all the cells. */
  grid: { x: number; y: number; w: number; h: number };
  /** No topic, or no byte: the empty phrase. */
  empty: boolean;
};

export function modeOf({ w, h }: MarimekkoSize): MarimekkoMode {
  if (w < 360 || h < 180) return 'mini';
  return w >= 800 ? 'maxi' : 'default';
}

const estimate = (text: string) => text.length * 7.5;
export const percent = (share: number) => (share > 0 && share < 0.005 ? '<1 %' : `${Math.round(share * 100)} %`);

type Topic = DashboardMarimekko['topics'][number] & { others: string[] };

/** The topics under MIN_W are summed into one column, unless there is only one. */
function gather(topics: DashboardMarimekko['topics'], total: number, gw: number): Topic[] {
  const all = topics.map((t) => ({ ...t, others: [] as string[] }));
  const room = gw - COL_GAP * (all.length - 1);
  const small = all.filter((t) => (t.bytes / total) * room < MIN_W);
  if (small.length < 2) return all;
  const gap: Topic['gap'] = (['missing', 'kept'] as const).find((g) => small.some((t) => t.gap === g)) ?? '';
  const cells = small[0].cells.map((_, i) => ({ bytes: small.reduce((s, t) => s + t.cells[i].bytes, 0), hot: false }));
  const rest = { name: '', bytes: small.reduce((s, t) => s + t.bytes, 0), gap, cells, others: small.map((t) => t.name) };
  return [...all.filter((t) => !small.includes(t)), rest];
}

/** The labels keep their order, do not overlap and stay between `top` and `bottom` when they can. */
function spread(racks: MarimekkoRack[], top: number, bottom: number) {
  const half = (r: MarimekkoRack) => (r.lines * LINE) / 2;
  let edge = top;
  for (const r of racks) {
    r.y = Math.max(r.y, edge + half(r));
    edge = r.y + half(r);
  }
  edge = bottom;
  for (let i = racks.length - 1; i >= 0; i--) {
    const r = racks[i];
    r.y = Math.min(r.y, edge - half(r));
    edge = r.y - half(r);
  }
}

export function layoutMarimekko(data: DashboardMarimekko | undefined, size: MarimekkoSize, opts: MarimekkoOptions = {}): MarimekkoLayout {
  const measure = opts.measure ?? estimate;
  const pctText = opts.pctText ?? percent;
  const mode = modeOf(size);
  const total = data?.topics.reduce((s, t) => s + t.bytes, 0) ?? 0;
  if (!data || total <= 0) {
    return { mode, columns: [], racks: [], labelX: 0, labelWidth: 0, grid: { x: 0, y: 0, w: 0, h: 0 }, empty: true };
  }

  // The parts come grouped by rack.
  const groups: { name: string; parts: number[] }[] = [];
  data.parts.forEach((p, i) => {
    const last = groups[groups.length - 1];
    if (last && last.name === p.rack) last.parts.push(i);
    else groups.push({ name: p.rack, parts: [i] });
  });
  const emptyOf = groups.map((g) => g.parts.filter((i) => data.parts[i].empty).map((i) => data.parts[i].name));
  const emptyText = opts.emptyText ?? ((names: string[]) => names.join(', '));
  const texts = groups.flatMap((g, i) => [g.name, emptyOf[i].length ? emptyText(emptyOf[i]) : '']).filter(Boolean);
  const labelWidth = texts.length ? Math.min(LABEL_MAX, Math.max(LABEL_MIN, ...texts.map((s) => measure(s) + 2 * CELL_PAD))) : 0;
  const gx = labelWidth ? labelWidth + LABEL_GAP : 0;
  const room = Math.max(0, size.w - gx - PAD_R);

  const topics = gather(data.topics, total, room);
  // The last column is the thinnest, a hair at times: the right edge leaves the count of the others its room, half on each side of it.
  const end = topics[topics.length - 1];
  const past = end.others.length ? (measure(`+${end.others.length}`) - (end.bytes / total) * room) / 2 : 0;
  const gw = Math.max(0, room - Math.max(0, past));
  const wu = Math.max(0, gw - COL_GAP * (topics.length - 1));
  const widths = topics.map((t) => (t.bytes / total) * wu);
  const top = HEAD;
  const gh = Math.max(0, size.h - top - PAD_B);
  const usable = Math.max(0, gh - RACK_GAP * (groups.length - 1));

  let x = gx;
  // The middle of each rack in the first column, where its label goes.
  const middles: number[] = [];
  const columns = topics.map((t, n): MarimekkoColumn => {
    const w = widths[n];
    // Brokers: one choice for the whole column, over its cells tall enough for a text.
    const tall = data.parts.flatMap((p, i) => (mode !== 'mini' && (t.cells[i].bytes / t.bytes) * usable >= CELL_H ? [{ name: p.name, share: t.cells[i].bytes / t.bytes }] : []));
    const names = tall.every((c) => w >= measure(c.name) + CELL_PAD);
    const both = names && !t.gap && tall.every((c) => w >= measure(c.name) + measure(pctText(c.share)) + 2 * CELL_PAD + TEXT_GAP);
    const cells: MarimekkoCell[] = [];
    let y = top;
    for (const g of groups) {
      const from = y;
      for (const i of g.parts) {
        const c = t.cells[i];
        if (!(c.bytes > 0)) continue;
        const share = c.bytes / t.bytes;
        const h = share * usable;
        const name = data.parts[i].name;
        const whole = g.parts.every((p) => t.cells[p].bytes > 0);
        const times = c.hot && whole ? (c.bytes * g.parts.length) / g.parts.reduce((s, p) => s + t.cells[p].bytes, 0) : null;
        let showName = false;
        let pct = '';
        if (mode !== 'mini' && h >= CELL_H && data.by === 'broker') {
          showName = names;
          if (both) pct = pctText(share);
        } else if (mode !== 'mini' && h >= CELL_H) {
          const text = t.gap ? '' : pctText(share);
          const both = measure(name) + (text ? measure(text) + CELL_PAD : 0) + 2 * CELL_PAD;
          showName = w >= both;
          if (text && (showName || w >= measure(text) + CELL_PAD)) pct = text;
        }
        cells.push({ part: i, name, rack: g.name, bytes: c.bytes, share, hot: c.hot, times, x, y, w, h, showName, pct });
        y += h;
      }
      if (n === 0) middles.push((from + y) / 2);
      y += RACK_GAP;
    }
    const narrow = w < FLAT_W;
    const nameX = x + w / 2;
    // A name has the width of its column; under a few letters it is only in the tip. The others always say how many they are.
    const nameWidth = t.others.length || w >= Math.min(NAME_MIN, measure(t.name)) ? w : 0;
    const col = { name: t.name, others: t.others, bytes: t.bytes, gap: t.gap, x, w, narrow, nameX, nameY: narrow ? top - 7 : top - 22, nameWidth, cells };
    x += w + COL_GAP;
    return col;
  });

  const racks: MarimekkoRack[] = [];
  const partial = data.topics.some((t) => t.gap === 'missing');
  const shared = mode !== 'mini' && !partial;
  groups.forEach((g, i) => {
    const bytes = topics.reduce((s, t) => s + g.parts.reduce((a, p) => a + t.cells[p].bytes, 0), 0);
    const lines = (g.name ? (shared ? 2 : 1) : 0) + (emptyOf[i].length ? 1 : 0);
    if (lines) racks.push({ name: g.name, share: shared && g.name ? bytes / total : null, y: middles[i], lines, empty: emptyOf[i] });
  });
  spread(racks, top, top + gh);

  return { mode, columns, racks, labelX: labelWidth, labelWidth, grid: { x: gx, y: top, w: gw, h: gh }, empty: false };
}

/** The column under the pointer, its head included, and the cell in it (null between two cells or above); null outside the columns. */
export function hitMarimekko(l: MarimekkoLayout, x: number, y: number): { column: MarimekkoColumn; cell: MarimekkoCell | null } | null {
  if (y < 0 || y > l.grid.y + l.grid.h) return null;
  const column = l.columns.find((c) => x >= c.x && x <= c.x + c.w);
  if (!column) return null;
  return { column, cell: column.cells.find((c) => y >= c.y && y < c.y + c.h) ?? null };
}
