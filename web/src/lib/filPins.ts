// The named markers of a thread (a rebalance of a group, later a restart of a broker): a thin vertical line at the hour of the event and
// its short name at the head of the thread. Two markers too close to carry both names: the second folds into a notch (no name, a bubble).
import type { Win } from './fil';

/** An event to mark: its date (ms), its short name, and what the bubble of a notch says. */
export interface Pin {
  at: number;
  label: string;
  title?: string;
}

export interface PlacedPin {
  key: string;
  x: number;
  label: string;
  title: string;
  /** Folded: drawn as a notch, its name only in the bubble. */
  notch: boolean;
  /** The name ends at the line instead of starting at it (near the right edge). */
  flip: boolean;
}

/** Width taken by a name at 11 px, with its gap (an estimate: the names are short and the fold errs on the safe side). */
export const pinWidth = (label: string): number => label.length * 7 + 12;

/** The pins inside the window, placed from the left; a name that would run into the previous one (folds; near the right edge the name turns to the left of its line. */
export function placePins(pins: readonly Pin[], win: Win, width: number): PlacedPin[] {
  const span = win.cols * win.step;
  if (width <= 0 || span <= 0) return [];
  const from = win.from * 1000;
  const to = (win.from + span) * 1000;
  const inside = pins.filter((p) => p.at >= from && p.at <= to).sort((a, b) => a.at - b.at);
  let free = 0;
  return inside.map((p, i) => {
    const x = ((p.at / 1000 - win.from) / span) * width;
    const w = pinWidth(p.label);
    const flip = x + w > width;
    const [lo, hi] = flip ? [x - w, x] : [x, x + w];
    const notch = lo < free || lo < 0;
    if (!notch) free = hi;
    return { key: `${p.at}/${i}`, x, label: p.label, title: p.title ?? p.label, notch, flip };
  });
}
