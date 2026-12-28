// The addresses of the Operations screen: two tabs, In progress (`block` absent) and History (`block=history`), the old ones translated
// into them. Pure: the page applies the patch with `router.set`.
import type { OperationState } from '../../lib/api/operations';

export type Pane = 'follow' | 'history';
export const paneOf = (q: URLSearchParams): Pane => (q.get('block') === 'history' ? 'history' : 'follow');
export const isTable = (q: URLSearchParams): boolean => q.get('as') === 'table';

/** What to change in an address of before, null when it stands. `opState` is that of `op`, once read. */
export function translate(q: URLSearchParams, opState?: OperationState): Record<string, string | null> | null {
  const block = q.get('block');
  // `versions` leads to another screen, `history` is where it should be.
  if (block !== null && block !== 'follow' && block !== 'declared') return null;
  // A job, a restart seen or an operation that is over are read in the history.
  if (q.has('job') || q.has('seen') || (q.has('op') && opState === 'ended')) return { block: 'history' };
  return block === null ? null : { block: null };
}

/** The line chosen in In progress (`lu`; `unit` is taken by the form). */
export type Lu = { kind: 'broker' | 'job'; id: number } | { kind: 'unit'; name: string };

export function parseLu(v: string | null): Lu | undefined {
  const at = v?.indexOf(':') ?? -1;
  if (!v || at < 0) return undefined;
  const kind = v.slice(0, at), rest = v.slice(at + 1);
  if (!rest) return undefined;
  if (kind === 'unit') return { kind, name: rest };
  return (kind === 'broker' || kind === 'job') && /^\d+$/.test(rest) ? { kind, id: Number(rest) } : undefined;
}

export const luParam = (lu: Lu): string => `${lu.kind}:${lu.kind === 'unit' ? lu.name : lu.id}`;

/** Where a line of the history comes from (`origin`, several joined by commas; absent: all). */
export const ORIGINS = ['declared', 'job', 'seen', 'outside'] as const;
export type Origin = (typeof ORIGINS)[number];

export function parseOrigins(v: string | null): Origin[] {
  const said = new Set((v ?? '').split(','));
  return ORIGINS.filter((o) => said.has(o));
}

export const originsParam = (l: readonly Origin[]): string | null => ORIGINS.filter((o) => l.includes(o)).join(',') || null;

/** Answers whether the cluster is another than at the last call: the first one is no change. */
export function clusterChanges(first: string): (cluster: string) => boolean {
  let last = first;
  return (cluster) => {
    const changed = cluster !== last;
    last = cluster;
    return changed;
  };
}
