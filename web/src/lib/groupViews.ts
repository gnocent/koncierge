// The sub-views of the lag of a group (v57): the map and the trajectory. Pure, no component, so that a spec can test it outside the browser.

/** The two pages of the lag of a consumer group with no topic open. */
export const LAG_SUBS = ['map', 'trajectory'] as const;
export type LagSub = (typeof LAG_SUBS)[number];

/** How the map is read: as the drawing or as the table. */
export type LagForm = 'map' | 'table';

/**
 * The sub-view the lag reads for the address (view=, sub=). Only the lag of a consumer group with no topic open has the two pages;
 * every other place keeps `sub` as it is. The old values are folded in: treemap and time to the map, messages to the map as a table,
 * retention, curves and heatmap to the trajectory.
 */
export function lagSubOf(a: { view: string; asked: string; sub: string | null | undefined; topic: string | undefined; share: boolean }): { sub: string; form?: LagForm } {
  const sub = a.sub ?? '';
  if (a.view !== 'topics' || a.share || a.topic !== undefined) return { sub };
  switch (sub) {
    case 'map':
    case 'trajectory':
      return { sub };
    case 'messages':
      return { sub: 'map', form: 'table' };
    case 'retention':
    case 'curves':
    case 'heatmap':
      return { sub: 'trajectory' };
    default:
      return { sub: 'map' };
  }
}

/** The form of the map asked by the address: `form=table`, else the drawing. */
export function formOf(query: { get(k: string): string | null }): LagForm {
  return query.get('form') === 'table' ? 'table' : 'map';
}

/** The two pages of the members of a consumer group: the chain and the balance. */
export const MEMBER_SUBS = ['chain', 'balance'] as const;
export type MemberSub = (typeof MEMBER_SUBS)[number];

export type MemberView = { view: 'members'; sub: string } | { view: 'topics'; sub: 'map'; by: 'member' | 'host' };

/**
 * Where the address (view=, sub=) of the members leads. Only the members of a consumer group, not shared, not in manual mode, fold the
 * old values: treemap and machines go to the map of the topics (by member, by host), time and messages to the balance, the rest to the chain.
 * An old address (`asked` time or messages) with no sub reads the balance. Share and manual keep `sub` as it is.
 */
export function memberSubOf(a: { view: string; asked: string; sub: string | null | undefined; share: boolean; manual: boolean }): MemberView {
  const sub = a.sub ?? '';
  if (a.view !== 'members' || a.share || a.manual) return { view: 'members', sub };
  switch (sub) {
    case 'chain':
    case 'balance':
      return { view: 'members', sub };
    case 'treemap':
      return { view: 'topics', sub: 'map', by: 'member' };
    case 'machines':
      return { view: 'topics', sub: 'map', by: 'host' };
    case 'time':
    case 'messages':
      return { view: 'members', sub: 'balance' };
    case '':
      return { view: 'members', sub: a.asked === 'time' || a.asked === 'messages' ? 'balance' : 'chain' };
    default:
      return { view: 'members', sub: 'chain' };
  }
}
