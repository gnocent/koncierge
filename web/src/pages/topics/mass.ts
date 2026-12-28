// Thousands of topics without the room for a name: an element for each holds the browser for seconds at every reading. Those of one
// colour or of one edge are drawn as one path, and the pointer finds its topic by its place. Pure: geometry only, no DOM.

/** The biggest, that many, are an element each, with a gradient; the smaller ones are drawn together. */
export const EACH = 800;

export interface Cell {
  x: number;
  y: number;
  w: number;
  h: number;
  rx: number;
  /** The class of what is under the wash: `sick`, `hatched` or nothing. */
  ground: string;
  /** `flat`: the colour without its gradient, which would run over the whole path. */
  wash: { flat: string; k: number } | null;
  /** The class of its edge. */
  edge: string;
  width: number;
  dash?: string;
}

/** What is drawn at once. */
export interface Layer {
  key: string;
  d: string;
  /** Its class; the fill of a wash has none. */
  kind: string;
  fill?: string;
  k?: number;
  width?: number;
  dash?: string;
}

const tenth = (v: number) => Math.round(v * 10) / 10;

export function outline({ x, y, w, h, rx }: Pick<Cell, 'x' | 'y' | 'w' | 'h' | 'rx'>): string {
  const [a, b, c, d, r] = [x, y, w, h, rx].map(tenth);
  // A corner under a pixel is not seen.
  if (r < 1) return `M${a} ${b}h${c}v${d}h${-c}z`;
  const [across, down] = [tenth(c - 2 * r), tenth(d - 2 * r)];
  return `M${tenth(a + r)} ${b}h${across}q${r} 0 ${r} ${r}v${down}q0 ${r} ${-r} ${r}h${-across}q${-r} 0 ${-r} ${-r}v${-down}q0 ${-r} ${r} ${-r}z`;
}

/** The biggest, with those that write their name, and the others; both in their order. */
export function split<C extends Pick<Cell, 'w' | 'h'>>(cells: C[], named: (c: C) => boolean): { big: C[]; small: C[] } {
  if (cells.length <= EACH) return { big: cells, small: [] };
  const biggest = new Set([...cells].sort((a, b) => b.w * b.h - a.w * a.h).slice(0, EACH));
  const [big, small]: [C[], C[]] = [[], []];
  for (const c of cells) (biggest.has(c) || named(c) ? big : small).push(c);
  return { big, small };
}

/** The grounds, then the washes, then the edges, as an element for each tile would stack them. */
export function together(cells: Cell[]): Layer[] {
  const by = new Map<string, Layer & { parts: string[] }>();
  const add = (key: string, part: string, layer: Omit<Layer, 'key' | 'd'>) => {
    const held = by.get(key);
    if (held) held.parts.push(part);
    else by.set(key, { key, d: '', ...layer, parts: [part] });
  };
  for (const c of cells) {
    const d = outline(c);
    add(`0 ${c.ground}`, d, { kind: `cell ${c.ground}`.trim() });
    if (c.wash) {
      const k = Math.round(c.wash.k * 50) / 50;
      add(`1 ${c.wash.flat} ${k}`, d, { kind: '', fill: c.wash.flat, k });
    }
    const width = Math.max(0.1, tenth(c.width));
    add(`2 ${c.edge} ${width} ${c.dash ?? ''}`, d, { kind: `edge ${c.edge}`, width, dash: c.dash });
  }
  return [...by.values()].sort((a, b) => (a.key < b.key ? -1 : 1)).map(({ parts, ...l }) => ({ ...l, d: parts.join('') }));
}

/** The tile at a place of the drawing. */
export const cellAt = <C extends Cell>(cells: C[], x: number, y: number): C | undefined => cells.find((c) => x >= c.x && x <= c.x + c.w && y >= c.y && y <= c.y + c.h);
