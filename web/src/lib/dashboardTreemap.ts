// The drawing of a treemap block of a dashboard (0.46): families of topics (the prefix before the first dot) squarified into
// frames, the topics squarified inside each frame, from the answer of the block and the measured size of its body alone. Pure:
// no DOM, no clock.
import type { DashboardBlockData, DashboardObject } from './api/dashboard.ts';
import { squarify } from './treemap.ts';

export const LEGEND_H = 22;
export const FRAME_MARGIN = 3;
export const FRAME_TITLE_H = 14;
const TITLE_MIN_W = 60;
const TITLE_MIN_H = 44;
const BOTH_MIN_W = 80;
const BOTH_MIN_H = 32;
const VALUE_MIN_W = 46;
const VALUE_MIN_H = 15;
/** Under this many columns of the grid, only the families are drawn. */
export const FAMILIES_ONLY_COLS = 6;

/** The class of colour of a tile: 0 under +4 % (stable or falling), 1 from +4 %, 2 from +15 %, 3 from +100 %; unknown without growth. */
export type TreemapHue = 0 | 1 | 2 | 3 | 'unknown';
/** What a tile writes: its name and its value, its value alone, nothing. */
export type TreemapLabel = 'both' | 'value' | 'none';

export type TreemapTile = {
  kind: 'topic' | 'family' | 'others';
  /** The full name of the topic; the prefix of a family; empty for « others ». */
  name: string;
  /** The number of topics a family or « others » stands for; 1 for a topic. */
  count: number;
  x: number;
  y: number;
  w: number;
  h: number;
  value: number;
  /** A share (0.06 = +6 %); null when unknown. */
  growth: number | null;
  hue: TreemapHue;
  label: TreemapLabel;
};

/** The frame of a family of several topics; `titled` says that its prefix is written in its first 14 px. */
export type TreemapFrame = { name: string; x: number; y: number; w: number; h: number; titled: boolean };

export type TreemapLayout = {
  frames: TreemapFrame[];
  tiles: TreemapTile[];
  /** The top of the legend (a line of LEGEND_H px at the bottom of the body). */
  legendY: number;
  /** The topics with no measure (or a null one), which have no area: the legend says « N sans mesure ». */
  unmeasured: number;
  familiesOnly: boolean;
};

export function hueOf(growth: number | null | undefined): TreemapHue {
  if (growth == null || !Number.isFinite(growth)) return 'unknown';
  if (growth >= 1) return 3;
  if (growth >= 0.15) return 2;
  if (growth >= 0.04) return 1;
  return 0;
}

export function labelOf(w: number, h: number): TreemapLabel {
  if (w > BOTH_MIN_W && h > BOTH_MIN_H) return 'both';
  if (w > VALUE_MIN_W && h > VALUE_MIN_H) return 'value';
  return 'none';
}

/** The family of a topic: what precedes its first dot (the whole name when it has none). */
export function familyOf(name: string): string {
  const i = name.indexOf('.');
  return i > 0 ? name.slice(0, i) : name;
}

type Item = { objs: DashboardObject[]; family: string; value: number; growth: number | null; others?: { count: number } };

/** The growth of a family: the mean of its topics' growth weighted by their value, over those that have one; null when none does. */
function familyGrowth(objs: DashboardObject[]): number | null {
  let num = 0;
  let den = 0;
  for (const o of objs) {
    if (o.growth == null || !(o.value! > 0)) continue;
    num += o.growth * o.value!;
    den += o.value!;
  }
  return den > 0 ? num / den : null;
}

function tileOf(kind: TreemapTile['kind'], name: string, count: number, r: { x: number; y: number; w: number; h: number }, value: number, growth: number | null): TreemapTile {
  return { kind, name, count, ...r, value, growth, hue: hueOf(growth), label: labelOf(r.w, r.h) };
}

/** Lays the answer of a treemap block out in a body of `w` × `h` px; `cols` is the width of the block on the grid. */
export function layoutTreemap(data: DashboardBlockData, w: number, h: number, cols: number): TreemapLayout {
  const familiesOnly = cols < FAMILIES_ONLY_COLS;
  const out: TreemapLayout = { frames: [], tiles: [], legendY: Math.max(0, h - LEGEND_H), unmeasured: 0, familiesOnly };
  const areaH = out.legendY;
  const byFamily = new Map<string, DashboardObject[]>();
  for (const o of data.objects) {
    if (o.gone) continue;
    if (!(o.value! > 0)) {
      out.unmeasured++;
      continue;
    }
    const f = familyOf(o.name);
    byFamily.set(f, [...(byFamily.get(f) ?? []), o]);
  }
  const items: Item[] = [];
  for (const [family, objs] of byFamily) {
    items.push({ objs, family, value: objs.reduce((n, o) => n + o.value!, 0), growth: familyGrowth(objs) });
  }
  if (data.others && data.others.value > 0) items.push({ objs: [], family: '', value: data.others.value, growth: null, others: { count: data.others.count } });
  const top = squarify(items, (i) => i.value, w, areaH);
  for (const t of top) {
    const it = t.item;
    const r = { x: t.x, y: t.y, w: t.w, h: t.h };
    if (it.others) {
      out.tiles.push(tileOf('others', '', it.others.count, r, it.value, null));
    } else if (it.objs.length === 1) {
      out.tiles.push(tileOf('topic', it.objs[0].name, 1, r, it.value, it.objs[0].growth ?? null));
    } else if (familiesOnly) {
      out.tiles.push(tileOf('family', it.family, it.objs.length, r, it.value, it.growth));
    } else {
      const titled = r.w > TITLE_MIN_W && r.h > TITLE_MIN_H;
      const inner = { x: r.x + FRAME_MARGIN, y: r.y + FRAME_MARGIN + (titled ? FRAME_TITLE_H : 0), w: r.w - 2 * FRAME_MARGIN, h: r.h - 2 * FRAME_MARGIN - (titled ? FRAME_TITLE_H : 0) };
      if (inner.w < 1 || inner.h < 1) {
        // no room for a frame: the family stays a tile, never dropped
        out.tiles.push(tileOf('family', it.family, it.objs.length, r, it.value, it.growth));
        continue;
      }
      out.frames.push({ name: it.family, ...r, titled });
      for (const s of squarify(it.objs, (o) => o.value!, inner.w, inner.h)) {
        out.tiles.push(tileOf('topic', s.item.name, 1, { x: inner.x + s.x, y: inner.y + s.y, w: s.w, h: s.h }, s.item.value!, s.item.growth ?? null));
      }
    }
  }
  return out;
}
