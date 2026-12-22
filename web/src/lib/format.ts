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

/** A date with its year, without the time of day: 21/11/2026. */
export function fullDate(ms: number): string {
  return new Date(ms).toLocaleDateString(locale(), { year: 'numeric', month: '2-digit', day: '2-digit', ...tz() });
}

/** UTC rendering for tooltips. */
export function utc(ms: number | undefined | null): string {
  if (!ms) return '';
  return new Date(ms).toISOString().replace('T', ' ').replace(/\.\d+Z$/, ' UTC');
}

export function bytes(n: number | undefined | null): string {
  if (n === undefined || n === null || n < 0) return '—';
  // Divided by 1024: binary units, as the throttles say MiB/s.
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toLocaleString(locale(), { maximumFractionDigits: v < 10 && i > 0 ? 1 : 0 })} ${units[i]}`;
}

/**
 * The bytes of a series of figures that are compared (a column, the values beside a heat map), written in one unit: the one the largest
 * of them asks for, with the digits that keep the small ones readable (« 0,40 GiB »; « < 0,01 GiB » when even those say 0). `suffix` is
 * added to the unit (« /s »). The unit is not chosen figure by figure as `bytes` does: 7,5 GiB, 4,4 MiB and 900 KiB side by side cannot be read.
 */
export function bytesFit(values: (number | undefined | null)[], suffix = ''): (n: number | undefined | null) => string {
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB', 'PiB'];
  let top = 0;
  for (const v of values) if (v !== undefined && v !== null && v > top) top = v;
  let i = 0;
  let scaled = top;
  while (scaled >= 1024 && i < units.length - 1) {
    scaled /= 1024;
    i++;
  }
  const digits = i === 0 ? 0 : scaled >= 100 ? 0 : scaled >= 10 ? 1 : 2;
  const unit = `${units[i]}${suffix}`;
  const fixed = (x: number) => x.toLocaleString(locale(), { minimumFractionDigits: digits, maximumFractionDigits: digits });
  return (n) => {
    if (n === undefined || n === null || n < 0) return '—';
    if (n === 0) return `0 ${unit}`;
    const x = n / 1024 ** i;
    return Number(x.toFixed(digits)) === 0 ? `< ${fixed(10 ** -digits)} ${unit}` : `${fixed(x)} ${unit}`;
  };
}

export function num(n: number | undefined | null): string {
  if (n === undefined || n === null || n < 0) return '—';
  return n.toLocaleString(locale());
}

/** A count, short: 9 800, 41,9 M, 1,2 G. */
export function shortCount(n: number): string {
  const f = (v: number, unit: string) => `${v.toLocaleString(locale(), { maximumFractionDigits: v < 100 ? 1 : 0 })} ${unit}`;
  if (n >= 1e9) return f(n / 1e9, 'G');
  if (n >= 1e6) return f(n / 1e6, 'M');
  return num(n);
}

export function pct(n: number | undefined | null): string {
  if (n === undefined || n === null || n < 0) return '—';
  if (n > 0 && n < 1) return '< 1 %';
  return `${n.toLocaleString(locale(), { maximumFractionDigits: 0 })} %`;
}

/** A rate, short: 0, 0,4, 60, 1 234, 3,2 k. */
export function rate(n: number | undefined | null): string {
  if (n === undefined || n === null || n < 0) return '—';
  if (n >= 10_000) return `${(n / 1000).toLocaleString(locale(), { maximumFractionDigits: 0 })} k`;
  if (n >= 1000) return `${(n / 1000).toLocaleString(locale(), { maximumFractionDigits: 1 })} k`;
  return n.toLocaleString(locale(), { maximumFractionDigits: n < 10 ? 1 : 0 });
}

/** Readable length of a period: 45 s, 12 min, 3 h 05, 2 d 4 h. */
export function duration(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000));
  const d = prefs.lang === 'fr' ? 'j' : 'd';
  if (s < 60) return `${s} s`;
  if (s < 3600) return `${Math.floor(s / 60)} min`;
  const h = Math.floor(s / 3600);
  if (h < 24) return `${h} h ${String(Math.floor((s % 3600) / 60)).padStart(2, '0')}`;
  return `${Math.floor(h / 24)} ${d} ${h % 24} h`;
}

/**
 * The hour a thing ends at, from the date of the reading that gave its duration and that duration: « vers 11:02 ». The base is the
 * date of the reading (`at`), never the clock of the screen, and nothing is extrapolated: an old reading gives an old hour. Another day
 * than the reading's says its date first. Shared by the catch-up of a group and the end of a reassignment (the first branch merged writes it).
 */
export function aboutClock(at: number, durationMs: number): string {
  const end = at + durationMs;
  const clock = fullDate(end) === fullDate(at) ? shortTime(end) : `${shortDate(end)} ${shortTime(end)}`;
  return `${prefs.lang === 'fr' ? 'vers' : 'around'} ${clock}`;
}

/** A ratio of unevenness: ×1,1 ; ×6,2 ; ×41. */
export function times(n: number | undefined | null): string {
  if (n === undefined || n === null || !Number.isFinite(n) || n < 0) return '—';
  return `×${n.toLocaleString(locale(), { minimumFractionDigits: n < 10 ? 1 : 0, maximumFractionDigits: n < 10 ? 1 : 0 })}`;
}
