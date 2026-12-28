// Places a flow on the screen with d3-sankey, in up to six columns: producers, the
// family zoomed, topics, the middle stage (brokers or partitions), members,
// groups; a stage that holds nothing is skipped. Thickness is the rate, and what
// has no rate keeps a thickness of its own, or a stopped group would vanish.
import { sankey, sankeyLinkHorizontal, type SankeyNode } from 'd3-sankey';
import type { Behind, CatchUp, Flow, FlowCopies, FlowLink, FlowNode } from './api';
import type { Picto } from './pictos';
import { duration, num, rate } from './format';
import { t, tn } from './i18n';
import { curveRows, LAG_FULL_MAX } from './lagline';
import { stateWord } from './groupStateText';
import { slopeShort } from './lagtrendText';

/** Width of a node, and the least thickness of a ribbon. */
const NODE_W = 12;
const MIN_PX = 4;
/** Room between two nodes: their labels take two lines. A node that draws curves takes a row more for each, or two lines when a column
 *  holds many of them (the name with the value or the curves, the facts): see shapeOf. */
const PAD = 30;
const ROW = 17;
/** Room between two nodes when a name takes two lines: the name, the key figure and the lines of the facts. */
/** The least width a name keeps beside the counter of trouble; under it the counter goes over the name. */
const MIN_NAME = 60;
const WRAP_PAD = 46;
/** And one more line of the name (three at most). */
const WRAP_LINE = 15;
const padOf = (shape: LagShape, rows: number) => (shape === 'full' ? 35 + ROW * rows : 32);

/** The lines of a node with curves, or fewer when a column is dense; none when no node has a curve. */
export type LagShape = 'full' | 'compact';

/** How the nodes of each column of a flow with curves draw them: full lines, or two when the column holds more than LAG_FULL_MAX of them;
 *  the most rows a node draws, and the most nodes with curves a column of full lines holds. */
function shapeOf(flow: Flow, nodes: FlowNode[], stageOf: (n: FlowNode) => number): { shapes: Map<number, LagShape>; rows: number; full: number } {
  const per = new Map<number, number>();
  let rows = 0;
  for (const n of nodes) {
    const r = curveRows(flow, n);
    if (r === 0) continue;
    rows = Math.max(rows, r);
    per.set(stageOf(n), (per.get(stageOf(n)) ?? 0) + 1);
  }
  const shapes = new Map<number, LagShape>();
  let full = 0;
  for (const [stage, count] of per) {
    shapes.set(stage, count <= LAG_FULL_MAX ? 'full' : 'compact');
    if (count <= LAG_FULL_MAX) full = Math.max(full, count);
  }
  return { shapes, rows, full };
}

/** The stages of a flow, left to right: producers, the family zoomed, topics, brokers or partitions, members, groups. */
export type Stage = 0 | 1 | 2 | 3 | 4 | 5;
export const STAGES: readonly Stage[] = [0, 1, 2, 3, 4, 5];

/** The nodes of each stage of a flow, in the order of its columns. */
export function stagesOf(flow: Pick<Flow, 'producers' | 'scope' | 'topics' | 'brokers' | 'members' | 'groups'>): FlowNode[][] {
  return [flow.producers, flow.scope, flow.topics, flow.brokers, flow.members, flow.groups].map((l) => l ?? []);
}

export interface PlacedNode {
  node: FlowNode;
  /** Its column among those drawn, from 0. */
  col: number;
  /** Its stage: what it is in the flow, whatever the columns drawn. */
  stage: Stage;
  /** The left of its bar, from the left of the chart. */
  x: number;
  y: number;
  h: number;
  /** The counter of trouble stands over the name, not beside it: beside, the name would keep less than `MIN_NAME` px. */
  stacked: boolean;
}

export interface PlacedLink {
  link: FlowLink;
  key: string;
  d: string;
  width: number;
  stopped: boolean;
  /** Everything folded on both sides: context, not a flow to read. */
  rest: boolean;
  /** The middle of the ribbon, for its counter. */
  mid: { x: number; y: number };
}

export interface Placed {
  nodes: PlacedNode[];
  links: PlacedLink[];
  height: number;
  /** Room of the labels of the first column (on the left): the width of what it says, a thin mark when it says little. */
  margin: number;
  /** Room of the labels of the last column (on the right). */
  right: number;
  /** The width between the two, and between two columns. */
  inner: number;
  step: number;
  nodeWidth: number;
  /** The columns drawn, and the stage each one holds. */
  columns: number;
  stages: Stage[];
  /** How the nodes with curves draw them, by stage: full lines, two when the column is dense. A flow without curves has none. */
  shapes: Map<number, LagShape>;
}

interface SNode {
  id: string;
  node: FlowNode;
  col: number;
  stage: Stage;
}

interface SLink {
  source: string;
  target: string;
  value: number;
  link: FlowLink;
}

const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v));

const folded = (id: string) => id.startsWith('others:') || id === 'p:others:topics';

/** The layout, or null when nothing flows in this scope. */
export function placeFlow(flow: Flow, width: number, titleOf?: (stage: Stage) => string): Placed | null {
  const staged = stagesOf(flow);
  const stageOfId = new Map<string, Stage>(staged.flatMap((list, i) => list.map((n): [string, Stage] => [n.id, i as Stage])));
  const links = (flow.links ?? []).filter((l) => stageOfId.has(l.source) && stageOfId.has(l.target));
  if (!links.length) return null;
  const used = new Set(links.flatMap((l) => [l.source, l.target]));
  const nodes = staged.flat().filter((n) => used.has(n.id));

  // The columns are the stages that hold a node, left to right; the nodes' column is that rank.
  const stages = STAGES.filter((s) => nodes.some((n) => stageOfId.get(n.id) === s));
  const columns = stages.length;
  const colOf = (n: FlowNode) => stages.indexOf(stageOfId.get(n.id) as Stage);
  const stageOf = (n: FlowNode) => stageOfId.get(n.id) as Stage;
  // The height follows the content: two lines per node, and a band for the
  // thickness that grows with them.
  const perColumn = stages.map(() => 0);
  for (const n of nodes) perColumn[colOf(n)]++;
  const rows = Math.max(...perColumn);
  const sum = (kind: FlowLink['kind']) => links.reduce((n, l) => n + (l.kind === kind ? l.rate : 0), 0);
  const total = Math.max(sum('produced'), sum('read'));
  const stage = Math.max(...(['produced', 'contains', 'partition', 'leader', 'read', 'member'] as const).map((k) => links.filter((l) => l.kind === k).length));
  const band = clamp(rows * 14, 110, 360);
  const { shapes, rows: curves, full } = shapeOf(flow, nodes, (n) => stageOfId.get(n.id) as number);
  const right = Math.round(clamp(width * 0.2, 160, 280));
  // The first column (the producers) takes the width of its labels: the longest line, the room of a count of pairs in trouble (a curve is drawn only on a node tall enough, A7).
  const CHAR = 7;
  // The title of the column is never cut either.
  const wanted = Math.max(
    titleOf ? titleOf(stages[0]).length * CHAR + 16 : 0,
    ...nodes
      .filter((n) => colOf(n) === 0)
      .map((n) => {
        const text = Math.max(nodeName(n, flow).length, nodeFacts(n, stageOf(n) <= 2 ? 'topic' : 'group').length);
        return text * CHAR + 24 + (hasTrouble(n) ? Math.round((troubleWords(n).length * 0.46 + 2.4) * 16) : 0);
      }),
  );
  const margin = Math.round(clamp(wanted, 48, right));
  const inner = Math.max(240, width - margin - right);
  const step = (inner - NODE_W) / (columns - 1);

  // A dense column sets the room between two nodes; a column of full lines must still hold its nodes.
  const dense = [...shapes.values()].includes('compact');
  // A name that does not fit its column goes to the next line (3 at most, A7): the nodes then keep the room of three lines.
  // The counter of trouble takes its room beside the name, whatever the column: the width that the card gives it (see troubleRoom).
  const whole = (n: FlowNode) => (colOf(n) === 0 ? margin - 20 : colOf(n) === columns - 1 ? right - 20 : step - 25);
  const counter = (n: FlowNode) => (hasTrouble(n) ? (troubleWords(n).length * 0.46 + 2.4) * 16 : 0);
  // A name that would keep less than MIN_NAME beside its counter takes the whole width, the counter going over it: one line more.
  const stacked = (n: FlowNode) => hasTrouble(n) && whole(n) - counter(n) < MIN_NAME;
  const room = (n: FlowNode) => (stacked(n) ? whole(n) : whole(n) - counter(n));
  // Per column: one name on three lines makes room for its own column only, not for the whole graph.
  const linesOf = (n: FlowNode) => Math.min(3, Math.ceil((nodeName(n, flow).length * CHAR) / Math.max(room(n), 20))) + (stacked(n) ? 1 : 0);
  const columnLines = stages.map((_, c) => Math.max(1, ...nodes.filter((n) => colOf(n) === c).map(linesOf)));
  const base = shapes.size === 0 ? PAD : padOf(dense ? 'compact' : 'full', curves);
  const padOfColumn = columnLines.map((l) => Math.max(base, l > 1 ? WRAP_PAD + (l - 2) * WRAP_LINE : 0));
  const pad = base;
  // The nodes are drawn on the room that their thickness asks for; a column of long names is then spread over the rest (see `spread`).
  const drawn = Math.max(band + (rows - 1) * base, full * padOf('full', curves));
  const fill = Math.max(band + Math.max(...perColumn.map((n, c) => (n - 1) * padOfColumn[c])), full * padOf('full', curves));
  const height = Math.max(fill + 8, 64);
  const top = (height - fill) / 2;
  // What has no rate keeps a thickness, never so much that the floors of a
  // stage of many ribbons outweigh the rates: a quarter of the band at most.
  // Nothing flows: every ribbon the same.
  const floor = total > 0 ? (total * MIN_PX) / Math.max(band - stage * MIN_PX, 4 * stage * MIN_PX) : 1;
  const value = (l: FlowLink) => Math.max(l.rate, floor);

  const layout = sankey<SNode, SLink>()
    .nodeId((d) => d.id)
    .nodeAlign((d) => d.col)
    .nodeWidth(NODE_W)
    .nodePadding(pad)
    .extent([
      [0, top],
      [inner, top + drawn],
    ])
    .iterations(10);
  const graph = layout({
    nodes: nodes.map((node): SNode => ({ id: node.id, node, col: colOf(node), stage: stageOfId.get(node.id) as Stage })),
    links: links.map((link): SLink => ({ source: link.source, target: link.target, value: value(link), link })),
  });
  // The nodes of a column keep at least `want` px between them, or the most that the height of the flow holds (it does not grow for it).
  const spread = (column: (typeof graph.nodes)[number][], want: number) => {
    if (column.length < 2) return false;
    const heights = column.reduce((sum, n) => sum + Math.max(MIN_PX, (n.y1 ?? 0) - (n.y0 ?? 0)), 0);
    const gap = Math.min(want, (fill - heights) / (column.length - 1));
    if (gap <= pad) return false;
    const move = (n: (typeof column)[number], y: number) => {
      n.y1 = y + ((n.y1 ?? 0) - (n.y0 ?? 0));
      n.y0 = y;
    };
    // Down, so that each node leaves the room to the one above; then up from the bottom edge, if the last has gone past it.
    for (let i = 1; i < column.length; i++) {
      const least = (column[i - 1].y1 ?? 0) + gap;
      if ((column[i].y0 ?? 0) < least) move(column[i], least);
    }
    // The lines of a node are centred on it: the last one keeps half of them inside the flow.
    const bottom = top + fill - gap / 2;
    const last = column[column.length - 1];
    if ((last.y1 ?? 0) > bottom) move(last, bottom - ((last.y1 ?? 0) - (last.y0 ?? 0)));
    for (let i = column.length - 2; i >= 0; i--) {
      const most = (column[i + 1].y0 ?? 0) - gap - ((column[i].y1 ?? 0) - (column[i].y0 ?? 0));
      if ((column[i].y0 ?? 0) > most) move(column[i], most);
    }
    return true;
  };
  const byY = (list: typeof graph.nodes) => [...list].sort((a, b) => (a.y0 ?? 0) - (b.y0 ?? 0));
  let moved = false;
  // A column of full lines (three lines a node) in a flow that a dense column sets the room of: its nodes keep the room that their lines
  // need (a label is centred on its node, a small node is about 14 px).
  if (dense) {
    for (const [st, shape] of shapes) {
      if (shape !== 'full') continue;
      moved = spread(byY(graph.nodes.filter((n) => n.stage === st)), padOf('full', curves) - 14) || moved;
    }
  }
  // A column whose names take more lines than the room between its nodes holds.
  for (let c = 0; c < columns; c++) {
    if (padOfColumn[c] > pad) moved = spread(byY(graph.nodes.filter((n) => n.col === c)), padOfColumn[c]) || moved;
  }
  if (moved) layout.update(graph);

  const path = sankeyLinkHorizontal<SNode, SLink>();
  return {
    margin,
    right,
    inner,
    step,
    height,
    columns,
    stages,
    nodeWidth: NODE_W,
    shapes,
    nodes: graph.nodes.map((n) => ({ node: n.node, col: n.col, stage: n.stage, x: n.x0 ?? 0, y: n.y0 ?? 0, h: Math.max(MIN_PX, (n.y1 ?? 0) - (n.y0 ?? 0)), stacked: stacked(n.node) })),
    links: graph.links.map((l) => {
      const s = l.source as SankeyNode<SNode, SLink>;
      const tg = l.target as SankeyNode<SNode, SLink>;
      return {
        link: l.link,
        key: `${l.link.source}>${l.link.target}`,
        d: path(l) ?? '',
        width: Math.max(MIN_PX - 1, l.width ?? 0),
        // Stopped or blocked with a lag is « to watch » since the 0.42 (choice A), « to handle » when the retention threatens it: both are drawn stopped.
        stopped: (l.link.state === 'bad' || l.link.state === 'warn') && l.link.rate === 0,
        rest: folded(l.link.source) && folded(l.link.target),
        mid: { x: ((s.x1 ?? 0) + (tg.x0 ?? 0)) / 2, y: ((l.y0 ?? 0) + (l.y1 ?? 0)) / 2 },
      };
    }),
  };
}

/** What a hovered node lights: its own path, from its producers to its readers. A read ribbon says the topics it
 *  carries: from a reader or a broker, only the topics they share are followed back. */
export function around(flow: Flow, id: string): { nodes: Set<string>; links: Set<string> } {
  const nodes = new Set<string>([id]);
  const lit = new Set<string>();
  const all = flow.links ?? [];
  const light = (l: FlowLink) => {
    lit.add(`${l.source}>${l.target}`);
    nodes.add(l.source);
    nodes.add(l.target);
  };
  const staged = stagesOf(flow);
  const stage = staged.findIndex((list) => list.some((n) => n.id === id));
  if (stage < 0) return { nodes, links: lit };
  const topics = new Set<string>();
  const walk = (from: string, up: boolean) => {
    // The read and member ribbons that reach a node (up) or leave it, and the topics they carry.
    const seen = new Set<string>([from]);
    for (let todo = [from]; todo.length; ) {
      const x = todo.pop() as string;
      for (const l of all) {
        if ((l.kind !== 'read' && l.kind !== 'member') || (up ? l.target : l.source) !== x) continue;
        light(l);
        for (const tp of l.topics ?? []) topics.add(tp);
        const next = up ? l.source : l.target;
        if (!seen.has(next)) {
          seen.add(next);
          todo.push(next);
        }
      }
    }
  };
  if (stage <= 2) {
    // The producers of a topic or of the family zoomed, the family itself, a topic: its topics.
    const own = stage === 0 ? id.slice(2) : id;
    const kids = all.filter((l) => l.kind === 'contains' && l.source === own);
    for (const k of kids.length ? kids.map((l) => l.target) : [own]) topics.add(k);
    for (const l of all) if (l.kind === 'produced' && l.target === own) light(l);
    for (const l of kids) light(l);
    for (const tp of topics) nodes.add(tp);
  } else if (stage === 3) {
    walk(id, false);
    for (const l of all) if ((l.kind === 'leader' || l.kind === 'partition') && l.target === id) topics.add(l.source);
  } else {
    walk(id, true);
    if (stage === 4) for (const l of all) if (l.kind === 'member' && l.source === id) light(l);
  }
  // From the topics: where they are written, the middle stage they lead to, and who reads them.
  for (const l of all) {
    if (l.kind === 'contains' && topics.has(l.target)) light(l);
    if ((l.kind === 'leader' || l.kind === 'partition') && topics.has(l.source) && (stage <= 2 || nodes.has(l.target))) light(l);
  }
  if (stage <= 2) {
    // Down the stages from what is lit: the reads that carry these topics.
    for (let grew = true; grew; ) {
      grew = false;
      for (const l of all) {
        if (lit.has(`${l.source}>${l.target}`) || !nodes.has(l.source)) continue;
        if (l.kind === 'read' ? !l.topics?.some((tp) => topics.has(tp)) : l.kind !== 'member') continue;
        light(l);
        grew = true;
      }
    }
  }
  // Where they are written: the producers of the topics, or of the family that holds them.
  const families = new Set(all.filter((l) => l.kind === 'contains' && topics.has(l.target)).map((l) => l.source));
  for (const l of all) if (l.kind === 'produced' && (topics.has(l.target) || families.has(l.target))) light(l);
  for (const tp of topics) nodes.add(tp);
  return { nodes, links: lit };
}

/** The ribbons that move, the busiest first, and how long a dash takes to
 *  pass: faster as the rate grows, on a log scale. */
export const MAX_ANIMATED = 60;
export const DASH = 16;
export function dashSeconds(r: number): number {
  return DASH / (8 * (1 + Math.log10(1 + r)));
}

/**
 * What a catch-up says in a word: ≈ 3 min, does not catch up, up to date, stopped; nothing when a speed is not measured yet.
 * `beyondEnd`: a position past the end of the log (its lag reads 0) is not "up to date", and the words say so. The delay (the
 * lag over the speed of reading) is not a catch-up and is not worded here: the state of health rests on it, nothing else.
 */
export function catchWord(c: CatchUp | undefined, beyondEnd = false): string {
  switch (c?.state) {
    case 'eta':
      return t('flow.approx', { d: duration(c.eta_ms ?? 0) });
    case 'never':
      return t('catchup.never');
    case 'keeping_pace':
      return t('catchup.keepingPace');
    case 'up_to_date':
      return beyondEnd ? t('gravity.beyondEnd') : t('flow.upToDate');
    case 'stopped':
      return t('flow.stopped');
  }
  return '';
}

/**
 * The time a rate is computed over: live, one window everywhere, the last 24 readings (6 minutes); a slice of 5
 * minutes for a past date, the head of a curve and the card of a relative rule.
 */
export type RateWindow = 'flux' | 'slice';

/** The window of a rate in a few words, to write beside it. */
export const windowWords = (w: RateWindow): string => t(`rate.win.${w}`);

/** What the window of a rate means, for a tooltip. */
export const windowHelp = (w: RateWindow): string => t(`rate.win.${w}.help`);

/** A rate alone, where a label beside it says produced or read: 60 msg/s. */
export const rateWords = (n: number): string => t('flow.rate', { n: rate(n) });

/** A rate is named by its gesture: what is written into topics… */
export type Gesture = 'produced' | 'read';

export const producedWords = (n: number): string => t('rate.produced', { n: rate(n) });

/** …or what groups read of them. A read of a topic says how many groups it adds up. */
export function readWords(n: number, groups?: number): string {
  return groups === undefined ? t('rate.read', { n: rate(n) }) : t('rate.readBy', { n: rate(n), groups: tn('flow.groupCount', groups) });
}

/** The groups that the read of a node adds up; none to tell for one group or member. */
export const groupsOf = (n: FlowNode, side: 'topic' | 'group'): number | undefined =>
  side === 'group' && (n.kind === 'group_family' || n.id === 'others:groups') ? n.count : undefined;

/** A delay in one duration, the age the server estimates; the bounds only where it serves no age. `beyondEnd` as for `catchWord`. */
export function behindWords(b: Behind, beyondEnd = false): string {
  if (b.open) return t('group.behindOpen', { d: duration(b.age ?? b.lo) });
  if (b.hi === 0) return beyondEnd ? t('gravity.beyondEnd') : t('flow.upToDate');
  if (b.age !== undefined) return duration(b.age);
  const [lo, hi] = [duration(b.lo), duration(b.hi ?? b.lo)];
  return lo === hi ? lo : t('group.behind', { lo, hi });
}

/** A count of pairs in trouble is worth showing on what gathers several: one pair has its exact state. */
export const hasTrouble = (n: { trouble: number; pairs: number }): boolean => n.trouble > 0 && n.pairs > 1;

export const troubleWords = (n: { trouble: number; pairs: number }): string => t('flow.trouble', { n: num(n.trouble), of: num(n.pairs) });

/** Name of a node as a person reads it; a folded node says what it gathers,
 *  at the level of its flow. */
export function nodeName(n: FlowNode, flow: Pick<Flow, 'level'>): string {
  switch (n.kind) {
    case 'others': {
      const byFamily = flow.level === 'families';
      if (n.id === 'others:topics') return t(byFamily ? 'flow.others.families' : 'flow.others.topics');
      if (n.id === 'others:brokers') return t('flow.others.brokers');
      if (n.id === 'others:partitions') return t('flow.others.partitions');
      if (n.id === 'others:members') return t('flow.others.members');
      return t(byFamily ? 'flow.others.groupFamilies' : 'flow.others.groups');
    }
    case 'partition':
      return t('flow.partitionName', { name: n.name });
    case 'producers':
      return n.uncounted ? t('flow.producersUncounted') : tn('flow.producers', n.count);
    case 'rack':
      return n.name ? t('flow.rackName', { name: n.name }) : t('flow.noRack');
    case 'broker':
      return t('flow.brokerName', { name: n.name });
  }
  return n.name;
}

/** The line under the name of a node after its rate, produced on the side of
 *  the topics, read on the side of the groups, whose read says how many. */
export function nodeFacts(n: FlowNode, side: 'topic' | 'group', dimension = true): string {
  const out: string[] = [];
  // The slope of the lag of a group, in front of the time it takes to empty: « ↗ +28 % · ne rattrape pas ».
  const slope = side === 'group' && (n.kind === 'group' || n.kind === 'group_family') ? slopeShort(n.catchup) : '';
  if (slope) out.push(slope);
  const catchUp = catchWord(n.catchup);
  if (catchUp) out.push(catchUp);
  if (side === 'topic' && (n.kind === 'family' || n.kind === 'others')) out.push(tn('flow.topicCount', n.count));
  if (side === 'group' && n.members) out.push(tn('flow.members', n.members));
  // The state of a group in Kafka is written when it is not Stable, by its own name: an unlisted one is said unknown, its raw name in the bubble.
  if (side === 'group' && n.kind === 'group' && n.group_state && n.group_state !== 'Stable') out.push(stateWord(n.group_state));
  // A group keeps a member node for what none of its members holds (count 0): it says so, and has no rack.
  if (n.kind === 'member' && !n.count) out.push(t('flow.unheld', { parts: tn('unit.partitions', n.partitions ?? 0) }));
  else if (n.kind === 'member') {
    if (dimension && n.partitions) out.push(tn('unit.partitions', n.partitions));
    if (n.group) out.push(n.group);
    out.push(n.rack ? t('flow.inRack', { rack: n.rack }) : t('flow.noRackDeclared'));
  }
  return out.join(' · ');
}

/** The copies read, deduced, in words: 4 on the leader, 2 on the copy of the rack… */
export function copiesWords(c: FlowCopies | undefined): string {
  if (!c) return '';
  const out: string[] = [];
  if (c.leader) out.push(tn('flow.copies.leader', c.leader));
  if (c.rack) out.push(tn('flow.copies.rack', c.rack));
  if (c.rack_any) out.push(tn('flow.copies.rackAny', c.rack_any));
  if (!out.length) return '';
  let s = t('flow.copies.said', { list: out.join(', ') });
  if (c.cross_rack) s += '\n' + tn('flow.copies.cross', c.cross_rack);
  return s;
}

/** A way out of the flow, offered by the panel of a node: the pictogram of the tab it leads to, its words, and where. */
export interface PanelExit {
  key: string;
  picto: Picto;
  label: string;
  href: string;
  /** A line under the label: what the way out leads to. */
  note?: string;
  /** The way out is there but cannot be taken, and this says why (a person who may not read the content of messages). */
  off?: string;
}

/** A curve of the panel of a node: its cells on the period of the band, drawn at 200 × 40. */
export interface PanelCurve {
  key: 'produced' | 'read' | 'lag';
  cells: (number | null)[];
  from: number;
  step: number;
  /** The words of a node that has none. */
  na?: string;
  partial?: { n: number; of: number };
  fmt: (v: number) => string;
  /** The mean size of its messages, for the bytes beside a rate; `bytesFloor`: some of them are counted without being weighed. */
  msgBytes?: number;
  bytesFloor?: boolean;
  /** The `read` curve of a group: what the topics of its pairs produce, on the same columns, to draw against what it reads. */
  intake?: (number | null)[];
  /** The mean size of the messages of `intake`; null: not known (the topics of a group have each their own). */
  intakeBytes?: number | null;
  /** The `read` curve of a group that has no room for the production: why, in words. */
  intakeNa?: string;
}
