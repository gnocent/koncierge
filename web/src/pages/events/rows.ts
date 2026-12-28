// The lines of the table of the Events screen: one for what a capture saw of one type. Pure.
import type { EventGroup, StoredEvent } from '../../lib/api';
import type { Sev } from './address';

export interface Line {
  key: string;
  group: EventGroup;
  level: Sev;
  /** Its event, when the line holds one only and it was read. */
  own?: StoredEvent;
  /** A date of the log of the metadata, not that of a capture. */
  exact: boolean;
  /** The objects the line sums up beyond the one it names: several events may be about one. */
  others: number;
  /** Who did it, as the event says: an account, `koncierge`, `outside`. */
  by?: string;
}

export const lineKey = (g: EventGroup) => `${g.ts_hi}:${g.type}${g.ts_lo !== 0 && g.ts_lo === g.ts_hi ? ':exact' : ''}`;

export const levelOf = (g: EventGroup): Sev => g.level ?? g.severity;

export function linesOf(groups: EventGroup[], ownOf: (g: EventGroup) => StoredEvent | undefined): Line[] {
  return groups.map((g) => {
    const own = g.count === 1 ? ownOf(g) : undefined;
    const by = own?.details.actor ?? own?.details.by;
    return { key: lineKey(g), group: g, level: levelOf(g), own, exact: g.ts_lo !== 0 && g.ts_lo === g.ts_hi, others: Math.max(0, (g.objects ?? g.count) - 1), by: typeof by === 'string' && by ? by : undefined };
  });
}

/** The line a choice of the address names (`<ts>:<type>[:exact]`); a label of the frieze gives the date of an event, within the second of its line. */
export function findLine(groups: EventGroup[], ev: string): EventGroup | undefined {
  const [ts, type] = ev.split(':');
  return groups.find((g) => lineKey(g) === ev) ?? groups.find((g) => g.type === type && Math.abs(g.ts_hi - Number(ts)) < 1000);
}

/** The line of the stop or of the lost disk that the column tells when nothing is chosen. */
export function causeLine(groups: EventGroup[], moment: { at?: number; brokers?: number[] } | undefined): string | undefined {
  const at = moment?.at;
  const broker = moment?.brokers?.[0];
  if (at === undefined || broker === undefined) return undefined;
  const g = groups.find((x) => /^(broker_left|broker_restarted|log_dir_offline)$/.test(x.type) && x.subject.split('/')[0] === String(broker) && Math.abs(x.ts_hi - at) < 120_000);
  return g && lineKey(g);
}

export const LEVELS: Sev[] = ['severe', 'warn', 'info', 'expected'];

/** The one object of the alerts a moment gathers; none when they are about several. */
export function causeObject<O extends { kind: string; name?: string }>(episodes: readonly number[] | undefined, alerts: readonly { id: number; object: O; objects?: unknown[] }[]): O | undefined {
  const of = alerts.filter((a) => episodes?.includes(a.id));
  if (!of.length || of.some((a) => (a.objects?.length ?? 0) > 1 || a.object.kind !== of[0].object.kind || a.object.name !== of[0].object.name)) return undefined;
  return of[0].object;
}
