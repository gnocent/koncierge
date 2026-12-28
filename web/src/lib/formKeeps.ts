// What a form that writes must not lose between what it read and what it sends or shows.
import type { BulkResult } from './api';

const MIB = 1024 * 1024;
const inBytes = (k: string) => k.endsWith('_byte_rate');

/** A quota limit the way the form says it: MiB/s for the bytes, never rounded down to nothing. */
export function limitShown(key: string, v: number): number {
  if (!inBytes(key)) return v;
  return Math.round((v / MIB) * 1000) / 1000 || v / MIB;
}

/** The way the API takes it. A limit that the form still shows as it was read goes back untouched. */
export function limitSent(key: string, shown: number, was: number | undefined): number {
  if (was !== undefined && limitShown(key, was) === shown) return was;
  return inBytes(key) ? Math.round(shown * MIB) : shown;
}

/** The bytes per second to say when the figure in MiB/s would read « 0 », that is a client shut out; null when the figure says it. */
export function limitBytes(key: string, shown: number, was: number | undefined): number | null {
  return inBytes(key) && shown > 0 && shown < 0.001 ? limitSent(key, shown, was) : null;
}

interface PlanTopic {
  topic: string;
  partitions: number[];
}

/** The topics of a plan beside the one of the page, which the form has to read. */
export function planTopics(parts: PlanTopic[] | undefined, page: string | undefined): PlanTopic[] {
  return (parts ?? []).filter((x) => x.topic !== page);
}

export function stillAwaited(awaited: PlanTopic[], read: string): PlanTopic[] {
  return awaited.filter((x) => x.topic !== read);
}

/** What an undo can say of what the job moved. */
export function undoView(back: unknown[] | null, failed: boolean): 'loading' | 'failed' | 'none' | 'list' {
  if (failed) return 'failed';
  if (!back) return 'loading';
  return back.length ? 'list' : 'none';
}

/** The balance of a bulk gesture: from its answer, whatever the panel and the filters became since. */
export function bulkBalance(res: BulkResult | undefined, at: number, cluster: string): Balance | null {
  return res ? { at, cluster, op: res.op, res } : null;
}

/** A bulk gesture as it was asked: its cluster is kept with it, the screen may show another when the answer comes. */
export interface BulkAsk {
  op: BulkResult['op'];
  names: string[];
  connect: string;
  cluster: string;
}

export const bulkAnswer = (sent: BulkAsk, res: BulkResult | undefined, at: number) => bulkBalance(res, at, sent.cluster);

export interface Balance {
  at: number;
  cluster: string;
  op: BulkResult['op'];
  res: BulkResult;
}

/** An answer that is read nowhere else goes to the screen that asked, even when its panel has left: the balance of a bulk, line by line. */
export const givenOnce = (kind: string) => kind === 'connector.bulk';

/** The page keeps one balance per cluster and Connect: an answer that comes late hides no other. */
export type Balances = Record<string, Balance>;
export const balanceKey = (cluster: string, connect: string) => JSON.stringify([cluster, connect]);
export const withBalance = (kept: Balances, b: Balance): Balances => ({ ...kept, [balanceKey(b.cluster, b.res.connect)]: b });
export const withoutBalance = (kept: Balances, cluster: string, connect: string): Balances => Object.fromEntries(Object.entries(kept).filter(([k]) => k !== balanceKey(cluster, connect)));

/** Whether a balance that the page keeps belongs to the cluster and the Connect cluster on show. */
export const balanceHere = (b: { cluster: string; res: { connect: string } } | null, cluster: string, scope: string) => !!b && b.cluster === cluster && b.res.connect === scope;
