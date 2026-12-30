// The refusals of Kafka told in words. The server keeps `kafka:<CODE>: <text of the broker>` in the error of a partition and
// in the reason of a job (older rows: `<CODE>: <text>`); this is the one reader of that form. What is not a refusal stays as it is.
import { t, tk, tn, type Key, type PluralKey } from './i18n';

export type Told = { phrase: string; orig?: string };

const CODED = /^(?:kafka:)?([A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+)(?:: ([\s\S]*))?$/;
const PREFIXED = /^kafka:([A-Z][A-Z0-9_]*)(?:: ([\s\S]*))?$/;

/** The code and the text of the broker, when the message is a refusal of Kafka. */
export function codedOf(msg: string): { code: string; text: string } | null {
  const m = PREFIXED.exec(msg) ?? CODED.exec(msg);
  return m ? { code: m[1], text: m[2] ?? '' } : null;
}

/** The sentence of a code; one Koncierge does not know says so, and the original text carries the rest. */
export const refusalPhrase = (code: string): string => tk(`refusal.${code}`, {}, t('refusal.unknown'));

/**
 * The sentence of a group of refusals of a gesture (`cancel`, `unthrottle`, `elect`): the one of the gesture for the code when there is one, else
 * the generic one; `error` is a refusal whose cause Kafka did not say (the text of the group carries what there is).
 */
export const groupPhrase = (gesture: string, code: string): string =>
  code === 'error' ? t('refusal.error') : tk(`refusal.${gesture}.${code}`, {}, refusalPhrase(code));

/** The title of the fold: the text is Kafka's unless the group is an `error` (a text of Koncierge or of the network). */
export const originalTitle = (code: string): string => t(code === 'error' ? 'refusal.originalOwn' : 'refusal.original');

/** The head of a group that refused the whole gesture: « Kafka a refusé les 3 annulations », or « Les 3 annulations ont échoué » when Kafka said nothing. */
export const groupHead = (gesture: 'cancel' | 'unthrottle' | 'elect', g: { code: string; n: number }): string => tn(`refusal.head.${gesture}.${g.code === 'error' ? 'failed' : 'refused'}` as PluralKey, g.n);

/** What a failed gesture says when it has no group: the words of a cancel that sent nothing (`cancel_unread`, `cancel_nothing`); null for any other text. */
export const sentNothingWords = (text: string): string | null => {
  const m = /^(cancel_unread|cancel_nothing)\b/.exec(text);
  return m ? t(`action.error.${m[1]}` as Key) : null;
};

/** The text of the broker as the fold shows it: `CODE: text`, or the code alone. */
export const originalOf = (c: { code: string; text: string }): string => (c.text ? `${c.code}: ${c.text}` : c.code);

/** What a refusal says in the reason of a job or the error of a partition: the sentence, and what the fold shows. */
export function told(msg: string, known: (m: string) => string = (m) => m): Told {
  const c = codedOf(msg);
  return c ? { phrase: refusalPhrase(c.code), orig: originalOf(c) } : { phrase: known(msg) };
}

/** The error of a partition in words: one of Koncierge (`topic_gone`), a refusal of Kafka, or the text as it is. */
export const itemTold = (e: string): Told => told(e, (m) => tk(`move.error.${m}`, {}, m));

/** What an export says of an error, next to the error itself. */
export const itemErrorText = (e: string): string => itemTold(e).phrase;


/** The sentence of a code inside another one (« En pause : … »): its first letter lowered, but for the names Kafka and Koncierge. */
export const inline = (phrase: string): string => (/^(Kafka|Koncierge)\b/.test(phrase) ? phrase : phrase.charAt(0).toLowerCase() + phrase.slice(1));

export type RefusalGroup = { code: string; text: string; n: number; objects: string[] };

/** The gesture of a refused cancel, removal of throttles or election of leaders, from the kind of the action or the action of the journal; '' for any other. */
export const refusedGesture = (kindOrAction: string): 'cancel' | 'unthrottle' | 'elect' | '' =>
  /placement\.cancel$/.test(kindOrAction) ? 'cancel' : /placement\.unthrottle$/.test(kindOrAction) ? 'unthrottle' : /placement\.leaders$/.test(kindOrAction) ? 'elect' : '';

/** The groups of refusals that a result keeps (an object, or its JSON as a request keeps it); null when there are none (an older entry keeps an English line). */
export function refusalGroupsOf(result: unknown): RefusalGroup[] | null {
  let r = result;
  if (typeof r === 'string') {
    try {
      r = JSON.parse(r);
    } catch {
      return null;
    }
  }
  const list = (r as { refused?: unknown } | null)?.refused;
  return Array.isArray(list) && list.length > 0 ? (list as RefusalGroup[]) : null;
}
