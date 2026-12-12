// The state of a group in words: see groupState.ts for the names and what each one is.
import { isKnownState } from './groupState';
import { t, type Key } from './i18n';

/** The word shown: Empty says « Vide », Unknown (and any name Koncierge does not know) « Inconnu », the others their name. */
export function stateWord(s: string): string {
  if (s === 'Empty') return t('group.state.Empty');
  return isKnownState(s) && s !== 'Unknown' ? s : t('group.state.Unknown');
}

/**
 * The bubble: what the state means and what to do about it, and for a name that is not listed, what Kafka said. In CompletingRebalance,
 * when the page knows the leader (the member that computes the assignment), the bubble names it.
 */
export function stateTip(s: string, leader?: string): string {
  if (s === 'CompletingRebalance' && leader) return t('group.stateTip.CompletingRebalance.leader', { who: leader });
  return isKnownState(s) ? t(`group.stateTip.${s}` as Key) : t('group.stateTip.unlisted', { raw: s });
}

