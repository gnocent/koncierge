// The scales and the dates of the heatmaps (components/Heat.svelte): a cell is a value in an hour, its colour a step
// of a scale that the legend writes in numbers. Nothing here draws.
import { bytes, duration, num, tz } from './format';
import { t } from './i18n';
import { lagSeconds } from './lagtime';
import { DELAY_STEPS } from './period';
import { prefs } from './prefs.svelte';
import { rowClassifier } from './heatRow';

/** The scales of the colours; the palettes are in heat-palette.css (--hm-a0 … --hm-a39, --hm-bn, --hm-bu0 … --hm-bd23). */
export type ScaleKind = 'excess' | 'cruise' | 'growth';

/** A label of the legend, at `at` of the bar (0 the bottom, 1 the top). */
export interface Tick {
  at: number;
  text: string;
  /** The label on one line where the legend is a thin column (a block of the dashboard); `text` then goes to the bubble. */
  short?: string;
  /** The threshold of a group that this label stands for: tinted like the colour it sits on. */
  tone?: 'warn' | 'bad';
}

/**
 * What a grid colours its cells with. `excess` (A): an excess is a problem, green at nothing then yellow, orange and red;
 * the cells of every row share the same thresholds. `cruise` (B): the cruising rate, a pale green around the median,
 * yellow to dark red above it, teal to blue under it.
 */
export interface Scale {
  kind: ScaleKind;
  /** The class of a value: `a0`…`a39` (A), `bn`, `bu0`…`bu23`, `bd0`…`bd23` (B); the colour is `var(--hm-<class>)`. */
  cls: (v: number) => string;
  ticks: Tick[];
  /** The gradient of the bar of the legend, from the bottom. */
  gradient: string;
}

const STEPS_A = 40;
const STEPS_B = 24;

const stop = (cls: string, at: number) => `var(--hm-${cls}) ${(at * 100).toFixed(1)}%`;
const gradient = (stops: string[]) => `linear-gradient(to top, ${stops.join(', ')})`;
/** The class of the step of the scale A that a position of 0 to 1 falls in, `top` the last step it may give. */
const stepA = (pos: number, top = STEPS_A - 1) => `a${Math.min(top, Math.max(0, Math.floor(pos * STEPS_A)))}`;
const GRADIENT_A = gradient(Array.from({ length: STEPS_A }, (_, i) => stop(`a${i}`, i / (STEPS_A - 1))));

/**
 * The scale A of the lag of a partition, in messages. With the thresholds of the group (what a delay of its warn and bad
 * duration makes in messages at the speed it reads), the colour goes from green at 0 to yellow at the first, then to red at
 * the second and above, the same for every row. Without them (the group read nothing) there is no amber and no red: only
 * the greens, by decades.
 */
export function lagScale(th: { warn: number; bad: number } | null): Scale {
  if (!th || !(th.warn > 0)) {
    const pos = (v: number) => (v <= 0 ? 0 : Math.min(0.25, 0.05 + 0.05 * Math.log10(v)));
    return {
      kind: 'excess',
      cls: (v) => stepA(pos(v)),
      ticks: [{ at: 0, text: '0' }, { at: 0.25, text: `≥ ${num(10_000)}` }],
      gradient: gradient(Array.from({ length: 11 }, (_, i) => stop(`a${i}`, (i / 10) * 0.25))),
    };
  }
  return thresholdScale(th.warn, th.bad, t('heat.lag.warnMark', { n: num(th.warn) }), t('heat.lag.badMark', { n: num(th.bad) }));
}

/** The scale A between two thresholds: green at 0, yellow at `warn`, red at `bad` and above, the same for every row. */
function thresholdScale(warn: number, bad: number, warnText: string, badText: string): Scale {
  const pos = (v: number) => (v <= 0 ? 0 : v >= bad ? 1 : v <= warn ? (0.5 * v) / warn : 0.5 + (0.5 * (v - warn)) / (bad - warn));
  return {
    kind: 'excess',
    // The last step, a39, is the alert threshold and above: under it the scale stops at a38.
    cls: (v) => (v >= bad ? `a${STEPS_A - 1}` : stepA(pos(v), STEPS_A - 2)),
    ticks: [
      { at: 0, text: '0' },
      { at: 0.5, text: warnText, tone: 'warn' },
      { at: 1, text: badText, tone: 'bad' },
    ],
    gradient: GRADIENT_A,
  };
}

/**
 * The scale A of a delay in time, for a row of messages that `rateRef` (messages a second) turns into seconds: green at 0, then
 * through the steps of DELAY_STEPS (1 min, 5 min, 15 min and more) to the last step. The conversion is `lagSeconds` (lib/lagtime.ts).
 * Contract: `rateRef` must be positive. Without a rate there is nothing to convert, so the caller does not ask for this scale: its
 * row has `cells: null` and a `na` word (HeatRow). A rate that is not positive gets the plain scale of «0» (`zeroScale()`), which
 * colours nothing wrongly when the caller has followed the contract, and never breaks the page.
 */
export function delayScale(rateRef: number): Scale {
  if (!(rateRef > 0)) return zeroScale();
  const last = DELAY_STEPS.length - 1;
  const pos = (v: number) => {
    const s = lagSeconds(v, rateRef) ?? 0;
    if (s <= 0) return 0;
    if (s >= DELAY_STEPS[last]) return 1;
    const k = DELAY_STEPS.findIndex((x, i) => i < last && s < DELAY_STEPS[i + 1]);
    return (k + (s - DELAY_STEPS[k]) / (DELAY_STEPS[k + 1] - DELAY_STEPS[k])) / last;
  };
  return {
    kind: 'excess',
    cls: (v) => (pos(v) >= 1 ? `a${STEPS_A - 1}` : stepA(pos(v), STEPS_A - 2)),
    ticks: DELAY_STEPS.map((s, i) => ({ at: i / last, text: i === 0 ? '0' : i === last ? t('heat.delay.top', { d: duration(s * 1000) }) : duration(s * 1000) })),
    gradient: GRADIENT_A,
  };
}

/** The scale A of a ratio of 0 to 1 that is judged by two thresholds (disk, CPU, RAM): the labels are in percent. */
export function percentScale({ warn, bad }: { warn: number; bad: number }): Scale {
  const pc = (v: number) => `${num(Math.round(v * 100))} %`;
  return thresholdScale(warn, bad, t('heat.percent.warnMark', { n: pc(warn) }), t('heat.percent.badMark', { n: pc(bad) }));
}

/** A group that was up to date at every hour: one green, and «0». */
export const zeroScale = (): Scale => ({ kind: 'excess', cls: () => 'a0', ticks: [{ at: 0, text: '0' }], gradient: 'var(--hm-a0)' });

/** The scale B is read from −50 % (the bottom of the bar) to +100 % (the top) of the median; ±10 % of it is the neutral green. */
const LOW = 0.5;
const HIGH = 1;
const NEUTRAL = 0.1;
const barAt = (d: number) => (d + LOW) / (LOW + HIGH);

const GRADIENT_B = gradient([
  ...Array.from({ length: STEPS_B }, (_, k) => stop(`bd${STEPS_B - 1 - k}`, barAt(-(NEUTRAL + ((LOW - NEUTRAL) * (STEPS_B - 1 - k)) / (STEPS_B - 1))))),
  stop('bn', barAt(-NEUTRAL)),
  stop('bn', barAt(NEUTRAL)),
  ...Array.from({ length: STEPS_B }, (_, k) => stop(`bu${k}`, barAt(NEUTRAL + ((HIGH - NEUTRAL) * k) / (STEPS_B - 1)))),
]);

/**
 * The scale B around `median`, the value that the rows are the usual of: the cells within 10 % of it are one pale green,
 * those from +10 % to +100 % climb through yellow-green, yellow and orange to dark red, those from −10 % to −50 % through
 * teal to blue. `medianText` is the label of the middle of the legend («médiane des brokers : 90 Kio/s»).
 */
export function cruiseScale(median: number, medianText: string): Scale {
  return {
    kind: 'cruise',
    cls: (v) => {
      if (!(median > 0)) return v > 0 ? `bu${STEPS_B - 1}` : 'bn';
      const d = v / median - 1;
      if (Math.abs(d) <= NEUTRAL) return 'bn';
      return d > 0 ? `bu${Math.min(STEPS_B - 1, Math.floor(((d - NEUTRAL) / (HIGH - NEUTRAL)) * STEPS_B))}` : `bd${Math.min(STEPS_B - 1, Math.floor(((-d - NEUTRAL) / (LOW - NEUTRAL)) * STEPS_B))}`;
    },
    ticks: [
      { at: 1, text: t('heat.cruise.top'), short: '+100 %' },
      { at: barAt(0.5), text: '+50 %' },
      { at: barAt(0), text: medianText },
      { at: 0, text: t('heat.cruise.bottom'), short: '−50 %' },
    ],
    gradient: GRADIENT_B,
  };
}

/**
 * The scale B of ONE row, read from its own cells (`rowClassifier`): every row shows its own variations; a row with no
 * measure has no scale. The legend of the grid stays the one of `cruiseScale`.
 */
export function rowScale(cells: (number | null | undefined)[] | null | undefined): Scale | undefined {
  const cls = rowClassifier(cells);
  return cls ? { ...cruiseScale(0, ''), cls } : undefined;
}

/** The latest hour that has a measure: the value at the right of a row. */
export function lastValue(cells: (number | null)[] | null | undefined): number | undefined {
  for (let i = (cells?.length ?? 0) - 1; i >= 0; i--) {
    const v = cells![i];
    if (v !== null && v !== undefined) return v;
  }
  return undefined;
}

/** The median of the values that are not null. */
export function median(values: (number | null | undefined)[]): number {
  const a = values.filter((v): v is number => v !== null && v !== undefined).sort((x, y) => x - y);
  if (!a.length) return 0;
  return a.length % 2 ? a[(a.length - 1) / 2] : (a[a.length / 2 - 1] + a[a.length / 2]) / 2;
}

export const bytesPerSecond = (v: number): string => `${bytes(v)}/s`;

const locale = () => (prefs.lang === 'fr' ? 'fr-FR' : 'en-GB');

/** The hour that a column stands for, «jeu. 19/11 14:00–15:00». */
export function hourWhen(from: number, step: number, i: number): string {
  const a = (from + i * step) * 1000;
  const day = new Date(a).toLocaleDateString(locale(), { weekday: 'short', day: 'numeric', month: 'numeric', ...tz() });
  const hm = (ms: number) => new Date(ms).toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit', ...tz() });
  return `${day} ${hm(a)}–${hm(a + step * 1000)}`;
}

/** The columns that begin a day (of the zone chosen), with the name of the day: the dotted lines of the grid. A column begins a day when its
 * date is not the date of the column before it, so that a step of 2 h or 4 h that never starts at 00:00 still marks its days. */
export function dayMarks(from: number, step: number, hours: number): { i: number; label: string }[] {
  const out: { i: number; label: string }[] = [];
  const dayOf = (d: Date) => d.toLocaleDateString('en-CA', tz());
  let prev = dayOf(new Date(from * 1000));
  for (let i = 1; i < hours; i++) {
    const d = new Date((from + i * step) * 1000);
    if (dayOf(d) !== prev) {
      out.push({ i, label: d.toLocaleDateString(locale(), { weekday: 'short', day: 'numeric', ...tz() }) });
      prev = dayOf(d);
    }
  }
  return out;
}

/** How many columns at the start have no measure on any row: a history shorter than the grid. */
export function noHistory(rows: ((number | null)[] | null | undefined)[]): number {
  const own = rows.filter((r): r is (number | null)[] => !!r);
  if (!own.length) return 0;
  const len = Math.max(...own.map((r) => r.length));
  let n = 0;
  while (n < len && own.every((r) => r[n] === null || r[n] === undefined)) n++;
  return n;
}

/** The span of a grid on its axis: whole days from 4 days («7 j»), whole hours below («72 h», «24 h»), else a duration. */
export function spanWords(seconds: number): string {
  const day = 86400;
  if (seconds >= 4 * day && seconds % day === 0) return `${num(seconds / day)} ${prefs.lang === 'fr' ? 'j' : 'd'}`;
  if (seconds >= 3600 && seconds % 3600 === 0) return `${num(seconds / 3600)} h`;
  return duration(seconds * 1000);
}
