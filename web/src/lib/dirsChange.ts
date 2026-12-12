// What the return of a broker with other log directories costs, said without more than is known. Pure.
import type { DirsChange, LogDir } from './api';

/** `all`: no replica has a size; `partial`: the size covers only the replicas that have one, `without` do not. */
export function dirsCost(c: Pick<DirsChange, 'replicas' | 'gap' | 'unknown'>): { kind: 'all' | 'partial' | 'full'; size: number; without: number } {
  const without = c.unknown ?? 0;
  const size = c.gap ?? 0;
  if (c.replicas > 0 && without >= c.replicas) return { kind: 'all', size: 0, without };
  return { kind: without > 0 ? 'partial' : 'full', size, without };
}

/** The replicas a directory leads, as the broker's own reading of its directories says (`led`): the topics of the inside stop at 20, so their sum is not it. Null when not told. */
export function dirLed(dirs: Pick<LogDir, 'dir' | 'led'>[] | null | undefined, dir: string): number | null {
  return (dirs ?? []).find((d) => d.dir === dir)?.led ?? null;
}
