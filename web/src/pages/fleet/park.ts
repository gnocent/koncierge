// What the column says of the whole fleet, when no cluster is chosen: what to handle now, what is announced, what to watch.
// Pure: the words are given.
import type { FleetAction, FleetBlock, FleetItem, FleetLine, Issue, Severity } from '../../lib/api/home';
import { gravity, type Gravity } from './gravity.ts';
import { noPoint, point, problems, statePoint, type Point, type Words } from './says.ts';

/**
 * The kinds that say the state of the service, as `healthKinds` of internal/clusters/fleet_levels.go lists them: a subject of one of
 * them is watched before the others. A test compares this list with the Go source.
 */
export const HEALTH_KINDS = [
  'unreachable', 'cluster_unreachable', 'cluster_failed',
  'broker_lost', 'broker_fenced', 'broker_mute', 'machine_lost', 'rack_lost',
  'controller_lost', 'partitions_offline', 'under_min_isr', 'replicas_out_of_isr',
  'disk_full', 'host_disk_full', 'storage_failed', 'collection_failed',
];

/** A point of a cluster, whichever way it came: the line of its block, or the line of the list of the server. */
export interface Pt {
  issue: Issue | FleetAction;
  severity: Severity;
  risk: boolean;
  critical: boolean;
  /** For a cluster that is not read: its state is the one point. */
  state?: boolean;
}

export interface Sorted {
  cluster: FleetItem;
  points: Pt[];
}

/** The points of a cluster that count (none for information): its block when it came, else its lines of the list of the server; its state alone when it is not read. */
export function pointsOf(c: FleetItem, body: FleetBlock | undefined, actions: FleetAction[]): Pt[] {
  const mine = actions.filter((a) => a.cluster === c.id);
  const critical = (id: string) => mine.some((a) => a.id === id && a.critical);
  if (c.state !== 'ok') return [];
  const from: Pt[] = body
    ? body.lines.map((l: FleetLine) => ({ issue: l, severity: l.severity, risk: l.class === 'risk', critical: critical(l.id) }))
    : mine.map((a) => ({ issue: a, severity: a.severity, risk: a.level === 'upcoming', critical: !!a.critical }));
  return from.filter((p) => p.severity !== 'info');
}

/** The points of a cluster by gravity, by the one rule of the cards. */
export function gravitiesOf(pts: Pt[]): Record<Gravity, number> {
  const out = { act: 0, watch: 0, ahead: 0 };
  for (const p of pts) {
    const g = gravity(p.severity, p.risk);
    if (g) out[g]++;
  }
  return out;
}

/** The same, for a card and for the column. Until its block comes, the points that the list of the server leaves out (it is cut, the gravest
 *  first) are to watch: the sum is the `attention` of the cluster. */
export function countsOf(c: FleetItem, body: FleetBlock | undefined, actions: FleetAction[]): Record<Gravity, number> {
  const out = gravitiesOf(pointsOf(c, body, actions));
  if (!body && c.state === 'ok') out.watch += Math.max(0, c.attention - out.act - out.watch - out.ahead);
  return out;
}

/** The lines that colour a cluster: those of its block, or until it comes those of the list of the server. */
export const linesOf = (c: FleetItem, body: FleetBlock | undefined, actions: FleetAction[]): FleetLine[] =>
  body || c.state !== 'ok' ? problems(body?.lines ?? []) : pointsOf(c, undefined, actions).map((p) => p.issue as FleetLine);

/** The key of a subject: `retention_risk` and `retention_risk.lost` are two, a rule is one per rule. */
export function subjectKey(i: Issue | FleetAction): string {
  if (i.kind === 'rule_crossed') return `rule_crossed:${i.subject ?? ''}`;
  return i.kind === 'retention_risk' && (i.items ?? []).some((x) => (x.overrun ?? 0) > 0) ? 'retention_risk.lost' : i.kind;
}

/** The name of a subject: its key of words, the title of the product for one that has none. */
export function subjectName(key: string, i: Issue | FleetAction | undefined, w: Words): string {
  if (key.startsWith('rule_crossed:')) return w.t('park.subject.rule_crossed', { name: key.slice(13) });
  const k = `park.subject.${key}`;
  const said = w.t(k);
  return said !== k || !i ? said : w.title(i as Issue);
}

export interface Now {
  c: FleetItem;
  /** The gravest point of the cluster, and how many others as grave. */
  point: Point;
  at: Pt | null;
  more: number;
}

export interface Soon {
  c: FleetItem;
  point: Point;
  at: Pt | null;
}

export interface Watch {
  key: string;
  name: string;
  picto: Point['picto'];
  /** The sentence of the first point, for the bubble. */
  text: string;
  critical: boolean;
  rank: number;
  /** The clusters, each with the point to go to (null: its page). */
  on: { c: FleetItem; at: Pt | null }[];
}

export interface Park {
  now: Now[];
  soon: Soon[];
  watch: Watch[];
  /** Clusters read whose points are not (their sentence is said at the foot). */
  unread: FleetItem[];
}

/** 0: a critical object; 1: the service state, or a cluster not read; 2: messages lost; 3: the others. */
export function rank(key: string, critical: boolean): number {
  if (critical) return 0;
  const kind = key.split(':')[0];
  if (HEALTH_KINDS.includes(kind) || key === 'never' || key === 'reading') return 1;
  return kind.startsWith('retention_risk') ? 2 : 3;
}

/**
 * `blocks`: the blocks that came; `actions`: the lines of the server, which stand in for the block of a cluster not come yet and say which
 * objects are critical. A cluster is read in the order of `items`.
 */
export function park(items: FleetItem[], blocks: Record<string, FleetBlock | undefined>, actions: FleetAction[], w: Words): Park {
  const now: Now[] = [];
  const soon: Soon[] = [];
  const groups = new Map<string, Watch>();
  const unread: FleetItem[] = [];
  const watchOf = (key: string, p: Point, i: Issue | FleetAction | undefined, c: FleetItem, at: Pt | null, critical: boolean) => {
    let g = groups.get(key);
    if (!g) groups.set(key, (g = { key, name: subjectName(key, i, w), picto: p.picto, text: p.text, critical: false, rank: 3, on: [] }));
    if (critical) g.critical = true;
    if (!g.on.some((o) => o.c.id === c.id)) g.on.push({ c, at });
  };
  for (const c of items) {
    if (c.state !== 'ok') {
      const p = statePoint(c, w)!;
      if (c.state === 'unreachable' || c.state === 'failed') now.push({ c, point: p, at: null, more: 0 });
      else watchOf(c.state, p, undefined, c, null, false);
      continue;
    }
    const pts = pointsOf(c, blocks[c.id], actions);
    if (!pts.length && noPoint(c, w) !== null) unread.push(c);
    const severe = pts.filter((p) => gravity(p.severity, p.risk) === 'act');
    if (severe.length) now.push({ c, point: point(severe[0].issue as Issue, w), at: severe[0], more: severe.length - 1 });
    for (const p of pts) {
      const g = gravity(p.severity, p.risk);
      if (g === 'ahead') soon.push({ c, point: point(p.issue as Issue, w), at: p });
      else if (g === 'watch') watchOf(subjectKey(p.issue), point(p.issue as Issue, w), p.issue, c, p, p.critical);
    }
  }
  const watch = [...groups.values()].map((g) => ({ ...g, rank: rank(g.key, g.critical) })).sort((a, b) => a.rank - b.rank || b.on.length - a.on.length);
  return { now, soon, watch, unread };
}
