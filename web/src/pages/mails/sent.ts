// The words of a mail that left: its recipients by name, what it came to, and the shortcuts to what it was about. Pure.
import type { MessageRecipient, MessageSent } from '../../lib/api';

/** The reasons of a refusal that the screen of the send has words for (`al.reason.*`). */
const REASONS = ['timeout', 'refused', 'dns', 'tls', 'smtp', 'config'];

/** What a failed send came to, in the words of the screen of the send: the refused address, the recipients that changed, or the class of the cause; never the raw word of the server. */
export function failureText(m: Pick<MessageSent, 'reason' | 'refused'>, say: (key: string, vars?: Record<string, string>) => string): string {
  if (m.refused) return `${say('compose.result.failed.title')} ${say('compose.result.refused', { address: m.refused.address })}`;
  if (m.reason === 'changed') return say('compose.result.changed');
  return say('compose.result.failed', { reason: say(`al.reason.${REASONS.includes(m.reason ?? '') ? m.reason : 'other'}`) });
}

/** The shortcuts of a send to what it was about: the cluster of each photo (the journal keeps their titles only), once each. */
export function clustersOf(m: Pick<MessageSent, 'clusters'>): { link: string; label: string }[] {
  return [...new Set(m.clusters)].filter((c) => c !== '').map((c) => ({ link: `/c/${encodeURIComponent(c)}`, label: c }));
}

type Say = (key: string, vars?: Record<string, string>) => string;

/** What a channel is called: the alerts, a team (its name from the recipients, else read in the channel), or a dash for the free mail. */
export const channelName = (ch: string, recipients: Pick<MessageRecipient, 'channel' | 'team'>[], say: Say): string =>
  ch === 'mail' ? say('compose.to.alerts') : ch ? say('compose.to.team', { team: recipients.find((r) => r.channel === ch)?.team ?? ch.split(':')[1] ?? ch }) : '—';

/** What a send came to, as the screen of the send said it: the title, then the cause or the advice. */
export const outcomeOf = (m: MessageSent, say: Say): string =>
  m.state === 'failed'
    ? failureText(m, say)
    : m.state === 'unknown'
      ? `${say('compose.result.unknown.title')} ${say('compose.result.unknown')}`
      : say(`compose.state.${m.state}`);
