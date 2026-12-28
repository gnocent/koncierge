import assert from 'node:assert/strict';
import { test } from 'node:test';
import { columns, shelf } from '../src/pages/health/broker/shelf.ts';

test('the bars stand next to the disks, and under them in a narrow card', () => {
  const wide = shelf(1000, 112, true);
  assert.deepEqual(wide.bars, { x: 396, y: 12, w: 592, h: 88 });
  assert.equal(wide.h, 112);
  const narrow = shelf(360, 112, true);
  assert.equal(narrow.bars!.y, 112);
  assert.equal(narrow.h, 236);
  assert.equal(shelf(1000, 112, false).diskW, 420);
});

test('one bar per broker by rack, and a crowd keeps the number of its own broker alone', () => {
  const few = columns([{ id: 3, rack: 'a', v: 1 }, { id: 2, rack: 'b', v: null }, { id: 1, rack: 'a', v: 1 }], 0, 400, 3);
  assert.deepEqual(few.list.map((b) => b.id), [1, 3, 2]);
  assert.ok(few.list.every((b) => b.named));
  const crowd = Array.from({ length: 60 }, (_, i) => ({ id: i + 1, rack: `rack-${i % 12}`, v: 1 }));
  const drawn = columns(crowd, 0, 400, 7);
  assert.deepEqual(drawn.list.filter((b) => b.named).map((b) => b.id), [7]);
  assert.ok(drawn.names.some((n) => n.mine));
  assert.ok(drawn.names.length < 12);
  assert.ok(drawn.list.every((b) => b.x >= 0 && b.x + b.w <= 400 + 6 * 12));
});
