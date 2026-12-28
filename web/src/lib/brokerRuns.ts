// What the departures of a broker say once read with care (BrokerRuns). Pure: no text, no page.
import type { RunLine } from './api';

/** When a line says the broker left: the departure, or the return minus the absence when only the return was written. */
export const leftOf = (l: RunLine): number | undefined => l.left_at ?? (l.back_at !== undefined && l.down_ms ? l.back_at - l.down_ms : undefined);

/** The most recent departure of the list, whatever the order of the lines. */
export function latestLine(items: RunLine[]): RunLine | undefined {
  let best: RunLine | undefined;
  for (const l of items) if (leftOf(l) !== undefined && (!best || (leftOf(l) as number) > (leftOf(best) as number))) best = l;
  return best;
}

/**
 * The departure without return of the latest line, and what is known of it: `lost` when the page knows the broker is lost (it is
 * away); otherwise its return is not established (the log of the metadata did not write it). Older lines without return say nothing.
 */
export function pendingDeparture(items: RunLine[], lost: boolean): { line: RunLine; away: boolean } | undefined {
  const l = latestLine(items);
  if (!l || l.back_at !== undefined || l.left_at === undefined) return undefined;
  return { line: l, away: lost };
}

/** The absences of the lines that cut the window [from, end]: a line without return lasts to `end`; a line without a date of departure and without duration says nothing. */
export function absencesIn(items: RunLine[], from: number, end: number): { from: number; to: number }[] {
  const out: { from: number; to: number }[] = [];
  for (const l of items) {
    const a = leftOf(l);
    if (a === undefined) continue;
    const b = l.back_at ?? end;
    if (b < from || a > end) continue;
    out.push({ from: Math.max(from, a), to: Math.min(end, b) });
  }
  return out.sort((x, y) => x.from - y.from);
}

/** The time it ran in [from, end]: the window minus the absences. Nothing when the log is not read (`read` false): a bar would say it ran. */
export function runningIn(items: RunLine[], from: number, end: number, read: boolean): { from: number; to: number }[] {
  if (!read) return [];
  const out: { from: number; to: number }[] = [];
  let cur = from;
  for (const g of absencesIn(items, from, end)) {
    if (g.from > cur) out.push({ from: cur, to: g.from });
    cur = Math.max(cur, g.to);
  }
  if (cur < end) out.push({ from: cur, to: end });
  return out;
}

/** The departures drawn as marks in [from, end]. */
export const marksIn = (items: RunLine[], from: number, end: number): RunLine[] => items.filter((l) => { const a = leftOf(l); return a !== undefined && a >= from && a <= end; });

/** "Started since": hidden while a departure without return contradicts it (the broker is lost, or left after the start). */
export const startedShown = (startedAt: number | undefined, pending: { line: RunLine; away: boolean } | undefined): boolean =>
  startedAt !== undefined && !(pending && (pending.away || startedAt <= (leftOf(pending.line) ?? 0)));

/** What "no departure" covers: the whole span, or only the history the cluster keeps (`since`, ms). */
export function noneSpan(end: number, kept: number, historyFrom: number | undefined): { full: boolean; since: number } {
  const start = end - kept;
  return historyFrom !== undefined && historyFrom > start ? { full: false, since: historyFrom } : { full: true, since: start };
}
