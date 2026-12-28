// Two versions of a schema face to face, and the rail of the versions: `npm run test:unit`.
import assert from 'node:assert/strict';
import { test } from 'node:test';
import type { SchemaShape } from '../src/lib/api/ecosystem.ts';
import type { SchemaRow } from '../src/lib/api/schemas.ts';
import { causeWords, changeWord, chosenRow, compared, faults, keptFor, rail, sides, sizes } from '../src/pages/schemas/fields.ts';

const field = (path: string) => ({ path, type: 'string', nullable: false });
const same = (path: string): SchemaRow => ({ state: 'same', old: field(path), new: field(path) });
const added = (path: string, why?: string[]): SchemaRow => ({ state: 'added', new: field(path), why });
const removed = (path: string): SchemaRow => ({ state: 'removed', old: field(path) });
const kept = (n: number, from = 0) => Array.from({ length: n }, (_, i) => same(`f${from + i}`));

test('a field that goes out and one that comes in stand at the same place', () => {
  const s = sides([same('a'), removed('b'), added('c', ['backward:field_without_default']), same('d')], { height: 500 });
  assert.equal(s.rolled, false);
  const [, out, come, last] = s.lines;
  assert.equal(out.old!.y, come.new!.y);
  assert.deepEqual([out.new, come.old], [undefined, undefined]);
  // The cause under the new field takes its room on that side only.
  assert.equal(come.new!.h, come.old?.h ?? out.old!.h + 20);
  assert.equal(last.new!.y - last.old!.y, 20);
  assert.equal(s.tall, 34 + 8 + 3 * 34 + 20);
});

test('60 fields: what does not change is folded, the map says where the changes are', () => {
  const rows = [...kept(20), removed('x'), ...kept(20, 20), added('y'), ...kept(18, 40)];
  const s = sides(rows, { height: 400 });
  assert.equal(s.rolled, true);
  assert.deepEqual(s.lines.map((l) => l.fold ?? l.row!.state), [20, 'removed', 20, 'added', 18]);
  assert.deepEqual([s.tall, s.below, s.next], [400, 0, undefined]);
  assert.deepEqual(s.map!.marks.map((m) => m.state), ['removed', 'added']);
  assert.ok(Math.abs(s.map!.window.y - 3) < 1e-9 && Math.abs(s.map!.window.h - 394) < 1e-9);
});

test('more changes than the column holds: they are counted, and the next page starts at them', () => {
  const rows = Array.from({ length: 60 }, (_, i) => added(`n${i}`));
  const first = sides(rows, { height: 400 });
  assert.equal(first.lines.length + first.below, 60);
  assert.ok(first.lines.every((l) => l.new!.y + l.new!.h <= 400 - 32));
  const next = sides(rows, { height: 400, from: first.next });
  assert.equal(next.lines[0].row, rows[first.lines.length]);
  assert.ok(next.map!.window.y > first.map!.window.y);
});

test('a renamed Protobuf field is one line with both names', () => {
  const s = sides([{ state: 'changed', old: field('M.old_name'), new: field('M.new_name') }], { height: 400 });
  assert.equal(s.lines.length, 1);
  assert.deepEqual([s.lines[0].row!.old!.path, s.lines[0].row!.new!.path, s.lines[0].old!.y], ['M.old_name', 'M.new_name', s.lines[0].new!.y]);
});

const versions = (n: number): SchemaShape[] => Array.from({ length: n }, (_, i) => ({ version: i + 1, fields: 10 + i, added: i % 3, removed: i % 5 ? 0 : 1 }));

test('the rail: a bar as tall as the fields, then what came in above what went out', () => {
  const few = rail(versions(5), { width: 1100, height: 94, from: 4, to: 5 });
  assert.equal(few.many, false);
  assert.deepEqual(few.bars.map((b) => [b.on, b.named]), [[false, true], [false, true], [false, true], [true, true], [true, true]]);
  assert.equal(few.bars[4].h, 62);
  assert.ok(few.bars.every((b) => b.x + b.w <= 1100 && b.plus <= b.h));

  const many = rail(versions(30), { width: 1100, height: 94, from: 29, to: 30 });
  assert.equal(many.many, true);
  assert.deepEqual(many.bars.filter((b) => b.named).map((b) => b.shape.version), [1, 11, 21, 29, 30]);
  assert.ok(many.bars.every((b) => b.y >= 0 && many.axis! + b.down <= 70 + 1e-9 && b.x + b.w <= 1100));
  assert.ok(Math.abs(many.selection!.x + many.selection!.w - 1100) < 1e-9);
  assert.deepEqual(rail([], { width: 1100, height: 94 }).bars, []);
});

test('a version not counted yet keeps the lowest bar', () => {
  assert.deepEqual(sizes([{ version: 1 }, { version: 2, fields: 4, added: 1 }], 20, 6), [{ h: 6, plus: 0 }, { h: 20, plus: 5 }]);
});

test('the versions compared: the last one against the one before, the arrows stop at both ends', () => {
  assert.deepEqual(compared([1, 2, 3], 3), { to: 3, from: 2, newer: { prev: 2, next: undefined }, older: { prev: 1, next: undefined } });
  assert.deepEqual(compared([1, 2, 5], 5, 2), { to: 2, from: 1, newer: { prev: undefined, next: 5 }, older: { prev: undefined, next: undefined } });
  assert.deepEqual(compared([1, 2, 3, 4], 4, 4, 1).older, { prev: undefined, next: 2 });
  assert.deepEqual([compared([1], 1).from, compared([], undefined).to], [undefined, undefined]);
});

test('a cause and a change in a few words, red only in the direction the level holds to', () => {
  const words = { t: (k: string, v: Record<string, string> = {}) => [k, ...Object.values(v)].join(' '), tn: (k: string) => k } as never;
  const row: SchemaRow = { state: 'changed', old: field('c'), new: field('c'), why: ['backward:symbol_unknown', 'forward:field_without_default'], changes: [{ path: 'c', kind: 'symbols_removed', old: 'USD, GBP' }] };
  assert.deepEqual(faults(row, 'NONE'), ['backward:symbol_unknown']);
  assert.deepEqual(faults(row, 'FORWARD_TRANSITIVE'), ['forward:field_without_default']);
  assert.equal(causeWords(row, row.why![0], words), 'sch.why.gone USD, GBP');
  assert.equal(causeWords(row, row.why![1], words), 'sch.why.missing c');
  assert.equal(changeWord(row, false, words), '− USD +1');
});

test('the field chosen: the one asked for when a row has it, else the first at fault, else the first changed', () => {
  const rows = [same('a'), removed('b'), added('c', ['backward:field_without_default'])];
  const pick = (level: string, asked?: string) => chosenRow(rows, level, asked)?.new?.path ?? chosenRow(rows, level, asked)?.old?.path;
  assert.equal(pick('BACKWARD'), 'c');
  assert.equal(pick('BACKWARD', 'a'), 'a');
  assert.equal(pick('BACKWARD', 'gone'), 'c');
  assert.equal(pick('FORWARD'), 'b');
  assert.equal(chosenRow([same('a')], 'BACKWARD'), undefined);
});

test('how long the messages of the older version stay, over the topics of a subject', () => {
  const day = 86_400_000;
  assert.deepEqual(keptFor([{ retention_ms: day }, { retention_ms: 7 * day }]), { forever: false, ms: 7 * day });
  assert.deepEqual(keptFor([{ retention_ms: day }, { retention_ms: -1 }]), { forever: true });
  assert.deepEqual(keptFor([{ retention_ms: day, compacted: true }]), { forever: true });
  assert.equal(keptFor([{}]), undefined);
  assert.equal(keptFor([]), undefined);
});
