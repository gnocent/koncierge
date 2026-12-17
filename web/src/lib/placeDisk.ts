// The reservoir of a rack (or of a machine by its brokers): the disk of its live brokers, summed. Pure: no clock, no text.
import type { Grid } from './api/flow';
import type { MapBroker, SaturationItem } from './api/home';
import type { Cells } from './fil.ts';
import { lastOf } from './brokerFil.ts';

export interface PlaceDiskInput {
  /** Grid of `broker_disk`: one row per broker, key `<id>`. */
  disk: Grid | null;
  members: MapBroker[];
  /** Alert threshold as a share of the capacity. */
  threshold: number;
  items: SaturationItem[];
  /** False = a past date is looked at: no projection. */
  live: boolean;
}

export interface PlaceDisk {
  cells: Cells;
  usedNow: number | null;
  total: number | null;
  ratioNow: number | null;
  thresholdBytes: number | null;
  /** The live broker with the highest fill (use of the moment over its `disk_total`), with its projection. */
  fullest: { id: number; ratioNow: number; cells: Cells; daysLeft: number | null; fullAt: number | null } | null;
  over: boolean;
  state: 'ok' | 'unknown_capacity' | 'empty';
}

export function placeDisk(input: PlaceDiskInput): PlaceDisk {
  const { disk, threshold, items, live } = input;
  const cols = disk?.cols ?? 0;
  const alive = input.members.filter((b) => !b.lost);
  const rowOf = (id: number): Cells => {
    const cells = disk?.rows?.find((r) => r.key === `${id}`)?.cells ?? [];
    return Array.from({ length: cols }, (_, c) => cells[c] ?? null);
  };
  const rows = alive.map((b) => ({ b, cells: rowOf(b.id) }));
  // Column by column sum of the live brokers; a column where every line is null stays null.
  const cells: Cells = Array.from({ length: cols }, (_, c) => {
    let s = 0, any = false;
    for (const r of rows) { const v = r.cells[c]; if (v !== null && v !== undefined) { s += v; any = true; } }
    return any ? s : null;
  });
  const usedNow = lastOf(cells);
  if (!alive.length || usedNow === null) return { cells, usedNow, total: null, ratioNow: null, thresholdBytes: null, fullest: null, over: false, state: 'empty' };
  const known = alive.every((b) => b.disk_total > 0);
  const total = known ? alive.reduce((n, b) => n + b.disk_total, 0) : null;
  // The fullest broker only among those whose capacity is known.
  let fullest: PlaceDisk['fullest'] = null;
  for (const r of rows) {
    const used = lastOf(r.cells);
    if (used === null || r.b.disk_total <= 0) continue;
    const ratioNow = used / r.b.disk_total;
    if (fullest && ratioNow <= fullest.ratioNow) continue;
    const item = live ? items.find((i) => i.scope === 'broker' && i.name === String(r.b.id)) : undefined;
    fullest = { id: r.b.id, ratioNow, cells: r.cells, daysLeft: item?.days_left ?? null, fullAt: item?.full_at ?? null };
  }
  const ratioNow = total ? usedNow / total : null;
  // Unknown capacity: only the level is kept.
  if (total === null) return { cells, usedNow, total: null, ratioNow: null, thresholdBytes: null, fullest: null, over: false, state: 'unknown_capacity' };
  const over = fullest ? fullest.ratioNow >= threshold : (ratioNow ?? 0) >= threshold;
  return { cells, usedNow, total, ratioNow, thresholdBytes: total * threshold, fullest, over, state: 'ok' };
}
