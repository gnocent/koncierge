// The columns of a period and the steps of a delay, shared by the heatmaps and the micro-curves. Pure: nothing here imports
// anything but types, so that it is tested outside the browser (e2e/communs-heat.spec.ts).

/** The periods of the screens: a window of the band (components/TimeBand.svelte). */
export type PeriodWindow = '1h' | '6h' | '24h' | '7d' | '15d';

const MIN = 60;
const HOUR = 3600;

/** The columns of a grid: how many, and the seconds of each. */
export interface Columns {
  cols: number;
  /** Seconds of a column. */
  step: number;
}

// The one table of the columns by period: the window is cut into cols × step seconds.
const COLUMNS: Record<PeriodWindow, Columns> = {
  '1h': { cols: 12, step: 5 * MIN },
  '6h': { cols: 72, step: 5 * MIN },
  '24h': { cols: 96, step: 15 * MIN },
  '7d': { cols: 84, step: 2 * HOUR },
  '15d': { cols: 90, step: 4 * HOUR },
};

/** The columns of a period; the 24 h of the default window when it is not one of them. */
export const periodColumns = (win: string | null | undefined): Columns => COLUMNS[win as PeriodWindow] ?? COLUMNS['24h'];

/** The steps of the scale of a delay, in seconds: 0, 1 min, 5 min, then 15 min and more. */
export const DELAY_STEPS = [0, MIN, 5 * MIN, 15 * MIN] as const;

/**
 * A span of the time axis of a heatmap or a curve that a screen marks: an incident, a deployment, a pause. `from` and `to` are
 * Unix seconds; `open` is a span that is not over: it runs up to now (the end of the grid or of the curve), is hatched, and has no
 * `to`. A span that is over has one. `href` is where the badge leads.
 */
export interface Band {
  from: number;
  to?: number;
  open?: boolean;
  title: string;
  href?: string;
}
