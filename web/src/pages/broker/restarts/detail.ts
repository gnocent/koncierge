// What the column on the right of the tab Restarts is about, and what « Que faire ? » says of it. Pure: no Svelte, no DOM, no clock.
import type { BrokerRuns } from '../../../lib/api/home';
import type { RestartReady } from '../../../lib/api/operations';
import type { Scope } from './address';

/** The case on the screen, the first that applies; null when nothing is known. */
export type Case = 'away' | 'catching' | 'stopped' | 'late' | 'mover' | 'yes' | 'yes_but' | 'no' | 'unknown';

export function caseOf({ by, ready, runs, lost }: { by: Scope; ready?: RestartReady; runs?: BrokerRuns; lost: boolean }): Case | null {
  if (by === 'broker') {
    if (lost || runs?.now?.phase === 'away') return 'away';
    if (runs?.now?.phase === 'catching') return 'catching';
  }
  if (!ready) return null;
  const verdict = ready.ready.verdict;
  if (verdict === 'wait') return ready.stopped?.length ? 'stopped' : ready.late?.length ? 'late' : 'unknown';
  if (verdict === 'no' || verdict === 'unknown') return verdict;
  if (ready.last && by === 'broker') return 'mover';
  // Voters that run nobody knows where may decide the quorum: that is not a yes.
  if (verdict === 'yes' && ready.quorum && ready.quorum.kept === undefined) return 'unknown';
  return verdict;
}

/** The lines of « Exporter »: every departure held, what is not measured left out. */
export const exportRows = (runs: BrokerRuns) =>
  runs.items.map((l) => ({
    left_at: l.left_at,
    back_at: l.back_at,
    down_ms: l.down_ms,
    synced_at: l.synced_at,
    led_at: l.led_at,
    how: l.how ?? 'unknown',
    how_by: l.how_by,
    release_from: l.release?.from,
    release_to: l.release?.to,
  }));

/** « Under their ISR minimum » of an impact: with a minimum not read, the count is only a floor, and 0 is not known. */
export function underMin(i: { under_min_isr: number; min_unknown?: number }, num: (n: number) => string, tn: (key: 'impact.minUnread' | 'impact.minUnreadAtLeast', n: number, vars: Record<string, string>) => string): { value: string } {
  const n = i.min_unknown;
  if (!n) return { value: num(i.under_min_isr) };
  return { value: tn(i.under_min_isr ? 'impact.minUnreadAtLeast' : 'impact.minUnread', n, { n: num(n), v: num(i.under_min_isr) }) };
}
