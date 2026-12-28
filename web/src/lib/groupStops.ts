// What a rebalance does to a consumer group, and how long it stopped: the one place the screens read it, as the assistant does
// (`internal/assistant/diagnose.go`).

/** `all`: every rebalance stops every member; `none`: the group moves partitions without stopping everyone; `unknown`: Kafka does not say. */
export type StopKind = 'all' | 'none' | 'unknown';

/**
 * `stops` absent means the group does not stop, or that its assignor is not known: only a cooperative assignor or the consumer
 * protocol say it does not.
 */
export function stopKind(summary: { stops?: boolean; protocol?: string; type?: string }): StopKind {
  if (summary.stops) return 'all';
  return summary.protocol === 'cooperative-sticky' || summary.type === 'consumer' ? 'none' : 'unknown';
}

/** The time the rebalances took, and whether it is a floor: a duration that is a bound, or missing, makes the total a floor. */
export function stoppedTime(turns: { durationMs?: number | null; durationBound?: boolean }[]): { ms: number; atLeast: boolean } {
  let ms = 0;
  let atLeast = false;
  for (const e of turns) {
    if (!e.durationMs || e.durationBound !== false) atLeast = true;
    ms += e.durationMs ?? 0;
  }
  return { ms, atLeast };
}
