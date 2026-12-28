// The rules of a cluster as the screen reads them: every 30 s, every 3 s while a replay is being made (20 times at most). A reading that
// fails keeps the last answer.
import { zoneMinutes } from '../../../lib/draft.svelte';
import { untrack } from 'svelte';
import { api, type ClusterRulesView } from '../../../lib/api';
import { LIVE_MS } from '../../../lib/poll.svelte';

export function rulesData(cluster: () => string) {
  let view = $state.raw<ClusterRulesView | null>(null);
  let readAt = $state(0);
  let failure = $state('');
  let again = $state(0);

  $effect(() => {
    const c = cluster();
    void again;
    const ctrl = new AbortController();
    let timer: ReturnType<typeof setTimeout> | undefined;
    let tries = 0;
    const load = async () => {
      let next = LIVE_MS;
      try {
        const got = await api.rulesView(c, undefined, ctrl.signal, zoneMinutes());
        if (ctrl.signal.aborted) return;
        view = got;
        readAt = Date.now();
        failure = '';
        if ((got.items ?? []).some((r) => r.replay?.state === 'pending') && ++tries < 20) next = 3000;
      } catch (e) {
        if (ctrl.signal.aborted) return;
        failure = (e as Error).message;
      }
      timer = setTimeout(load, next);
    };
    untrack(() => void load());
    return () => {
      ctrl.abort();
      clearTimeout(timer);
    };
  });
  // Another cluster starts from nothing.
  $effect.pre(() => {
    void cluster();
    untrack(() => {
      view = null;
      failure = '';
    });
  });

  return {
    get view() {
      return view;
    },
    /** When the answer shown was read, ms. */
    get readAt() {
      return readAt;
    },
    get failure() {
      return failure;
    },
    retry: () => again++,
  };
}
