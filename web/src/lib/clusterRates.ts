// The produced and read rates of a whole cluster, added up from its families: the one source and the one
// bound for the blocks "Produced" and "Read" of the summary bands (overview, organization, groups).
// One page of 1,000 families is read; a cluster with more is cut there and says so (`partial`).
import { api } from './api';

const pageSize = 1000;

export interface ClusterRates {
  /** Produced into the topics, in msg/s. */
  produced: number;
  /** Read of them by the groups, in msg/s. */
  read: number;
  /** `produced` in bytes/s, estimated from the mean size of the messages (≈); absent when no family has one. */
  bytes?: number;
  /** A topic with a rate and no mean size is not counted: `bytes` is a floor. */
  bytesPartial: boolean;
  /** More families than the page holds: the sums leave the others out. */
  partial: boolean;
  /** How many families the cluster has. */
  total: number;
}

export async function clusterRates(cluster: string, at?: number, signal?: AbortSignal): Promise<ClusterRates> {
  const page = await api.families(cluster, { limit: pageSize, offset: 0, at }, signal);
  const items = page.items ?? [];
  let produced = 0;
  let read = 0;
  let bytes: number | undefined;
  let bytesPartial = false;
  for (const f of items) {
    produced += f.rate ?? 0;
    read += f.read;
    if (f.bytes_rate !== undefined) bytes = (bytes ?? 0) + f.bytes_rate;
    if (f.bytes_partial || ((f.rate ?? 0) > 0 && f.bytes_rate === undefined)) bytesPartial = true;
  }
  return { produced, read, bytes, bytesPartial, partial: page.total > items.length, total: page.total };
}
