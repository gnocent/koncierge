// The places of the map of the topics: a tile for each, in the frame of its family when there are several; beyond 60 topics one box for
// each family, all its topics inside. Nothing leaves the drawing and no topic is left out. Pure: geometry only, no DOM.
import { pave, scale } from '../../lib/inventory/surfaces.ts';

/** The room of a small topic of a frame: its name, its figure and the words under it. */
const WORDS = 215 * 90;

/** Beyond this, the topics have no room for a name each. */
export const MANY = 60;

export interface Rect {
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface MapTopic {
  name: string;
  family?: string;
}

export interface MapTile<T> extends Rect {
  topic: T;
  cut: boolean;
  small: boolean;
  /** What the box around the tile already says of its name, the dot included; empty without a box. */
  prefix: string;
}

export interface MapFamily<T> extends Rect {
  name: string;
  topics: T[];
}

export interface TopicMap<T> {
  crowded: boolean;
  tiles: MapTile<T>[];
  /** The frames of the families; crowded, one box for each. */
  families: MapFamily<T>[];
  /** The word that all the names of the families begin with, written once, dot included. */
  prefix: string;
  /** Of the whole map: a tile or a box is cut, `times` says by how much; `small` were enlarged. */
  cut: boolean;
  times: number;
  small: number;
}

type Item<T> = { family: string; topics: T[] } | { topic: T };

function group<T extends MapTopic>(topics: T[]): { family: string; topics: T[] }[] {
  const by = new Map<string, T[]>();
  for (const t of topics) {
    const name = t.family ?? t.name;
    const held = by.get(name);
    if (held) held.push(t);
    else by.set(name, [t]);
  }
  return [...by].map(([family, l]) => ({ family, topics: l }));
}

/** The room left inside a box under its name; it shrinks with the box, so that the topics always keep some. */
function inside(box: Rect, side: number, head: number, foot: number): Rect {
  const s = Math.min(side, box.w / 4), t = Math.min(head, box.h / 2), b = Math.min(foot, box.h / 8);
  return { x: box.x + s, y: box.y + t, w: box.w - 2 * s, h: box.h - t - b };
}

export function topicMap<T extends MapTopic>(topics: T[], value: (t: T) => number, area: Rect): TopicMap<T> {
  const crowded = topics.length > MANY;
  const families = group(topics);
  const sum = (l: T[]) => l.reduce((a, t) => a + value(t), 0);
  const items: Item<T>[] = crowded ? families : families.flatMap((f): Item<T>[] => (f.topics.length > 1 && families.length > 1 ? [f] : f.topics.map((topic) => ({ topic }))));
  const scaled = scale(items, (i) => ('topic' in i ? value(i.topic) : sum(i.topics)), crowded ? { least: 0.6 / families.length } : {});
  // A frame of small ones needs room for each of them.
  if (!crowded) for (const q of scaled.tiles) if ('topics' in q.item) q.v = Math.max(q.v, Math.min(0.12, q.item.topics.length * 0.024));

  const out: TopicMap<T> = { crowded, tiles: [], families: [], prefix: '', cut: scaled.tiles.some((q) => q.cut), times: scaled.times, small: scaled.small };
  for (const q of pave(scaled.tiles, area.x, area.y, area.w, area.h)) {
    const box = { x: q.x, y: q.y, w: q.w, h: q.h };
    if ('topic' in q.item) {
      out.tiles.push({ ...box, topic: q.item.topic, cut: q.cut, small: q.small, prefix: '' });
      continue;
    }
    const { family, topics: held } = q.item;
    out.families.push({ ...box, name: family, topics: held });
    const room = crowded ? inside(box, 7.5, box.h > 83 ? 42.5 : 26.5, 7.5) : inside(box, 5, 32, 6);
    const within = scale(held, value, crowded ? { cap: 0.45, least: 0.3 / held.length } : { cap: null, least: Math.min(0.24, 0.7 / held.length, WORDS / Math.max(1, room.w * room.h)) });
    for (const z of pave(within.tiles, room.x, room.y, room.w, room.h)) out.tiles.push({ x: z.x, y: z.y, w: z.w, h: z.h, topic: z.item, cut: z.cut, small: z.small, prefix: `${family}.` });
  }

  if (crowded) {
    const first = new Set(families.filter((f) => f.topics.length > 1).map((f) => f.family.split('.')[0]));
    if (first.size === 1) out.prefix = `${[...first][0]}.`;
  }
  return out;
}
