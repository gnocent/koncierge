// The reading of the board of the mails: polled, faster while a send goes on, the last one kept when a poll fails; the lines picked are read
// whole (their text) only when picked.
import { untrack } from 'svelte';
import { composeApi, type MessageRecipient, type MessageSent, type MessagesOutgoing } from '../../lib/api';
import { LIVE_MS, Poll } from '../../lib/poll.svelte';
import { SPANS, type MailSpan } from './address.ts';

export class MailsData {
  data = $state<MessagesOutgoing | null>(null);
  from = $state(0);
  to = $state(0);
  recipients = $state<MessageRecipient[]>([]);
  readonly poll = new Poll();

  /** Starts to read a period, and returns what stops it. */
  start(span: MailSpan): () => void {
    untrack(() => {
      this.data = null;
      this.poll.reset();
      this.poll.start(
        async (signal) => {
          const to = Date.now();
          const from = to - SPANS[span];
          const data = await composeApi.messagesOutgoing(from, to + 1, -new Date(to).getTimezoneOffset(), signal);
          this.from = from;
          this.to = to;
          this.data = data;
        },
        true,
        () => (this.data?.mails.some((m) => m.state === 'sending') ? 4000 : LIVE_MS),
      );
      // The names of the teams are a background: a reading that fails leaves the channel's own.
      composeApi.messageRecipients().then((r) => (this.recipients = r.items), () => {});
    });
    return () => this.poll.stop();
  }

  retry() {
    this.poll.reset();
    this.poll.reload();
  }
}

/** The whole lines of the mails picked: one by its number, else those of the period. */
export async function wholeMails(ids: number[], since: number, signal: AbortSignal): Promise<MessageSent[]> {
  if (!ids.length) return [];
  const items = ids.length === 1 ? (await composeApi.messageSent(ids[0], signal)).items : (await composeApi.messagesSent(since, 500)).items.filter((m) => ids.includes(m.id));
  // A message with no photo or no cluster is written `null`.
  return items.map((m) => ({ ...m, pieces: m.pieces ?? [], channels: m.channels ?? [], recipients: m.recipients ?? [], clusters: m.clusters ?? [], about: m.about ?? [] }));
}
