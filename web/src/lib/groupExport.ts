// The rows of the export of the positions of a consumer group, one per partition. Pure.
import type { Position } from './api/groups';

/** `read`: msg/s by « topic|partition », as the page holds it. A rate that is not measured is null: an empty cell, never 0. */
export function positionRows(positions: Position[], read: ReadonlyMap<string, number | null>, memberName: (id: string) => string) {
  return positions.map((p) => ({ topic: p.topic, partition: p.partition, member: p.member ? memberName(p.member) : '', commit: p.commit, end: p.end, lag: p.lag, beyond_end: p.beyond_end, read_rate: read.get(`${p.topic}|${p.partition}`) ?? p.rate ?? null }));
}
