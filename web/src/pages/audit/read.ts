// What the Audit reads for its drawing: the gestures under the choice made, and the whole of the period for what heads the screen.
// Pure: the call is given.
import type { AuditGestures } from '../../lib/api/platform';
import { axisOf, type By } from './address.ts';
import { frameOf } from './data.ts';

type Query = Record<string, string | number | string[] | undefined>;

export async function readBoard(get: (q: Query) => Promise<AuditGestures>, query: Query, asked: By | undefined): Promise<{ answer: AuditGestures; all: AuditGestures; by: By; lines: AuditGestures }> {
  let by = axisOf(asked, 0);
  let answer = await get({ ...query, by });
  // One account only: what it did it to says more than its one row.
  if (asked === undefined && axisOf(undefined, answer.people) !== by) {
    by = 'object';
    answer = await get({ ...query, by });
  }
  // A row listed in part lists the whole of the frame only when the server is told where it stands.
  const frame = frameOf(answer);
  if (frame && answer.rows.some((r) => r.total > r.items.length)) answer = await get({ ...query, by, focus_from: frame.from, focus_to: frame.to });
  // What is shown is a choice on the lines: the pills count all of them.
  const lines = query.show ? await get({ ...query, show: undefined, by }) : answer;
  // The verdict judges the period, not the account, the object or the words that the lines are narrowed to.
  const narrowed = !!(query.actor || query.object || query.q || [query.kind].flat().some(Boolean));
  const all = narrowed ? await get({ ...query, show: undefined, actor: undefined, object: undefined, q: undefined, kind: undefined, by }) : lines;
  return { answer, all, by, lines };
}
