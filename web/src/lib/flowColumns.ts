// The flow of a dashboard block in two columns: the topics on the left, their consumer groups on the right, one ribbon per pair
// (thickness = rate, colour = state). Plain functions, drawn by FlowChart (`columns="topics-groups"`).
import type { Flow, FlowLink, FlowNode, FlowState } from './api';
import { cut, labelWidth, spreadLabels } from './lineLabels.ts';

export interface ColumnLink {
  source: string;
  target: string;
  rate: number;
  lag: number;
  state: FlowState | '';
}

export interface FlowColumns {
  topics: FlowNode[];
  groups: FlowNode[];
  links: ColumnLink[];
}

const RANK: Record<string, number> = { '': 0, ok: 1, warn: 2, bad: 3 };

/** The topics, the groups and the topic → group ribbons of a flow. A read link that stands for several topics (`topics`) shares its rate between them; a topic nobody reads keeps its node. */
export function flowColumns(flow: Pick<Flow, 'topics' | 'groups' | 'links'>): FlowColumns {
  const byRate = (a: FlowNode, b: FlowNode) => b.rate - a.rate || a.name.localeCompare(b.name);
  const topics = [...(flow.topics ?? [])].sort(byRate);
  const groups = [...(flow.groups ?? [])].sort(byRate);
  const t = new Set(topics.map((n) => n.id));
  const g = new Set(groups.map((n) => n.id));
  const pairs = new Map<string, ColumnLink>();
  const add = (source: string, target: string, l: FlowLink, share: number) => {
    const key = `${source}\u0000${target}`;
    const p = pairs.get(key) ?? { source, target, rate: 0, lag: 0, state: '' as const };
    p.rate += l.rate * share;
    p.lag += l.lag * share;
    if ((RANK[l.state] ?? 0) > (RANK[p.state] ?? 0)) p.state = l.state;
    pairs.set(key, p);
  };
  for (const l of flow.links ?? []) {
    if (l.kind !== 'read' || !g.has(l.target)) continue;
    const from = t.has(l.source) ? [l.source] : (l.topics ?? []).filter((id) => t.has(id));
    for (const id of from) add(id, l.target, l, 1 / from.length);
  }
  return { topics, groups, links: [...pairs.values()].sort((a, b) => b.rate - a.rate) };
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
}
export interface ColumnPlace {
  nodes: ColumnNode[];
  ribbons: ColumnRibbon[];
}

const GAP = 8;
const MIN_H = 6;

/** Places the nodes of each column over `height` px (rate-proportional bars) and draws each ribbon between the bars, from x1 to x2. */
export function placeColumns(c: FlowColumns, height: number, x1: number, x2: number): ColumnPlace {
  const floor = Math.max(1e-9, c.links.reduce((s, l) => s + l.rate, 0) * 0.01);
  const val = (l: ColumnLink) => Math.max(l.rate, floor);
  const sums = (ids: FlowNode[], end: 'source' | 'target') =>
    ids.map((n) => c.links.filter((l) => l[end] === n.id).reduce((s, l) => s + val(l), 0));
  const tSum = sums(c.topics, 'source');
  const gSum = sums(c.groups, 'target');
  // The gap and the minimum bar shrink when the column is full, so that the nodes never go past `height`.
  const fit = (n: number) => {
    const gap = n > 1 ? Math.min(GAP, (height * 0.3) / (n - 1)) : 0;
    return { gap, min: n ? Math.max(1, Math.min(MIN_H, (height - (n - 1) * gap) / n)) : MIN_H };
  };
  const room = (n: number) => Math.max(0, height - (n - 1) * fit(n).gap - n * fit(n).min);
  // One scale for both sides, so that a ribbon has the same thickness at both ends.
  const k = Math.min(
    ...[tSum, gSum].map((s) => (s.length && s.reduce((a, b) => a + b, 0) > 0 ? room(s.length) / s.reduce((a, b) => a + b, 0) : Infinity)),
    Infinity,
  );
  const scale = Number.isFinite(k) ? k : 0;
  const stack = (list: FlowNode[], sum: number[], side: ColumnNode['side']): ColumnNode[] => {
    let y = 0;
    const { gap, min } = fit(list.length);
    return list.map((node, i) => {
      const h = min + sum[i] * scale;
      const out = { node, side, y, h };
      y += h + gap;
      return out;
    });
  };
  const nodes = [...stack(c.topics, tSum, 'topic'), ...stack(c.groups, gSum, 'group')];
  const at = new Map(nodes.map((n) => [n.node.id, n]));
  const used = new Map<string, number>();
  const take = (id: string, w: number) => {
    const n = at.get(id) as ColumnNode;
    const y = n.y + (used.get(id) ?? 0) + w / 2;
    used.set(id, (used.get(id) ?? 0) + w);
    return y;
  };
  const mid = (x1 + x2) / 2;
  const ribbons = c.links.map((l): ColumnRibbon => {
    const width = val(l) * scale;
    const y1 = take(l.source, width);
    const y2 = take(l.target, width);
    return { ...l, width, y1, y2, d: `M${x1},${y1} C${mid},${y1} ${mid},${y2} ${x2},${y2}` };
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

/** How much of the legend fits `avail` px: 0 whole, 1 the three chips with their words (explanation in the bubble), 2 the chips alone. */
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
