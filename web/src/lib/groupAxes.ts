// The axes a group's partitions are read along (v57): member, machine, rack, subnet, broker, topic. Pure, and it imports types
// only, so that a spec can test it outside the browser (as lagtime.ts does).
import type { GroupAxes, GroupAxis, Position } from './api/groups';

/** The axes in the order they are offered, with the i18n key of each (`group.axes.<axis>`). */
export const AXES: { axis: string; key: string }[] = ['member', 'host', 'client_rack', 'subnet', 'broker', 'broker_rack', 'topic'].map((axis) => ({
  axis,
  key: `group.axes.${axis}`,
}));

/** What an axis needs to read a position: the members by id and the racks of the brokers by id. */
export interface AxisCtx {
  members: Record<string, { client_id: string; client_host: string; rack?: string }>;
  brokers: Record<string, { rack?: string }>;
}

/** What the axes read a position by: the members by id, the racks of the brokers by id. */
export function axisCtxOf(members: { id: string; client_id: string; client_host: string; rack?: string }[] | undefined, brokers: { id: number | string; rack?: string }[] | undefined): AxisCtx {
  return {
    members: Object.fromEntries((members ?? []).map((m) => [m.id, { client_id: m.client_id, client_host: m.client_host, rack: m.rack }])),
    brokers: Object.fromEntries((brokers ?? []).map((b) => [String(b.id), { rack: b.rack }])),
  };
}

/** The subnet of an address, the way the server writes it: a.b.c.0/24 for an IPv4, empty otherwise. */
export function subnetOf(host: string | undefined): string {
  const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(host ?? '');
  if (!m || m.slice(1).some((n) => Number(n) > 255)) return '';
  return `${m[1]}.${m[2]}.${m[3]}.0/24`;
}

/** The value of a position on an axis; empty when the position has none there (no member, no rack). */
export function axisValueOf(p: Position, axis: string, ctx: AxisCtx): string {
  const m = p.member ? ctx.members[p.member] : undefined;
  switch (axis) {
    case 'member':
      return p.member ?? '';
    case 'host':
      return m?.client_host ?? '';
    case 'client_rack':
      return m?.rack ?? '';
    case 'subnet':
      return subnetOf(m?.client_host);
    case 'broker':
      return p.leader === undefined ? '-1' : String(p.leader); // no leader: « -1 », as the server writes it, so the shares and the excess are found
    case 'broker_rack':
      return p.leader === undefined ? '' : (ctx.brokers[String(p.leader)]?.rack ?? '');
    case 'topic':
      return p.topic;
    default:
      return '';
  }
}

/** True when no position of a group has a member: its empty value on a client axis (member, machine, rack, subnet) means « no member », not « no value ». */
export function unowned(positions: Position[]): boolean {
  return positions.length > 0 && positions.every((p) => !p.member);
}

export interface PositionGroup {
  key: string;
  label: string;
  positions: Position[];
}

/** The positions grouped along an axis, in the order of `axis.values` when given (the values it does not name follow, in order of appearance).
 * A member is named by its client id, followed by the end of its id when another member has the same client id. */
export function groupPositions(positions: Position[], axis: string, ctx: AxisCtx, order?: GroupAxis): PositionGroup[] {
  const by = new Map<string, Position[]>();
  for (const p of positions) {
    const k = axisValueOf(p, axis, ctx);
    const a = by.get(k);
    if (a) a.push(p);
    else by.set(k, [p]);
  }
  const keys = [...by.keys()];
  if (order) {
    const rank = new Map(order.values.map((v, i) => [v.key, i]));
    keys.sort((a, b) => (rank.get(a) ?? Infinity) - (rank.get(b) ?? Infinity)); // stable: the unnamed keep their order
  }
  const clash = (id: string): boolean => {
    const cid = ctx.members[id]?.client_id;
    return Object.entries(ctx.members).some(([o, m]) => o !== id && m.client_id === cid);
  };
  const label = (k: string): string => {
    if (axis !== 'member' || !ctx.members[k]) return k;
    const cid = ctx.members[k].client_id || k;
    return clash(k) ? `${cid} ·${k.slice(-4)}` : cid;
  };
  return keys.map((key) => ({ key, label: label(key), positions: by.get(key)! }));
}

/** The age of the oldest unread message of a position, in seconds, as served (`behind`, ms). Null when it lags and no age is served, or when
 * its lag is not measured; 0 when nothing waits. No rate enters it. */
export function partitionAgeSeconds(p: Pick<Position, 'lag' | 'behind'>): number | null {
  if (p.behind !== null && p.behind !== undefined) return p.behind / 1000;
  return p.lag === 0 ? 0 : null;
}

/** The lag in time of several partitions (a topic, a member), in seconds: the oldest age served among those that lag. 0 when `lag`, their
 * sum, is 0; null when messages wait and none is dated. */
export function oldestAgeSeconds(rows: Pick<Position, 'lag' | 'behind'>[], lag: number): number | null {
  if (lag === 0) return 0;
  return rows.reduce<number | null>((worst, p) => {
    const s = p.lag === 0 ? null : partitionAgeSeconds(p);
    return s === null ? worst : Math.max(worst ?? 0, s);
  }, null);
}

/** The steps of the scale of the lag in time, in seconds (those of the colour scale of the mock-up). */
export const LAG_STOPS = [0, 60, 300, 900, 7200];

/** The step of a lag in seconds: 0 under 1 min, 1 under 5 min, 2 under 15 min, 3 under 2 h, 4 beyond; null when not known. */
export function lagTier(s: number | null | undefined): number | null {
  if (s === null || s === undefined || !Number.isFinite(s)) return null;
  let t = 0;
  for (let i = 1; i < LAG_STOPS.length; i++) if (s >= LAG_STOPS[i]) t = i;
  return t;
}

/** The slope of a series of lags: its last cell against the one four cells before. */
export function trendOf(cells: (number | null)[]): 'up' | 'down' | 'flat' {
  const k = cells.length - 1;
  if (k < 0) return 'flat';
  const now = cells[k] ?? 0;
  const before = cells[k - 4] ?? 0;
  return now > before * 1.08 + 50 ? 'up' : now < before * 0.92 - 50 ? 'down' : 'flat';
}

/** A partition is stopped when it lags and nothing is read from it. The rate is live only: on a dated view (none served) nothing can be said stopped. */
export function stopped(p: Pick<Position, 'lag' | 'rate'>): boolean {
  return p.rate !== undefined && (p.lag ?? 0) > 0 && !(p.rate > 0);
}

/** The axis shown: the one asked by `by=` when it is one of ours, otherwise the one the server proposes, otherwise the topic. */
export function pickAxis(asked: string | null | undefined, axes?: Pick<GroupAxes, 'default_axis'> | null): string {
  if (asked && AXES.some((a) => a.axis === asked)) return asked;
  if (axes?.default_axis && AXES.some((a) => a.axis === axes.default_axis)) return axes.default_axis;
  return 'topic';
}
