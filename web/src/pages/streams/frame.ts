// The geometry of the drawing of the list of the Streams applications, in px: four columns (what is read, the application and its steps,
// its instances, what waits), tall lines where something is found, thin ones for the others. Pure: no Svelte, no DOM, no clock, no word.
import type { StreamItem, StreamStep } from '../../lib/api/ecosystem';

export interface Columns { a0: number; a1: number; c0: number; c1: number; i0: number; w0: number; w1: number }
export interface Barrel { x: number; store: StreamStep['stores'][number] }
export interface Step { x: number; w: number; step: StreamStep; barrels: Barrel[]; moreStores: number }
export interface Seat { x: number; size: number; here: boolean }
export interface Line { app: StreamItem; y: number; h: number; steps: Step[]; moreSteps: number }
export interface Tall extends Line { roomy: boolean; topics: { name: string; y: number; h: number }[]; moreTopics: number; seats: Seat[] }
export interface Frame { columns: Columns; narrow: boolean; tall: Tall[]; rows: Line[]; hidden: number; hiddenQuiet: boolean; /** Those the count stands for. */ folded: StreamItem[]; height: number }

const TOP = 38;
const TALL_MAX = 172;
/** Under it, the second line of words of a tall line falls out of its frame. */
const TALL_MIN = 62;
const ROW = 26;
const ROWS = 6;
const BOX = { min: 104, max: 190, gap: 26 };
const SMALL = { w: 26, pitch: 35 };
/** The room of a « +2 ». */
const MORE = 30;

function columnsOf(width: number): { columns: Columns; narrow: boolean } {
  const narrow = width < 1131;
  const wide = Math.max(0, width - 1131);
  return {
    narrow,
    columns: {
      a0: 14, a1: narrow ? 182 : 226, c0: narrow ? 214 : 276,
      c1: width - (narrow ? 344 : 394) - 0.4 * wide, i0: width - (narrow ? 326 : 372) - 0.4 * wide,
      w0: width - (narrow ? 194 : 226) - 0.25 * wide, w1: width - 14,
    },
  };
}

/** The boxes of a chain, one a step with its barrels, those that do not fit counted. */
function chain(steps: StreamStep[], x0: number, x1: number): { steps: Step[]; moreSteps: number } {
  const room = x1 - x0;
  let n = steps.length;
  if (n * (BOX.min + BOX.gap) - BOX.gap > room) n = Math.max(1, Math.floor((room - MORE + BOX.gap) / (BOX.min + BOX.gap)));
  const w = Math.min(BOX.max, (room - (n < steps.length ? MORE : 0) - BOX.gap * (n - 1)) / Math.max(1, n));
  return {
    moreSteps: steps.length - n,
    steps: steps.slice(0, n).map((step, i) => {
      const x = x0 + i * (w + BOX.gap);
      // The barrels start past the name of the step; the size of what is kept, or the « +2 », is at the right.
      const fit = (reserve: number) => Math.max(1, Math.floor((w - 66 - reserve) / 21));
      let shown = Math.min(step.stores.length, fit(w > 150 ? 64 : 0));
      if (shown < step.stores.length) shown = Math.min(step.stores.length, fit(MORE));
      return { x, w, step, barrels: step.stores.slice(0, shown).map((store, j) => ({ x: x + 66 + j * 21, store })), moreStores: step.stores.length - shown };
    }),
  };
}

/** The same steps in little, from the right. */
function small(steps: StreamStep[], x0: number, x1: number): { steps: Step[]; moreSteps: number } {
  const room = x1 - x0;
  let n = steps.length;
  if (n * SMALL.pitch - 9 > room) n = Math.max(1, Math.floor((room - MORE + 9) / SMALL.pitch));
  const from = x1 - (n * SMALL.pitch - 9) - (n < steps.length ? MORE : 0);
  return {
    moreSteps: steps.length - n,
    steps: steps.slice(0, n).map((step, i) => ({ x: from + i * SMALL.pitch, w: SMALL.w, step, barrels: [], moreStores: 0 })),
  };
}

/** Its instances and those that left, as many as fit; none where they were not read. */
function seats(a: StreamItem, c: Columns, roomy: boolean): Seat[] {
  const i = a.instances;
  if (!i?.known || !i.items) return [];
  const here = i.items.length;
  const all = Math.max(here, i.before.state === 'dropped' ? i.before.count : 0, 1);
  const room = c.w0 - c.i0 - 14;
  const size = Math.max(14, Math.min(roomy ? 26 : 22, Math.floor(room / Math.min(all, 9)) - 4));
  const n = Math.min(all, 9, Math.floor((room + 4) / (size + 4)));
  return Array.from({ length: n }, (_, k) => ({ x: c.i0 + k * (size + 4), size, here: k < here }));
}

/** `items` in the order of the screen; `width` and `height` of the drawing. */
export function frame(items: StreamItem[], width: number, height: number): Frame {
  const { columns: c, narrow } = columnsOf(width);
  const found = (a: StreamItem) => !!a.findings?.length;
  const big = items.length <= 4 ? items : items.filter(found).slice(0, 5);
  const rest = items.filter((a) => !big.includes(a));
  const shown = rest.slice(0, ROWS);
  const below = rest.length ? ROW * shown.length + 34 : 0;
  const each = Math.max(TALL_MIN, Math.min(TALL_MAX, (height - 40 - TOP - below) / Math.max(1, big.length)));

  const tall: Tall[] = big.map((app, r) => {
    const y = TOP + r * each + 5;
    const h = each - 10;
    const roomy = h > 104;
    const th = roomy ? 34 : 26;
    const read = app.sources.slice(0, Math.min(roomy ? 3 : 2, Math.max(1, Math.floor((h + 6) / (th + 6)))));
    const from = y + h / 2 - (read.length * (th + 6) - 6) / 2;
    const steps = app.steps ?? [];
    return {
      app, y, h, roomy,
      ...(roomy ? chain(steps, c.c0 + 13, c.c1 - 13) : small(steps, c.c0 + (narrow ? 200 : 236), c.c1 - 14)),
      topics: read.map((name, i) => ({ name, y: from + i * (th + 6), h: th })),
      moreTopics: app.sources.length - read.length,
      seats: seats(app, c, roomy),
    };
  });

  let y = TOP + big.length * each + (rest.length ? 12 : 0);
  const rows: Line[] = shown.map((app) => {
    const line = { app, y, h: ROW, ...small(app.steps ?? [], c.c0 + (narrow ? 200 : 236), c.c1 - 14) };
    y += ROW;
    return line;
  });
  const hidden = rest.slice(ROWS);
  return { columns: c, narrow, tall, rows, hidden: hidden.length, hiddenQuiet: !hidden.some(found), folded: hidden, height: rest.length ? Math.max(height, y + 40) : Math.max(y, Math.min(height, y + 48)) };
}
