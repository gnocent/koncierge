// What the tab Restarts reads while it is open: today, the answer of the server, the runs and the leaders away; at a date, the runs
// and what the absence cost, and no answer: nothing is judged for the past.
import { untrack } from 'svelte';
import { api, type BrokerImpact, type BrokerRuns, type ClusterMap, type ImpactMode, type LeadershipAway, type ReadyUnit, type RestartReady } from '../../../lib/api';
import { LIVE_MS, Poll } from '../../../lib/poll.svelte';
import { noneRead, staleOf } from '../read';

export interface RestartData {
  ready?: RestartReady;
  runs?: BrokerRuns;
  away?: LeadershipAway;
  impact?: BrokerImpact;
  /** Where each broker stands; read today only. */
  map?: ClusterMap;
  /** The threshold of the shipped rule `broker_restarts`. */
  limit?: number;
}

export function restartData(ask: () => { cluster: string; id: number; at: number | undefined; unit: ReadyUnit | null; mode?: ImpactMode }) {
  let data = $state.raw<RestartData>({});
  // The last reading was cut off or refused: what stands is that of the one before.
  let cut = $state(false);
  const poll = new Poll();
  const key = $derived(JSON.stringify(ask()));
  $effect(() => {
    void key;
    const { cluster, id, at, unit, mode } = untrack(ask);
    untrack(() => {
      data = {};
      cut = false;
      const asked = key;
      poll.reset();
      poll.start(
        async (signal) => {
          // One reading that fails does not hide the others; the first failure is still said by the poll.
          // The rules only add a threshold: not read, nothing fails.
          const rules = api.rulesView(cluster, undefined, signal).then((v) => v.thresholds.find((x) => x.name === 'broker_restarts')?.value, () => undefined);
          const [ready, runs, away, impact, map] = await Promise.allSettled([
            at === undefined && unit ? api.restartReady(cluster, unit, signal, { wider: true, others: true, topics: true }) : undefined,
            api.brokerRuns(cluster, id, at, signal),
            at === undefined ? api.leadershipAway(cluster, signal) : undefined,
            // Today too: the server says what an absence did when the broker is not there.
            api.brokerImpact(cluster, id, mode, at, signal),
            at === undefined ? api.map(cluster, undefined, signal) : undefined,
          ]);
          const limit = await rules;
          if (signal.aborted) {
            if (asked === key) cut = true;
            return;
          }
          // Every reading refused: the last one stays.
          cut = noneRead([ready, runs, away, impact, map]);
          if (cut) throw [ready, runs, away, impact, map].find((r) => r.status === 'rejected')!.reason;
          const got = <T,>(r: PromiseSettledResult<T>): T | undefined => (r.status === 'fulfilled' ? r.value : undefined);
          data = { ready: got(ready), runs: got(runs), away: got(away), impact: got(impact), map: got(map), limit };
          const failed = [ready, runs, away, impact, map].find((r) => r.status === 'rejected');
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
      return staleOf(cut, poll.status, data.ready?.at ?? data.runs?.at);
    },
  };
}
