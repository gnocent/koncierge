// Dates in the zone the person chose (the clock of the browser, or UTC: prefs.zone), with UTC in tooltips;
// sizes and counts.
import { prefs } from './prefs.svelte';

export function locale(): string {
  return prefs.lang === 'fr' ? 'fr-FR' : 'en-GB';
}

/** The `timeZone` option of every date written below: UTC when chosen, the clock of the browser otherwise. */
export const tz = (): { timeZone?: string } => (prefs.zone === 'utc' ? { timeZone: 'UTC' } : {});

export function dateTime(ms: number | undefined | null, withSeconds = false): string {
  if (!ms) return '—';
  return new Date(ms).toLocaleString(locale(), {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    ...(withSeconds ? { second: '2-digit' } : {}),
    ...tz(),
  });
}

export function shortTime(ms: number): string {
  return new Date(ms).toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit', ...tz() });
}

/** The time of day, with its seconds on request, and the day first when it is not today: the date of a reading that is not recent. */
export function timeOfDay(ms: number, withSeconds = false): string {
  const time = new Date(ms).toLocaleTimeString(locale(), { hour: '2-digit', minute: '2-digit', ...(withSeconds ? { second: '2-digit' } : {}), ...tz() });
  // Today is the day of the zone chosen, not always the one of the browser.
  return fullDate(ms) === fullDate(Date.now()) ? time : `${shortDate(ms)} ${time}`;
}

export function shortDate(ms: number): string {
  return new Date(ms).toLocaleDateString(locale(), { month: '2-digit', day: '2-digit', ...tz() });
}

/** What follows « depuis »: the hour on the day of `now`, the date then the hour before it. `now` is the date of the view, not the clock. */
export function sinceClock(ms: number, now: number): string {
  return fullDate(ms) === fullDate(now) ? shortTime(ms) : `${shortDate(ms)} ${shortTime(ms)}`;
}

/** `sinceClock` inside a sentence, where the day and the hour need their words: « le 23/12 à 23:25 ». */
export const sinceSaid = (ms: number, now: number, dated: (day: string, time: string) => string): string =>
  fullDate(ms) === fullDate(now) ? shortTime(ms) : dated(shortDate(ms), shortTime(ms));

/** A date with its year, without the time of day: 21/11/2026. */
export function fullDate(ms: number): string {
  return new Date(ms).toLocaleDateString(locale(), { year: 'numeric', month: '2-digit', day: '2-digit', ...tz() });
}

/** The day, with its year when it is not the one of today. */
export function dayDate(ms: number): string {
  const year = (at: number) => new Date(at).toLocaleDateString('en', { year: 'numeric', ...tz() });
  return year(ms) === year(Date.now()) ? shortDate(ms) : fullDate(ms);
}

/** UTC rendering for tooltips. */
export function utc(ms: number | undefined | null): string {
  if (!ms) return '';
  return new Date(ms).toISOString().replace('T', ' ').replace(/\.\d+Z$/, ' UTC');
}

const BYTE_UNITS = { 'fr-FR': ['o', 'Kio', 'Mio', 'Gio', 'Tio', 'Pio'], 'en-GB': ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'] };

/** The `i`th binary unit (0: the octet) in the language of the screen. */
export const byteUnit = (i: number): string => BYTE_UNITS[locale() as keyof typeof BYTE_UNITS][i];

// `toLocaleString` with options builds a formatter at each call, a tenth of a millisecond that a map of 2 000 topics pays thousands of times.
const formats = new Map<string, Intl.NumberFormat>();

/** `n` in the language of the screen, with at most `max` and at least `min` decimals: what `toLocaleString` writes, the formatter kept. */
export function written(n: number, max?: number, min?: number): string {
  const lang = locale();
  const key = `${lang} ${max} ${min}`;
  let f = formats.get(key);
  if (!f) formats.set(key, (f = new Intl.NumberFormat(lang, { maximumFractionDigits: max, minimumFractionDigits: min })));
  return f.format(n);
}

export function bytes(n: number | undefined | null): string {
  if (n === undefined || n === null || n < 0) return '—';
  // A rate can be less than an octet a second: « 0 o/s » would say that nothing goes through.
  if (n > 0 && n < 0.5) return `< 1 ${byteUnit(0)}`;
  // Divided by 1024: binary units, as the throttles say MiB/s.
  let i = 0;
  let v = n;
  while (v >= 1024 && i < 5) {
    v /= 1024;
    i++;
  }
  return `${written(v, v < 10 && i > 0 ? 1 : 0)} ${byteUnit(i)}`;
}

/**
 * The bytes of a series of figures that are compared (a column, the values beside a heat map), written in one unit: the one the largest
 * of them asks for, with the digits that keep the small ones readable (« 0,40 GiB »; « < 0,01 GiB » when even those say 0). `suffix` is
 * added to the unit (« /s »). The unit is not chosen figure by figure as `bytes` does: 7,5 GiB, 4,4 MiB and 900 KiB side by side cannot be read.
 */
export function bytesFit(values: (number | undefined | null)[], suffix = ''): (n: number | undefined | null) => string {
  let top = 0;
  for (const v of values) if (v !== undefined && v !== null && v > top) top = v;
  let i = 0;
  let scaled = top;
  while (scaled >= 1024 && i < 5) {
    scaled /= 1024;
    i++;
  }
  const digits = i === 0 ? 0 : scaled >= 100 ? 0 : scaled >= 10 ? 1 : 2;
  const fixed = (x: number) => written(x, digits, digits);
  return (n) => {
    if (n === undefined || n === null || n < 0) return '—';
    const unit = `${byteUnit(i)}${suffix}`;
    if (n === 0) return `0 ${unit}`;
    const x = n / 1024 ** i;
    return Number(x.toFixed(digits)) === 0 ? `< ${fixed(10 ** -digits)} ${unit}` : `${fixed(x)} ${unit}`;
  };
}

export function num(n: number | undefined | null): string {
  if (n === undefined || n === null || n < 0) return '—';
  return written(n);
}

/** The unit of 10⁹ of a count. */
export const billion = () => (prefs.lang === 'fr' ? 'Md' : 'bn');

/** A count, short: 9 800, 41,9 M, 1,2 Md. */
export function shortCount(n: number): string {
  const f = (v: number, unit: string) => `${written(v, v < 100 ? 1 : 0)} ${unit}`;
  if (n >= 1e9) return f(n / 1e9, billion());
  if (n >= 1e6) return f(n / 1e6, 'M');
  return num(n);
}

/** Words quoted as they are, in the quotes of the language. */
export const quoted = (text: string): string => (prefs.lang === 'fr' ? `«\u00a0${text}\u00a0»` : `“${text}”`);

export function pct(n: number | undefined | null): string {
  if (n === undefined || n === null || n < 0) return '—';
  if (n > 0 && n < 1) return '< 1 %';
  if (n >= 99.5 && n < 100) return '> 99 %';
  return `${written(n, 0)} %`;
}

/** A rate, short: 0, 0,4, 60, 1 234, 3,2 k. */
export function rate(n: number | undefined | null): string {
  if (n === undefined || n === null || n < 0) return '—';
  if (n >= 1_000_000) return `${written(n / 1_000_000, n >= 100_000_000 ? 0 : 1)} M`;
  if (n >= 10_000) return `${written(n / 1000, 0)} k`;
  if (n >= 1000) return `${written(n / 1000, 1)} k`;
  if (n > 0 && n < 0.05) return `< ${written(0.1)}`;
  return written(n, n < 10 ? 1 : 0);
}

/** A rate in full, « 12 345 »: under 10 it keeps a decimal, as a slow one is not 0. */
export const fullRate = (n: number): string => (n > 0 && n < 10 ? rate(n) : num(Math.round(n)));

/** Readable length of a period: 45 s, 12 min, 3 h 05, 2 d 4 h. */
export function duration(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000));
  const d = prefs.lang === 'fr' ? 'j' : 'd';
  if (s < 60) return `${s} s`;
  if (s < 3600) return `${Math.floor(s / 60)} min`;
  const h = Math.floor(s / 3600);
  if (h < 24) return `${h} h ${String(Math.floor((s % 3600) / 60)).padStart(2, '0')}`;
  return `${Math.floor(h / 24)} ${d}${h % 24 ? ` ${h % 24} h` : ''}`;
}

/**
 * The hour a thing ends at, from the date of the reading that gave its duration and that duration: « vers 11:02 ». The base is the
 * date of the reading (`at`), never the clock of the screen, and nothing is extrapolated: an old reading gives an old hour. Another day
 * than the reading's says its date first. Shared by the catch-up of a group and the end of a reassignment (the first branch merged writes it).
 */
export const aboutClock = (at: number, durationMs: number): string => aroundClock(at + durationMs, at);

/** The date a thing is expected to end at, when that date is what is known: « vers 11:02 », « vers le 27/12 à 03:00 » on another day than `now`. */
export function aroundClock(end: number, now = Date.now()): string {
  const fr = prefs.lang === 'fr';
  const clock = fullDate(end) === fullDate(now) ? shortTime(end) : fr ? `le ${shortDate(end)} à ${shortTime(end)}` : `${shortDate(end)} at ${shortTime(end)}`;
  return `${fr ? 'vers' : 'around'} ${clock}`;
}

/** A ratio of unevenness: ×1,1 ; ×6,2 ; ×41. */
export function times(n: number | undefined | null): string {
  if (n === undefined || n === null || !Number.isFinite(n) || n < 0) return '—';
  return `×${written(n, n < 10 ? 1 : 0, n < 10 ? 1 : 0)}`;
}
