// The drawing of a block of the form matrix (one bubble per group x topic pair), from what the server answers and the size of
// the body of the block. Pure: no DOM, no clock, no catalogue (the texts of "+ n groups" are made by the component from the counts).
import type { DashboardMatrix } from './api/dashboard';
import { thinLabels } from './dashboardLabels.ts';

const LABEL_W = 96; // the room of the group names, left of the grid
const HEAD_H = 64; // at most 150 when the names are long and the block tall // the room of the tilted topic names, above the grid
const FOOT_H = 16; // the legend under the grid
const MORE_H = 14; // the "+ n" counts, on their own line
const PAD = 4;
const CHAR_W = 7; // the width of one character of a name (12 px text, a little above the mean so a cut name never overruns)
const RIGHT_W = 64; // the room right of the grid for the tilted names of the last columns
const SIN45 = Math.SQRT1_2; // the names are tilted by 45 degrees
const MIN_R = 4; // no bubble under 8 px across

export type MatrixSize = { w: number; h: number };

export type MatrixBubble = {
  g: number;
  t: number;
  lag: number;
  /** The centre and the radius; the area is proportional to the lag. */
  cx: number;
  cy: number;
  r: number;
  /** Lag 0: drawn as a ring, not as a bubble. */
  ring: boolean;
  /** Messages went unread: drawn red. */
  lost: boolean;
};

export type MatrixLabel = {
  /** The text, cut (with an ellipsis) to the room it has. */
  text: string;
  /** The full name, for the tooltip. */
  full: string;
  /** The anchor: the centre of the row (groups) or the foot of the column (topics). */
  x: number;
  y: number;
  /** False when the name is left out of the drawing (rows closer than a text), the tooltip keeping it. */
  shown?: boolean;
};

export type MatrixLayout = {
  bubbles: MatrixBubble[];
  groups: (MatrixLabel & { state: string })[];
  topics: MatrixLabel[];
  /** The rows of the grid: the y of the top of each, and the height of a row. */
  rowH: number;
  colW: number;
  /** The groups and the topics left out (the component writes "+ n groups" and "+ n topics"). */
  moreGroups: number;
  moreTopics: number;
  /** The names of the topics lie flat above their column; else they are tilted. */
  level: boolean;
  /** There is room for the legend. */
  legend: boolean;
  /** No group in the selection (a cluster without group). */
  empty: boolean;
};

/** A name cut in its middle to `max` characters, with an ellipsis; whole when it fits. */
export function cutName(name: string, max: number): string {
  if (max < 1) return '';
  if (name.length <= max) return name;
  if (max === 1) return '…';
  const tail = Math.floor((max - 1) / 2);
  return name.slice(0, max - 1 - tail) + '…' + name.slice(name.length - tail);
}

/** What all the names start with, up to a separator; '' for fewer than two names. */
function sharedPrefix(names: string[]): string {
  if (names.length < 2) return '';
  let p = names[0];
  for (const n of names) while (!n.startsWith(p)) p = p.slice(0, -1);
  const cut = p.slice(0, Math.max(p.lastIndexOf('.'), p.lastIndexOf('-'), p.lastIndexOf('_')) + 1);
  return names.some((n) => n === cut) ? '' : cut;
}

/** A topic name cut after its last separator that fits, so that no word is split; in its middle when that would keep less than half the room. */
export function cutTopic(name: string, max: number): string {
  if (name.length <= max) return name;
  for (let i = max - 2; i >= max / 2 - 1 && i > 0; i--) if ('.-_'.includes(name[i])) return name.slice(0, i + 1) + '…';
  return cutName(name, max);
}

export function layoutMatrix(data: DashboardMatrix | undefined, size: MatrixSize): MatrixLayout {
  const groups = data?.groups ?? [];
  const topics = data?.topics ?? [];
  const moreGroups = data?.more_groups ?? 0;
  const moreTopics = data?.more_topics ?? 0;
  const base = { bubbles: [], groups: [], topics: [], rowH: 0, colW: 0, moreGroups, moreTopics, level: false, legend: false };
  if (groups.length === 0) return { ...base, empty: true };
  const foot = (size.h >= 140 ? FOOT_H : 0) + (moreGroups > 0 || moreTopics > 0 ? MORE_H : 0);
  // The names are whole when the block can give them their room.
  const longest = (l: string[]) => Math.max(0, ...l.map((n) => n.length)) * CHAR_W;
  const labelW = Math.max(LABEL_W, Math.min(longest(groups.map((g) => g.name)) + 2 * PAD, size.w * 0.3));
  const cols = Math.max(1, topics.length);
  const level = (size.w - labelW - 2 * PAD) / cols >= longest(topics) + PAD;
  const headH = level ? 20 : Math.max(HEAD_H, Math.min(150, longest(topics) * SIN45 + 16, size.h * 0.45));
  const gridW = Math.max(1, size.w - labelW - (level ? 0 : RIGHT_W) - 2 * PAD);
  const gridH = Math.max(1, size.h - headH - foot - 2 * PAD);
  const colW = gridW / cols;
  const rowH = gridH / groups.length;
  const rMax = Math.max(MIN_R, Math.min(16, Math.min(colW, rowH) / 2 - 2));
  const x0 = labelW + PAD;
  const y0 = headH + PAD;
  // The topics in the order of their first reader, the groups then in the order of their topics: the pairs make a diagonal.
  const pairs = data?.pairs ?? [];
  const order = (n: number, key: (i: number) => number) => {
    const at = new Array<number>(n);
    Array.from({ length: n }, (_, i) => i)
      .sort((a, b) => key(a) - key(b) || a - b)
      .forEach((i, k) => (at[i] = k));
    return at;
  };
  const mean = (l: number[]) => (l.length ? l.reduce((s, v) => s + v, 0) / l.length : Number.MAX_SAFE_INTEGER);
  const col = order(topics.length, (t) => Math.min(Number.MAX_SAFE_INTEGER, ...pairs.filter((p) => p.t === t).map((p) => p.g)));
  const row = order(groups.length, (g) => mean(pairs.filter((p) => p.g === g).map((p) => col[p.t])));
  const lagMax = Math.max(0, ...pairs.map((p) => p.lag));
  const bubbles: MatrixBubble[] = pairs.map((p) => {
    const ring = p.lag <= 0;
    const r = ring ? MIN_R : Math.max(MIN_R, rMax * Math.sqrt(p.lag / lagMax));
    return { g: p.g, t: p.t, lag: p.lag, cx: x0 + (col[p.t] + 0.5) * colW, cy: y0 + (row[p.g] + 0.5) * rowH, r, ring, lost: p.lost };
  });
  const nameChars = Math.floor((labelW - PAD) / CHAR_W);
  // a name tilted by 45 degrees runs over headH / sin 45 of its own length, and the next name is one column further
  const topicChars = level ? Math.floor(colW / CHAR_W) : Math.floor((headH - PAD - 12) / SIN45 / CHAR_W); // minus the height of the letters
  const shown = thinLabels(groups.map((_, i) => y0 + (i + 0.5) * rowH), 12);
  const rooms = topics.map((t, i) => Math.min(topicChars, level ? topicChars : Math.floor((size.w - PAD - (x0 + (col[i] + 0.5) * colW)) / SIN45 / CHAR_W)));
  // The beginning every name has in common says nothing; two names that would read alike are cut in their middle instead.
  const prefix = sharedPrefix(topics);
  const heads = topics.map((t, i) => cutTopic(t.slice(prefix.length), rooms[i]));
  const texts = heads.map((x, i) => (heads.indexOf(x) !== heads.lastIndexOf(x) ? cutName(topics[i].slice(prefix.length), rooms[i]) : x));
  return {
    ...base,
    bubbles,
    groups: groups.map((g, i) => ({ text: cutName(g.name, nameChars), full: g.name, state: g.state, x: x0 - PAD, y: y0 + (row[i] + 0.5) * rowH, shown: shown[row[i]] })),
    topics: topics.map((t, i) => {
      const x = x0 + (col[i] + 0.5) * colW;
      return { text: texts[i], full: t, x, y: y0 - PAD };
    }),
    level,
    legend: size.h >= 140,
    rowH,
    colW,
    empty: false,
  };
}
