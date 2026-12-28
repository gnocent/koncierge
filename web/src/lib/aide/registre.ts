// The explanations of the screens (one JSON per screen, in this folder), read in pure TypeScript: which one fits a screen and a query, and its steps in a language.
import { conditionsMet, type Ecran } from '../tree/index.ts';

export type Lang = 'fr' | 'en';

export interface Textes {
  titre: string;
  quoi: string;
  regarder: string;
  ensuite?: string;
}

export interface Zone {
  /** The value of `data-anchor`. */
  ancre: string;
  /** One visible element, instead of the union of all: the one chosen on the screen, else the first. */
  premier?: boolean;
  /** The screen draws it at times only (a magnifier, when a fact is worth it): the walk goes past it, the e2e does not ask for it. */
  parfois?: boolean;
  /** What `data-objet` of its elements names. */
  objet?: 'topic' | 'broker' | 'rack' | 'cluster' | 'consumer group' | 'family';
  fr: Textes;
  en: Textes;
}

export interface Explication {
  id: string;
  /** An id of the tree (`lib/tree`). */
  ecran: string;
  quand: Ecran['quand'];
  /** An address on the server of the e2e. */
  essai: string;
  /** For the assistant: the call of a tool that gives the figures as this screen draws them. */
  outil?: string;
  /** What a guide of the assistant puts in the address: the drawing whose figures `outil` gives. */
  ouvre?: Record<string, string>;
  zones: Zone[];
}

export interface Etape {
  ancre: string;
  objet?: string;
  premier?: boolean;
  titre: string;
  quoi: string;
  regarder: string;
  ensuite?: string;
  /** Assistant: replaces the three lines. */
  phrase?: string;
  /** Tour: one goes on by clicking the zone. */
  clic?: boolean;
  /** Tour: the number shown, when two steps follow under the same one. */
  rang?: number;
}

type Query = Pick<URLSearchParams, 'get' | 'has'>;

/** The explanation of a screen: among those of its id whose conditions are met, the one that asks for the most; none otherwise. */
export function explicationDe(liste: Explication[], ecran: string, query: Query): Explication | undefined {
  let best: Explication | undefined;
  let bestN = -1;
  for (const e of liste) {
    if (e.ecran !== ecran) continue;
    const n = conditionsMet(e.quand, query);
    if (n > bestN) {
      best = e;
      bestN = n;
    }
  }
  return best;
}

/** The steps of an explanation, in the order of its zones, in a language. */
export function etapesDe(explication: Explication, lang: Lang): Etape[] {
  return explication.zones.map((z) => {
    const e: Etape = { ancre: z.ancre, titre: z[lang].titre, quoi: z[lang].quoi, regarder: z[lang].regarder };
    if (z.objet) e.objet = z.objet;
    if (z.premier) e.premier = true;
    if (z[lang].ensuite) e.ensuite = z[lang].ensuite;
    return e;
  });
}

/** The zones that are there while a screen still loads: they prove nothing about the drawing. */
const ZONES_FIXES = ['colonne', 'menus', 'date'];
export const dessine = (ancres: string[]): boolean => ancres.some((a) => !ZONES_FIXES.includes(a));

/** How long a zone that is not drawn is waited for (ms): long for the first one of an explanation, until the screen has drawn something else than its frame; the tour waits as long for its drawing. */
export function delaiAttente(o: { premiere: boolean; ancre: string; visite: boolean; dessinees: string[] }): number {
  if (o.premiere && !dessine(o.dessinees)) return 6000;
  if (o.visite && (o.ancre === 'dessin' || o.ancre === 'ecrit')) return 6000;
  return 1500;
}
