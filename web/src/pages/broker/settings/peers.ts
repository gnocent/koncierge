// What the comparison says of the other brokers: the settings of a broker only name it when it is the one apart. Pure.
import type { ConfigGaps } from '../../../lib/api/home';
import type { t, tn } from '../../../lib/i18n';

function others(gaps: ConfigGaps | undefined, id: number, atDefault: boolean): Map<string, number[]> {
  const out = new Map<string, number[]>();
  for (const g of gaps?.gaps ?? []) {
    if (!!g.at_default?.some((d) => d.broker === id) !== atDefault) continue;
    const brokers = g.differ.map((d) => d.broker).filter((b) => b !== id);
    if (brokers.length) out.set(g.key, brokers);
  }
  return out;
}

/** By key, the brokers other than `id` that differ from the majority. */
export const othersOf = (gaps: ConfigGaps | undefined, id: number): Map<string, number[]> => others(gaps, id, false);

/** The same on the keys that `id` holds at the default of its release: it is not with the majority there. */
export const releaseOf = (gaps: ConfigGaps | undefined, id: number): Map<string, number[]> => others(gaps, id, true);

/** « broker 5 diffère »: three names at most, then how many more. */
export function whoDiffers(brokers: number[], w: { t: typeof t; tn: typeof tn; num: (n: number) => string }): string {
  const all = [...new Set(brokers)].sort((a, b) => a - b);
  const more = all.length - 3;
  const names = all.slice(0, 3).join(', ') + (more > 0 ? ` ${w.tn('bset.top.andMore', more, { n: w.num(more) })}` : '');
  return w.tn('bset.top.differ', all.length, { ids: names });
}

/** A tile of the Description: what the others have on `keys` when this broker is not with them; null when it is, or was not compared. */
export function othersHold(gaps: ConfigGaps | null, id: number, keys: string[]): { tie: boolean; values: string[] } | null {
  if (!gaps?.compared?.includes(id)) return null;
  const hit = gaps.gaps.filter((g) => keys.includes(g.key) && g.differ.some((d) => d.broker === id));
  if (!hit.length) return null;
  const values = hit.flatMap((g) => {
    if (!g.tie) return [g.majority_absent ? '' : (g.majority ?? '')];
    // No majority: what the other brokers hold, each value once.
    const mine = g.differ.find((d) => d.broker === id)!;
    return [...new Set(g.differ.filter((d) => d.broker !== id && (d.value !== mine.value || d.absent !== mine.absent)).map((d) => (d.absent ? '' : d.value)))];
  });
  return { tie: hit.some((g) => g.tie), values };
}
