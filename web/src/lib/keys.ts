// One press of Escape closes one thing, the nearest. What closes something over a screen registers here: it is heard from the
// window in the capture phase, before any screen, and the press it takes reaches nothing else.
import { menuOuvert } from './menu.ts';

/** The nearest first: the bubble under the pointer, then a panel or a dialog, then the band of time unfolded at the foot. */
export const BUBBLE = 0;
export const PANEL = 1;
export const BAND = 2;

/** Closes what it holds and says so; false when it has nothing to close. */
type Closer = (e: KeyboardEvent) => boolean;
const closers: Set<Closer>[] = [new Set(), new Set(), new Set()];

/** Gives the press to the nearest thing that is open, the last registered first among equals. */
export function closeNearest(e: KeyboardEvent, tiers: Iterable<Closer>[]): boolean {
  if (e.key !== 'Escape' || e.defaultPrevented) return false;
  for (const tier of tiers) {
    for (const close of [...tier].reverse()) {
      if (!close(e)) continue;
      e.preventDefault();
      e.stopPropagation();
      return true;
    }
  }
  return false;
}

/** For an `$effect`: registers, and gives back what takes it off. */
export function onEscape(tier: number, close: Closer): () => void {
  closers[tier].add(close);
  return () => void closers[tier].delete(close);
}

/** A held Enter or Space repeats; on a thing of a drawing it would choose it and then narrow the view. Native controls keep theirs. */
export const heldDown = (key: string, repeat: boolean, drawn: boolean): boolean => repeat && drawn && (key === 'Enter' || key === ' ');

if (typeof window !== 'undefined') {
  addEventListener('keydown', (e) => e.key === 'Escape' && !menuOuvert() && closeNearest(e, closers), true);
  addEventListener(
    'keydown',
    (e) => {
      const on = e.target as Element;
      // A thing of a drawing: anything of an SVG, or a row that plays the button.
      if (!heldDown(e.key, e.repeat, on instanceof SVGElement || on.getAttribute?.('role') === 'button')) return;
      e.preventDefault();
      e.stopPropagation();
    },
    true,
  );
}
