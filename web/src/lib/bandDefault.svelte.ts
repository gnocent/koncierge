// The period a screen opens on when the address says none (`win`): the time band reads it, and writes `win` only for another one.
import { SvelteMap } from 'svelte/reactivity';

const defaults = new SvelteMap<symbol, string>();

export const bandDefault = {
  /** Records the screen's own default (the id of a window of the band); the function returned takes it away. */
  declare(win: string): () => void {
    const id = Symbol();
    defaults.set(id, win);
    return () => defaults.delete(id);
  },
  /** The last one recorded; null when the screen keeps the default of the band. */
  get on(): string | null {
    return [...defaults.values()].at(-1) ?? null;
  },
};
