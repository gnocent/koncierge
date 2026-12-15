// The contract between the frame of the thread (`Fil.svelte`) and its lanes (`Lane*.svelte`).
// The frame owns the time: the window, the width of the plot, the cursor, the marks and the axis of hours. A lane is a block
// stacked under the previous one: a label on the left (`--fil-left`), its own <svg> of `width` px in the middle, the present
// state on the right (`--fil-right`). The cursor and the marks are drawn once by the frame, over all the lanes.
// Every lane lays itself out on the same grid, `grid-template-columns: var(--fil-left) auto var(--fil-right)`: a lane that
// leaves it shifts its plot off the shared axis.
import { getContext, setContext } from 'svelte';
import type { Win } from '../../lib/fil';

/** One line a lane says in the shared bubble, at the column under the cursor. */
export interface FilReading {
  label: string;
  value: string;
  tone?: '' | 'ok' | 'warn' | 'bad';
}

/** What a lane registers with the frame: the bubble lists the lanes by `order`, top to bottom. */
export interface FilLane {
  id: string;
  /** Rank of the lane on screen (0 by default): a lane built late still reads at its place. */
  order?: number;
  /** What the lane reads at a column; an empty list when it has no measure there. */
  at: (col: number) => FilReading[];
}

/** Read by the lanes; `win`, `width` and `cursor` are live getters (read them in a `$derived`). */
export interface FilContext {
  readonly win: Win;
  /** Width of the plot in px (the same for every lane). */
  readonly width: number;
  /** The column under the cursor; null when the pointer is away and no column is pinned. */
  readonly cursor: number | null;
  /** The x of the centre of a column in the plot. */
  x(col: number): number;
  /** Called by a lane while it is built; returns what takes it out. */
  register(lane: FilLane): () => void;
}

const KEY = Symbol('fil');
export const provideFil = (c: FilContext) => setContext(KEY, c);
export const useFil = (): FilContext => getContext<FilContext>(KEY);
