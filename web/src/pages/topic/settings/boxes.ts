// The boxes of the settings of a topic, under what is kept: which ones are drawn large, which on a line, and what the small drawing
// of each one says. Pure: no Svelte, no DOM; the values are written and the texts measured by the caller. Px.
import type { Setting, SettingsFacts } from './facts.ts';

export type Only = 'set' | 'default';

export type Sketched =
  | { kind: 'copies'; needed: number; copies: number }
  | { kind: 'segments'; fills: number[]; times: number }
  | { kind: 'keys' }
  | { kind: 'oldest' }
  /** Shares of the width: the largest partition and the limit. */
  | { kind: 'size'; largest: number; limit: number }
  /** Shares of the width: the value and the default. */
  | { kind: 'against'; value: number; def: number };

export interface Box { s: Setting; x: number; y: number; w: number; h: number }
export interface Chip { s: Setting; x: number; y: number; w: number; value: string }
export interface BoxesFrame {
  boxes: Box[];
  chips: Chip[];
  /** Neither drawn large nor on a line. */
  hidden: number;
  height: number;
}

const EDGE = 14;
const HEAD = 22;
const BOX = 134;
const ROW = 29;
const FIRST = ['min.insync.replicas', 'cleanup.policy'];
/** Up to this many settings the lines hold them all. */
const ALL = 12;

export const boxCount = (w: number) => (w > 1500 ? 5 : w >= 1060 ? 4 : 3);

export function boxesFrame({ facts, w, only, all = false, value, measure }: {
  facts: SettingsFacts;
  w: number;
  only?: Only;
  all?: boolean;
  value: (s: Setting) => string;
  /** The width of a text at 13 px. */
  measure: (text: string) => number;
}): BoxesFrame {
  if (facts.refused) return { boxes: [], chips: [], hidden: 0, height: HEAD + BOX };
  const source = only === 'set' ? facts.mine : only === 'default' ? facts.rest : facts.settings;
  const shown = source.filter((s) => s.mine || FIRST.includes(s.key));
  const k = boxCount(w);
  for (const s of source) if (shown.length < k && !shown.includes(s)) shown.push(s);
  const bw = (w - 2 * EDGE - (k - 1) * 10) / k;
  const boxes = shown.slice(0, k).map((s, i) => ({ s, x: EDGE + i * (bw + 10), y: HEAD, w: bw, h: BOX }));
  const lined = [...shown.slice(k), ...(all || source.length <= ALL ? source.filter((s) => !shown.includes(s)) : [])];
  let x = EDGE, row = 0;
  const chips = lined.map((s) => {
    const said = value(s);
    const cw = Math.min(w - 2 * EDGE, Math.ceil(27 + measure(s.key) + 5 + measure(said) * 1.06 + 14));
    if (x > EDGE && x + cw > w - EDGE) {
      x = EDGE;
      row++;
    }
    const chip = { s, x, y: HEAD + BOX + 8 + row * ROW, w: cw, value: said };
    x += cw + 7;
    return chip;
  });
  return { boxes, chips, hidden: source.length - boxes.length - chips.length, height: HEAD + BOX + (chips.length ? 8 + (row + 1) * ROW : 0) };
}

const positive = (v: unknown) => (Number(v) > 0 && Number(v) < 9e18 ? Number(v) : null);
const median = (list: number[]) => [...list].sort((a, b) => a - b)[list.length >> 1];

/** Null when the drawing would say nothing more than the value. */
export function sketchOf(s: Setting, facts: SettingsFacts): Sketched | null {
  const sizes = facts.partitions.flatMap((p) => (p.verdict === 'unknown' && p.reason === 'no_size' ? [] : [p.size]));
  const v = positive(s.value);
  if (s.key === 'min.insync.replicas') return v && facts.replication ? { kind: 'copies', needed: v, copies: facts.replication } : null;
  if (s.key === 'cleanup.policy') return { kind: facts.compact ? 'keys' : 'oldest' };
  if (s.key === 'segment.bytes' && v && sizes.length) {
    const times = Math.max(1, median(sizes) / v);
    const n = Math.min(Math.ceil(times), 12);
    return { kind: 'segments', times, fills: Array.from({ length: n }, (_, i) => (i === n - 1 && times <= 12 ? Math.max(0.2, times - Math.floor(times) || 1) : 1)) };
  }
  if (s.key === 'retention.bytes' && v && sizes.length) {
    const largest = Math.max(...sizes);
    const top = Math.max(largest, v) * 1.05;
    return { kind: 'size', largest: largest / top, limit: v / top };
  }
  // The default may be written in another unit (hours): the readable numbers share theirs.
  const [a, b] = [s.readable?.value, s.default?.readable?.value];
  const [value, def] = a !== undefined && b !== undefined ? [positive(a), positive(b)] : [v, positive(s.default?.value)];
  if (!value || !def) return null;
  const top = Math.max(value, def) * 1.05;
  return { kind: 'against', value: value / top, def: def / top };
}
