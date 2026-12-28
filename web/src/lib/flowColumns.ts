// The flow of a dashboard block in two columns: the topics on the left, their consumer groups on the right, one ribbon per pair
// (thickness = rate, colour = state). Plain functions, drawn by FlowChart (`columns="topics-groups"`).
import type { Flow, FlowNode, FlowState } from './api';
import { cut, labelWidth, spreadLabels } from './lineLabels.ts';

export interface ColumnLink {
  source: string;
  target: string;
  rate: number;
  /** `rate` in bytes/s, an estimate; a floor with `bytes_partial`. */
  bytes_rate?: number;
  bytes_partial?: boolean;
  lag: number;
  state: FlowState | '';
}

export interface FlowColumns {
  topics: FlowNode[];
  groups: FlowNode[];
  links: ColumnLink[];
}

/** The topics, the groups and the topic → group ribbons of a flow. Only the read links of a pair are drawn: the block is served the
 * logical view, whose links start at a topic; a link that stands for several topics says nothing of each and is left out. A topic nobody
 * reads keeps its node. */
export function flowColumns(flow: Pick<Flow, 'topics' | 'groups' | 'links'>): FlowColumns {
  const byRate = (a: FlowNode, b: FlowNode) => b.rate - a.rate || a.name.localeCompare(b.name);
  const topics = [...(flow.topics ?? [])].sort(byRate);
  const groups = [...(flow.groups ?? [])].sort(byRate);
  const t = new Set(topics.map((n) => n.id));
  const g = new Set(groups.map((n) => n.id));
  const links = (flow.links ?? [])
    .filter((l) => l.kind === 'read' && t.has(l.source) && g.has(l.target))
    .map(({ source, target, rate, bytes_rate, bytes_partial, lag, state }): ColumnLink => ({ source, target, rate, ...(bytes_rate === undefined ? {} : { bytes_rate, bytes_partial }), lag, state }));
  return { topics, groups, links: links.sort((a, b) => b.rate - a.rate) };
}

export interface ColumnNode {
  node: FlowNode;
  side: 'topic' | 'group';
  y: number;
  h: number;
}
export interface ColumnRibbon extends ColumnLink {
  d: string;
  width: number;
  y1: number;
  y2: number;
  /** The path of the light ridge: the upper edge of the ribbon. */
  crest: string;
}
export interface ColumnPlace {
  nodes: ColumnNode[];
  ribbons: ColumnRibbon[];
}

const GAP = 8;
const MIN_H = 6;
/** The least thickness (px) of a ribbon. */
export const MIN_RIBBON = 4;

/** Places the nodes of each column over `height` px (rate-proportional bars) and draws each ribbon between the bars, from x1 to x2. */
export function placeColumns(c: FlowColumns, height: number, x1: number, x2: number, minH = MIN_H): ColumnPlace {
  // The gap and the minimum bar shrink when the column is full, so that the nodes never go past `height`.
  const fit = (n: number) => {
    const gap = n > 1 ? Math.min(GAP, (height * 0.3) / (n - 1)) : 0;
    // A taller minimum leaves a quarter of the column to the ribbons, or a low block would draw none.
    return { gap, min: n ? Math.max(1, Math.min(minH, (height * (minH > MIN_H ? 0.75 : 1) - (n - 1) * gap) / n)) : minH };
  };
  const room = (n: number) => Math.max(0, height - (n - 1) * fit(n).gap - n * fit(n).min);
  // One scale for both sides, so that a ribbon has the same thickness at both ends. Every ribbon keeps MIN_RIBBON px at least, less when
  // the room divided by the number of ribbons says so; the floor is part of the value of the ribbon, so the scale is the greatest one for
  // which the ribbons still fit the room of the most crowded column: a node is its bar plus its ribbons, and nothing goes past `height`.
  const links = c.links.length;
  const roomMax = links ? Math.min(room(c.topics.length), room(c.groups.length)) : 0;
  const floor = links ? Math.min(MIN_RIBBON, roomMax / links) : 0;
  const total = c.links.reduce((s, l) => s + l.rate, 0);
  const used = (k: number) => c.links.reduce((s, l) => s + Math.max(l.rate * k, floor), 0);
  let lo = 0;
  let hi = total > 0 ? roomMax / total : 0;
  for (let i = 0; i < 50 && hi > 0; i++) {
    const m = (lo + hi) / 2;
    if (used(m) <= roomMax) lo = m;
    else hi = m;
  }
  const width = (l: ColumnLink) => Math.max(l.rate * lo, floor);
  const sums = (ids: FlowNode[], end: 'source' | 'target') =>
    ids.map((n) => c.links.filter((l) => l[end] === n.id).reduce((s, l) => s + width(l), 0));
  const tSum = sums(c.topics, 'source');
  const gSum = sums(c.groups, 'target');
  const stack = (list: FlowNode[], sum: number[], side: ColumnNode['side']): ColumnNode[] => {
    let y = 0;
    const { gap, min } = fit(list.length);
    return list.map((node, i) => {
      const h = min + sum[i];
      const out = { node, side, y, h };
      y += h + gap;
      return out;
    });
  };
  const nodes = [...stack(c.topics, tSum, 'topic'), ...stack(c.groups, gSum, 'group')];
  const at = new Map(nodes.map((n) => [n.node.id, n]));
  const taken = new Map<string, number>();
  const sums2 = new Map([...c.topics.map((n, i) => [n.id, tSum[i]] as const), ...c.groups.map((n, i) => [n.id, gSum[i]] as const)]);
  const take = (id: string, w: number) => {
    const n = at.get(id) as ColumnNode;
    // A node given a whole line keeps its ribbons in the middle of it.
    const y = n.y + (minH > MIN_H ? (n.h - (sums2.get(id) ?? 0)) / 2 : 0) + (taken.get(id) ?? 0) + w / 2;
    taken.set(id, (taken.get(id) ?? 0) + w);
    return y;
  };
  const mid = (x1 + x2) / 2;
  const ribbons = c.links.map((l): ColumnRibbon => {
    const w = width(l);
    const y1 = take(l.source, w);
    const y2 = take(l.target, w);
    return { ...l, width: w, y1, y2, d: `M${x1},${y1} C${mid},${y1} ${mid},${y2} ${x2},${y2}`, crest: `M${x1},${y1 - w / 2} C${mid},${y1 - w / 2} ${mid},${y2 - w / 2} ${x2},${y2 - w / 2}` };
  });
  return { nodes, ribbons };
}

const FONT = 12; // --t1
/** Room kept above and below the drawing: half the height of a label, so that none leaves the svg. */
export const PLOT_MARGIN = 10;

/** The width (px) of the label column: a fifth of `width` between 120 and 240, widened to the longest line of figures (`figs`) up to 35 % of `width`. */
export function labelColumn(width: number, figs: string[]): number {
  const base = Math.min(240, Math.max(120, Math.floor(width * 0.2)));
  const need = Math.max(0, ...figs.map((f) => labelWidth(f.length, FONT))) + 14;
  return Math.max(base, Math.min(need, Math.floor(width * 0.35)));
}

/** A line of figures that fits `room` px: whole, else the short one, else cut with an ellipsis. */
export function fitFigure(full: string, short: string, room: number): string {
  if (labelWidth(full.length, FONT) <= room) return full;
  if (labelWidth(short.length, FONT) <= room) return short;
  return cut(short, Math.max(4, Math.floor(room / (FONT * 0.58))));
}

/** A group at a stop: no member, or Kafka says it is empty or dead. A node that tells no state of Kafka (a family of groups) is not said to be stopped. */
export function groupStopped(n: Pick<FlowNode, 'kind' | 'group_state' | 'members'>): boolean {
  return n.kind === 'group' && !!n.group_state && (!n.members || /^(empty|dead)$/i.test(n.group_state));
}

/** The pastilles of the legend: the three states, and « à l'arrêt » one more when at least one group of the flow is stopped. */
export function legendChips(words: string[], stopped: string, groups: Pick<FlowNode, 'kind' | 'group_state' | 'members'>[]): string[] {
  return groups.some(groupStopped) ? [...words, stopped] : words;
}

/** How much of the legend fits `avail` px: 0 whole, 1 the chips (three, four with « à l'arrêt») with their words (explanation in the bubble), 2 the chips alone. */
export function legendLevel(avail: number, explanation: string, words: string[]): 0 | 1 | 2 {
  const chips = words.length * (22 + 8 + 6);
  const w = words.reduce((s, x) => s + labelWidth(x.length, FONT) + 6, 0);
  if (8 + labelWidth(explanation.length, FONT) + chips + w <= avail) return 0;
  return 8 + chips + w <= avail ? 1 : 2;
}

export interface LabelPlan {
  /** The baseline (px) of each label written, by node id. A node that is not in it has no label (its name stays in its <title>). */
  y: Map<string, number>;
  /** The nodes of the column left without a label: « + N autres » is written at `moreY`. */
  more: number;
  moreY: number;
}

/** The labels of one column of `height` px: `line` px apart at least, inside the drawing. When they do not all fit, the biggest nodes keep theirs and the last line says « + N autres ». `wanted` is the baseline each node asks for. */
export function planLabels(nodes: ColumnNode[], wanted: (n: ColumnNode) => number, height: number, line = 12): LabelPlan {
  const min = line / 2;
  const max = Math.max(min, height - line / 2);
  const room = Math.max(1, Math.floor((max - min) / line) + 1);
  let kept = nodes;
  let more = 0;
  if (nodes.length > room) {
    // One line is kept for « + N autres ».
    kept = [...nodes].sort((a, b) => b.h - a.h || a.y - b.y).slice(0, Math.max(0, room - 1));
    more = nodes.length - kept.length;
  }
  const top = more ? max - line : max;
  const order = [...kept].sort((a, b) => a.y - b.y);
  const ys = spreadLabels(order.map(wanted), line, min, Math.max(min, top));
  return { y: new Map(order.map((n, i) => [n.node.id, ys[i]])), more, moreY: max };
}
