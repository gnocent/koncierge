// The page that a second click opens, where the view has nothing to narrow: that of the thing, when the menu of the screen holds it. A
// thing whose page is in another menu keeps its link in the column, which says where it leads. Pure: no Svelte.
import { objectPath } from './objectPath.ts';
import { match } from './routes.ts';
import { screenOf } from './tree/index.ts';

export interface Page {
  path: string;
  query?: Record<string, string>;
}

type Query = Pick<URLSearchParams, 'get' | 'has'>;

// A family has no page of its own: its topics are what it opens on.
const pageIn = (base: string, kind: string, name: string): Page | undefined => {
  if (kind === 'family') return { path: `${base}/org`, query: { tab: 'topics', family: name } };
  const path = objectPath(base, kind === 'app' ? 'application' : kind, name);
  if (path === undefined) return undefined;
  const [bare, query] = path.split('?');
  return query ? { path: bare, query: Object.fromEntries(new URLSearchParams(query)) } : { path: bare };
};

/** The page of `lu`, `<kind>:<name>` as a drawing writes it, from the screen at `path?query`; null when it has none in the same menu,
 *  or when it is the screen in view. */
export function pageOf(path: string, query: Query, lu: string): Page | null {
  const here = match(path);
  const cut = lu.indexOf(':');
  const name = lu.slice(cut + 1);
  if (cut < 1 || !name || here.params.cluster === undefined) return null;
  const page = pageIn(`/c/${encodeURIComponent(here.params.cluster)}`, lu.slice(0, cut), name);
  if (!page || (page.path === path && Object.entries(page.query ?? {}).every(([k, v]) => query.get(k) === v))) return null;
  const there = match(page.path);
  const menu = screenOf(here.name, query, here.params)?.domaine;
  return menu !== undefined && menu === screenOf(there.name, new URLSearchParams(page.query), there.params)?.domaine ? page : null;
}
