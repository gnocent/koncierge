// Lays the replicas of a broker out for the canvas: one block per topic, or
// per family of topics when there are too many to tell apart, each block a
// small grid of tiles, the biggest blocks first, packed on shelves.
import type { Replica } from './api';
import { t } from './i18n';

/** Beyond this, replicas are grouped by family of topics. */
export const FAMILY_THRESHOLD = 2000;

// A flat name is its own family: 25,000 topics of a real Kafka gave a label per
// tile, 3 s of drawing and a canvas taller than browsers accept.
export const MAX_BLOCKS = 200;

const LABEL_H = 18;
const BLOCK_GAP = 14;
const SHELF_GAP = 10;
const MIN_BLOCK_W = 96;
const MIN_CELL = 5;
const MAX_CELL = 26;

export interface Block {
  name: string;
  items: Replica[];
  x: number;
  y: number;
  w: number;
  h: number;
  cols: number;
}

export interface Layout {
  blocks: Block[];
  cell: number;
  height: number;
  byFamily: boolean;
  maxSize: number;
}

// Inside a block the roles make areas, as on the bars of the map: the share of
// leaders reads at a glance, and a change moves the border between two areas.
const roleRank: Record<Replica['role'], number> = { leader: 0, follower: 1, out_of_isr: 2, adding: 3 };
const byRole = (a: Replica, b: Replica) => roleRank[a.role] - roleRank[b.role];

/** What a tile is worth, in the unit of the measure drawn (bytes, messages per second): absent, the tile is not drawn by value. */
export type Worth = (r: Replica) => number | undefined;

function groups(items: Replica[], byFamily: boolean, worth?: Worth): { name: string; items: Replica[] }[] {
  const by = new Map<string, Replica[]>();
  for (const r of items) {
    const name = byFamily ? (r.family ?? r.topic) : r.topic;
    const g = by.get(name);
    if (g) g.push(r);
    else by.set(name, [r]);
  }
  // A measure drawn by value puts the topics that are worth the most first; otherwise the topics with the most replicas.
  const weight = (list: Replica[]) => (worth ? list.reduce((n, r) => n + (worth(r) ?? 0), 0) : list.length);
  const list = [...by]
    .map(([name, list]) => ({ name, items: list.sort(byRole) }))
    .sort((a, b) => weight(b.items) - weight(a.items) || a.name.localeCompare(b.name));
  if (list.length <= MAX_BLOCKS) return list;
  const others = list.slice(MAX_BLOCKS - 1).flatMap((g) => g.items);
  return [...list.slice(0, MAX_BLOCKS - 1), { name: t('flow.others'), items: others.sort(byRole) }];
}

// A full shelf spreads its blocks to both edges.
function justify(shelf: Block[], width: number) {
  const last = shelf[shelf.length - 1];
  const spare = width - (last.x + last.w);
  shelf.forEach((b, i) => (b.x += shelf.length > 1 ? Math.floor((spare * i) / (shelf.length - 1)) : 0));
}

/** Packs the blocks in the given width; the cell is sized to fill a comfortable area. */
export function layoutReplicas(items: Replica[], width: number, worth?: Worth): Layout {
  const byFamily = items.length > FAMILY_THRESHOLD;
  const list = groups(items, byFamily, worth);
  const area = Math.min(width * width * 0.6, width * 640);
  const cell = Math.max(MIN_CELL, Math.min(MAX_CELL, Math.floor(Math.sqrt(area / Math.max(items.length, 1)))));
  const blocks: Block[] = [];
  let x = 0;
  let y = 0;
  let shelf = 0;
  let first = 0; // first block of the shelf
  for (const g of list) {
    const n = g.items.length;
    let cols = Math.max(1, Math.ceil(Math.sqrt(n * 2.4)));
    cols = Math.min(cols, Math.floor(width / cell));
    const w = Math.max(cols * cell, MIN_BLOCK_W);
    cols = Math.min(Math.floor(w / cell), n);
    const rows = Math.ceil(n / cols);
    const h = LABEL_H + rows * cell;
    if (x > 0 && x + w > width) {
      justify(blocks.slice(first), width);
      first = blocks.length;
      x = 0;
      y += shelf + SHELF_GAP;
      shelf = 0;
    }
    blocks.push({ name: g.name, items: g.items, x, y, w, h, cols });
    x += w + BLOCK_GAP;
    shelf = Math.max(shelf, h);
  }
  let maxSize = 0;
  for (const r of items) maxSize = Math.max(maxSize, (worth ? worth(r) : r.size) ?? 0);
  return { blocks, cell, height: y + shelf, byFamily, maxSize };
}

/** The replica under a point of the layout, if any. */
export function hit(l: Layout, px: number, py: number): { block: Block; index: number; replica: Replica } | null {
  for (const b of l.blocks) {
    if (px < b.x || px >= b.x + b.w || py < b.y + LABEL_H || py >= b.y + b.h) continue;
    const col = Math.floor((px - b.x) / l.cell);
    const row = Math.floor((py - b.y - LABEL_H) / l.cell);
    if (col >= b.cols) return null;
    const index = row * b.cols + col;
    const replica = b.items[index];
    return replica ? { block: b, index, replica } : null;
  }
  return null;
}

/** Top left corner of a tile, in layout coordinates. */
export function tileAt(l: Layout, b: Block, index: number): { x: number; y: number } {
  return { x: b.x + (index % b.cols) * l.cell, y: b.y + LABEL_H + Math.floor(index / b.cols) * l.cell };
}

export const LABEL_HEIGHT = LABEL_H;
