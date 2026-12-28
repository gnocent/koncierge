// The reading of the board of the rights of Koncierge: polled, the last one kept when a poll fails, and "recheck now".
import { untrack } from 'svelte';
import { api, ApiError, type KonciergeRights } from '../../lib/api';
import { t } from '../../lib/i18n';
import { Poll } from '../../lib/poll.svelte';

const REFRESH_MS = 10_000;

export class RightsData {
  data = $state<KonciergeRights | null>(null);
  rechecking = $state(false);
  recheckFailure = $state('');
  now = $state(Date.now());
  readonly poll = new Poll();

  /** Starts to read, and returns what stops it. */
  start(): () => void {
    untrack(() => {
      this.poll.start(
        async (signal) => {
          this.data = await api.konciergeRights(signal);
        },
        true,
        REFRESH_MS,
      );
    });
    const tick = setInterval(() => (this.now = Date.now()), 1000);
    return () => {
      this.poll.stop();
      clearInterval(tick);
    };
  }

  /** After a failure with nothing to show: forgets it and reads again. */
  retry() {
    this.poll.reset();
    this.poll.reload();
  }

  async recheck(cluster: string) {
    if (this.rechecking) return;
    this.rechecking = true;
    this.recheckFailure = '';
    try {
      const fresh = await api.konciergeRightsRefresh(cluster);
      if (this.data) this.data = { ...this.data, clusters: this.data.clusters.map((c) => fresh.clusters.find((x) => x.id === c.id) ?? c) };
    } catch (e) {
      this.recheckFailure = recheckWords(e);
    } finally {
      this.rechecking = false;
    }
  }
}

// The reason a recheck did not go through, in the language of the screen: the 429 has two causes, told apart by the code of the answer. A
// request that the browser abandoned (the tab is closing) says nothing.
function recheckWords(e: unknown): string {
  if (e instanceof DOMException && e.name === 'AbortError') return '';
  if (e instanceof ApiError && e.status === 429) return t(e.code === 'busy' ? 'kr.recheck.busy' : 'kr.recheck.throttled');
  return t('kr.recheck.failed', { msg: (e as Error).message });
}
