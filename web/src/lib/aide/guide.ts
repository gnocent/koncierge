// What the assistant shows on a screen it opens: the steps it chose among the zones of an explanation, as steps of the reader.
// Pure (unit/aideGuide.test.ts): the explanations and the language come from the caller.
import type { Etape, Explication, Lang } from './registre';

export interface GuideStep {
  zone: string;
  /** The name of one object of the zone (`data-objet`): the zone as a whole when it is not on the screen. */
  object?: string;
  /** What the assistant says of the zone, instead of the text of the explanation. */
  say?: string;
}

/** The guide of an answer of the chat: the id of an explanation, and the steps. */
export interface GuideAnswer {
  explanation: string;
  steps: GuideStep[];
}

/** The steps of a guide, in the order the assistant gave; a zone that the explanation does not know is left out, and so is an unknown explanation. */
export function etapesGuide(guide: GuideAnswer | undefined, liste: Explication[], lang: Lang): Etape[] {
  const explication = liste.find((e) => e.id === guide?.explanation);
  if (!guide || !explication) return [];
  const out: Etape[] = [];
  for (const s of guide.steps) {
    const z = explication.zones.find((x) => x.ancre === s.zone);
    if (!z) continue;
    const e: Etape = { ancre: z.ancre, titre: z[lang].titre, quoi: z[lang].quoi, regarder: z[lang].regarder };
    if (z[lang].ensuite) e.ensuite = z[lang].ensuite;
    if (z.premier) e.premier = true;
    if (s.object) e.objet = s.object;
    if (s.say?.trim()) e.phrase = s.say.trim();
    out.push(e);
  }
  return out;
}

/** The line of a step in the list under the answer: what the assistant said, else what the zone is. */
export const ligneDe = (e: Pick<Etape, 'titre' | 'quoi' | 'phrase'>): string => e.phrase ?? `${e.titre} : ${e.quoi}`;

/** The parameters of an address that change the screen (the same as the router's: a choice inside a screen is not another one). */
const PARAMS_ECRAN = ['tab', 'view', 'pane', 'block', 'mode', 'subject'];

/** Two addresses are the same one: same path and same parameters, whatever their order (a filter, a topic, a date are other addresses). */
export function memeAdresse(a: string, b: string, origine = 'http://x'): boolean {
  const [u, v] = [new URL(a, origine), new URL(b, origine)];
  const cles = (x: URL) => [...x.searchParams].map(([k, w]) => `${k}=${w}`).sort().join('&');
  return u.pathname === v.pathname && cles(u) === cles(v);
}

/** Two addresses show the same screen: same path and same value of every parameter that makes the screen. */
export function memeEcran(a: string, b: string, origine = 'http://x'): boolean {
  const [u, v] = [new URL(a, origine), new URL(b, origine)];
  return u.pathname === v.pathname && PARAMS_ECRAN.every((k) => (u.searchParams.get(k) ?? '') === (v.searchParams.get(k) ?? ''));
}
