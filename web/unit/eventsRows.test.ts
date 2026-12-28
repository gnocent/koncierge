import { test } from 'node:test';
import assert from 'node:assert/strict';
import { causeLine, causeObject, findLine, linesOf } from '../src/pages/events/rows.ts';
import type { EventGroup, StoredEvent } from '../src/lib/api.ts';

const groups = [
  { ts_lo: 100_000, ts_hi: 160_000, type: 'isr_shrunk', severity: 'warn', count: 44, subject: 't/1' },
  { ts_lo: 130_500, ts_hi: 130_500, type: 'broker_left', severity: 'warn', level: 'severe', count: 1, subject: '7' },
] as EventGroup[];

test('a line for each capture, at the level the server gives, with who did it', () => {
  const [many, one] = linesOf(groups, () => ({ details: { by: 'outside' } }) as unknown as StoredEvent);
  assert.deepEqual([many.level, many.others, many.exact, many.by], ['warn', 43, false, undefined]);
  assert.deepEqual([one.level, one.exact, one.by, one.key], ['severe', true, 'outside', '130500:broker_left:exact']);
});

test('the others of a line are objects, not events', () => {
  const [line] = linesOf([{ ...groups[0], objects: 3 }], () => undefined);
  assert.equal(line.others, 2);
});

test('the line of a choice, of a label of the frieze and of the cause', () => {
  assert.equal(findLine(groups, '130500:broker_left:exact'), groups[1]);
  assert.equal(findLine(groups, '130900:broker_left'), groups[1]);
  assert.equal(findLine(groups, '130500:leader_changed'), undefined);
  assert.equal(causeLine(groups, { at: 131_000, brokers: [7] }), '130500:broker_left:exact');
  assert.equal(causeLine(groups, { at: 131_000, brokers: [8] }), undefined);
});

test('the object of a moment is the one all its alerts are about', () => {
  const a = (id: number, name: string) => ({ id, object: { kind: 'group', name } });
  assert.deepEqual(causeObject([1, 2], [a(1, 'g'), a(2, 'g'), a(3, 'h')]), { kind: 'group', name: 'g' });
  assert.equal(causeObject([1, 3], [a(1, 'g'), a(3, 'h')]), undefined);
  assert.equal(causeObject(undefined, [a(1, 'g')]), undefined);
});
