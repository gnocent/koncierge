// The two readings of the list of consumer groups: the board at the pace of the collection, and its curves over the period of the foot
// once a minute. A filter or a period that changes keeps the old drawing until the new one; another cluster or date clears it.
import { untrack } from 'svelte';
import { api, type Board, type BoardCells, type BoardQuery } from '../../lib/api';
import { readPeriod } from '../../lib/groupRead';
import { LIVE_MS, Poll } from '../../lib/poll.svelte';

const CELLS_MS = 60_000;

export interface BoardSource {
  cluster: string;
  at: number | undefined;
  /** The period of the foot, as in the address. */
  win: string | null;
  /** The filters of the list and the axis (`by`); `size` is asked of the cells only. */
  query: BoardQuery;
}

export class BoardData {
  readonly poll = new Poll();
  #cells = new Poll();
  #read = $state.raw<{ key: string; board: Board; at: number; by: BoardQuery['by'] } | null>(null);
  #curves = $state.raw<{ key: string; cells: BoardCells } | null>(null);
  #key: () => string;

  /** Null before the first reading of this cluster at this date. */
  get board() { return this.#read?.key === this.#key() ? this.#read.board : null; }
  /** The axis of the `values` of the board: the old one until the new one is read. */
  get by() { return this.#read?.by; }
  get curves() { return this.#curves?.key === this.#key() ? this.#curves.cells : null; }
  /** ms, the clock of the browser when the board came: for the age of an answer, never for a date. */
  get readAt() { return this.#read?.at ?? 0; }

  /** `source` is an object of getters: each reading depends only on the fields it uses. */
  constructor(source: BoardSource) {
    const key = $derived(`${source.cluster}|${source.at}`);
    this.#key = () => key;
    $effect.pre(() => {
      void key;
      untrack(() => {
        this.poll.reset();
        this.#cells.reset();
      });
    });
    // A string: the reading starts again only when what it asks changes.
    const asked = $derived(JSON.stringify(source.query));
    $effect(() => {
      const [c, d, k, q] = [source.cluster, source.at, key, JSON.parse(asked) as BoardQuery];
      untrack(() => {
        this.poll.start(async (signal) => {
          const board = await api.groupsBoard(c, { ...q, by: q.by === 'size' ? undefined : q.by, at: d }, signal);
          if (!signal.aborted) this.#read = { key: k, board, at: Date.now(), by: q.by };
        }, d === undefined, LIVE_MS);
      });
      return () => this.poll.stop();
    });
    $effect(() => {
      const [c, d, w, k, q] = [source.cluster, source.at, source.win, key, JSON.parse(asked) as BoardQuery];
      untrack(() => {
        this.#cells.start(async (signal) => {
          const { from, to, cols } = readPeriod(w, d ?? Date.now());
          const cells = await api.groupsBoardCells(c, { ...q, by: q.by === 'size' ? 'size' : undefined, at: d, cols, from, to }, signal);
          if (!signal.aborted) this.#curves = { key: k, cells };
        }, d === undefined, CELLS_MS);
      });
      return () => this.#cells.stop();
    });
  }
}
