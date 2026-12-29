// What the axis Lots reads: GET batching, again every ten seconds. Read live only: the counters are in memory, a past date has none. A route that does
// not answer is the same as a cluster that is not measured, and the axis says « non mesurés ».
import { untrack } from 'svelte';
import { writesApi } from '../../../lib/api/writes';
import { Poll } from '../../../lib/poll.svelte';
import type { Batching, BatchState, BatchTopic } from '../../../lib/api/writes';
import { t } from '../../../lib/i18n';
import { littleCount, measuredTopics, regrouped } from './batches';

export class BatchesData {
  poll = new Poll();
  /** undefined: not read yet; null: no answer. */
  #got = $state.raw<{ key: string; got: Batching | null } | null>(null);
  #key: () => string;
  /** A reading failed since the last answer: the one drawn is older than it looks. */
  #failed = $state(false);

  /** `keep`: the topics of the filter of the screen; absent, all of them. */
  #keep: () => ((name: string) => boolean) | undefined;

  constructor(source: { cluster: string; at: number | undefined; keep?: ((name: string) => boolean) | undefined }) {
    this.#keep = () => source.keep;
    this.#key = () => `${source.cluster}|${source.at}`;
    $effect(() => {
      const k = this.#key();
      return untrack(() => {
        if (source.at !== undefined) {
          this.#failed = false;
          this.#got = { key: k, got: null };
          return;
        }
        const c = source.cluster;
        this.poll.start(async (signal) => {
          let got: Batching | null = null;
          try {
            got = await writesApi.batching(c, undefined, signal);
          } catch {
            if (signal.aborted) return;
          }
          if (signal.aborted) return;
          // A reading that fails after one that came keeps that one: the axis is not left for a hiccup.
          if (got === null && this.#got?.key === k && this.#got.got) {
            this.#failed = true;
            return;
          }
          this.#failed = false;
          this.#got = { key: k, got };
        }, true);
        return () => this.poll.stop();
      });
    });
  }

  /** Whether the reading of this cluster and this date has come. */
  get read(): boolean {
    return this.#got?.key === this.#key();
  }
  get batching(): Batching | null {
    return this.read ? (this.#got?.got ?? null) : null;
  }
  get measured(): boolean {
    return !!this.batching?.measured;
  }
  get pending(): boolean {
    return !this.read;
  }
  #only(list: BatchTopic[]): BatchTopic[] {
    const keep = this.#keep();
    return keep ? list.filter((x) => keep(x.topic)) : list;
  }
  get toRegroup(): BatchTopic[] {
    return this.batching && this.measured ? this.#only(regrouped(this.batching)) : [];
  }
  get all(): BatchTopic[] {
    return this.batching && this.measured ? this.#only(measuredTopics(this.batching)) : [];
  }
  /** When the reading drawn was taken (ms), from the first failure of a reading until the next answer; else undefined. */
  get stale(): number | undefined {
    return this.#failed && this.batching ? this.batching.at : undefined;
  }
  /** Whether a filter of the screen narrows the topics. */
  get filtered(): boolean {
    return !!this.#keep();
  }
  /**
   * What the lots say when none is to regroup: the state of the cluster, or of the topics filtered when a filter is set (little, else few, else full).
   * A server that gives no state says full.
   */
  get nothing(): BatchState {
    const b = this.batching;
    if (!b) return 'full';
    const states = this.filtered ? this.all.map((x) => x.state) : [b.state];
    return states.includes('little') ? 'little' : states.includes('few') ? 'few' : 'full';
  }
  /** How many topics judged would gain too little: of the filtered list when a filter is set, else the totals of the server. */
  get little(): number {
    const b = this.batching;
    if (!b) return 0;
    return this.#keep() ? this.all.filter((x) => !x.regroup && x.target_lots !== undefined).length : littleCount(b);
  }
  /** The one topic chosen on the axis, the same for the drawing, the table, the right column and the advice (the address is not rewritten). */
  chosen(name: string | undefined, table: boolean): { name: string | undefined; topic: BatchTopic | undefined } {
    const inAll = this.all.find((x) => x.topic === name);
    const first = this.toRegroup[0];
    const topic = table ? (inAll ?? first) : (this.toRegroup.find((x) => x.topic === name) ?? first ?? inAll);
    return { name: topic?.topic, topic };
  }
  /** « 2 sur 12 »: the topics to regroup out of those judged. */
  get tag(): string | undefined {
    const b = this.batching;
    return b?.measured && b.judged ? t('tboard.axis.of', { n: b.regroup ?? 0, total: b.judged }) : undefined;
  }
}
