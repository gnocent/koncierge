// The sentence a head says of a figure against its usual (« d’hab. 12 msg/s », « pas d’habitude connue (3 jours…) »): the words
// of components/Deviation.svelte in `head` mode, shared with the tooltips that carry the same sentence where there is no room for it.
import { rateWords } from './flow';
import { tn, t } from './i18n';
import { num } from './format';
import { bytesPerSecond } from './volume';
import { DAYS_MIN, DAYS_NEEDED, FAR, deviation, pctSign } from './usual';
import type { UsualFigure } from './api';

/** The figure in the unit of its comparison. */
export const usualWords = (n: number, unit: 'rate' | 'lag' | 'bytes'): string =>
  unit === 'rate' ? rateWords(n) : unit === 'bytes' ? bytesPerSecond(n) : tn('unit.messages', Math.round(n));

/**
 * The words of the pill. Past FAR a rate says how many times the usual (« × 260 »), and a lag says the usual itself (« d’hab. 16 »):
 * against a usual that is next to nothing, a multiple of a lag says nothing.
 */
export function usualPillWords(pct: number, value: number, unit: 'rate' | 'lag' | 'bytes'): string {
  if (pct <= FAR) return `${pctSign(pct)}${num(Math.abs(pct))} %`;
  return unit === 'lag' ? t('usual.far', { n: num(Math.round(value)) }) : `× ${num(Math.round(1 + pct / 100))}`;
}

/** What the usual is taken on, as the tooltips say it: the days of the same kind of the last 14 days, or the last 7 days. */
export const usualSpan = (weekly: boolean): string => t(weekly ? 'usual.span.weekly' : 'usual.span.days');

/** The sentence of the head; empty when the figure has none to say. */
export function usualHeadWords(figure: UsualFigure | undefined, unit: 'rate' | 'lag' | 'bytes'): string {
  const dev = deviation(figure);
  if (dev?.state === 'pct') return t(dev.pct > FAR ? 'usual.head.far' : 'usual.head.pct', { usual: usualWords(dev.value, unit) });
  if (dev?.state === 'zero') return t(`usual.head.zero.${unit}`);
  if (dev?.state === 'unknown' && dev.reason === 'short_history') return t('usual.head.unknown.history', { age: tn('unit.days', dev.ageDays ?? 0), need: DAYS_NEEDED });
  if (dev?.state === 'unknown' && dev.reason === 'few_days') return t('usual.head.unknown.days', { days: dev.days, need: DAYS_MIN });
  return '';
}
