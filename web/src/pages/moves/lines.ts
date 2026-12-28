// The partitions of a job as the screen counts them: when its short lines are read again, and how many a filter keeps. Pure.

export const ROWS_MS = 10_000;

export interface LinesRead { job: number; at: number; state: string }

/** A job that ends between two readings leaves lines that still say "on the way": a change of its state reads them again. */
export const linesStale = (read: LinesRead, job: { id: number; state: string; active: boolean }, now: number): boolean =>
  job.id !== read.job || job.state !== read.state || (job.active && now - read.at >= ROWS_MS);

/** The lines of the list: those of the reason when the list is kept on one, else those of the state, else all of them. */
export function lineCount(counts: Partial<Record<string, number>>, filter?: string, reason?: string, failures: { error: string; n: number }[] = []): number {
  const told = reason === undefined ? undefined : failures.find((f) => f.error === reason)?.n;
  return told ?? (filter ? (counts[filter] ?? 0) : Object.values(counts).reduce<number>((n, c) => n + (c ?? 0), 0));
}
