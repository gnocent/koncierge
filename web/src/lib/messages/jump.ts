// The « Aller à » box of the form: what a text typed there means. An offset (`1420850`, `3:1420850`), a date, a duration back
// from now (`15 min`), or else a text that a value holds. Nothing here reads or writes the address: the form takes what is understood.
import { tn } from '../i18n';
import { localMoment } from '../localDate';
import { spanMs } from './address';

export type Jump =
  | { kind: 'empty' }
  /** Around an offset, on the partition typed or the one the form has. */
  | { kind: 'around'; offset: number; partition: number }
  | { kind: 'date'; ms: number }
  /** A duration back from now, as the address writes it (`-PT15M`). */
  | { kind: 'span'; span: string }
  | { kind: 'text'; text: string }
  /** An offset with no partition to put it on. */
  | { kind: 'ask'; offset: number }
  /** A partition that the topic does not have. */
  | { kind: 'bounds'; partition: number; min: number; max: number };

const UNITS: [RegExp, 'S' | 'M' | 'H' | 'D'][] = [
  [/^(s|sec|secs|seconde|secondes|second|seconds)$/i, 'S'],
  [/^(m|min|mins|minute|minutes)$/i, 'M'],
  [/^(h|heure|heures|hour|hours)$/i, 'H'],
  [/^(j|d|jour|jours|day|days)$/i, 'D'],
];

/** « 15 min », « 2 h », « 1 jour »: a duration back from now, as the address writes it (`-PT15M`, `-PT2H`, `-P1D`). */
function spanOf(text: string): string | undefined {
  const m = /^(\d+)\s*([a-zA-Z]+)$/.exec(text);
  if (!m || Number(m[1]) <= 0) return undefined;
  const unit = UNITS.find(([re]) => re.test(m[2]))?.[1];
  if (!unit) return undefined;
  const span = `-P${unit === 'D' ? '' : 'T'}${Number(m[1])}${unit}`;
  return (spanMs(span) ?? Infinity) > 366 * 86400000 ? undefined : span; // the server refuses more than 366 days
}

/** An ISO date (`2026-11-28`, `2026-11-28 14:30:05`) or a French one (`28/11/2026 14:30`), on the clock of the form's fields. */
function dateOf(text: string): number | undefined {
  let y: string, mo: string, d: string, rest: string | undefined;
  let m = /^(\d{4})-(\d\d)-(\d\d)(?:[T ](\d\d:\d\d(?::\d\d)?))?$/.exec(text);
  if (m) [y, mo, d, rest] = [m[1], m[2], m[3], m[4]];
  else if ((m = /^(\d\d?)\/(\d\d?)\/(\d{4})(?:[T ](\d\d?:\d\d(?::\d\d)?))?$/.exec(text))) [d, mo, y, rest] = [m[1], m[2], m[3], m[4]];
  else return undefined;
  const [Y, M, D] = [Number(y), Number(mo), Number(d)];
  const check = new Date(Date.UTC(Y, M - 1, D));
  if (check.getUTCFullYear() !== Y || check.getUTCMonth() !== M - 1 || check.getUTCDate() !== D) return undefined;
  const two = (n: number) => String(n).padStart(2, '0');
  const time = rest ? (rest.length <= 5 ? `${rest.padStart(5, '0')}:00` : rest.padStart(8, '0')) : '00:00:00';
  const ms = localMoment(`${y}-${two(M)}-${two(D)}T${time}`).ms;
  return Number.isFinite(ms) ? ms : undefined;
}

const digitsOf = (s: string) => Number(s.replace(/\D/g, ''));

/**
 * What the text means. `ids` are the partitions of the topic, `partition` the one the form has (none when « Toutes » or nothing is chosen).
 * A bare number is an offset on the partition the form has, or on the only one a topic has; with several and none chosen it asks.
 */
export function understand(raw: string, ids: number[], partition: number | undefined): Jump {
  const text = raw.trim();
  if (!text) return { kind: 'empty' };
  const pair = /^(\d+)\s*:\s*(\d[\d\s\u202f\u00a0]*)$/.exec(text);
  if (pair) {
    const p = Number(pair[1]);
    if (!ids.includes(p)) return { kind: 'bounds', partition: p, min: Math.min(...ids), max: Math.max(...ids) };
    return { kind: 'around', offset: digitsOf(pair[2]), partition: p };
  }
  const date = dateOf(text);
  if (date !== undefined) return { kind: 'date', ms: date };
  const span = spanOf(text);
  if (span) return { kind: 'span', span };
  if (/^\d[\d\s\u202f\u00a0]*$/.test(text)) {
    const offset = digitsOf(text);
    const p = partition !== undefined ? partition : ids.length === 1 ? ids[0] : undefined;
    return p === undefined ? { kind: 'ask', offset } : { kind: 'around', offset, partition: p };
  }
  return { kind: 'text', text };
}

/** « 15 minutes », « 1 jour 2 heures »: a duration of the address, said. */
export function spanText(v: string): string {
  const m = /^-P(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?$/.exec(v);
  const [d, h, mi, sec] = (m ?? []).slice(1).map((x) => Number(x ?? 0));
  return [d && tn('messages.span.d', d), h && tn('messages.span.h', h), mi && tn('messages.span.m', mi), sec && tn('messages.span.s', sec)].filter(Boolean).join(' ');
}
