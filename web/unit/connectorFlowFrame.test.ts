// The geometry of the drawing of the Flow tab of a connector: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import { axisMarks, chainFrame, crowdFrame, sourceCrowdFrame, sourceFrame, TOP, type Box } from '../src/pages/connector/flow/frame.ts';

const WIDTHS = [835, 1131, 1610], HEIGHTS = [468, 568, 850];
const over = (a: Box, b: Box) => a.x < b.x + b.w - 0.01 && b.x < a.x + a.w - 0.01 && a.y < b.y + b.h - 0.01 && b.y < a.y + a.h - 0.01;
function apart(boxes: Box[], width: number, foot: number, said: string) {
  for (const [i, a] of boxes.entries()) {
    assert.ok(a.w >= 100 && a.h >= 20 && a.x >= 0 && a.x + a.w <= width && a.y >= TOP && a.y + a.h <= foot + 0.01, `${said}: ${i} ${JSON.stringify(a)}`);
    for (const b of boxes.slice(i + 1)) assert.ok(!over(a, b), `${said}: ${JSON.stringify(a)} on ${JSON.stringify(b)}`);
  }
}
const present = (...boxes: (Box | undefined)[]) => boxes.filter((b): b is Box => !!b);

test('a sink with 1, 2 and 5 readers: nothing on anything, everything in the card', () => {
  for (const width of WIDTHS) for (const height of HEIGHTS) for (const readers of [1, 2, 5]) {
    const f = chainFrame(width, height, readers - 1), said = `${width}×${height}, ${readers}`;
    apart(present(f.writers, f.topic, f.outer, ...f.readers, f.alone, f.fold), width, f.foot, said);
    apart(f.lanes, width, f.axis, said);
    for (const lane of f.lanes) assert.ok(lane.h >= 30 && lane.x > f.topic.x && lane.x + lane.w < f.topic.x + f.topic.w, said);
    assert.equal(f.readers.length, Math.min(readers, 4), said);
    assert.equal(!!f.alone, readers === 1, said);
    assert.equal(f.hidden, Math.max(0, readers - 4), said);
  }
});

test('a source with no, 1, 2 and 5 readers', () => {
  for (const width of WIDTHS) for (const height of HEIGHTS) for (const readers of [0, 1, 2, 5]) {
    const f = sourceFrame(width, height, readers);
    apart(present(f.outer, f.connector, f.topic, ...f.readers, f.fold), width, f.foot, `${width}×${height}, ${readers}`);
    assert.equal(f.readers.length, Math.max(1, Math.min(readers, 3)));
  }
});

test('a crowd of 2, 20 and 100 topics', () => {
  for (const width of WIDTHS) for (const height of HEIGHTS) for (const [topics, others] of [[2, 0], [20, 3], [100, 30]]) {
    const f = crowdFrame(width, height, topics, others), said = `${width}×${height}, ${topics}`;
    apart(present(f.writers, f.topic, f.outer, f.own, ...f.others, f.fold), width, f.foot, said);
    apart(f.rows, width, f.foot, said);
    assert.equal(f.rows.length, topics > 9 ? 10 : topics, said);
    assert.equal(f.hidden, Math.max(0, others - 5), said);
  }
});

test('the crowd of a source: its lines in the card, on nothing', () => {
  for (const width of WIDTHS) for (const height of HEIGHTS) for (const topics of [2, 20]) {
    const f = sourceCrowdFrame(width, height, topics), said = `${width}×${height}, ${topics}`;
    apart([f.outer, f.connector, f.topic], width, f.foot, said);
    apart(f.rows, width, f.foot, said);
    assert.ok(f.topic.w >= 360 && f.rows.length === Math.min(topics, 10), said);
  }
});

test('the marks of the axis: one a day over seven days, four to eight otherwise', () => {
  assert.equal(axisMarks(7 * 86_400_000).length, 8);
  for (const hours of [1, 6, 24, 72, 720, 8760]) {
    const marks = axisMarks(hours * 3_600_000);
    assert.ok(marks.length >= 4 && marks.length <= 9 && marks[0] === 0 && marks.at(-1) === 1, `${hours} h: ${marks}`);
  }
});
