// What the column on the right of the tab Replicas says and prepares: the partition chosen, the one thing to do, the body of a move. Pure.
import type { ActionBody } from '../../../lib/api';
import type { ServedAdvice } from '../../../lib/api/advice';
import type { BrokerReplicas, ReplicaRow, ReplicaTopic } from '../../../lib/api/home';
import type { Lu } from './address';
import type { TopicLine } from './facts';

/** `<topic>/<n>` of the partition on view: the one of the address; without one, the heavy one, or the first this broker leads. None for a
 *  broker gone or when what is late comes from one broker: the column then speaks of them. */
export function chosenOf(data: BrokerReplicas, lu: Lu | null, lines: TopicLine[], filtered: boolean): string | null {
  if (lu) return lu.kind === 'partition' ? `${lu.topic}/${lu.partition}` : null;
  if (data.state === 'lost' || data.summary.late_source !== undefined) return null;
  const heavy = data.summary.heavy;
  if (heavy && !filtered) return `${heavy.topic}/${heavy.partition}`;
  const first = lines[0]?.topic;
  const r = first?.replicas.find((x) => x.role === 'leader') ?? first?.replicas[0];
  return r ? `${first!.topic}/${r.id}` : null;
}

export function rowOf(topics: ReplicaTopic[], key: string | null): { topic: ReplicaTopic; r: ReplicaRow } | null {
  for (const topic of topics) {
    const r = topic.replicas.find((x) => `${topic.topic}/${x.id}` === key);
    if (r) return { topic, r };
  }
  return null;
}

/** The move of one replica of this broker: that partition and no other, never the whole broker. The advised broker only for the partition advised. */
export function moveBody(advice: ServedAdvice[] | undefined, id: number, topic: string, partition: number): ActionBody {
  const a = advice?.find((x) => x.code === 'move');
  const to = a?.code === 'move' && a.topic === topic && a.partition === partition ? a.to : undefined;
  return { kind: 'placement.move', parts: [{ topic, partitions: [partition] }], from: [id], ...(to === undefined ? {} : { brokers: [to] }) };
}

/** One sentence of « Que faire ? »: its key in the catalogue, what fills it, and the number that chooses its plural. */
export interface Sentence {
  key: string;
  vars?: Record<string, string | number>;
  n?: number;
}

/** What this tab alone knows of a stop or of another directory, and the broker whose health is then worth a look: what to do about the broker is the
 *  server's, said on every tab. `crowd`: the brokers to leave running are not listed. */
export function adviceOf(data: BrokerReplicas, crowd: boolean, id?: number, quiet = false): { say: Sentence[]; health?: number } {
  // A past date, or a reading that failed since; a broker unheard or set aside, of which nothing more is known.
  if (quiet || data.state === 'mute' || data.state === 'isolated') return { say: [] };
  const s = data.summary;
  if (data.state === 'lost') {
    const rows = (data.topics ?? []).flatMap((t) => t.replicas);
    const say: Sentence[] = [];
    const none = rows.filter((r) => r.left === 0).length;
    if (none) say.push({ key: 'brep.side.noCopy', vars: { count: none }, n: none });
    const held = rows.filter((r) => r.left > 0);
    if (held.length) {
      const k = Math.min(...held.map((r) => r.left));
      // `n` chooses the plural and fills `{n}`: the count of partitions goes under another name.
      say.push({ key: 'brep.side.fewCopies', vars: { count: held.filter((r) => r.left === k).length, k }, n: k });
    }
    return { say };
  }
  // Under `dir` the screen speaks of one directory, but a stop takes the whole broker.
  const w = data.whole ?? s;
  const keep = crowd ? [] : (w.keep ?? []).slice(0, 4);
  const keeps: Sentence[] = keep.length === 1 ? [{ key: 'brep.side.keepOne', vars: { id: keep[0] } }] : keep.length ? [{ key: 'brep.side.keep', vars: { list: keep.join(', ') } }] : [];
  const stops: Sentence[] = [];
  if (w.offline) stops.push({ key: 'brep.side.alsoStop.offline', vars: { n: w.offline }, n: w.offline });
  if (w.closed) stops.push({ key: 'brep.side.alsoStop.closed', vars: { n: w.closed }, n: w.closed });
  const elsewhere = (w.late ?? 0) - (s.late ?? 0);
  if (s.late && elsewhere > 0) return { say: [{ key: 'brep.side.lateElsewhere', vars: { n: elsewhere }, n: elsewhere }, ...stops, ...keeps] };
  if (s.late) return { say: keeps };
  if (w.late) return { say: [{ key: 'brep.side.lateElsewhere', vars: { n: w.late }, n: w.late }, ...stops, ...keeps], health: w.late_source ?? id };
  if (w.offline && w.closed) return { say: [{ key: 'brep.side.wouldStop.both', vars: { offline: w.offline, n: w.closed }, n: w.closed }] };
  if (w.offline) return { say: [{ key: 'brep.side.wouldStop.offline', vars: { n: w.offline }, n: w.offline }] };
  if (w.closed) return { say: [{ key: 'brep.side.wouldStop.closed', vars: { n: w.closed }, n: w.closed }] };
  return { say: [] };
}

/** « Lui en donner »: the broker alone receives, so never one that is gone, silent or isolated. */
export function giveBody(data: Pick<BrokerReplicas, 'state' | 'brokers'>, id: number): { kind: 'placement.rebalance'; avoid: number[] } | null {
  if (!data.brokers || data.state === 'lost' || data.state === 'mute' || data.state === 'isolated') return null;
  return { kind: 'placement.rebalance', avoid: data.brokers.filter((b) => b.id !== id && !b.lost).map((b) => b.id) };
}
