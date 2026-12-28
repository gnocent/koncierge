// The verdict of a Health tab never stands under the level the server gives its object.
import type { Verdict } from '../../components/frame/Indicators.svelte';
import type { Etat } from '../../lib/frame.svelte';
import type { ObjectLevel } from '../../lib/api/home.ts';
import type { t } from '../../lib/i18n';
import type { Lu } from './address.ts';

export interface Answer { verdict: Verdict; lu: Lu | null }

const rank = (v: string | undefined) => (v === 'bad' ? 2 : v === 'warn' ? 1 : 0);

export function served(answer: Answer, level: ObjectLevel | undefined, cause: string | null, say: typeof t, short: boolean): Answer {
  if (!level || (level.state !== 'warn' && level.state !== 'bad') || rank(answer.verdict.niveau) >= rank(level.state)) return answer;
  const word = say(`mhealth.level.${level.state}`);
  // Where the line lacks room the cause goes under the level.
  const [nom, texte] = short || !cause ? [word, cause ?? ''] : [cause, ''];
  return { verdict: { niveau: level.state, nom, texte }, lu: null };
}

/** Over a reading that could not be renewed nothing is good: a green answer says instead the time of what is drawn. */
export function blind(verdict: Verdict, words: string | undefined): Verdict {
  return words !== undefined && verdict.niveau === 'ok' ? { niveau: 'mute', nom: words, texte: '' } : verdict;
}

/** The pill of the header over such a reading; an old one (`old`, the words of the column) also drops the advice. */
export function blindHead(state: Etat, words: string, old: string | undefined): Etat {
  const said: Etat = state.niveau === 'ok' ? { ...state, niveau: 'mute', texte: words, court: words } : state;
  return old === undefined ? said : { ...said, conseils: [], rien: old };
}

/** A reading that failed for another reason than having nothing to give. */
export const readingFailed = (r: PromiseSettledResult<unknown>): boolean =>
  r.status === 'rejected' && !['no_data', 'not_found', 'no_metrics'].includes((r.reason as { code?: string } | null)?.code ?? '');
