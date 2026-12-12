// The ribbon of the Activity tab (v33, lot D4a, step 28): the object in the middle, its neighbours around it, one time scale. Pure: types
// only are imported. A lane is an object; the object comes first, then the most active neighbours (four), the whole cluster last; the others
// are folded in a rest. A duration is a stroke, an instant is a dot, and dots that touch are a pile. Nothing here says that one thing
// caused another: lanes are told apart by distance, not by cause.
import type { ChronicleAnswer, ChronicleItem } from './api/chronicle';
import { isGap, markKind, PILE_PX, type MarkKind } from './marks';

/** Neighbours drawn as lanes; the others are folded. */
export const LANES_SHOWN = 4;

export type LaneRole = 'self' | 'near' | 'cluster';

export interface Entry {
  key: string;
  kind: MarkKind;
  item: ChronicleItem;
  /** The newest bound, ms. */
  at: number;
  /** The oldest bound of a date seen late, 0 for an instant. */
  from: number;
}

export interface Span {
  entry: Entry;
  /** Pixels from the left of the scale. */
  x0: number;
  x1: number;
}

export interface Pile {
  x: number;
  entries: Entry[];
}

export interface Lane {
  key: string;
  role: LaneRole;
  object: ChronicleItem['object'];
  /** How the object relates to the one asked for (the first element's). */
  relation: string;
  entries: Entry[];
  spans: Span[];
  piles: Pile[];
}

/** A hole of the collection: nothing was read between `from` and `to`. */
export interface Gap {
  from: number;
  to: number;
}

export interface Rest {
  /** The kind of object, as the chronicle names it. */
  kind: string;
  lanes: number;
  entries: number;
}

export interface Ribbon {
  lanes: Lane[];
  rest: Rest[];
  /** The folded lanes themselves, most active first: what the fold opens on. */
  folded: Lane[];
  gaps: Gap[];
}

export interface RibbonArgs {
  /** The window, ms. */
  from: number;
  to: number;
  /** The width of the scale, px. */
  width: number;
  /** Drawn neighbours; the default is LANES_SHOWN. */
  shown?: number;
  /** Two dots closer than this are a pile; the default is PILE_PX. */
  pile?: number;
}

const laneKey = (o: ChronicleItem['object']) => `${o.kind}:${o.name}`;

/** The duration of an entry, ms: 0 for an instant. */
export const durationOf = (e: Pick<Entry, 'at' | 'from'>): number => (e.from && e.from < e.at ? e.at - e.from : 0);

/** Strokes and piles of entries sorted by time: a duration is a stroke, dots closer than `px` are a pile. */
export function layout(entries: Entry[], xOf: (ms: number) => number, px: number): { spans: Span[]; piles: Pile[] } {
  const spans: Span[] = [];
  const piles: Pile[] = [];
  let last = -Infinity;
  for (const e of entries) {
    if (durationOf(e)) {
      spans.push({ entry: e, x0: xOf(e.from), x1: xOf(e.at) });
      continue;
    }
    const x = xOf(e.at);
    const top = piles[piles.length - 1];
    if (top && x - last < px) top.entries.push(e);
    else piles.push({ x, entries: [e] });
    last = x;
  }
  return { spans, piles };
}

/** Puts the elements of an answer on lanes, over the window and the width given. Elements outside the window are left out. */
export function ribbonOf(ans: Pick<ChronicleAnswer, 'items' | 'object'> | null | undefined, a: RibbonArgs): Ribbon {
  const out: Ribbon = { lanes: [], rest: [], folded: [], gaps: [] };
  if (!ans || a.to <= a.from || a.width <= 0) return out;
  const xOf = (ms: number) => Math.min(a.width, Math.max(0, ((ms - a.from) / (a.to - a.from)) * a.width));
  const byLane = new Map<string, Lane>();
  ans.items.forEach((it, i) => {
    const lo = it.ts_lo && it.ts_lo < it.ts ? it.ts_lo : 0;
    if (it.ts < a.from || (lo || it.ts) > a.to) return;
    if (isGap(it)) {
      out.gaps.push({ from: lo || it.ts, to: it.ts });
      return;
    }
    const kind = markKind(it);
    if (!kind) return;
    const k = laneKey(it.object);
    let lane = byLane.get(k);
    if (!lane) {
      const role: LaneRole = laneKey(it.object) === laneKey(ans.object) ? 'self' : it.relation === 'cluster' || it.object.kind === 'cluster' ? 'cluster' : 'near';
      lane = { key: k, role, object: it.object, relation: it.relation ?? '', entries: [], spans: [], piles: [] };
      byLane.set(k, lane);
    }
    lane.entries.push({ key: it.key ?? [it.source, it.week, it.ref ?? `#${i}`].filter((x) => x !== undefined && x !== '').join(':'), kind, item: it, at: it.ts, from: lo });
  });
  out.gaps.sort((x, y) => x.from - y.from);
  const px = a.pile ?? PILE_PX;
  for (const lane of byLane.values()) {
    lane.entries.sort((x, y) => x.at - y.at || (x.key < y.key ? -1 : 1));
    Object.assign(lane, layout(lane.entries, xOf, px));
  }
  const all = [...byLane.values()];
  const newest = (l: Lane) => l.entries[l.entries.length - 1].at;
  const near = all.filter((l) => l.role === 'near').sort((x, y) => y.entries.length - x.entries.length || newest(y) - newest(x) || (x.key < y.key ? -1 : 1));
  const n = a.shown ?? LANES_SHOWN;
  out.lanes = [...all.filter((l) => l.role === 'self'), ...near.slice(0, n), ...all.filter((l) => l.role === 'cluster')];
  out.folded = near.slice(n);
  const rest = new Map<string, Rest>();
  for (const l of out.folded) {
    const r = rest.get(l.object.kind) ?? { kind: l.object.kind, lanes: 0, entries: 0 };
    r.lanes++;
    r.entries += l.entries.length;
    rest.set(l.object.kind, r);
  }
  out.rest = [...rest.values()].sort((x, y) => y.entries - x.entries || (x.kind < y.kind ? -1 : 1));
  return out;
}
