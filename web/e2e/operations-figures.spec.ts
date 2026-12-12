import { test, expect } from '@playwright/test';
import { operationFigures } from '../src/lib/operationsFigures';
import type { Operation, OperationList, MoveJob } from '../src/lib/api';

// v34 E2.25: the figures of the band of the operations, outside the browser (pure function, the bounds are given).
const FROM = 1000;
const TO = 2000;
const op = (o: Partial<Operation>) => ({ id: 1, state: 'active', ...o }) as Operation;
const job = (state: string) => ({ state }) as unknown as MoveJob;
const list = (o: Partial<OperationList>): OperationList => ({ operations: null, jobs: null, outside: null, ...o });

test.describe('the figures of the operations band', () => {
  test('nothing read: every figure is absent, none is made up', () => {
    for (const none of [null, undefined]) {
      expect(operationFigures(none, {}, FROM, TO)).toEqual({ unitsDone: null, unitsPlanned: null, programmed: null, seen: null, moves: null, leaders: null, expected: null });
    }
  });
  test('nothing in progress: units and alerts are zero, the rest counts', () => {
    const f = operationFigures(list({ operations: [op({ state: 'programmed' }), op({ id: 2, state: 'programmed' }), op({ id: 3, state: 'ended' })] }), {}, FROM, TO);
    expect(f).toMatchObject({ unitsDone: 0, unitsPlanned: 0, programmed: 2, expected: 0, moves: 0, seen: 0 });
  });
  test('the units done are the checked, worse and marked ones, over all the units of the operations in progress', () => {
    const f = operationFigures(list({ operations: [op({ units: { checked: 2, worse: 1, pending: 3, down: 1 } }), op({ id: 2, units: { marked: 1, catching_up: 1 } }), op({ id: 3, state: 'ended', units: { checked: 9 } })] }), {}, FROM, TO);
    expect(f).toMatchObject({ unitsDone: 4, unitsPlanned: 9 });
  });
  test('an operation in progress that does not say its units leaves the gauge empty', () => {
    expect(operationFigures(list({ operations: [op({})] }), {}, FROM, TO)).toMatchObject({ unitsDone: null, unitsPlanned: null });
  });
  test('the restarts seen are those whose stop falls in the period, ends included', () => {
    const r = (down: number) => ({ broker: 1, down, state: 'checked' as const });
    const f = operationFigures(list({ seen: [{ from: 0, restarts: [r(FROM - 1), r(FROM), r(1500)] }, { from: 0, restarts: [r(TO), r(TO + 1)] }] }), {}, FROM, TO);
    expect(f.seen).toBe(3);
    expect(operationFigures(list({ seen: [{ from: 0, restarts: [r(5000)] }] }), {}, FROM, 0).seen).toBe(1);
  });
  test('the moves in progress are the jobs neither done nor cancelled', () => {
    expect(operationFigures(list({ jobs: [job('running'), job('paused'), job('done'), job('cancelled'), job('finishing')] }), {}, FROM, TO).moves).toBe(3);
  });
  test('the leaders and the expected alerts come from what the page read; an unread detail is absent, not zero', () => {
    const l = list({ operations: [op({})] });
    expect(operationFigures(l, { leaders: 12, expected: 2 }, FROM, TO)).toMatchObject({ leaders: 12, expected: 2 });
    expect(operationFigures(l, {}, FROM, TO)).toMatchObject({ leaders: null, expected: null });
    expect(operationFigures(l, { leaders: 0, expected: 0 }, FROM, TO)).toMatchObject({ leaders: 0, expected: 0 });
  });
});
