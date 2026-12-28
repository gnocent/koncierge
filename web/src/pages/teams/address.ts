// The address of the Teams screen: the axis, the view, the object chosen, the « give a team » asked for, and the translation of the
// addresses of the screen it replaces. Pure: no DOM, no router, no clock.

export type Axis = 'team' | 'object';
export type View = 'draw' | 'table';

export interface Lu {
  kind: 'team' | 'topic' | 'group';
  /** `-` for the team of what nobody owns. */
  name: string;
}

export interface Give {
  kind: 'topic' | 'group';
  name: string;
  rule?: string;
  team?: string;
}

export interface Address {
  axis: Axis;
  view: View;
  /** The object chosen; null: the screen chooses. */
  lu: Lu | null;
  give: Give | null;
  /** The team opened (`-`: nobody's); by object, the teams kept. */
  teams: string[];
}

/** The name of what no team owns, in the address. */
export const NOBODY = '-';

export function parseLu(v: string | null): Lu | null {
  const m = /^(team|topic|group):(.+)$/.exec(v ?? '');
  return m ? { kind: m[1] as Lu['kind'], name: m[2] } : null;
}

export const luParam = (lu: Lu | null): string | null => (lu ? `${lu.kind}:${lu.name}` : null);

export function readAddress(q: URLSearchParams): Address {
  const axis: Axis = q.get('by') === 'object' ? 'object' : 'team';
  const view: View = axis === 'object' || q.get('as') === 'table' ? 'table' : 'draw';
  const g = /^(topic|group):(.+)$/.exec(q.get('give') ?? '');
  const give: Give | null = g ? { kind: g[1] as Give['kind'], name: g[2] } : null;
  if (give && q.has('rule')) give.rule = q.get('rule')!;
  if (give && q.get('team')) give.team = q.get('team')!;
  // With `give`, `team` is the team of the form: it opens no band.
  const named = give ? [] : q.getAll('team').filter(Boolean);
  const teams = axis === 'object' && named.length === 1 ? named[0].split(',').filter(Boolean) : named;
  return { axis, view, lu: parseLu(q.get('lu')), give, teams };
}

export type Translation =
  /** The accounts of a team are on the Security screen. */
  | { security: { tab: 'users'; team: string | null } }
  | { set: Record<string, string | null> };

/** What an old address changes to, to be set once when the screen opens; null when there is nothing to translate. */
export function translate(q: URLSearchParams): Translation | null {
  if (q.get('type') === 'principal') return { security: { tab: 'users', team: q.get('team') } };
  const set: Record<string, string | null> = {};
  const as = q.get('as');
  if (as === 'portfolios') set.as = 'table';
  if (as === 'objects' || as === 'list') Object.assign(set, { as: null, by: 'object' });
  const open = q.get('open');
  if (open !== null) {
    set.open = null;
    const m = /^(team|t|g):(.*)$/.exec(open);
    if (m?.[1] === 'team') set.lu = `team:${m[2] || NOBODY}`;
    else if (m && m[2]) set.lu = `${m[1] === 't' ? 'topic' : 'group'}:${m[2]}`;
  }
  return Object.keys(set).length ? { set } : null;
}
