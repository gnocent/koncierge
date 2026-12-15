// The sentence a head says of a figure against its usual (« d’hab. 12 msg/s », « pas d’habitude connue (3 jours…) »): the words
// of components/Deviation.svelte in `head` mode, shared with the tooltips that carry the same sentence where there is no room for it.
import { rateWords } from './flow';
import { tn, t } from './i18n';
import { bytesPerSecond } from './volume';
import { DAYS_MIN, DAYS_NEEDED, deviation } from './usual';
import type { UsualFigure } from './api';

/** The figure in the unit of its comparison. */
export const usualWords = (n: number, unit: 'rate' | 'lag' | 'bytes'): string =>
  unit === 'rate' ? rateWords(n) : unit === 'bytes' ? bytesPerSecond(n) : tn('unit.messages', Math.round(n));

/** The sentence of the head; empty when the figure has none to say. */
export function usualHeadWords(figure: UsualFigure | undefined, unit: 'rate' | 'lag' | 'bytes'): string {
  const dev = deviation(figure);
  if (dev?.state === 'pct') return t('usual.head.pct', { usual: usualWords(dev.value, unit) });
  if (dev?.state === 'zero') return t(`usual.head.zero.${unit}`);
  if (dev?.state === 'unknown' && dev.reason === 'short_history') return t('usual.head.unknown.history', { age: tn('unit.days', dev.ageDays ?? 0), need: DAYS_NEEDED });
  if (dev?.state === 'unknown' && dev.reason === 'few_days') return t('usual.head.unknown.days', { days: dev.days, need: DAYS_MIN });
  return '';
}
