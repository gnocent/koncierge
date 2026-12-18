// What the home screen of the fleet needs to word and link a line, shared by its blocks, its detail and its next actions.
// Nothing here orders or counts: the server did (GET /api/v1/fleet).
import type { FleetAction, FleetCounts, FleetItem, FleetLine, FleetSummary, Issue } from './api';
import { clusterLevel } from './level.ts';
import { isLostState } from './fleetSummary.ts';
export { clusterLevel };
import { issueTitle, itemPath } from './issues';
import { t, type Key } from './i18n';
import type { Picto } from './pictos';
import { enc, href } from './router.svelte';
import { ecrans, hrefOf } from './tree';

/** The four levels of a line, in the order of the screen: high, to come (a risk with a deadline ahead), medium, low. */
export const FLEET_LEVELS = ['severe', 'upcoming', 'warn', 'info'] as const;
export type FleetLevel = (typeof FLEET_LEVELS)[number];

/** The level of a line of a block: a risk is "to come", a problem has its severity. */
export const lineLevel = (l: FleetLine): FleetLevel => (l.class === 'risk' ? 'upcoming' : l.severity);


/** The cluster is read (ok): only then do the counts mean something. */
export const isRead = (c: FleetItem): boolean => c.state === 'ok';

/** The cluster cannot be seen: it is not said ill, it is not known. */
export const isUnseen = (c: FleetItem): boolean => isLostState(c.state);

/** The problems of a cluster, without the risks to come. */
export const problemCount = (n: FleetCounts): number => n.severe + n.warn + n.info;

/**
 * Where a line leads: the screen of its only object, or the cluster with the problem in focus. The cluster itself for a line
 * that says it cannot be seen.
 */
export function lineTarget(cluster: string, i: Issue | FleetAction): { path: string; query?: Record<string, string> } {
  const base = `/c/${enc(cluster)}`;
  if ('unseen' in i && i.unseen) return { path: base };
  const issue = i as Issue;
  if (issue.items?.length === 1 && issue.total === 1) return itemPath(issue, base, issue.items[0].name);
  return { path: base, query: { focus: issue.id } };
}

/** A share in percent, as the server gives it (one decimal): without the decimal when it is a whole number. */
export function percentLabel(p: number): string {
  return (p < 10 ? p.toFixed(1) : Math.round(p).toString()).replace(/\.0$/, '');
}

/**
 * The tab a link of the home screen arrives on: its pictogram (the one of the menu of the cluster) and the key of its name, so that every
 * way out of a block says where it goes. The screens of an object (a broker, a machine) are those of the overview.
 */
export function arrival(path: string): { picto: Picto; tab: Key } {
  const first = path.replace(/^\/c\/[^/]+\/?/, '').split('/')[0];
  switch (first) {
    case 't':
      return { picto: 'cylinder', tab: 'org.topics' };
    case 'g':
      return { picto: 'people', tab: 'org.groups' };
    case 'flow':
      return { picto: 'flow', tab: 'tab.flow' };
    case 'moves':
      return { picto: 'reassign', tab: 'tab.moves' };
    case 'alerts':
      return { picto: 'bell', tab: 'alerts.title' };
    case 'security':
      return { picto: 'shield', tab: 'tab.security' };
    case 'schemas':
      return { picto: 'schema', tab: 'tab.schemas' };
    case 'connect':
      return { picto: 'plug', tab: 'tab.connect' };
    default:
      return { picto: 'overview', tab: 'tab.overview' };
  }
}

/** A shortcut of the detail of a cluster to one of its screens: the address of the line of the table, its title and its pictogram. */
export interface DetailShortcut {
  id: string;
  href: string;
  titre: Key;
  picto: Picto;
}

const SHORTCUTS = ['brokers', 'topics', 'groupes', 'alertes', 'reassignations', 'connect', 'schemas'] as const;

/** The shortcuts of a cluster, in the order of the screens; Connect and the registry only when the body says the cluster has one. */
export function detailShortcuts(c: { id: string }, summary?: Pick<FleetSummary, 'connect' | 'registry'>): DetailShortcut[] {
  const out: DetailShortcut[] = [];
  for (const id of SHORTCUTS) {
    if (id === 'connect' && !summary?.connect) continue;
    if (id === 'schemas' && !summary?.registry) continue;
    const e = ecrans.find((x) => x.id === id);
    if (e?.picto) out.push({ id, href: hrefOf(e, c.id), titre: e.titre as Key, picto: e.picto as Picto });
  }
  return out;
}

/** The sentence of a line of the next actions: a cluster that cannot be seen says so, any other line is the title of its problem. */
export function actionTitle(a: FleetAction): string {
  if (a.kind === 'cluster_unreachable' || a.kind === 'cluster_failed' || a.kind === 'cluster_never') return t(`fleet.action.${a.kind}` as Key);
  return issueTitle(a as unknown as Issue);
}

/** The link of a line of the next actions (the screen of its object, or the cluster with the problem in focus). */
export function actionHref(a: FleetAction): string {
  const to = lineTarget(a.cluster, a);
  return href(to.path, to.query);
}
