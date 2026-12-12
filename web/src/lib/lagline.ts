// What the nodes of the flow say of their curves (v25, « Retard dans les flux », v28 lot 3): the lag of a reader under its name, with the
// value beside it in the unit the blocks « Retard en » chose, and the other curves of the flow (what is produced, what is read). The
// curves are drawn by Spark, on the period of the band, whatever the unit.
import type { Flow, FlowCurve, FlowNode } from './api';

/** Up to this many nodes with a curve in a column of a flow, each takes its full lines; beyond, two (the name with the value or the curves). */
export const LAG_FULL_MAX = 8;

export type LagUnit = 'msg' | 'vol' | 'time';
export const LAG_UNITS: readonly LagUnit[] = ['msg', 'vol', 'time'];
/** The unit asked for in the address (`lag`): messages when it says nothing or something else. */
export const asLagUnit = (v: string | null | undefined): LagUnit => (v === 'vol' || v === 'time' ? v : 'msg');

/** The curves a node draws, by what they say: produced (a rate), read (a rate) and lag (messages). */
export type CurveKey = 'produced' | 'read' | 'lag';

type Curves = Pick<Flow, 'produced_series' | 'read_series' | 'lag_series' | 'series_unavailable'>;

/** The curve of a node, when the flow was asked for them and the node has one. */
export function curveOf(flow: Curves, key: CurveKey, n: FlowNode): FlowCurve | undefined {
  // The producers of a node write to it: they draw what it produces (`p:t:orders` takes the curve of `t:orders`).
  const id = n.kind === 'producers' && n.id.startsWith('p:') ? n.id.slice(2) : n.id;
  return (key === 'produced' ? flow.produced_series : key === 'read' ? flow.read_series : flow.lag_series)?.[id];
}

/** Whether the series of the flow were asked for: a flow that was not has no curve to draw, and says nothing of it. */
export const withCurves = (flow: Pick<Flow, 'series_from' | 'series_unavailable'>): boolean => flow.series_from !== undefined || !!flow.series_unavailable;

/** The curves a node draws, in their order: a topic, a family or a partition what is produced; a broker or a rack what it takes in and gives; a
 *  reader (group, family of groups, member) what it reads, and its lag in a row of its own. */
export function curveKeys(n: FlowNode): CurveKey[] {
  switch (n.kind) {
    case 'family':
    case 'topic':
    case 'partition':
    case 'producers':
      return ['produced'];
    case 'rack':
    case 'broker':
      return ['produced', 'read'];
    case 'group':
    case 'group_family':
    case 'member':
      return ['read'];
  }
  return [];
}

/**
 * What a reader says of its lag under its name: a curve, that the lag was not read, or that the curve is not served (the series could not be
 * read, or the request is at its bound). Nothing (null) for what is not a reader, for a node that has no lag, and when the flow was not
 * asked for its curves.
 */
export type LagKind = 'curve' | 'unknown' | 'off';

export function lagKind(flow: Curves & Pick<Flow, 'series_from'>, n: FlowNode): LagKind | null {
  if (!['group', 'group_family', 'member'].includes(n.kind) || !withCurves(flow)) return null;
  if (n.lag_unknown) return 'unknown';
  if (!n.lag) return null;
  const c = curveOf(flow, 'lag', n);
  if (flow.series_unavailable || c?.na) return 'off';
  return c ? 'curve' : null;
}

/** Why a reader has no curve when lagKind says `off`: the series could not be read, or the request is at its bound. */
export function lagOffWhy(flow: Pick<Flow, 'series_unavailable'>): 'unavailable' | 'capped' {
  return flow.series_unavailable ? 'unavailable' : 'capped';
}

/** How many rows of curves the most laden node of the flow draws: one for most, two for a reader in lag and a broker. */
export function curveRows(flow: Curves & Pick<Flow, 'series_from'>, n: FlowNode): number {
  if (!withCurves(flow)) return 0;
  const keys = curveKeys(n);
  const lag = lagKind(flow, n) !== null;
  if (keys.length === 0 && !lag) return 0;
  return keys.length + (lag ? 1 : 0);
}
