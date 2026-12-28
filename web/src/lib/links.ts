// The links of a cluster screen: a link to another view keeps the date and the window; inside the map it also keeps the focus and the simulation.
import { href, router } from './router.svelte';
import { hrefOf, type Ecran } from './tree';

/** A link to another view keeps the date and the window. */
export function keep(path: string, extra: Record<string, string | undefined> = {}): string {
  const q = router.query;
  return href(path, { at: q.get('at'), win: q.get('win'), ...extra });
}

/** A link inside the map keeps the date, the window, the focus and the simulation. */
export function link(path: string): string {
  const q = router.query;
  return href(path, { at: q.get('at'), win: q.get('win'), focus: q.get('focus'), sim: q.get('sim') });
}

/**
 * The address of a menu entry: the date, the window and the query of the line; `as` and `by` of the page in view
 * go along from a list to a list (`transit`).
 */
export function entryHref(ecran: Ecran, cluster: string, transit = ecran.route === 'org'): string {
  const own = transit ? { as: router.query.get('as') ?? undefined, by: router.query.get('by') ?? undefined } : {};
  return keep(hrefOf(ecran, cluster).split('?')[0], { ...ecran.requete, ...own });
}
