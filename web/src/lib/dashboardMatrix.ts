// The drawing of a block of the form matrix (one bubble per group x topic pair), from what the server answers and the size of
// the body of the block. Pure: no DOM, no clock, no catalogue (the texts of "+ n groups" are made by the component from the counts).
import type { DashboardMatrix } from './api/dashboard';
import { thinLabels } from './dashboardLabels.ts';

const LABEL_W = 96; // the room of the group names, left of the grid
const HEAD_H = 64; // the room of the tilted topic names, above the grid
const FOOT_H = 16; // the room of the "+ n" counts, under the grid
const PAD = 4;
const CHAR_W = 7; // the width of one character of a name (12 px text, a little above the mean so a cut name never overruns)
const RIGHT_W = 36; // the room right of the grid for the tilted names of the last columns
const SIN45 = Math.SQRT1_2; // the names are tilted by 45 degrees
const RING_R = 0.3; // the radius of the ring of a pair read without lag, as a share of the largest bubble
const MIN_R = 2; // a lag that is not 0 is always seen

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
  /** No group in the selection (a cluster without group). */
  empty: boolean;
};

/** A name cut to `max` characters, with an ellipsis; whole when it fits. */
export function cutName(name: string, max: number): string {
  if (max < 1) return '';
  if (name.length <= max) return name;
  return max === 1 ? '…' : name.slice(0, max - 1) + '…';
}

export function layoutMatrix(data: DashboardMatrix | undefined, size: MatrixSize): MatrixLayout {
  const groups = data?.groups ?? [];
  const topics = data?.topics ?? [];
  const moreGroups = data?.more_groups ?? 0;
  const moreTopics = data?.more_topics ?? 0;
  const base = { bubbles: [], groups: [], topics: [], rowH: 0, colW: 0, moreGroups, moreTopics };
  if (groups.length === 0) return { ...base, empty: true };
  const foot = moreGroups > 0 || moreTopics > 0 ? FOOT_H : 0;
  const gridW = Math.max(1, size.w - LABEL_W - RIGHT_W - 2 * PAD);
  const gridH = Math.max(1, size.h - HEAD_H - foot - 2 * PAD);
  const cols = Math.max(1, topics.length);
  const colW = gridW / cols;
  const rowH = gridH / groups.length;
  const rMax = Math.max(MIN_R, Math.min(colW, rowH) / 2 - 2);
  const x0 = LABEL_W + PAD;
  const y0 = HEAD_H + PAD;
  const maxLag = Math.max(0, ...(data?.pairs ?? []).map((p) => p.lag));
  const bubbles: MatrixBubble[] = (data?.pairs ?? []).map((p) => {
    const ring = p.lag <= 0;
    const r = ring ? Math.max(MIN_R, rMax * RING_R) : Math.max(MIN_R, rMax * Math.sqrt(p.lag / maxLag));
    return { g: p.g, t: p.t, lag: p.lag, cx: x0 + (p.t + 0.5) * colW, cy: y0 + (p.g + 0.5) * rowH, r, ring, lost: p.lost };
  });
  const nameChars = Math.floor((LABEL_W - PAD) / CHAR_W);
  // a name tilted by 45 degrees runs over HEAD_H / sin 45 of its own length, and the next name is one column further
  const topicChars = Math.floor((HEAD_H - PAD - 12) / SIN45 / CHAR_W); // minus the height of the letters themselves (12 px)
  const shown = thinLabels(groups.map((_, i) => y0 + (i + 0.5) * rowH), 12);
  return {
    ...base,
    bubbles,
    groups: groups.map((g, i) => ({ text: cutName(g.name, nameChars), full: g.name, state: g.state, x: x0 - PAD, y: y0 + (i + 0.5) * rowH, shown: shown[i] })),
    topics: topics.map((t, i) => {
      const x = x0 + (i + 0.5) * colW;
      // a tilted name also runs right by its length x sin 45: it must end inside the drawing
      const room = Math.floor((size.w - PAD - x) / SIN45 / CHAR_W);
      return { text: cutName(t, Math.min(topicChars, room)), full: t, x, y: y0 - PAD };
    }),
    rowH,
    colW,
    empty: false,
  };
}
