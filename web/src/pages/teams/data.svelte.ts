// What the Teams screen reads: the teams of the cluster with their objects, at the pace of the collection.
import { api } from '../../lib/api';
import type { Teams } from '../../lib/api/flow';
import { clusters } from '../../lib/clusters.svelte';
import { Poll } from '../../lib/poll.svelte';
import { dayBefore } from './top';

export class TeamsData {
  readonly poll = new Poll();
  data = $state.raw<Teams | null>(null);
  /** The same figures a day earlier, read once; null when there is no capture of then. */
  before = $state.raw<Teams | null>(null);

  /** Returns what stops the readings. A past date is read once. */
  start(cluster: string, at: number | undefined, register: (p: Poll) => void): () => void {
    this.data = null;
    this.before = null;
    let asked = false;
    register(this.poll);
    this.poll.start(async (signal) => {
      const r = await api.teams(cluster, at, signal, true);
      if (signal.aborted) return;
      this.data = r;
      if (asked) return;
      // The list of clusters says how far the history goes: waited for, so that yesterday does not hang on the next reading.
      if (!clusters.loaded) await clusters.load();
      const from = clusters.byId(cluster)?.history_from;
      // Not known (no capture): asking would only be a 404. A live screen tries again.
      if (from === undefined || signal.aborted) return;
      asked = true;
      const then = dayBefore(at ?? r.at, from);
      if (then === undefined) return;
      // Not awaited: the screen does not wait for yesterday.
      api.teams(cluster, then * 1000, signal).then(
        (b) => !signal.aborted && (this.before = b),
        () => {},
      );
    }, at === undefined);
    return () => this.poll.stop();
  }
}
