// Why a value of the map is missing or estimated, as the key of its bubble. Pure.
import type { LotMeasure } from '../../../lib/api/home.ts';

export type Why = LotMeasure['why'];

/** What a broker gives out: not attributed when its consumers may read a copy, deduced from positions when estimated. */
export function readWhy(why: Why, value: number | null | undefined, estimated: boolean) {
  if (value === null || value === undefined) return why === 'rack_aware' ? ('pb.why.rackAware' as const) : why === 'config_unread' ? ('pb.why.configUnread' as const) : undefined;
  return estimated ? ('pb.why.readEstimated' as const) : undefined;
}

/** A missing CPU or memory: only the machine says them. */
export function machineWhy(why: Why, value: number | null | undefined) {
  if (value !== null && value !== undefined) return undefined;
  return why === 'no_agent' ? ('pb.why.noAgent' as const) : why === 'not_kept' ? ('pb.why.notKept' as const) : ('pb.why.noHost' as const);
}
