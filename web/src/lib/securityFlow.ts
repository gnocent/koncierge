// The flow of the rights (SE-2) as a drawing: the nodes the server gathered (principals, operations, resources) in three columns, and a ribbon
// for each link. The server counts; here only what the drawing needs: a name, a few facts, a colour level and a width.
import type { SecurityFlowNode, SecurityFlow } from './api/security';

/** Says a word of the catalogue; the numbers come raw and the speaker formats them. */
export type Say = (key: string, params?: Record<string, string | number>) => string;

/** A denial wins over a wide right, which wins over a plain allowance: the worst of what goes through. */
export type FlowLevel = 'deny' | 'broad' | 'allow';

export interface DrawNode {
  id: string;
  name: string;
  facts: string;
  count: number;
  /** At least one ACL through the node denies: the node carries a mark that does not rely on colour. */
  marked: boolean;
  level: FlowLevel;
}

export interface DrawLink {
  id: string;
  from: string;
  to: string;
  count: number;
  level: FlowLevel;
  /** In units of drawing, the square root of the count so that a hundred ACLs are not a hundred times a single one. */
  width: number;
  title: string;
}

export interface FlowDraw {
  /** No ACL to draw (the cluster has none, or the filters keep none). */
  empty: boolean;
  cols: [DrawNode[], DrawNode[], DrawNode[]];
  links: DrawLink[];
}

export const levelOf = (x: { denies: number; broad: number }): FlowLevel => (x.denies > 0 ? 'deny' : x.broad > 0 ? 'broad' : 'allow');

/** The ribbon is 2 units thick for one ACL, 14 for the widest. */
export const MIN_WIDTH = 2;
export const MAX_WIDTH = 14;
export const widthOf = (count: number, widest: number) => MIN_WIDTH + (MAX_WIDTH - MIN_WIDTH) * Math.sqrt(Math.max(0, count) / Math.max(1, widest));

function nameOf(n: SecurityFlowNode, t: Say): string {
  switch (n.kind) {
    case 'others':
      return t('security.flow.others', { n: n.names ?? 0 });
    case 'named': {
      const type = n.resource_type ?? '';
      const key = `security.flow.named.${type}`;
      return type === 'topic' || type === 'group' || type === 'transactional_id' ? t(key, { n: n.names ?? 0 }) : t('security.flow.named.other', { n: n.names ?? 0, type });
    }
    case 'resource':
      return `${n.resource_type}:${n.name}`;
    default:
      return n.name ?? n.id;
  }
}

function factsOf(n: SecurityFlowNode, t: Say): string {
  const parts: string[] = [];
  if (n.denies > 0) parts.push(t('security.flow.denies', { n: n.denies }));
  if (n.broad > 0) parts.push(t('security.flow.broad', { n: n.broad }));
  return parts.length ? parts.join(' · ') : t('security.flow.allowed');
}

const nodeOf = (n: SecurityFlowNode, t: Say): DrawNode => ({ id: n.id, name: nameOf(n, t), facts: factsOf(n, t), count: n.count, marked: n.denies > 0, level: levelOf(n) });

/** The three columns and the ribbons; a cluster without ACLs is mute (`empty`). */
export function flowDraw(f: SecurityFlow, t: Say): FlowDraw {
  const cols: FlowDraw['cols'] = [f.principals.map((n) => nodeOf(n, t)), f.operations.map((n) => nodeOf(n, t)), f.resources.map((n) => nodeOf(n, t))];
  if (f.total === 0 || f.links.length === 0) return { empty: true, cols: [[], [], []], links: [] };
  const names = new Map(cols.flat().map((n) => [n.id, n.name]));
  const widest = Math.max(1, ...f.links.map((l) => l.count));
  const links = f.links.map((l) => ({
    id: `${l.from}>${l.to}`,
    from: l.from,
    to: l.to,
    count: l.count,
    level: levelOf(l),
    width: widthOf(l.count, widest),
    title: t('security.flow.link', { from: names.get(l.from) ?? l.from, to: names.get(l.to) ?? l.to, n: l.count }),
  }));
  return { empty: false, cols, links };
}
