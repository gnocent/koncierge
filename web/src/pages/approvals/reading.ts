// What the screen holds of its readings: whose they are, all that waits, and when the open request must be read again. Pure.
import type { ApprovalCheck, ApprovalDetail, ApprovalRequest, ApprovalStats } from '../../lib/api/actions';

/** The most that one call lists, and the most of waiting requests that are read. */
export const PAGE = 200;
export const MOST = 1000;

export interface List {
  items: ApprovalRequest[] | null;
  counts: Record<string, number> | null;
  stats?: ApprovalStats;
}

/** All the waiting requests, page by page (the latest first: the oldest, which expire first, are in the last); `partial`: some were not read. */
export async function readPending(page: (before?: number) => Promise<List>): Promise<{ items: ApprovalRequest[]; partial: boolean }> {
  const items: ApprovalRequest[] = [];
  for (;;) {
    const r = await page(items.at(-1)?.id);
    items.push(...(r.items ?? []));
    if ((r.items?.length ?? 0) < PAGE) return { items, partial: false };
    if (items.length >= MOST) return { items, partial: (r.counts?.pending ?? Infinity) > items.length };
  }
}

/** The latest requests of every state, and the waiting ones that are older than them. */
export function merge(latest: ApprovalRequest[], pending: ApprovalRequest[]): ApprovalRequest[] {
  const seen = new Set(latest.map((r) => r.id));
  return [...latest, ...pending.filter((r) => !seen.has(r.id))];
}

/** What was read of another cluster is not shown under this one. */
export const ofCluster = <T extends { cluster: string }>(read: T | null, cluster: string): T | null => (read?.cluster === cluster ? read : null);

/** The open request no longer says what the list or the second reading say: it left its state, or its check differs. */
export function outdated(d: ApprovalDetail, row: ApprovalRequest | undefined, check: ApprovalCheck | undefined, whole: boolean): boolean {
  if (row ? row.state !== d.state : d.state === 'pending' && whole) return true;
  if (d.state !== 'pending' || !check) return false;
  const asked = d.preview?.fingerprint;
  const now = d.preview_now?.fingerprint;
  const moved = d.plan_moved ?? (!!asked && !!now && asked !== now);
  const blocked = !!d.preview_now?.blockers?.length;
  return check === 'moved' ? !moved : check === 'blocked' ? !blocked : moved || blocked;
}
