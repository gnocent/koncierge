// What the browser voice says, as pure functions: the sentences of a step, the sentences of an answer of the assistant, and which
// installed voice to take. No Svelte here (unit/aideVoix.test.ts).
import type { Etape } from './registre';

/** The quotation marks of the texts are not said: "Que faire ?" is read as Que faire ?. */
const sansGuillemets = (s: string) => s.replace(/[«»“”]/g, '').replace(/\s+/g, ' ').trim();

/** The sentences of a step, one utterance each: its own sentence (assistant), else title, what, look at, then. */
export function phrases(e: Pick<Etape, 'titre' | 'quoi' | 'regarder' | 'ensuite' | 'phrase'>): string[] {
  const l = e.phrase ? [e.phrase] : [e.titre, e.quoi, e.regarder, e.ensuite ?? ''];
  return l.map(sansGuillemets).filter(Boolean);
}

/** A point of a list. */
const POINT = /^\s*(?:[-*+]|\d+[.)])\s+\S/;

/** An answer of the assistant, without Markdown, tables, code or chart markers, cut into at most `max` sentences. */
export function phrasesReponse(md: string, max = 5): string[] {
  const texte = md
    .replace(/```[\s\S]*?(```|$)/g, ' ')
    .split('\n')
    .filter((l) => !/^\s*\|/.test(l) && !/^\s*\[\[(graphique|chart):[^\]]*\]{0,2}\s*$/i.test(l))
    // The points of a list that end with no mark: a short pause after each, the last one ends the sentence.
    .map((l, i, all) => (POINT.test(l) && !/[.!?…:;,]\s*$/.test(l) ? `${l.trimEnd()}${POINT.test(all[i + 1] ?? '') ? ' ;' : '.'}` : l))
    .map((l) =>
      l
        .replace(/\[\[(graphique|chart):[^\]\n]*\]{0,2}/gi, '')
        .replace(/^\s*(#{1,6}|>|[-*+]|\d+[.)])\s+/, '')
        .replace(/`([^`]*)`/g, '$1') // a name, most of the time: it is what the sentence is about
        .replace(/!?\[([^\]]*)\]\([^)]*\)/g, '$1')
        .replace(/[*_~]{1,3}/g, ''),
    )
    .join(' ');
  // A sentence ends before a space: the dots of a name (audit.user-actions.v1) and of a number do not end one, nor a mark inside quotes.
  return texte
    .replace(/\s+/g, ' ')
    .trim()
    .split(/(?<=[.!?…])\s+(?![»”):;])/)
    .map(sansGuillemets)
    .filter((s) => /[\p{L}\p{N}]/u.test(s))
    .slice(0, max);
}

/** What stands for a word after a number, said in full: one, then more than one. */
const UNITES: Record<'fr' | 'en', Record<string, [string, string]>> = {
  fr: {
    msg: ['message', 'messages'], req: ['requête', 'requêtes'], o: ['octet', 'octets'], Kio: ['kilo-octet', 'kilo-octets'], Mio: ['méga-octet', 'méga-octets'], Gio: ['giga-octet', 'giga-octets'], Tio: ['téra-octet', 'téra-octets'],
    j: ['jour', 'jours'], h: ['heure', 'heures'], min: ['minute', 'minutes'], s: ['seconde', 'secondes'], ms: ['milliseconde', 'millisecondes'], k: ['mille', 'mille'], M: ['million', 'millions'],
  },
  en: {
    msg: ['message', 'messages'], req: ['request', 'requests'], B: ['byte', 'bytes'], KiB: ['kilobyte', 'kilobytes'], MiB: ['megabyte', 'megabytes'], GiB: ['gigabyte', 'gigabytes'], TiB: ['terabyte', 'terabytes'],
    d: ['day', 'days'], h: ['hour', 'hours'], min: ['minute', 'minutes'], s: ['second', 'seconds'], ms: ['millisecond', 'milliseconds'], k: ['thousand', 'thousand'], M: ['million', 'million'],
  },
};
/** The English words of Kafka as they are said in French: a French voice reads « consumer » as consumé. */
const DITS_FR: Record<string, string> = { consumer: 'consumeur', broker: 'brokeur', cluster: 'clusteur', leader: 'lideur' };
const SIGNES = { fr: { '≈': 'environ', '≥': 'au moins', '≤': 'au plus', '×': 'fois' }, en: { '≈': 'about', '≥': 'at least', '≤': 'at most', '×': 'times' } } as const;

/** A sentence as it is said: units, short durations, signs and names with dots are written for the eye. Nothing of it is shown. */
export function aDire(phrase: string, lang: 'fr' | 'en'): string {
  const unites = UNITES[lang];
  /** French counts from two on, English anything but one. */
  const plusieurs = (n: number) => (lang === 'fr' ? n >= 2 : n !== 1);
  const noms = Object.keys(unites).sort((a, b) => b.length - a.length).join('|');
  return phrase
    .replace(/[\u00a0\u202f]/g, ' ')
    .replace(/(?<=\d) (?=\d{3}(?!\d))/g, '') // 34 853 714 is one number
    // « brokers 1,2 » is a list, not a number with a comma; « partitions 3-5 » a range.
    .replace(/(?<!\p{L})((?:partitions|brokers|racks|machines|répliques|replicas) )(\d+(?:[-–]\d+)?(?:,\d+(?:[-–]\d+)?)+)(?!\d|[.,]\d| ?(?:%|[KMGT]i?[oB]|\p{L}+\/s))/giu, (_, nom: string, l: string) => nom + l.replaceAll(',', ', '))
    .replace(/(?<![\p{L}\d._–-]|\d,)(\d+)(?:-| ?– ?)(\d+)(?![\p{L}\d_–-]|[.,]\d)/gu, lang === 'fr' ? '$1 à $2' : '$1 to $2')
    .replace(/\b(\d{1,2}):(\d{2})\b/g, (m, h: string, mn: string) => (lang === 'fr' ? `${+h} ${unites.h[+h > 1 ? 1 : 0]}${mn === '00' ? '' : ` ${+mn}`}` : m))
    .replace(new RegExp(`(\\d+(?:[.,]\\d+)?) ?(${noms})(/s)?(?![\\p{L}\\d/])`, 'gu'), (_, n: string, u: string, par?: string) => `${n} ${unites[u][plusieurs(Number.parseFloat(n.replace(',', '.'))) ? 1 : 0]}${par ? (lang === 'fr' ? ' par seconde' : ' per second') : ''}`)
    .replace(/(?<![\p{L}\d])msg\/s(?![\p{L}\d])/gu, lang === 'fr' ? 'messages par seconde' : 'messages per second')
    .replace(/[≈≥≤×]/g, (c) => ` ${SIGNES[lang][c as keyof (typeof SIGNES)['fr']]} `)
    .replace(/(?<![\p{L}\d._-])p(\d+)(?![\p{L}\d]|[._-][\p{L}\d])/gu, 'partition $1')
    .replace(/(?<=[\p{L}\d])[._](?=\p{L})/gu, ' ') // the name of a topic
    .replace(/(?<!\p{L})(consumer|broker|cluster|leader)(?=s?(?!\p{L}))/giu, (m) => (lang === 'fr' ? DITS_FR[m.toLowerCase()] : m))
    .replace(/ ?[·—–] ?/g, ', ')
    .replace(/[↗↘→]/g, ' ')
    .replace(/\s+/g, ' ')
    .trim();
}

export interface VoixInfo {
  localService: boolean;
  lang: string;
}

/** An installed voice (never one that is online: the text would leave) in the language of the interface, else none. */
export function voixLocale<V extends VoixInfo>(voix: readonly V[], lang: string): V | undefined {
  return voix.find((v) => v.localService === true && v.lang.toLowerCase().replace('_', '-').split('-')[0] === lang.toLowerCase());
}

/** Which voice reads: the one of the server when it has one (the administrator chose it), else an installed one of the browser, else none. */
export function choixVoix(serveur: boolean, navigateur: boolean): 'serveur' | 'navigateur' | null {
  return serveur ? 'serveur' : navigateur ? 'navigateur' : null;
}

/** The server takes 600 characters a sentence: a longer one is said in several, each cut at the last full stop before, else at the
 *  last comma, else at the last space. Nothing of it is lost. */
export const MAX_SERVEUR = 600;
export function pourServeur(phrase: string): string[] {
  const out: string[] = [];
  let reste = phrase.trim();
  while (reste.length > MAX_SERVEUR) {
    const debut = reste.slice(0, MAX_SERVEUR);
    const k = [/^.*[.!?…](?= )/s, /^.*,(?= )/s, /^.*(?= )/s].map((r) => r.exec(debut)?.[0].length ?? 0).find((n) => n > 0) ?? MAX_SERVEUR;
    out.push(reste.slice(0, k).trim());
    reste = reste.slice(k).trim();
  }
  return reste ? [...out, reste] : out;
}

/** A sound that cannot start is a failure; one cut at its very beginning (a pause or a stop right at `play()`) is not. */
export function estPanne(e: unknown): boolean {
  return !(typeof e === 'object' && e !== null && (e as { name?: unknown }).name === 'AbortError');
}

/** A text to say, and the index of the displayed sentence it belongs to. */
export interface Dit {
  ligne: number;
  texte: string;
}

/** The longest text of the n-th sound of a reading: short at the start, so that the voice begins soon. */
const LONGUEUR = [70, 110, 170];
/** The words before which a long text without a mark is cut; never inside a number in words (« vingt et un »). */
const LIAISONS = {
  fr: /(?<=\s)(?:et(?! (?:un|une|onze)(?!\p{L}))|mais|puis|donc|car|qui|dont|où|avec|pour(?! cent(?!\p{L}))|sur)(?=\s)/giu,
  en: /(?<=\s)(?:and|but|then|so|because|which|that|with|for|on)(?=\s)/giu,
};
const MINI = 20;

/** Where a text that is too long for its rank is cut (the end of the first piece), or 0 when it is not cut. */
function coupure(reste: string, max: number, lang: 'fr' | 'en'): number {
  const fin = (re: RegExp, de: number, a: number) => {
    let k = 0;
    for (const m of reste.matchAll(re)) {
      const n = m.index + 1; // the mark stays with the piece
      if (n >= de && n <= a) k = n;
    }
    return k;
  };
  const premier = (re: RegExp, de: number, a: number) => {
    for (const m of reste.matchAll(re)) if (m.index + 1 > de && m.index + 1 <= a) return m.index + 1;
    return 0;
  };
  const k = fin(/[.!?…](?= )/g, MINI, max) || fin(/,(?= )/g, MINI, max) || premier(/[,.!?…](?= )/g, max, Math.floor(max * 1.5));
  if (k) return k;
  if (reste.length <= 130) return 0;
  let l = 0;
  let avant = -2;
  for (const m of reste.matchAll(LIAISONS[lang])) {
    const suit = m.index === avant + 1; // « and that »: before the first of the two
    avant = m.index + m[0].length;
    if (!suit && m.index >= MINI && m.index <= max) l = m.index;
  }
  return l;
}

/** The texts of a reading by the server, cut so that the first sounds are short (70, 110, then 170 characters): the voice of the
 *  server takes about 0.8 s and 0.03 s a character. Whatever fits is not cut; nothing is lost, the marks stay at the end of their piece. */
export function morceaux(textes: Dit[], lang: 'fr' | 'en'): Dit[] {
  const out: Dit[] = [];
  for (const { ligne, texte } of textes) {
    let reste = texte.trim();
    for (;;) {
      const max = LONGUEUR[Math.min(out.length, LONGUEUR.length - 1)];
      const k = reste.length > max ? coupure(reste, max, lang) : 0;
      if (!k) {
        if (reste) out.push({ ligne, texte: reste });
        break;
      }
      out.push({ ligne, texte: reste.slice(0, k).trim() });
      reste = reste.slice(k).trim();
    }
  }
  return out;
}
