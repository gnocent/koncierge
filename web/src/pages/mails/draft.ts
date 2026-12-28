// Beside the sheet of a draft: who will receive it, and what stands between it and its send. Pure.
import type { MessagePreview, MessageRecipient } from '../../lib/api/compose';

/** `unknown`: not read, never a tick. */
export type Tick = 'ok' | 'no' | 'unknown';
export type CheckId = 'subject' | 'people' | 'operator' | 'relay' | 'read';

export interface Check {
  id: CheckId;
  state: Tick;
}

/** The server names one reason when it gives no token: what it does not name is known only by what was read. */
export function checksOf(subject: string, preview: MessagePreview | null, relay: boolean | undefined, sent: boolean): Check[] {
  const why = preview?.reason ?? '';
  return [
    { id: 'subject', state: subject.trim() ? 'ok' : 'no' },
    { id: 'people', state: !preview ? 'unknown' : preview.count > 0 ? 'ok' : 'no' },
    { id: 'operator', state: preview?.token ? 'ok' : why === 'not_operator' || why === 'missing_role' ? 'no' : 'unknown' },
    { id: 'relay', state: why === 'no_relay' || relay === false ? 'no' : relay ? 'ok' : 'unknown' },
    // A draft is read back by the send itself: until it left, it has not been.
    { id: 'read', state: sent ? 'ok' : 'no' },
  ];
}

/** The recipients of the draft, each with the number of its addresses when the list gives them. */
export function toOf(channels: string[], recipients: MessageRecipient[] | undefined): { channel: string; team?: string; addresses?: number }[] {
  return channels.map((channel) => {
    const r = recipients?.find((x) => x.channel === channel);
    return { channel, team: r?.team, addresses: r?.addresses?.length };
  });
}

/** The sheet keeps the fields it was made with: a draft a template is still filling (`filling`) has none yet. */
export const sheetShown = (open: number, read: number, filling: number): boolean => open === read && open !== filling;

/** What became of the send of a draft: `sent_ms` also stands for a send that may have left, so it alone never says « sent ». */
export function fateOf(d: { sent_ms?: number; sent_state?: string }): 'unsent' | 'sending' | 'unknown' | 'sent' {
  if (d.sent_state === 'sending' || d.sent_state === 'unknown') return d.sent_state;
  if (!d.sent_ms) return 'unsent';
  return d.sent_state === 'sent' ? 'sent' : 'unknown';
}
