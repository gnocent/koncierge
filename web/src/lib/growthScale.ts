// The scale of the growth (v32 C3b), apart from lib/heat.ts so that it is pure (no preferences, no catalogue): it is tested outside the browser.
import type { Scale } from './heat';

const STEPS = 24;
const stop = (cls: string, at: number) => `var(--hm-${cls}) ${(at * 100).toFixed(1)}%`;

/**
 * The scale of a growth (bytes gained or lost in a column): symmetric, one for every row. Nothing is the neutral green, a gain climbs
 * to dark red (`bu*`), a fall to blue (`bd*`), both reaching their last step at `max`, the greatest figure drawn (a column of any row,
 * the folded row not counted: it would wash out the others). `text` writes a figure.
 */
export function growthScale(max: number, text: (v: number) => string): Scale {
  const step = (v: number) => Math.min(STEPS - 1, Math.floor((Math.abs(v) / max) * STEPS));
  const half = STEPS - 1;
  return {
    kind: 'growth',
    cls: (v) => (!(max > 0) || v === 0 ? 'bn' : v > 0 ? `bu${step(v)}` : `bd${step(v)}`),
    ticks: [
      { at: 1, text: `+ ${text(max)}` },
      { at: 0.5, text: '0' },
      { at: 0, text: `− ${text(max)}` },
    ],
    gradient: `linear-gradient(to top, ${[
      ...Array.from({ length: STEPS }, (_, k) => stop(`bd${half - k}`, (k / half) * 0.5)),
      ...Array.from({ length: STEPS }, (_, k) => stop(`bu${k}`, 0.5 + (k / half) * 0.5)),
    ].join(', ')})`,
  };
}

/** The greatest figure, in absolute value, of the cells of the rows (0 when there is none). */
export const maxAbs = (rows: ((number | null)[] | null | undefined)[]): number =>
  rows.reduce((m, r) => (r ?? []).reduce((n: number, v) => (v === null || v === undefined ? n : Math.max(n, Math.abs(v))), m), 0);

/** A signed figure, «+ 212 GiB», «− 90 GiB»: the sign and a space, then the figure of `text` on the absolute value. */
export const signed = (n: number, text: (v: number) => string): string => (n === 0 ? text(0) : `${n > 0 ? '+' : '−'} ${text(Math.abs(n))}`);

