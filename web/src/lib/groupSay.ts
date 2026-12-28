// How the six tabs of a consumer group write their figures and their hours, the same way in each. What is not measured is « – », never 0.
// Times are in seconds.
import { billion, duration, fullDate, locale, num, pct, shortDate, shortTime, written } from './format';
import { prefs } from './prefs.svelte';

export const DASH = '–';

type Figure = number | null | undefined;
const none = (v: Figure): v is null | undefined => v === null || v === undefined;

/** A rate in msg/s: one decimal under a hundred; `most`: the greatest of those beside it, so that they are written the same way. A rate too
 *  low for its decimals is not « 0 »: « < 0,1 ». */
export function per(v: Figure, most: Figure = v): string {
  if (none(v)) return DASH;
  const digits = (most ?? v) >= 100 || !v ? 0 : 1, least = 10 ** -digits;
  if (v > 0 && v < least / 2) return `< ${written(least)}`;
  return written(v, digits);
}

export const count = (n: Figure): string => (none(n) ? DASH : num(Math.round(n)));

const million = (n: number, digits: number) => `${written(n / 1e6, digits)} M`;

/** A count where the exact one is elsewhere: 9 800, 41 k, 1,2 M, 12 M, 3,1 Md. */
export function kilo(n: Figure): string {
  if (none(n)) return DASH;
  // From the count that would be written « 1 000 M ».
  if (n >= 9.995e8) return `${written(n / 1e9, n >= 1e10 ? 0 : 1)} ${billion()}`;
  if (n >= 1e6) return million(n, n >= 1e7 ? 0 : 1);
  return n >= 1e4 ? `${num(Math.round(n / 1e3))} k` : num(Math.round(n));
}

/** The figure of a crest: whole up to a million, then 1,82 M. */
export const fine = (n: Figure): string => (none(n) || n < 1e6 ? count(n) : n < 1e8 ? million(n, 2) : kilo(n));

/** A part of a whole, in percent; nothing to divide by is not 0 %, and what is not the whole is not 100 %. */
export const part = (of: Figure, whole: Figure): string => (none(of) || !whole ? DASH : pct((100 * of) / whole));

export const hour = (s: number): string => shortTime(s * 1000);
export const date = (s: number): string => shortDate(s * 1000);
/** Whole days without their « 0 h ». */
export const span = (s: Figure): string => (none(s) ? DASH : duration(s * 1000));

/** A period, where a few minutes more or less are not its name: « 24 h », not « 23 h 59 », and « 3 j » past a day and a half. */
export function about(s: number): string {
  if (s > 1.5 * 86_400) return `${Math.round(s / 86_400)} ${prefs.lang === 'fr' ? 'j' : 'd'}`;
  const over = s % 3600;
  return s >= 3300 && (over < 300 || over >= 3300) ? `${Math.round(s / 3600)} h` : span(s);
}

/** How many hours of a series are behind a sentence « over 24 h »: those of its columns, or since the first capture kept (ms) when it is inside them. */
export function hoursRead(g: { from: number; cols: number; step: number }, began: number | undefined, nowMs: number): number {
  return began !== undefined && began / 1000 > g.from + 300 ? Math.max(0, (nowMs - began) / 3_600_000) : Math.round((g.cols * g.step) / 3600);
}

/** The days of measures behind the pace of a disk. */
const PACE_DAYS = 7;
/** The first capture kept (ms) when it is inside the days a disk is judged on: over its limit from the first measure, it has been so since then at least. */
export const firstMeasure = (began: number | undefined, nowMs: number): number | null => (began !== undefined && began > nowMs - PACE_DAYS * 86_400_000 ? began : null);

/** What follows « depuis »: the hour, or « le 22/12 à 05:02 » on another day than `now`, the date of the view. */
export function when(s: number, now: number): string {
  if (fullDate(s * 1000) === fullDate(now * 1000)) return hour(s);
  return prefs.lang === 'fr' ? `le ${date(s)} à ${hour(s)}` : `${date(s)} at ${hour(s)}`;
}

/** A period in a sentence, « à 06:00 » when it holds in a minute: « de 18:43 à 21:58 », « le 25/12 de 18:43 à 21:58 » on one other day, « du 25/12 à 23:10 au 26/12 à 01:00 » over two. */
export function stretch(a: number, b: number, now: number): string {
  if (fullDate(a * 1000) === fullDate(b * 1000) && hour(a) === hour(b)) return endedAt(a, now);
  const fr = prefs.lang === 'fr';
  if (fullDate(a * 1000) !== fullDate(b * 1000)) return fr ? `du ${date(a)} à ${hour(a)} au ${date(b)} à ${hour(b)}` : `from ${date(a)} at ${hour(a)} to ${date(b)} at ${hour(b)}`;
  const times = fr ? `de ${hour(a)} à ${hour(b)}` : `from ${hour(a)} to ${hour(b)}`;
  return fullDate(a * 1000) === fullDate(now * 1000) ? times : fr ? `le ${date(a)} ${times}` : `on ${date(a)} ${times}`;
}

/** What follows « fini »: « à 01:57 », or « le 22/12 à 05:02 » on another day than `now`. */
export function endedAt(s: number, now: number): string {
  if (fullDate(s * 1000) === fullDate(now * 1000)) return `${prefs.lang === 'fr' ? 'à' : 'at'} ${hour(s)}`;
  return prefs.lang === 'fr' ? when(s, now) : `on ${when(s, now)}`;
}

/** What follows « à partir »: « de 16:58 », or « du 27/12 à 04:58 » on another day than `now`. */
export function onward(s: number, now: number): string {
  if (prefs.lang !== 'fr') return when(s, now);
  return fullDate(s * 1000) === fullDate(now * 1000) ? `de ${hour(s)}` : `du ${date(s)} à ${hour(s)}`;
}

/** The least and the greatest, as one when they are written the same way: « 2,4 à 5,3 », « 1 ou 2 », « 3 ». Those not known are left out. */
export function between(values: Figure[], form: (v: number) => string): string {
  const l = values.filter((v): v is number => !none(v));
  if (!l.length) return DASH;
  const a = Math.min(...l), b = Math.max(...l);
  if (form(a) === form(b)) return form(a);
  const next = Number.isInteger(a) && b - a === 1;
  return `${form(a)} ${prefs.lang === 'fr' ? (next ? 'ou' : 'à') : next ? 'or' : 'to'} ${form(b)}`;
}

/** « p0, p5 et p7 ». */
export const list = (words: string[]): string => new Intl.ListFormat(prefs.lang, { type: 'conjunction' }).format(words);
