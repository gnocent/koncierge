// What the first paragraph of « Que faire ? » of a topic says when writes are slow: the broker that makes them wait, or the slow brokers that lead
// its partitions. Pure: the route `writes` and the partitions of the topic in, a plain description out (the words and links are the page's).
import type { Writes } from '../api/writes';

interface Placed {
  leader: number;
  replicas: number[];
}

/** `named`: the cause is a broker that is late to copy, `n` partitions of the topic have a copy on it; `led`: slow brokers lead `n` partitions of the topic. */
export type TopicSlow =
  | { kind: 'named'; broker: number; since: number; n: number; total: number }
  | { kind: 'led'; brokers: number[]; since: number; n: number; total: number };

/** Nothing for any state but `slow`, for a slowness that no broker of the topic has a part in, and for one that is not dated. */
export function topicSlow(w: Writes | null | undefined, parts: Placed[] | null | undefined): TopicSlow | null {
  if (!w || w.state !== 'slow' || !parts?.length) return null;
  const total = parts.length;
  const cause = w.cause?.step === 'copies' ? w.cause.broker : undefined;
  if (cause !== undefined) {
    const n = parts.filter((p) => p.replicas.includes(cause)).length;
    const since = w.brokers?.find((b) => b.id === cause)?.since ?? w.since;
    if (n > 0 && since !== undefined) return { kind: 'named', broker: cause, since, n, total };
  }
  const slow = new Map((w.brokers ?? []).filter((b) => b.state === 'slow').map((b) => [b.id, b.since ?? w.since]));
  const led = parts.filter((p) => slow.has(p.leader));
  const brokers = [...new Set(led.map((p) => p.leader))].sort((a, b) => a - b);
  const dates = brokers.map((id) => slow.get(id)).filter((d): d is number => d !== undefined);
  if (!led.length || !dates.length) return null;
  return { kind: 'led', brokers, since: Math.min(...dates), n: led.length, total };
}
