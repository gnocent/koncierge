// What the lanes and the lines of the approvals compute. Pure: no Svelte, no DOM, no clock.
import type { ApprovalRequest } from '../../lib/api/actions';

/** The balance of an approved bulk of connectors; one with no answer, or skipped, is counted as failed: it was not done. */
export function lot(r: Pick<ApprovalRequest, 'kind' | 'state' | 'result'>): { done: number; refused: number; failed: number } | null {
  if (r.kind !== 'connector.bulk' || r.state !== 'executed' || !r.result) return null;
  try {
    const items = (JSON.parse(r.result) as { items?: { outcome: string }[] }).items;
    if (!Array.isArray(items)) return null;
    const of = (...o: string[]) => items.filter((i) => o.includes(i.outcome)).length;
    return { done: of('done'), refused: of('refused'), failed: of('unknown', 'skipped') };
  } catch {
    return null;
  }
}

/** The state of a request in the table: a lot says its counts there, and reads as done only when nothing was refused or failed. */
export function stateCell(r: Pick<ApprovalRequest, 'kind' | 'state' | 'result'>, state: string, [done, refused, failed]: string[], num: (n: number) => string): { text: string; tone?: string } {
  const bulk = lot(r);
  const open = r.state === 'failed' && /^(unknown|interrupted):/.test(r.result ?? '');
  const tone = open ? undefined : bulk && bulk.refused + bulk.failed ? 'bad' : ({ pending: 'warn', failed: 'bad', executed: 'ok' } as Record<string, string>)[r.state];
  return { text: bulk ? `${state} · ${done} ${num(bulk.done)} · ${refused} ${num(bulk.refused)} · ${failed} ${num(bulk.failed)}` : state, tone };
}

/** Where the chips of a lane go: as near as may be of the place their deadline asks, none over another; null when they cannot all hold. */
export function spread(spots: { x: number; w: number }[], width: number, gap = 6): number[] | null {
  if (spots.reduce((a, s) => a + s.w + gap, -gap) > width) return null;
  let edge = 0;
  const out = spots.map((s) => {
    const x = Math.max(edge, s.x);
    edge = x + s.w + gap;
    return x;
  });
  let limit = width;
  for (let i = out.length - 1; i >= 0; i--) {
    out[i] = Math.min(out[i], limit - spots[i].w);
    limit = out[i] - gap;
  }
  return out;
}

export type Sort = 'due' | 'created' | 'author';

/** The order of the requests of a lane: the first to expire, the latest asked, or by author. */
export const sorted = (list: ApprovalRequest[], by: Sort): ApprovalRequest[] =>
  [...list].sort((a, b) => (by === 'due' ? a.expires - b.expires : by === 'author' ? a.author.localeCompare(b.author) : 0) || b.created - a.created || b.id - a.id);

const STATES: ApprovalRequest['state'][] = ['pending', 'running', 'executed', 'refused', 'withdrawn', 'expired', 'failed'];

/** What a lane holds over all the requests read, whatever the state shown: how many of each state, and how many `person` decided. */
export function tally(all: ApprovalRequest[], mine: (r: ApprovalRequest) => boolean, person?: string) {
  const own = all.filter(mine);
  return {
    stack: STATES.map((state) => ({ state, n: own.filter((r) => r.state === state).length })).filter((s) => s.n > 0),
    waiting: own.filter((r) => r.state === 'pending').length,
    destructive: own.filter((r) => r.destructive).length,
    decided: person === undefined ? 0 : all.filter((r) => r.decided_by === person).length,
  };
}

/** Whether the requests read are all those the server counts: the list of every state stops at the latest ones. */
export const allRead = (counts: Record<string, number>, read: number): boolean => Object.values(counts).reduce((a, b) => a + b, 0) <= read;
