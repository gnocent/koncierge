// What moves outside the jobs, put in the words of a job's drawing: the partitions under way, those arrived since it was seen, and the
// brokers that the server names. Pure.
import type { MoveProgress, MoveRow } from '../../lib/api/actions';
import type { Outside } from '../../lib/api/outside';
import { modelOf, NEW_COPY, type Model } from './model.ts';

export function outsideRows(o: Outside): MoveRow[] {
  const under = o.moves.flatMap((m) => m.parts.map((p): MoveRow => {
    const adding = p.adding ?? [];
    const before = [...p.to.filter((id) => !adding.includes(id)), ...(p.removing ?? []).filter((id) => !p.to.includes(id))];
    return { t: m.topic, p: p.partition, before, after: p.to, bytes: (p.size ?? 0) * adding.length, copied: p.copied, state: 'moving' };
  }));
  const landed = (o.arrivals ?? []).map((a): MoveRow => ({ t: a.topic, p: a.partition, before: a.from, after: a.to, bytes: a.size * a.to.filter((id) => !a.from.includes(id)).length, state: 'done' }));
  return [...under, ...landed];
}

const UNLISTED = Number.MIN_SAFE_INTEGER;

/** The server lists a few partitions of each topic only, and does not always say so. */
export const outsideCut = (o: Outside): boolean => o.moves.reduce((n, m) => n + m.parts.length, 0) < o.move_partitions;

const STALE_MS = 5 * 60_000;

/** The date of the reading when it no longer says what moves now: old, or the screen no longer reads (`failedSince`). */
export const outsideStale = (o: Outside, now: number, failedSince: number | null): number | undefined =>
  failedSince !== null || now - o.moves_at > STALE_MS ? o.moves_at : undefined;

/** Null when the server names no broker that receives: there is nothing to draw. */
export function outsideDrawing(o: Outside): { model: Model; progress: MoveProgress } | null {
  const receivers = o.receivers ?? [];
  if (!receivers.length) return null;
  const rows = outsideRows(o);
  const landed = rows.filter((r) => r.state === 'done').reduce((n, r) => n + r.bytes, 0);
  const progress = {
    receivers,
    givers: o.givers ?? [],
    bytes_known: o.moves.every((m) => m.parts.every((p) => p.size !== undefined)),
    to_copy: receivers.reduce((n, r) => n + r.total_bytes, landed),
    copied: receivers.reduce((n, r) => n + r.copied_bytes, landed),
    copied_at_least: receivers.some((r) => r.copied_at_least),
    samples: [],
  } as unknown as MoveProgress;
  const model = modelOf(rows, progress);
  // A broker that the server does not name has no place in the drawing: no ribbon goes to it.
  const gives = new Set(model.givers.map((g) => g.broker));
  const takes = new Set(model.receivers.map((r) => r.broker));
  const pairs = model.pairs.filter((p) => (p.from === NEW_COPY || gives.has(p.from)) && takes.has(p.to));
  if (!outsideCut(o)) return { model: { ...model, pairs }, progress };
  // The list is cut: what is left of a ribbon or of a giver cannot be summed from it. The pair to no broker is never drawn, it
  // keeps a giver with no listed partition from reading as done.
  const unsaid = [...gives].map((from) => ({ from, to: UNLISTED, partitions: 0, total: 0, copied: null }));
  return { model: { ...model, pairs: [...pairs.map((p) => ({ ...p, copied: null, atLeast: true })), ...unsaid] }, progress };
}
