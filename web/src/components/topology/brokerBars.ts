// One bar per broker under « Coordinates » and « Commits » in the panel of a broker. Pure: the words are given, no Svelte, no DOM.
// A broker whose figure is not known has a bar with no value (drawn empty), never 0.
import type { BrokerRow } from '../../lib/api/groups';

export interface Bar {
  id: number;
  /** The number under the bar, empty when there are too many to write them. */
  label: string;
  v?: number;
  me: boolean;
  tip: string;
}

/** Up to this many brokers, all of them; above, the busiest ones and this one. */
export const BARS_ALL = 24;
export const BARS_BUSIEST = 11;

export function brokerBars(
  brokers: BrokerRow[],
  me: number,
  of: (b: BrokerRow) => number | undefined,
  say: (b: BrokerRow, v: number | undefined) => string,
): Bar[] {
  if (brokers.length < 2 || brokers.every((b) => of(b) === undefined)) return [];
  const many = brokers.length > BARS_ALL;
  const kept = many ? [...brokers].sort((a, b) => (of(b) ?? -1) - (of(a) ?? -1) || a.id - b.id).filter((b, i) => i < BARS_BUSIEST || b.id === me) : brokers;
  return [...kept]
    .sort((a, b) => a.id - b.id)
    .map((b) => ({ id: b.id, label: many ? '' : String(b.id), v: of(b), me: b.id === me, tip: say(b, of(b)) }));
}
