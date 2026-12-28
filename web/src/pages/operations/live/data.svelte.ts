// The reading of In progress: the one route of the live work, every 5 s while something runs, at the pace of the collection otherwise.
// It is read at the present only. The last reading stays while the next is read; it is cleared when the cluster changes.
import { untrack } from 'svelte';
import { api } from '../../../lib/api';
import type { OperationDetail, OperationsLive, OperationState } from '../../../lib/api/operations';
import { LIVE_MS, Poll } from '../../../lib/poll.svelte';
import { asRead, busy } from './top';

const FOLLOW_MS = 5_000;

export interface LiveSource {
  cluster: string;
  at: number | undefined;
  /** The operation the address asks for. */
  op: number | undefined;
}

export class LiveData {
  poll = new Poll();
  #got = $state.raw<{ cluster: string; live: OperationsLive; readAt: number } | null>(null);
  #op = $state.raw<{ cluster: string; id: number; detail: OperationDetail } | null>(null);
  #source: LiveSource;

  /** The last reading of this cluster, null until there is one. */
  get live(): OperationsLive | null {
    return this.#shown;
  }

  #shown = $derived.by(() => (this.#got?.cluster === this.#source.cluster ? asRead(this.#got.live, this.poll.status === 'failed') : null));

  /** When it was read (ms): the « now » of the drawing. */
  get readAt(): number {
    return this.#got?.readAt ?? 0;
  }

  /** The state of the operation asked for, once read: one that is over is read in the history. */
  get opState(): OperationState | undefined {
    const { cluster, op } = this.#source;
    if (op === undefined) return undefined;
    const front = this.live?.operation;
    if (front?.operation.id === op) return front.state;
    return this.other?.state;
  }

  /** The operation asked for that is not the one in front, once read. */
  get other(): OperationDetail | undefined {
    const { cluster, op } = this.#source;
    return this.#op?.cluster === cluster && this.#op.id === op ? this.#op.detail : undefined;
  }

  constructor(source: LiveSource) {
    this.#source = source;
    const present = $derived(source.at === undefined);
    $effect.pre(() => {
      void source.cluster;
      untrack(() => this.poll.reset());
    });
    $effect(() => {
      const [c, on] = [source.cluster, present];
      return untrack(() => {
        if (!on) return;
        this.poll.start(
          async (signal) => {
            const live = await api.operationsLive(c, signal);
            if (!signal.aborted) this.#got = { cluster: c, live, readAt: Date.now() };
          },
          true,
          () => (this.live && busy(this.live) ? FOLLOW_MS : LIVE_MS),
        );
        return () => this.poll.stop();
      });
    });
    // An operation asked for that is not the one in front is read again with each reading of the live work: a gesture changes it.
    const other = $derived(source.op !== undefined && this.live !== null && this.live.operation?.operation.id !== source.op ? source.op : undefined);
    $effect(() => {
      const [c, id] = [source.cluster, other];
      void this.#got?.readAt;
      if (id === undefined) return;
      const ctrl = new AbortController();
      api.operation(c, id, ctrl.signal).then(
        (d) => {
          if (!ctrl.signal.aborted) this.#op = { cluster: c, id, detail: d };
        },
        // Unknown or unreadable: the address stands, the screen says what it has.
        () => {},
      );
      return () => ctrl.abort();
    });
  }
}
