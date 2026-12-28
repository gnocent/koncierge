// What the voice says of a displayed sentence, written for the ear (pure, no Svelte). Two lengths of pause: a colon or a semicolon
// becomes a full stop inside one call (the short pause of the voice); the end of a sentence ends the call (the end of a sound, then
// the pause that the player adds: the long one). « Violet : lu dans Kafka. Gris : lu ailleurs. » keeps its two pairs.
import { aDire, pourServeur } from './phrases.ts';

const UN = ['zéro', 'un', 'deux', 'trois', 'quatre', 'cinq', 'six', 'sept', 'huit', 'neuf', 'dix', 'onze', 'douze', 'treize', 'quatorze', 'quinze', 'seize', 'dix-sept', 'dix-huit', 'dix-neuf'];
const DIZ = ['', '', 'vingt', 'trente', 'quarante', 'cinquante', 'soixante', 'soixante', 'quatre-vingt', 'quatre-vingt'];

/** A whole number in French words (below one thousand billion). */
export function enLettres(n: number): string {
  if (n < 20) return UN[n];
  if (n < 100) {
    const d = Math.floor(n / 10);
    const u = d === 7 || d === 9 ? (n % 10) + 10 : n % 10;
    if (u === 0) return d === 8 ? 'quatre-vingts' : DIZ[d];
    return DIZ[d] + ((u === 1 || u === 11) && d < 8 ? ' et ' : '-') + UN[u];
  }
  if (n < 1000) {
    const c = Math.floor(n / 100);
    const r = n % 100;
    return `${c > 1 ? `${UN[c]} ` : ''}cent${c > 1 && !r ? 's' : ''}${r ? ` ${enLettres(r)}` : ''}`;
  }
  for (const [v, mot] of [[1e9, 'milliard'], [1e6, 'million'], [1e3, 'mille']] as [number, string][]) {
    if (n < v) continue;
    const q = Math.floor(n / v);
    const r = n % v;
    // « quatre-vingt mille », « deux cent mille »: no s before mille, and never « un mille ».
    const tete = v > 1e3 ? `${enLettres(q)} ` : q === 1 ? '' : `${enLettres(q).replace(/(vingt|cent)s$/, '$1')} `;
    return `${tete}${mot}${v > 1e3 && q > 1 ? 's' : ''}${r ? ` ${enLettres(r)}` : ''}`;
  }
  return String(n);
}

/** The feminine nouns that the texts of Koncierge count: « 1 » before one is « une ». */
const NOMS_F =
  'action|adresse|alerte|annulation|application|arrivée|bande|barre|boîte|bulle|carte|case|cause|clé|colonne|commande|connexion|copie|coupure|courbe|date|demande|équipe|erreur|étape|famille|fiche|flèche|fonction|forme|heure|image|instance|lecture|ligne|limite|lettre|machine|mesure|milliseconde|minute|moyenne|note|opération|page|panne|partie|partition|personne|photo|place|position|production|proposition|question|règle|réplique|reprise|requête|ressource|rubrique|seconde|section|semaine|série|source|suppression|tâche|valeur|version|vue|zone';
const FEMININS = new RegExp(`^ (?:(?:(?:autre|même) )?(?:${NOMS_F}|fois)s?|seule|nouvelle|ancienne|petite|grande|dernière|première)(?!\\p{L})`, 'u');

/** Numbers in words: several voices skip or invent digits (« 93 % », « 61 », « 1,5 »). */
function nombres(s: string): string {
  return s
    .replace(/(?<![\p{L}\d.,_-])(\d{1,12})(?:,(\d{1,6}))?(?![\d_]|[.,]\d|\p{L})/gu, (m: string, e: string, d: string | undefined, pos: number, tout: string) => {
      const mots = enLettres(Number(e));
      if (d) return `${mots} virgule ${d.replace(/^0+(?=\d)|^0+$/, (z) => 'zéro '.repeat(z.length)).replace(/\d+$/, (x) => enLettres(Number(x))).trim()}`;
      return /(^|-| )un$/.test(mots) && FEMININS.test(tout.slice(pos + m.length)) ? `${mots}e` : mots;
    })
    .replace(/ ?%/g, ' pour cent');
}

const maj = (p: string) => p.charAt(0).toUpperCase() + p.slice(1);

/** Cuts into sentences, a colon or a semicolon into a full stop, and gives every sentence its full stop (a title is a sentence:
 * without it some voices raise the tone, as for a question). Nothing without a letter or a digit is kept. */
function coupe(s: string): string[] {
  return s
    .split(/(?<=[.!?…])\s+/)
    .filter((p) => /[\p{L}\d]/u.test(p))
    .map((p) => maj(p).replace(/(?<=[\p{L}\d)]) ?[:;] (\S)/gu, (_m, c: string) => `. ${c.toUpperCase()}`))
    .map((p) => (/[.!?…]$/.test(p) ? p : `${p}.`));
}

/** One French sentence (already through aDire) as the calls a voice reads well. */
export function pourVoix(phrase: string): string[] {
  return coupe(
    nombres(
      phrase
        .replace(/[\u00a0\u202f]/g, ' ')
        .replace(/[’‘]/g, "'")
        // The name of a topic or of a group: web-clickstream-raw-v1 (« est-ce », « peut-on », « a-t-il » stay).
        .replace(/(?<![\p{L}\d'-])[a-z0-9]+(?:-[a-z0-9]+){2,}(?![\p{L}\d-])/giu, (m) => (/-t-/i.test(m) ? m : m.replaceAll('-', ' ')))
        .replace(/[ .-]v(\d{1,2})(?![\p{L}\d-]|[.,]\d)/gu, ', version $1,'), // between two pauses: « version un porte » is heard « version importe »
    )
      .replace(/ ?([?!…]) ?: ?/g, '$1 ') // « Que faire ? : par où commencer. »
      .replace(/ ([?!.,])/g, '$1')
      .replace(/,+(?=\s*(?:[.!?…:;,]|$))/g, '')
      .replace(/\s+/g, ' ')
      .trim(),
  );
}

/** What the voice says of a displayed sentence, one text a call. Never an empty text; a sentence with no letter or digit gives none. */
export function dites(phrase: string, lang: 'fr' | 'en'): string[] {
  const dit = aDire(phrase, lang);
  const textes = lang === 'fr' ? pourVoix(dit) : coupe(dit.replace(/\s+/g, ' ').trim()); // English: numbers stay digits (nothing measured)
  return textes.flatMap(pourServeur).filter((x) => /[\p{L}\d]/u.test(x));
}
