// Pure, apart from `audit.ts` so that the table of the Audit and its tests read it without the router.
import type { AuditEntry } from './api/platform';

/** The changes that each of these gestures explains, as the page has them: the one rule of the journal and of the table of the Audit. */
export function explainedBy(entries: AuditEntry[], gestures: { has: (id: number) => boolean }): Map<number, AuditEntry[]> {
  const out = new Map<number, AuditEntry[]>();
  for (const e of entries) if (e.change_id && e.gesture && gestures.has(e.gesture)) out.set(e.gesture, [...(out.get(e.gesture) ?? []), e]);
  return out;
}
