// How grave the points of a cluster are, said the same by its card and by the column. Pure.
import type { Severity } from '../../lib/api/home';

/** `act`: severe, already there or announced. `watch`: the others already there. `ahead`: the others announced. */
export type Gravity = 'act' | 'watch' | 'ahead';
export const GRAVITIES = ['act', 'watch', 'ahead'] as const;

/** Null for a point for information, which counts nowhere. The server puts a severe risk among those to come (`counts.upcoming`): a red
 *  cluster would then have nothing to act on. */
export const gravity = (severity: Severity, risk: boolean): Gravity | null => (severity === 'severe' ? 'act' : severity !== 'warn' ? null : risk ? 'ahead' : 'watch');
