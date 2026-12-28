// The slope of a lag, said from the catch-up of the server: its arrow, and how much of what is produced is not read. Pure: the words are given.
import type { CatchUp } from '../../lib/api/groups';
import type { t as T } from '../../lib/i18n';

const ARROW = { rising: '↗', falling: '↘', stable: '→' } as const;

/** « ↗ 13 % of the produce is not read » (the share is the server's `net_pct`; the arrow alone without it); « ↘ empties » for a falling lag, never a negative share. */
export function slopeSay(c: Pick<CatchUp, 'trend' | 'net_pct'> | undefined, t: typeof T): string | null {
  if (!c?.trend) return null;
  if (c.trend === 'rising' && c.net_pct !== undefined && Math.round(c.net_pct) > 0) return t('flowp.slope.up', { p: Math.round(c.net_pct) });
  if (c.trend === 'falling') return t('flowp.slope.down');
  return ARROW[c.trend];
}
