// What the screen of the channels reads besides the list of the alerts, which the page polls: what left and what did not, on seven days
// and every cluster the caller operates. A poll that fails keeps the last reading and its date.
import { untrack } from 'svelte';
import { composeApi, type MessagesOutgoing } from '../../../lib/api';
import { Poll } from '../../../lib/poll.svelte';

const SPAN = 7 * 86_400_000;
const EVERY = 30_000;

export class ChannelsData {
  out = $state<MessagesOutgoing | null>(null);
  readAt = $state(0);
  readonly poll = new Poll();

  /** Starts to read for a cluster, and returns what stops it. */
  start(cluster: string): () => void {
    untrack(() => {
      this.out = null;
      this.readAt = 0;
      this.poll.reset();
      this.poll.start(
        async (signal) => {
          const to = Date.now();
          const out = await composeApi.messagesOutgoing(to - SPAN, to + 1, -new Date(to).getTimezoneOffset(), signal, cluster);
          // Answered after the screen left this cluster.
          if (signal.aborted) return;
          this.out = out;
          this.readAt = to;
        },
        true,
        EVERY,
      );
    });
    return () => this.poll.stop();
  }

  retry() {
    // With a reading on screen, the failure stays said until a new one succeeds.
    if (!this.out) this.poll.reset();
    this.poll.reload();
  }
}
