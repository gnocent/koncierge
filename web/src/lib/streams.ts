// What the screens of the Kafka Streams applications judge from what the server said: the age of
// a reading, the return after lost instances, the state of an application.
import type { StreamApp } from './api';

/** The instances of an application of the list: the machines of the last pass, never the threads of its group (`members`); null where they are not known. */
export function instanceCount(a: { instances?: { known: boolean; items: unknown[] | null } }): number | null {
  return a.instances?.known && a.instances.items ? a.instances.items.length : null;
}

/** The structure is unknown when no internal topic was found: one empty sub-topology and no store. */
export const structureUnknown = (a: { subtopologies: number; stores: number }) => a.subtopologies <= 1 && a.stores === 0;

/** A reading older than this (against the date of the server) is said so: the cards stay those of the last reading. */
export const STALE_MS = 5 * 60_000;

/** The date of a live reading that is stale, by the date the server gave with it; undefined when fresh, at a date, or when the server gave none. */
export function staleSinceOf(x: { live?: boolean; at: number; now_ms?: number } | null | undefined): number | undefined {
  return x?.live && x.now_ms && x.now_ms - x.at > STALE_MS ? x.at : undefined;
}

/** A pass older than this (against the date of the server) is said so: its judgments are not told as current. */
export const PASS_OLD_MS = 20 * 60_000;

/** The date of the pass of a live reading whose judgments are old, by the dates the server gave; undefined when fresh, at a date, or when the server gave none. */
export function passOldSince(x: { live?: boolean; pass_at?: number; now_ms?: number } | null | undefined): number | undefined {
  return x?.live && x.pass_at && x.now_ms && x.now_ms - x.pass_at > PASS_OLD_MS ? x.pass_at : undefined;
}

/** How far an application that lost instances has come back: the machines present against those of before, 0 to 1; none where nothing was lost. */
export function recoveryShare(a: { instances?: { known: boolean; items: unknown[] | null; before: { state: string; count: number } } }): number | undefined {
  const n = instanceCount(a);
  const before = a.instances?.before;
  if (n === null || !before || before.state !== 'dropped' || before.count <= 0) return undefined;
  return Math.min(1, n / before.count);
}

export type StreamLevel = 'ok' | 'warn' | 'bad' | 'mute';

/** What the page says of the application at the top, worst first: stopped, an anomaly, an old reading, a lag that rises, else nothing to report. */
export function streamEtat(
  a: Pick<StreamApp, 'anomalies' | 'members' | 'instances' | 'lags'>,
  stale: boolean,
): { niveau: StreamLevel; why: 'stopped' | 'anomaly' | 'stale' | 'rising' | 'ok' } {
  if (a.members === 0 && a.instances?.known === true) return { niveau: 'bad', why: 'stopped' };
  if (a.anomalies.length > 0) return { niveau: 'bad', why: 'anomaly' };
  if (stale) return { niveau: 'warn', why: 'stale' };
  if (a.lags?.some((l) => l.rising)) return { niveau: 'warn', why: 'rising' };
  return { niveau: 'ok', why: 'ok' };
}
