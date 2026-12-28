// The drawing of a block of the form calendar (one row per day, one cell per local hour), from what the server answers and the size
// of the body of the block. Pure: no DOM, no clock, no zone of the machine (the days are dates of the server, read as plain dates).
import type { DashboardCalendar } from './api/dashboard';

/** The levels of the colour ramp: a cell takes the nearest one (a gradient each, in the component). */
export const LEVELS = 8;

const LABEL_W = 56; // the days column
const HEAD = 16; // the hours row
const FOOT = 20; // the legend
const FIG = 60; // the room of a figure of the legend, beside the ramp
const PAD_R = 4;
const GAP = 1;
const DAY_MIN_PITCH = 14; // two day labels need this much height between them
const HOUR_MIN_PITCH = 24; // two hour labels need this much width between them
const DAY_STEPS = [1, 2, 3, 5, 7];
const HOUR_STEPS = [1, 2, 3, 4, 6, 12];

export type CalendarSize = { w: number; h: number };

export type CalendarOptions = {
  /** The text of a day label, from its date ("2026-10-25") and its weekday (0 = Sunday). Default: the day of the month. */
  dayLabel?: (date: string, weekday: number) => string;
};

export type CalendarCell = {
  row: number;
  hour: number;
  x: number;
  y: number;
  w: number;
  h: number;
  /** Null: no measure (hatched). */
  value: number | null;
  /** 0 to LEVELS - 1 from the minimum to the maximum; null without a measure. */
  level: number | null;
};

export type CalendarDay = {
  date: string;
  /** 0 = Sunday. */
  weekday: number;
  weekend: boolean;
  label: string;
  /** Whether the label is written (one row in `step` when the rows are tight; the last, today, always). */
  show: boolean;
  /** The middle of the row. */
  y: number;
};

export type CalendarLayout = {
  cells: CalendarCell[];
  days: CalendarDay[];
  /** The hours written above the columns: the x of their centre. */
  hours: { hour: number; x: number }[];
  /** The legend: a ramp from the minimum to the maximum, and the two figures. Null without a measure. */
  legend: { x: number; y: number; w: number; h: number; min: number; max: number } | null;
  /** The box of all the cells. */
  grid: { x: number; y: number; w: number; h: number };
  /** The count of cells with a measure. */
  measured: number;
  /** No row, or no measure at all: the empty phrase. */
  empty: boolean;
};

/** The weekday (0 = Sunday) of a date "2006-01-02", read as a plain date: no zone enters. */
export function weekdayOf(date: string): number {
  const [y, m, d] = date.split('-').map(Number);
  return new Date(Date.UTC(y, m - 1, d)).getUTCDay();
}

/** The level of a value on the ramp; the middle one when every measure is equal. */
export function levelOf(v: number, min: number, max: number): number {
  if (!(max > min)) return Math.floor((LEVELS - 1) / 2);
  return Math.min(LEVELS - 1, Math.max(0, Math.round(((v - min) / (max - min)) * (LEVELS - 1))));
}

/** The clock of the server ("UTC+2"), said when the reader has another one at the start of the window; undefined when they agree.
 *  `readerMin` is the offset of the reader in minutes at a unix second. */
export function serverClock(data: DashboardCalendar | undefined, readerMin: (s: number) => number): string | undefined {
  if (!data?.days.length) return undefined;
  const [y, m, d] = data.days[0].split('-').map(Number);
  const min = Math.round((Date.UTC(y, m - 1, d) / 1000 - data.from) / 60);
  if (min === readerMin(data.from)) return undefined;
  const a = Math.abs(min);
  const rest = a % 60 ? `:${String(a % 60).padStart(2, '0')}` : '';
  return `UTC${min < 0 ? '−' : '+'}${Math.floor(a / 60)}${rest}`;
}

const stepFor = (steps: number[], pitch: number, need: number) => steps.find((s) => s * pitch >= need) ?? steps[steps.length - 1];

export function layoutCalendar(data: DashboardCalendar | undefined, size: CalendarSize, opts: CalendarOptions = {}): CalendarLayout {
  const rows = data?.days.length ?? 0;
  const none = { x: 0, y: 0, w: 0, h: 0 };
  const values: number[] = [];
  for (const r of data?.hours ?? []) for (const v of r) if (v !== null && v !== undefined) values.push(v);
  if (!data || rows === 0 || values.length === 0) {
    return { cells: [], days: [], hours: [], legend: null, grid: none, measured: 0, empty: true };
  }
  const min = Math.min(...values);
  const max = Math.max(...values);
  const gx = LABEL_W;
  const gy = HEAD;
  const gw = Math.max(24, size.w - LABEL_W - PAD_R);
  const gh = Math.max(rows, size.h - HEAD - FOOT);
  const cw = gw / 24;
  const rh = gh / rows;
  const cells: CalendarCell[] = [];
  data.hours.forEach((r, row) => {
    r.forEach((v, hour) => {
      const value = v === null || v === undefined ? null : v;
      cells.push({ row, hour, x: gx + hour * cw, y: gy + row * rh, w: Math.max(1, cw - GAP), h: Math.max(1, rh - GAP), value, level: value === null ? null : levelOf(value, min, max) });
    });
  });
  const label = opts.dayLabel ?? ((date: string) => String(Number(date.slice(8, 10))));
  const dayStep = stepFor(DAY_STEPS, rh, DAY_MIN_PITCH);
  const days = data.days.map((date, i) => {
    const weekday = weekdayOf(date);
    return { date, weekday, weekend: weekday === 0 || weekday === 6, label: label(date, weekday), show: (rows - 1 - i) % dayStep === 0, y: gy + i * rh + rh / 2 };
  });
  const hourStep = stepFor(HOUR_STEPS, cw, HOUR_MIN_PITCH);
  const hours: { hour: number; x: number }[] = [];
  for (let h = 0; h < 24; h += hourStep) hours.push({ hour: h, x: gx + h * cw + cw / 2 });
  // The ramp leaves FIG on each side for the two figures (« 999,9 MiB » at 12 px), so neither goes out of the drawing.
  const lw = Math.max(24, Math.min(gw - 2 * FIG, 240));
  return {
    cells,
    days,
    hours,
    legend: { x: gx + (gw - lw) / 2, y: gy + gh + 8, w: lw, h: 8, min, max },
    grid: { x: gx, y: gy, w: gw, h: gh },
    measured: values.length,
    empty: false,
  };
}
