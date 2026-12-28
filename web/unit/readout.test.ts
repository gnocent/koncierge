import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { ReadLine } from '../src/lib/readout.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { span, unit, fewest, column, pointAtX, place, aim, rings } = await import('../src/lib/readout.ts');

const at = (d: number, h: number, m: number) => Date.UTC(2026, 11, d, h, m);

test('a point says what it covers, the second date only when the step is wide and changes day', () => {
  assert.equal(span(at(24, 14, 30), 900_000), '24/12, 14:30 à 14:45');
  assert.equal(span(at(24, 14, 35), 60_000), '24/12, 14:35');
  assert.equal(span(at(23, 23, 45), 900_000), '23/12, 23:45 à 00:00');
  assert.equal(span(at(16, 22, 0), 4 * 3_600_000), '16/12, 22:00 à 17/12, 02:00');
});

test('the unit stands apart, a duration and words stay whole', () => {
  assert.deepEqual(unit('42,2 msg/s'), ['42,2', 'msg/s']);
  assert.deepEqual(unit('4 623 msg/s'), ['4 623', 'msg/s']);
  assert.deepEqual(unit('≈ 12 k msg/s'), ['≈ 12 k', 'msg/s']);
  assert.deepEqual(unit('−27 Mio'), ['−27', 'Mio']);
  for (const whole of ['1 h 22', '20 min', '3 j 4 h', 'à jour', '≈ 150 k']) assert.deepEqual(unit(whole), [whole, '']);
});

test('six lines at most, the one aimed at among them, the others counted with their range', () => {
  const lines: ReadLine[] = Array.from({ length: 12 }, (_, i) => ({ key: `p${i}`, colour: 'red', name: `p${i}`, value: `${i} msg/s`, rank: i, on: i === 1 }));
  const out = fewest(lines);
  assert.deepEqual(out.lines.map((l) => l.name), ['p11', 'p10', 'p9', 'p8', 'p7', 'p1']);
  assert.equal(out.more, 'et 6 autres, de 0 à 6 msg/s');
  assert.equal(fewest(lines.slice(0, 6)).more, undefined);
});

test('a column, and none outside the plot', () => {
  assert.deepEqual([column(10, 10, 110, 10), column(110, 10, 110, 10), column(9, 10, 110, 10), column(111, 10, 110, 10)], [0, 9, null, null]);
});

test('the point of a path at an abscissa, none in a hole', () => {
  // Two runs, 0 to 10 and 50 to 60: a length jumps over the hole.
  const path = { getTotalLength: () => 20, getPointAtLength: (l: number) => ({ x: l <= 10 ? l : 40 + l, y: 2 * l }) };
  assert.ok(Math.abs(pointAtX(path, 4, 1)!.y - 8) < 1);
  assert.ok(pointAtX(path, 55, 1));
  assert.equal(pointAtX(path, 30, 5), null);
  assert.equal(pointAtX(path, 70, 5), null);
});

test('the bubble stands beside the pointer, at the left near the edge, above a finger', () => {
  const view = { w: 1000, h: 800 };
  assert.deepEqual(place({ x: 100, y: 400, right: 900 }, 200, 100, view, false), { left: 114, top: 350 });
  assert.deepEqual(place({ x: 800, y: 400, right: 900 }, 200, 100, view, false), { left: 586, top: 350 });
  assert.deepEqual(place({ x: 100, y: 400, right: 900, dots: [{ x: 100, y: 380, colour: '' }] }, 200, 100, view, true), { left: 8, top: 246 });
});

test('the curve aimed at is bold, unless the drawing says which', () => {
  const lines = [{ key: 'a', colour: '', name: 'a', value: '1' }, { key: 'b', colour: '', name: 'b', value: '2' }];
  assert.deepEqual(aim(lines, 'b').map((l) => l.on), [false, true]);
  assert.deepEqual(aim([{ ...lines[0], on: true }, lines[1]], 'b').map((l) => l.on), [true, undefined]);
});

test('a hole has no ring', () => {
  const dots = [{ x: 10, y: 20, colour: 'red', key: 'in' }, { x: 10, y: 40, colour: 'red', key: 'out' }];
  const lines = [{ key: 'in', colour: 'blue', name: 'écrit', value: '4 Kio/s' }, { key: 'out', colour: 'violet', name: 'lu', value: null }];
  assert.deepEqual(rings(dots, lines), [{ x: 10, y: 20, colour: 'blue', key: 'in' }]);
});
