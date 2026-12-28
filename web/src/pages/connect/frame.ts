// The geometry of the drawing of the list of the connectors, in px: one row a connector, from where its data come to where they go. The
// failed ones are tall and share what the others leave; past what fits, the others are thin lines, then counted. Pure: no Svelte, no DOM,
// no clock, no sentence and no colour.
import type { ConnectItemTask, ConnectorItem } from '../../lib/api/ecosystem';

/** `off`: paused or stopped. */
export type RowKind = 'bad' | 'off' | 'run';

/** The two edges of each column: a (what is at the left), c (the connector), z (at the right), w (the seven days). */
export interface Columns { a0: number; a1: number; c0: number; c1: number; z0: number; z1: number; w0: number; w1: number }

export interface Block { task: ConnectItemTask; x: number; y: number; w: number; h: number }

export interface Row {
  item: ConnectorItem;
  kind: RowKind;
  /** A failed row high enough for its tasks and the words of its cause. */
  big: boolean;
  /** A calm row high enough for two lines of words. */
  boxed: boolean;
  y: number;
  h: number;
  cy: number;
  /** The height of the boxes of both ends; 0: words alone. */
  endH: number;
  tasks: Block[];
  /** The tasks that have no block. */
  more: number;
  /** The thickness of the ribbons before and after the connector: after it, the share of its tasks that run. */
  ribbon: { in: number; out: number };
}

export interface ConnectFrame {
  x: Columns;
  rows: Row[];
  /** The y of the line between the failed ones and the others. */
  separator: number | null;
  /** Those that have no line; `running`: all of them run. */
  rest: { n: number; running: boolean; y: number } | null;
  h: number;
}

/** The room a short list is drawn in, whatever the screen. */
export const EASE = 568;
const TOP = 38, LEGEND = 40, THIN = 26, GAP = 5;
/** Under this width a block of a task says nothing. */
const LEAST = 8;

const r = (n: number) => Math.round(n * 10) / 10;

export function kindOf(c: ConnectorItem): RowKind {
  if (c.health === 'FAILED') return 'bad';
  return c.health === 'PAUSED' || c.state === 'PAUSED' || c.state === 'STOPPED' ? 'off' : 'run';
}

/** A connector said running that nothing carries: no task, or tasks that do not run. Null when all of them run. */
export function idle(c: { state: string; tasks: { state: string }[] }): { key: 'noTask' | 'noWorker' | 'notUp'; n: number } | null {
  if (c.state !== 'RUNNING') return null;
  if (!c.tasks.length) return { key: 'noTask', n: 0 };
  const out = c.tasks.filter((x) => x.state !== 'RUNNING' && x.state !== 'FAILED');
  if (!out.length) return null;
  return { key: out.every((x) => x.state === 'UNASSIGNED') ? 'noWorker' : 'notUp', n: out.length };
}

/** It should run and does not: a task or itself waits for a worker or restarts, or it has no task. */
export const waits = (c: ConnectorItem) => c.health !== 'FAILED' && (idle(c) !== null || (c.health === 'OTHER' && c.state !== 'STOPPED'));

/** How a stretch of the seven days is painted: green is RUNNING alone, what was not followed is `missing`. */
export function weekLook(kind: string, state: string | undefined): 'ok' | 'bad' | 'off' | 'warn' | 'missing' {
  if (kind !== 'state') return 'missing';
  if (state === 'RUNNING') return 'ok';
  if (state === 'FAILED') return 'bad';
  if (state === 'PAUSED' || state === 'STOPPED') return 'off';
  return state === 'UNASSIGNED' || state === 'RESTARTING' ? 'warn' : 'missing';
}

const RANK: Record<RowKind, number> = { bad: 0, off: 1, run: 2 };

/** The height the rows need in the least room: the box of the drawing keeps it, and its card scrolls. */
export const rowsHeight = (items: ConnectorItem[]) => frame({ items, w: 900, h: 420, narrow: false }).h;

/** The height of a list short enough to be drawn whole, at its ease, and the card to end after it; null: the drawing takes the room. */
export function shortHeight(items: ConnectorItem[]): number | null {
  const f = frame({ items, w: 900, h: EASE, narrow: false });
  return !f.rest && f.h < EASE ? f.h : null;
}

/** `w`, `h`: the room of the drawing; `narrow`: the screen of 1280 px. */
export function frame({ items, w, h, narrow }: { items: ConnectorItem[]; w: number; h: number; narrow: boolean }): ConnectFrame {
  const wide = Math.max(0, w - 1131), pick = (a: number, b: number) => (narrow ? b : a);
  const x: Columns = {
    a0: 14, a1: pick(214, 190), c0: pick(272, 226), c1: r(w - pick(498, 408) - 0.3 * wide),
    z0: r(w - pick(440, 368) - 0.3 * wide), z1: w - pick(240, 178), w0: w - pick(218, 160), w1: w - 14,
  };
  const sorted = [...items].sort((a, b) => RANK[kindOf(a)] - RANK[kindOf(b)] || a.name.localeCompare(b.name, 'fr') || a.connect.localeCompare(b.connect, 'fr'));
  const bad = sorted.filter((c) => kindOf(c) === 'bad'), rest = sorted.slice(bad.length);
  const n = bad.length, m = rest.length, foot = h - LEGEND, room = foot - TOP, tall = Math.min(1.5, h / 568), gap = n && m ? 12 : 0;

  const low = m ? Math.min(74 * tall, (room - gap - n * 116 * tall) / m) : 0;
  const calm = Math.max(THIN, low), fits = calm * m + n * 116 * tall + gap <= room + 1;
  const spare = fits ? calm * m : m ? Math.max(120, room * 0.36) : 0;
  const b = n ? Math.max(58, Math.min(154 * tall, (room - gap - spare) / n)) : 0;

  const rows: Row[] = [];
  let y = TOP;

  /** The blocks that hold in `width` from `x0`; past `most`, one place goes to the count of the others. */
  const blocks = (list: ConnectItemTask[], most: number, x0: number, width: number, between: number, top: number, high: number) => {
    const shown = list.length > most ? list.slice(0, most - 1) : list;
    const places = list.length > most ? most : shown.length;
    const bw = (width - between * (places - 1)) / (places || 1);
    return { tasks: shown.map((task, i) => ({ task, x: r(x0 + i * (bw + between)), y: r(top), w: r(bw), h: high })), more: list.length - shown.length };
  };
  const thickness = (c: ConnectorItem, kind: RowKind, full: number) => {
    if (kind === 'off') return full;
    const up = c.tasks.filter((t) => t.state === 'RUNNING').length;
    const share = c.tasks.length ? up / c.tasks.length : kind === 'bad' || waits(c) ? 0 : 1;
    return r(Math.max(3, full * share));
  };

  for (const item of bad) {
    const big = b >= 130, box = b - 10, half = Math.min(27, box / 2 - 2);
    // In their order while they all hold; when some are only counted, the failed ones are those kept.
    const order = item.tasks.length > 4 ? [...item.tasks].sort((p, q) => Number(q.state === 'FAILED') - Number(p.state === 'FAILED')) : item.tasks;
    const drawn = big ? blocks(order, 4, x.c0 + 14, x.c1 - x.c0 - 28, 6, y + 62, 32) : { tasks: [], more: item.tasks.length };
    rows.push({ item, kind: 'bad', big, boxed: true, y: r(y), h: r(b), cy: r(y + b / 2), endH: r(2 * half), ...drawn, ribbon: { in: 22, out: thickness(item, 'bad', 22) } });
    y += b;
  }
  const separator = gap ? r(y + 6) : null;
  y += gap;

  const lines = fits ? m : Math.min(m, Math.max(0, Math.floor((foot - y - 20) / THIN)));
  const h0 = fits && m ? Math.min(74 * tall, (foot - y) / m) : THIN;
  for (const item of rest.slice(0, lines)) {
    const kind = kindOf(item), boxed = h0 >= 54, cy = y + h0 / 2, full = boxed ? 18 : 7;
    const name = boxed ? pick(238, 196) : pick(210, 176), width = x.c1 - x.c0 - name - 14;
    const most = Math.max(1, Math.floor((width + GAP) / (LEAST + GAP)));
    const drawn = blocks(item.tasks, most, x.c0 + name, width, GAP, cy - (boxed ? 12 : 6), boxed ? 24 : 12);
    rows.push({ item, kind, big: false, boxed, y: r(y), h: r(h0), cy: r(cy), endH: boxed ? r(Math.min(54, h0 - 10)) : 0, ...drawn, ribbon: { in: full, out: thickness(item, kind, full) } });
    y += h0;
  }
  const hidden = rest.slice(lines);
  const more = hidden.length ? { n: hidden.length, running: hidden.every((c) => c.health === 'RUNNING' && !waits(c)), y: r(y + 14) } : null;

  const height = fits ? Math.min(h, y + 52) : Math.max(h, y + (more ? 20 : 0) + LEGEND);
  return { x, rows, separator, rest: more, h: r(height) };
}
