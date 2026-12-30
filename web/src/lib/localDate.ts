// The date of a datetime-local field has no zone: it is the one of the clock of the browser. The night
// the clock changes, an hour of it is ambiguous (the clock goes back: it is read twice) or does not
// exist (the clock goes forward). The first of two is taken, a missing one is refused, and the offset
// from UTC is said, so that the date typed is the date sent. When the person chose UTC (prefs.zone), the
// fields are on that clock instead: no offset, no ambiguous hour.

import { t } from './i18n';
import { prefs, type TimeZoneMode } from './prefs.svelte';

const DAY = 86_400_000;

export interface LocalMoment {
  /** Unix ms; NaN while the field is not a whole date, or its hour does not exist. */
  ms: number;
  /** The offset from UTC of that moment, `UTC+02:00`; empty without one. */
  offset: string;
  /** The hour is read twice that night: the first time is the one taken. */
  twice: boolean;
  /** The hour does not exist: the clock skips it. */
  gap: boolean;
}

/** The offset of the clock the fields are on at an instant, in ms east of UTC: the one of the browser, or 0 in UTC. */
export const offsetAt = (ms: number, zone: TimeZoneMode = prefs.zone) => (zone === 'utc' ? 0 : -new Date(ms).getTimezoneOffset() * 60_000);

/** The offset the axes ask for each of their dates: minutes east of UTC at an instant in seconds, so that a change of hour inside a period is followed. */
export const minutesAt = (s: number) => offsetAt(s * 1000) / 60_000;

/** The IANA name of the zone the hours are written in: UTC when the person chose UTC; undefined when the browser does not say. */
export const zoneName = () => (prefs.zone === 'utc' ? 'UTC' : Intl.DateTimeFormat().resolvedOptions().timeZone || undefined);

/** The clock a label says its dates are on: « heure locale » / « local time », or « UTC ». */
export const clockWord = () => (prefs.zone === 'utc' ? 'UTC' : t('clock.local'));

export function offsetText(ms: number, zone: TimeZoneMode = prefs.zone): string {
  const min = Math.round(offsetAt(ms, zone) / 60_000);
  const abs = Math.abs(min);
  return `UTC${min < 0 ? '-' : '+'}${String(Math.floor(abs / 60)).padStart(2, '0')}:${String(abs % 60).padStart(2, '0')}`;
}

/** The zone said after a date, with the offset it had at that instant: UTC, UTC+1, UTC+2, UTC+5:30. */
export function zoneWord(ms: number, zone: TimeZoneMode = prefs.zone): string {
  const m = Math.round(offsetAt(ms, zone) / 60_000);
  if (m === 0) return 'UTC';
  const a = Math.abs(m);
  return `UTC${m < 0 ? '-' : '+'}${Math.floor(a / 60)}${a % 60 ? `:${String(a % 60).padStart(2, '0')}` : ''}`;
}

/** The value of a datetime-local field for an instant, to the second. */
export const local = (ms: number, zone: TimeZoneMode = prefs.zone) => new Date(ms + offsetAt(ms, zone)).toISOString().slice(0, 19);

const FIELD = /^(\d{4})-(\d\d)-(\d\d)T(\d\d):(\d\d)(?::(\d\d))?$/;

/** The instant a datetime-local value stands for, on the clock of the fields (see offsetAt). */
export function localMoment(value: string, zone: TimeZoneMode = prefs.zone): LocalMoment {
  const m = FIELD.exec(value);
  if (!m) return { ms: NaN, offset: '', twice: false, gap: false };
  const [y, mo, d, h, mi, s] = [m[1], m[2], m[3], m[4], m[5], m[6] ?? '0'].map(Number);
  const wall = Date.UTC(y, mo - 1, d, h, mi, s);
  // The offsets of the day before and the day after: one of them, or both, is the one of that hour.
  const found = [...new Set([offsetAt(wall - DAY, zone), offsetAt(wall + DAY, zone)])]
    .map((o) => wall - o)
    .filter((ms) => wall - ms === offsetAt(ms, zone))
    .sort((a, b) => a - b);
  if (!found.length) return { ms: NaN, offset: '', twice: false, gap: true };
  return { ms: found[0], offset: offsetText(found[0], zone), twice: found.length > 1, gap: false };
}

/** A field typed on the clock of the zone `was`, written again on the clock of the zone now chosen: the same instant. A text that is not a whole date stays as it is. */
export function carry(value: string, was: TimeZoneMode): string {
  const { ms } = localMoment(value, was);
  return Number.isFinite(ms) ? local(ms) : value;
}
