// The name of a gesture, the same on Events, the Journal and the Audit: never its code.
import type { tk as tkType } from './i18n';

/** An action of a cluster says its kind and, when it did not end well or only began, how (`unsure` or `state: 'unknown'`: no answer from Kafka); any other entry has its own words, a change seen on the
 *  cluster those of its event; its code only when nothing names it. */
export function gestureWords(action: string, tk: typeof tkType, details?: unknown): string {
  const [, said, told] = /^(?:action\.)?(?:(failed|partial|started)\.)?(.*)$/.exec(action)!;
  // A failed or partial entry that Kafka did not answer is said so: it may have been done.
  const d = (details ?? {}) as { unsure?: boolean; state?: string };
  const issue = (said === 'failed' || said === 'partial') && (d.unsure || d.state === 'unknown') ? 'unknown' : said;
  const kind = told === 'placement.leaders' ? leaders(details) : told;
  const name = tk(`audit.entry.action.${kind}`, {}, tk(`journal.action.${kind}`, {}, tk(`event.${kind}`, {}, action)));
  return tk(`audit.entry.${kind === told ? action : action.replace(told, kind)}`, {}, issue ? tk(`audit.entry.outcome.${issue}`, { name }, name) : name);
}

/** The election of the leaders says which of its three kinds it was: the preferred ones, a balance (it reordered first), a removal from brokers. */
function leaders(details: unknown): string {
  // `leaders` is said by the answers that carry no details.
  const d = (details ?? {}) as { leaders?: 'balance' | 'away'; away?: unknown; after?: { leader_spread?: unknown } };
  if (d.leaders) return d.leaders === 'away' ? 'placement.leadersAway' : 'placement.leadersBalance';
  if (Array.isArray(d.away) ? d.away.length > 0 : d.away === true) return 'placement.leadersAway';
  return d.after?.leader_spread ? 'placement.leadersBalance' : 'placement.leaders';
}
