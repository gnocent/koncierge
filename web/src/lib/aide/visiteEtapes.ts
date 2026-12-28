// The steps of the guided tour (visite/pas.json), read in pure TypeScript: the steps in a language, and what the address must hold at each.
import type { Etape, Lang, Textes } from './registre.ts';

/** What the screen must show at a step: nothing chosen, a topic chosen, or the screen reduced to its path. */
export type EtatVisite = 'libre' | 'choisi' | 'filtre';

/** The texts of a step; a step that clicks the object also has its sentence for a family (the Flow groups topics by family on a big cluster). */
export type TextesPas = Textes & { ensuiteFamille?: string };

export interface Pas {
  ancre: string;
  premier?: boolean;
  clic?: boolean;
  rang?: number;
  etat: EtatVisite;
  fr: TextesPas;
  en: TextesPas;
}

/** The names of the address that choose or reduce the flow screen: the tour takes them off when it ends. */
export const CLES_VISITE = ['lu', 'family', 'topic', 'group', 'group_family', 'broker', 'member'] as const;

/** What the tour clicks: a topic, or a family when the drawing groups them. */
export type Genre = 'topic' | 'family';

export function etapesVisite(pas: Pas[], lang: Lang, genre: Genre = 'topic'): Etape[] {
  return pas.map((p) => {
    const e: Etape = { ancre: p.ancre, titre: p[lang].titre, quoi: p[lang].quoi, regarder: p[lang].regarder };
    const ensuite = genre === 'family' && p[lang].ensuiteFamille ? p[lang].ensuiteFamille : p[lang].ensuite;
    if (ensuite) e.ensuite = ensuite;
    if (p.premier) e.premier = true;
    if (p.clic) e.clic = true;
    if (p.rang) e.rang = p.rang;
    return e;
  });
}

/** What the tour added to the address: the keys of the screen that are there now and were not when it started. */
export function clesAjoutees(depart: readonly string[], actuelles: readonly string[]): string[] {
  return CLES_VISITE.filter((k) => actuelles.includes(k) && !depart.includes(k));
}
