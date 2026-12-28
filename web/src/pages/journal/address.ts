// The address of the Journal of a cluster: what it says, and the older ones it still understands. Pure: no Svelte, no DOM, no clock.

const HOUR = 3_600_000;
/** The windows of the foot, shortest first. */
const WINDOWS: [string, number][] = [['1h', HOUR], ['6h', 6 * HOUR], ['24h', 24 * HOUR], ['7d', 7 * 24 * HOUR], ['15d', 15 * 24 * HOUR]];
/** The week is offered to who reads less than it. */
export const offersWeek = (ms: number) => ms < 7 * 24 * HOUR;
/** The shortest window of the foot that holds `ms`; undefined: none does. */
const holding = (ms: number) => WINDOWS.find(([, w]) => w >= ms)?.[0];

export interface JournalAddress {
  view: 'drawing' | 'table';
  /** Undefined: by account, or by object when there is one account only. */
  by?: 'actor' | 'object';
  /** What is opened, as the frieze names it: `gesture:88`, `gesture:c:<change>`, `alert:12`, `operation:d3`. */
  chosen?: string;
  /** The table reads the journal with no lower bound: an older address asked for more than the foot holds. */
  unbounded: boolean;
}

/** The parameters to change so that an older address reads as today's, at the instant `now`; undefined when there is none. */
export function translate(q: URLSearchParams, now: number): Record<string, string | undefined> | undefined {
  const patch: Record<string, string | undefined> = {};
  if (q.get('as') === 'frieze') patch.as = undefined;
  const period = q.get('period');
  // Everything, or more than the longest window: the table, which reads back as far as it is asked to.
  const everything = () => Object.assign(patch, { as: 'table', period: 'all' });
  if (period === 'all') {
    if (q.get('as') !== 'table') everything();
  } else if (period !== null && q.get('as') !== 'table') {
    patch.period = undefined;
    if (period === '24h' || period === '7d') patch.win = period;
    else if (period === '30d') everything();
    else if (period === 'other') {
      const from = Number(q.get('from'));
      const to = Number(q.get('to'));
      patch.from = patch.to = undefined;
      if (to > 0) patch.at = String(to);
      const win = from > 0 ? holding((to > 0 ? to : now) - from) : undefined;
      if (win) patch.win = win;
      else if (from > 0 || to > 0) everything();
    }
  }
  return Object.keys(patch).length ? patch : undefined;
}

export function readAddress(q: URLSearchParams): JournalAddress {
  const by = q.get('by');
  const entry = q.get('entry');
  const sel = q.get('sel');
  return {
    view: q.get('as') === 'table' ? 'table' : 'drawing',
    by: by === 'actor' || by === 'object' ? by : undefined,
    chosen: entry ? `gesture:${entry}` : sel && /^(alert|operation):./.test(sel) ? sel : undefined,
    unbounded: q.get('period') === 'all',
  };
}

export const axisOf = (by: JournalAddress['by'], people: number): 'actor' | 'object' => by ?? (people === 1 ? 'object' : 'actor');

/** The parameters of a choice (null: none): a gesture is `entry`, anything else `sel`, never both. */
export function choose(id: string | null): { entry: string | undefined; sel: string | undefined } {
  const entry = id?.startsWith('gesture:') ? id.slice('gesture:'.length) : undefined;
  return { entry, sel: entry ? undefined : (id ?? undefined) };
}
