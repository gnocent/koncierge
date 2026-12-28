// What only the Activity tab of a rack says of its replicas out of the ISR: the sum of those of its brokers, over time. Pure: the words
// are given, no Svelte, no DOM, no clock.
import type { FriezeBand } from '../../components/group/draw/frieze.types.ts';
import type { Rates, Through } from '../../lib/api/through.ts';
import { num } from '../../lib/format.ts';
import { DASH } from '../../lib/groupSay.ts';
import type { t as Say, tn as SayCount } from '../../lib/i18n';

/** Column by column; null where no broker is measured. */
export function addedIsr(rows: { cells: Rates }[], cols: number): Rates {
  return Array.from({ length: cols }, (_, i) => rows.reduce<number | null>((s, r) => (r.cells[i] === null || r.cells[i] === undefined ? s : (s ?? 0) + r.cells[i]!), null));
}

/** The band, and its line on a scale that goes up to the most; undefined when no replica was out of the ISR in the period. */
export function isrBand(a: Through, cells: Rates | undefined, now: number | null, period: string, { t, tn }: { t: typeof Say; tn: typeof SayCount }): { band: FriezeBand; most: number } | undefined {
  const most = Math.max(0, ...(cells ?? []).map((v) => v ?? 0));
  if (!cells || most <= 0) return undefined;
  return {
    most,
    band: {
      id: 'isr', icon: 'copies', name: t('through.isr'), sub: tn('through.isr.of', a.brokers?.length ?? 0), min: 56, most: 66, pickable: true,
      rows: [
        { name: t('through.isr.now'), values: [now === null ? DASH : num(now)] },
        { name: t('through.isr.most', { period }), values: [num(most)], level: 'warn' },
      ],
    },
  };
}
