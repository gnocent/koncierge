import { ApiError } from '../api';
import { t } from '../i18n';
import { dateTime, num } from '../format';

// What a saved reading says of itself and of a refusal, in the words of the screen (never a code or a message of the server).
type Spec = { mode?: string; window?: Record<string, string | number> };

/** « -PT24H » as « 24 h »; nothing when the duration is not one the screen knows. */
function span(iso: string): string {
  const m = /^-?P(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?)?$/.exec(iso);
  if (!m) return '';
  const [, d, h, mi] = m;
  return [d && t('msgsaved.span.d', { n: d }), h && t('msgsaved.span.h', { n: h }), mi && t('msgsaved.span.m', { n: mi })].filter(Boolean).join(' ');
}

/** The window of a saved reading, in one phrase (figure 7): « depuis 24 h », « autour de l’offset 88 214 », « 50 derniers ». */
export function windowText(s: Spec): string {
  const w = s.window ?? {};
  if (s.mode === 'tail') return t('msgsaved.win.tail');
  if (w.around !== undefined) return t('msgsaved.win.around', { n: num(Number(w.around)) });
  if (w.last !== undefined) return t('msgsaved.win.last', { n: num(Number(w.last)) });
  if (typeof w.from_span === 'string' && span(w.from_span)) return t('msgsaved.win.since', { span: span(w.from_span) });
  if (w.from !== undefined) {
    const ms = typeof w.from === 'number' || /^\d+$/.test(String(w.from)) ? Number(w.from) : Date.parse(String(w.from));
    if (Number.isFinite(ms)) return t('msgsaved.win.from', { date: dateTime(ms) });
  }
  if (w.offset !== undefined) return t('msgsaved.win.offset', { n: num(Number(w.offset)) });
  return '';
}

/** The sentence of a refusal of the routes of the saved readings. */
export function refusal(e: unknown): string {
  if (!(e instanceof ApiError)) return t('msgsaved.refused.other');
  if (e.code === 'too_many_readings') return t('msgsaved.limit');
  if (e.code === 'masking_changed') return t('msgsaved.conflict');
  if (e.status === 403) return t('msgsaved.refused.forbidden');
  if (e.code === 'reading_exists') return t('msgsaved.refused.reading_exists');
  if (e.code === 'filters_withheld') return t('msgsaved.refused.filters_withheld');
  if (e.code === 'too_large') return t('msgsaved.refused.too_large');
  return t('msgsaved.refused.other');
}
