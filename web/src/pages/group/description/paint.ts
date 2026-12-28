// The colour of a rack in the drawing of the Description tab: that of the broker that serves, the same on its lane, chips and ribbons.
import { rackPaint } from '../../../lib/groupDraw.ts';

export const paint = (rack: string | null, racks: readonly string[]): string => rackPaint(rack, racks);

/** The suffix of the gradients of a rack (`gt-rack*` of `DrawDefs`): the fourth and beyond, and an unknown one, are slate. */
export function rackKey(rack: string | null, racks: readonly string[]): string {
  const i = rack ? racks.indexOf(rack) : -1;
  return i >= 0 && i < 3 ? String(i) : 'n';
}
