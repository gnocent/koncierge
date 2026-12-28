// The unit of the screen on view, chosen at the foot (`frame/UnitFoot`): a screen says which ones it takes, the choice stays in the address
// (`unit`, absent for the first one).
import { SvelteMap } from 'svelte/reactivity';

export interface UnitSays {
  /** The units, the default one first: its `value` is never written in the address. `text` completes « En … ». */
  options: { value: string; text: string }[];
  /** The one in view. */
  value: string;
}

const units = new SvelteMap<symbol, UnitSays>();

export const unitFoot = {
  /** Records the screen; the function returned takes it away. */
  declare(says: UnitSays): () => void {
    const id = Symbol();
    units.set(id, says);
    return () => units.delete(id);
  },
  /** The last one recorded: a screen that opens is there before the one it replaces has gone. */
  get on(): UnitSays | null {
    return [...units.values()].at(-1) ?? null;
  },
};
