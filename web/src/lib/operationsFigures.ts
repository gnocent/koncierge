// The figures of the band of the operations (v34): worked out from what the page already reads, pure, the bounds given (nothing reads the clock).
// It imports nothing at run time: the spec reads it with no browser. A figure whose source is not read is null, never a zero made up.
import type { Operation, OperationList, UnitState } from './api';

export interface OperationFigures {
  /** Units done (checked, worse, marked) over the units planned, among the operations in progress; null when none of them says its units. */
  unitsDone: number | null;
  unitsPlanned: number | null;
  /** The operations programmed and not begun. */
  programmed: number | null;
  /** The restarts seen (nobody declared them) whose stop falls in the period. */
  seen: number | null;
  /** The jobs of reassignments not ended (not done, not cancelled). */
  moves: number | null;
  /** The leaders held by the brokers set aside; null when the state cannot be judged. */
  leaders: number | null;
  /** The alerts the operation in progress expects; null when an operation is in progress and its detail is not read. */
  expected: number | null;
}

/** What the page reads besides the list: the detail of the operation in progress and the leadership away (each undefined while not read). */
export interface FigureExtras {
  /** The alerts expected by the operation in progress, as its detail gives them; undefined when its detail is not the one in progress. */
  expected?: number | undefined;
  /** The leaders of the brokers set aside; undefined when unread or unknown. */
  leaders?: number | undefined;
}

const DONE: UnitState[] = ['checked', 'worse', 'marked'];
const sum = (m: Partial<Record<UnitState, number>>, only?: UnitState[]) => Object.entries(m).reduce((n, [k, v]) => (only && !only.includes(k as UnitState) ? n : n + (v ?? 0)), 0);

export function operationFigures(list: OperationList | null | undefined, extras: FigureExtras, from: number, to: number): OperationFigures {
  const none: OperationFigures = { unitsDone: null, unitsPlanned: null, programmed: null, seen: null, moves: null, leaders: extras.leaders ?? null, expected: null };
  if (!list) return none;
  const ops: Operation[] = list.operations ?? [];
  const active = ops.filter((o) => o.state === 'active');
  const withUnits = active.filter((o) => o.units);
  const seen = (list.seen ?? []).flatMap((g) => g.restarts).filter((r) => r.down >= from && (to <= 0 || r.down <= to)).length;
  return {
    unitsDone: active.length === 0 ? 0 : withUnits.length ? withUnits.reduce((n, o) => n + sum(o.units ?? {}, DONE), 0) : null,
    unitsPlanned: active.length === 0 ? 0 : withUnits.length ? withUnits.reduce((n, o) => n + sum(o.units ?? {}), 0) : null,
    programmed: ops.filter((o) => o.state === 'programmed').length,
    seen,
    moves: (list.jobs ?? []).filter((j) => j.state !== 'done' && j.state !== 'cancelled').length,
    leaders: extras.leaders ?? null,
    expected: active.length === 0 ? 0 : (extras.expected ?? null),
  };
}
