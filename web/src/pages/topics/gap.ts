// The words of the « gap » column of the table: what the pill of the rate says (lib/usual.ts judges it, as the tile of the Rate axis
// does), written as text for the export. The words are given. A dash when there is nothing to say.
import type { UsualFigure } from '../../lib/api';
import { deviation } from '../../lib/usual.ts';

export function gapWords(figure: UsualFigure | undefined, words: { pill: (pct: number, value: number) => string; zero: string }): string {
  const dev = deviation(figure);
  if (dev?.state === 'pct') return words.pill(dev.pct, dev.value);
  if (dev?.state === 'zero') return words.zero;
  return '—';
}
