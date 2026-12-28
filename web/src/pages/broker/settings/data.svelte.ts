// What the tab Settings reads while it is open: the settings of the broker, and the comparison of the brokers, which alone says who
// was compared (a broker whose settings were not read is not « like the others »). Both come from the collection, never the cluster.
import { untrack } from 'svelte';
import { api, type BrokerSettings, type ConfigGaps } from '../../../lib/api';
import { LIVE_MS, Poll } from '../../../lib/poll.svelte';
import { noneRead, staleOf } from '../read';

export interface SettingsData {
  settings?: BrokerSettings;
  gaps?: ConfigGaps;
}

export function settingsData(ask: () => { cluster: string; id: number; at: number | undefined }) {
  let data = $state.raw<SettingsData>({});
  // The last reading was cut off or refused: what stands is that of the one before.
  let cut = $state(false);
  const poll = new Poll();
  const key = $derived(JSON.stringify(ask()));
  $effect(() => {
    void key;
    const { cluster, id, at } = untrack(ask);
    untrack(() => {
      data = {};
      cut = false;
      const asked = key;
      poll.reset();
      poll.start(
        async (signal) => {
          // One reading that fails does not hide the other; the first failure is still said by the poll.
          const [settings, gaps] = await Promise.allSettled([api.brokerSettings(cluster, id, at, signal), api.configGaps(cluster, at, signal)]);
          if (signal.aborted) {
            if (asked === key) cut = true;
            return;
          }
          // Every reading refused: the last one stays.
          cut = noneRead([settings, gaps]);
          if (cut) throw (settings as PromiseRejectedResult).reason;
          data = { settings: settings.status === 'fulfilled' ? settings.value : undefined, gaps: gaps.status === 'fulfilled' ? gaps.value : undefined };
          const failed = [settings, gaps].find((r) => r.status === 'rejected');
          if (failed) throw failed.reason;
        },
        at === undefined,
        () => LIVE_MS,
      );
    });
    return () => poll.stop();
  });
  return {
    get data() {
      return data;
    },
    poll,
    /** When what stands was read, once the server has stopped answering; absent while it answers. */
    get staleAt() {
      return staleOf(cut, poll.status, data.settings?.at);
    },
  };
}
