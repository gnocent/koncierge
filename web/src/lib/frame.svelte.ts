import type { Snippet } from 'svelte';
import { clusters } from './clusters.svelte';
import type { Offre } from './tree';
import type { Way } from './ways';

/** The four states of a screen: a word and a shape each, never a color alone. */
export type Niveau = 'ok' | 'warn' | 'bad' | 'mute';

/** What a screen says of itself; the advice goes to « Que faire ? ». */
export interface Etat {
  niveau: Niveau;
  texte: string;
  /** A short word of the state for the pill of the header, when the sentence is too long for the line (the sentence stays in the side panel). */
  court?: string;
  /** The bubble of the pill, instead of its words. */
  bulle?: string;
  /** What « Que faire ? » says when there is no advice, instead of the common sentence. */
  rien?: string;
  conseils?: { texte: string; /** The names the sentence says, in bold. */ gras?: (string | null | undefined)[]; texteTestid?: string; /** A bubble on the sentence (what the icon of the origin said in the v33). */ bulle?: string; href?: string; /** What the address of `href` cannot say (see lib/ways.ts). */ voir?: Partial<Way>; lien?: string; testid?: string; action?: { texte: string; run: () => void }; /** What follows the sentence (details, links, preparations) when a sentence and one link are not enough. */ suite?: Snippet }[];
}

/** The key of the Svelte context that `pages/Cluster.svelte` sets and `Screen` reads (what comes from the cluster, not from the screen). */
export const CLUSTER_CONTEXT = Symbol('frame-cluster');

/** What the cluster tells the screens it holds. */
export interface ClusterContext {
  cluster: string;
  /** What the cluster offers: which entries of the menus are shown. */
  offre?: Offre;
  /** The alerts under way and the requests that wait: the figures of the entries that name them. */
  alertCount?: number;
  pending?: number;
}

/** What a cluster offers, for the menus: as `pages/Cluster.svelte` decides which tabs to show (`approvals` is true on its own screen elsewhere). */
export function offreOf(cluster: string): Offre {
  const info = clusters.byId(cluster);
  return {
    schema_registry: !!info?.schema_registry,
    connect: !!info?.connect,
    actions: !!info?.actions,
    teams: !!info?.teams?.length,
    operates: clusters.operates(cluster),
    approvals: !!((info?.approval?.length || info?.approval_requests) && clusters.operates(cluster)),
  };
}

/** The alerts under way on the cluster in view: set by `pages/Cluster.svelte`, read by the bar of the domains in the header. */
export const frameCounts = $state({ alertCount: 0 });

/** What a pill of the cluster says beside the title (the declared operation, the versions): the pill, and the sentence and link of « Que faire ? ». */
export interface Bande {
  pill: { testid: string; titre: string };
  ligne: { testid: string; texte: string };
  lien: { testid: string; texte: string; href: string };
}

/** The two pills the cluster puts beside the title of every screen: set by `OperationStrip` and `VersionsStrip`, read by `Screen`. */
class Bandes {
  operation = $state.raw<Bande | undefined>();
  versions = $state.raw<Bande | undefined>();
}
export const frameBandes = new Bandes();

/** Context of the bar of actions: the length its names are cut at, raised by the screen as far as the row holds them. */
export const BAR_CUT = 'bar-cut';
export type BarCut = { max: number };
/** The length a name is cut at when nothing says otherwise: « Déplacer ses réplicas… » stays whole. */
export const NAME_MAX = 24;
