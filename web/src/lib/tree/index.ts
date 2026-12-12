// The table of the tree, read in pure TypeScript (no Svelte, no browser): which screen a route is, what a domain menu holds, where a screen lives.
import physique from './physique.json' with { type: 'json' };
import donnees from './donnees.json' with { type: 'json' };
import consommation from './consommation.json' with { type: 'json' };
import exploitation from './exploitation.json' with { type: 'json' };
import organisation from './organisation.json' with { type: 'json' };
import hors from './hors.json' with { type: 'json' };

export type Domaine = 'physique' | 'donnees' | 'consommation' | 'exploitation' | 'organisation' | 'hors';

/** What the cluster offers: the `si` of a line is true when the name is here. */
export const OFFRES = ['schema_registry', 'connect', 'actions', 'teams', 'approvals', 'operates'] as const;
export type Offre = Partial<Record<(typeof OFFRES)[number], boolean>>;

/** An old address: a route and what tells it apart. */
export interface Redirection {
  route: string;
  quand?: Ecran['quand'];
  /** What the old address becomes: these parameters are set over the query (the one of `quand` always, the others only when the old address did not name them). */
  vers?: Record<string, string>;
}

/** One line of the table: one screen. */
export interface Ecran {
  id: string;
  /** A key of the translations. */
  titre: string;
  /** A name of `patterns` in `routes.ts`. */
  route: string;
  /** What tells the screens of one route apart: `{ tab: 'topics' }` (the value of a query parameter), `{ present: 'topic' }` (a parameter that is there), `{ absent: 'tab' }` (one that is not). */
  quand: { present?: string; absent?: string; [param: string]: string | undefined };
  /** The path, with `:cluster` and the other parameters of the route. */
  chemin: string;
  requete: Record<string, string>;
  /** The list screen of an object. */
  parent: string | null;
  menu: boolean;
  si: keyof Offre | null;
  testid: string | null;
  picto: string | null;
  compteur: 'alerts' | 'approvals' | null;
  mcp: string[];
  sans_mcp?: string;
  volets: string[];
  /** The old addresses that lead here: a route and its conditions, as in `quand`. Empty in S0. */
  redirige: Redirection[];
  lot?: string;
  domaine: Domaine;
}

type Line = Omit<Ecran, 'domaine'>;
const files: [Domaine, Line[]][] = [
  ['physique', physique as unknown as Line[]],
  ['donnees', donnees as unknown as Line[]],
  ['consommation', consommation as unknown as Line[]],
  ['exploitation', exploitation as unknown as Line[]],
  ['organisation', organisation as unknown as Line[]],
  ['hors', hors as unknown as Line[]],
];

export const domaines: Domaine[] = files.map(([d]) => d);
export const ecrans: Ecran[] = files.flatMap(([domaine, lines]) => lines.map((l) => ({ ...l, domaine })));

type Query = Pick<URLSearchParams, 'get' | 'has'>;

export function conditionsMet(quand: Ecran['quand'], query: Query): number {
  let n = 0;
  for (const [k, v] of Object.entries(quand)) {
    if (k === 'present') {
      if (!query.has(v as string)) return -1;
    } else if (k === 'absent') {
      if (query.has(v as string)) return -1;
    } else if (query.get(k) !== v) return -1;
    n++;
  }
  return n;
}

/** The screen of a route and a query: among the lines of the route, the one whose conditions are met and that asks for the most; a line without condition is the default. Parameters of the path (a crossing has `topic` in its route) count as query for `present`. */
export function screenOf(route: string, query: Query, params: Record<string, string> = {}): Ecran | undefined {
  const seen: Query = { get: (k) => query.get(k) ?? params[k] ?? null, has: (k) => query.has(k) || k in params };
  let best: Ecran | undefined;
  let bestN = -1;
  for (const e of ecrans) {
    if (e.route !== route || e.lot) continue;
    const n = conditionsMet(e.quand, seen);
    if (n > bestN) {
      best = e;
      bestN = n;
    }
  }
  return best;
}

/** The entries of the menu of a domain, in the order of the table: those the cluster offers. `compteur` stays the name of the figure to show. */
export function menuOf(domaine: Domaine, offre: Offre = {}): Ecran[] {
  return ecrans.filter((e) => e.domaine === domaine && e.menu && (!e.si || offre[e.si] === true));
}

/** The path of a screen on a cluster: parameters filled (`cluster`, and the others of the route) and its own query. */
export function hrefOf(ecran: Ecran, cluster: string, params: Record<string, string> = {}): string {
  const path = ecran.chemin.replace(/:(\w+)/g, (_, k: string) => encodeURIComponent(k === 'cluster' ? cluster : (params[k] ?? '')));
  const q = new URLSearchParams(ecran.requete).toString();
  return q ? `${path}?${q}` : path;
}
