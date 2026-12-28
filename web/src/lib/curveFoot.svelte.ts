// The curves on screen, for the control of the foot (« Comparer à ») : each one says here what it cannot show, so that the control
// offers a setting as soon as one curve takes it. The settings themselves stay in the address (`cmp`, `usual`, `marks`).
// A screen drawn whole from one reading (the flow) has no curve to shift: it says instead that it can be read against an older date (`vs`).
import { SvelteMap } from 'svelte/reactivity';
import { COMPARES, type Compare, type Off } from './curveCompare.ts';
import type { NoBand } from './usualBand.ts';

/** Why a curve cannot be compared at a shift: what is known before reading, or a reading that came back empty. */
export type Why = Off | 'absent';

/** What a mounted curve says of itself. */
export interface CurveSays {
  off: Partial<Record<Compare, Why>>;
  habituel: boolean;
  /** Why it takes no usual band, when `habituel` is false. */
  sansHabituel?: NoBand | 'absent';
  /** Its page reads the marks of the chronicle for it. */
  reperes?: boolean;
}

const curves = new SvelteMap<symbol, CurveSays>();

export const curveFoot = {
  /** Records a curve, or replaces what it said; the function returned takes it away. */
  inscrire(id: symbol, dit: CurveSays): () => void {
    curves.set(id, dit);
    return () => {
      if (curves.get(id) === dit) curves.delete(id);
    };
  },
  /** At least one curve is on screen. */
  get any(): boolean {
    return curves.size > 0;
  },
  /** At least one curve takes the usual band. */
  get habituel(): boolean {
    return [...curves.values()].some((c) => c.habituel);
  },
  /** Why no curve takes the band: the reason of one that keeps a usual, if any, rather than of a series that keeps none. */
  get sansHabituel(): NoBand | 'absent' | undefined {
    if (this.habituel) return undefined;
    const why = [...curves.values()].map((c) => c.sansHabituel);
    return why.find((w) => w !== 'kind') ?? why[0];
  },
  /** At least one curve draws marks. */
  get reperes(): boolean {
    return [...curves.values()].some((c) => c.reperes);
  },
  /** The shifts that every curve refuses, each with the reason of the first. */
  get off(): Partial<Record<Compare, Why>> {
    const all = [...curves.values()];
    return Object.fromEntries(COMPARES.flatMap((c) => (all.length && all.every((x) => x.off[c]) ? [[c, all[0].off[c]]] : [])));
  },
};

/** What a screen that is read against an older date says of itself. */
export interface DatedSays {
  /** The newer side, ms: the date shown, or the last slice that is finished. */
  recent: () => number;
  /** Reads both sides again. */
  reload?: () => void;
}

const dated = new SvelteMap<symbol, DatedSays>();

export const dateFoot = {
  /** Records the screen; the function returned takes it away. */
  declare(says: DatedSays): () => void {
    const id = Symbol();
    dated.set(id, says);
    return () => dated.delete(id);
  },
  /** The last one recorded: a screen that opens is there before the one it replaces has gone. */
  get on(): DatedSays | null {
    return [...dated.values()].at(-1) ?? null;
  },
};
