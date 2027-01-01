// The table of the list of the Streams applications: what each column sorts on. Pure: no Svelte, no DOM, no clock.
import type { StreamItem } from '../../lib/api/ecosystem';
import { ordered } from './facts.ts';
import { instancesOf } from './instances.ts';

export type Col = 'app' | 'wrong' | 'topics' | 'steps' | 'states' | 'kept' | 'back' | 'instances' | 'lag' | 'oldest';

const statesOf = (a: StreamItem) => a.steps.reduce((n, s) => n + s.stores.length, 0);

/** What a column sorts on; null where not known. `rank`: of `wrong`, the higher the graver. */
function value(a: StreamItem, col: Col, rank: Map<StreamItem, number>): number | string | null {
  switch (col) {
    case 'app':
      return a.name;
    case 'wrong':
      return a.findings ? rank.get(a)! : null;
    case 'topics':
      return a.sources.length;
    case 'steps':
      return a.steps.length || null;
    case 'states':
      return statesOf(a);
    case 'kept':
      return a.kept_total ?? null;
    case 'back':
      return a.back?.hi_ms ?? null;
    case 'instances':
      return instancesOf(a).here;
    case 'lag':
      return a.lag_known ? a.lag : null;
    case 'oldest':
      return a.behind_ms ?? (a.lag_known && a.lag === 0 ? 0 : null);
  }
}

/** What is not known stays last in both directions. */
export function sorted(items: StreamItem[], col: Col, down: boolean): StreamItem[] {
  const order = ordered(items);
  const rank = new Map(order.map((a, i) => [a, order.length - i]));
  return order.sort((a, b) => {
    const [x, y] = [value(a, col, rank), value(b, col, rank)];
    if (x === null || y === null) return x === y ? 0 : x === null ? 1 : -1;
    const d = typeof x === 'string' ? x.localeCompare(y as string) : x - (y as number);
    return down ? -d : d;
  });
}

/** What the tip of a step says of its age: null when it is not known, 'upToDate' under a minute, else the age in ms. The server judges each step
 * on its own topics: an age it gives is true, whatever is not known of the rest of the application. */
export function stepAge(behindMs: number | null | undefined): 'upToDate' | number | null {
  if (behindMs === null || behindMs === undefined) return null;
  return behindMs < 60_000 ? 'upToDate' : behindMs;
}
