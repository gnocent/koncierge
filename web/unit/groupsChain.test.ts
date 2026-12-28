// The boxes and the ribbons of the axes of the list of consumer groups: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { BoardRow, BoardValue } from '../src/lib/api/groups.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { plan } = await import('../src/pages/groups/plan.ts');
const { chain } = await import('../src/pages/groups/chain.ts');

const NOW = 2_000_000, time = { from: NOW - 86_400, now: NOW, past: false, offsetMin: 0 };
const rows = (n: number, late: number): BoardRow[] =>
  Array.from({ length: n }, (_, i) => ({ name: `g${i}`, state: 'Stable', members: 1, topics: 1, coordinator: 1, lag: 100, ...(i < late ? { behind: { lo: (n - i) * 60_000, age: (n - i) * 60_000 } } : {}) }));
const value = (v: string, groups: number[], o: { of?: number; lateOf?: number; lag?: number } = {}): BoardValue =>
  ({ value: v, partitions: 3, lag: o.lag, groups: groups.map((i) => ({ name: `g${i}`, of: o.of ?? 1, late_of: o.lateOf ?? 1 })) });
const draw = (n: number, late: number, values: BoardValue[], o: { more?: number; rest?: { count: number; names?: string[] }; width?: number } = {}) => {
  const p = plan({ rows: rows(n, late), ages: new Map(), width: o.width ?? 1131, height: 568, ...time });
  return { p, c: chain({ plan: p, values, more: o.more, rest: o.rest, ...time }) };
};
type Drawn = ReturnType<typeof draw>;

/** One under the other, inside the drawing. */
function holds({ p, c }: Drawn) {
  let y = p.top;
  for (const b of [...c.boxes, ...(c.rest ? [c.rest] : [])]) {
    assert.ok(b.y >= y - 0.01 && b.h >= 12, `${b.kind} at ${b.y} after ${y}, ${b.h} high`);
    y = b.y + b.h;
  }
  assert.ok(y <= p.foot + 0.01, `${y} under ${p.foot}`);
}
const boxes = (d: Drawn) => d.c.boxes.map((b) => [b.kind, b.kind === 'value' ? b.value.value : b.kind === 'orphan' ? b.row.name : b.count]);

test('the values come in the order of their consumer groups, the greatest lag first; what is shared or alone is red', () => {
  const d = draw(6, 3, [value('b', [1, 2]), value('a', [0], { of: 3, lag: 10 }), value('c', [0], { of: 3, lag: 90 })], { rest: { count: 4, names: ['x'] } });
  holds(d);
  assert.deepEqual(boxes(d), [['value', 'c'], ['value', 'a'], ['value', 'b']]);
  const [c, , b] = d.c.boxes as Extract<Drawn['c']['boxes'][number], { kind: 'value' }>[];
  assert.deepEqual([c.red, c.alone, c.single?.row.name, b.red, b.single], [true, true, 'g0', true, null]);
  // g0 has two late values: its two ribbons leave one under the other; the two groups of « b » arrive side by side.
  const late = d.c.ribbons.filter((r) => r.kind === 'late');
  assert.equal(late.length, 4);
  assert.equal(late[1].y0, late[0].y0 + late[0].w0);
  assert.equal(late[3].y1, late[2].y1 + late[2].w1);
  assert.ok(late.every((r) => r.x0 === d.c.x.h1 + 6 && r.x1 === d.c.x.v0));
  // The calm ones go to what has nothing waiting, one ribbon each.
  assert.equal(d.c.ribbons.filter((r) => r.kind === 'calm').length, 3);
  assert.deepEqual([d.c.rest!.count, d.c.rest!.names], [4, ['x']]);
});

test('no member is a value of its own, said by a dashed trait; a group that no value names is said too', () => {
  const d = draw(4, 2, [value('', [0])]);
  holds(d);
  assert.deepEqual(boxes(d), [['value', ''], ['orphan', 'g1']]);
  assert.deepEqual(d.c.ribbons.map((r) => [r.kind, r.w0]), [['none', 0], ['none', 0]]);
  assert.equal(d.c.rest, null);
  // With values left out by the server, a group that none names is among them, not without one.
  assert.deepEqual(boxes(draw(4, 2, [value('', [0])], { more: 5 })), [['value', ''], ['more', 5]]);
});

test('more values than fit: the last box counts the others, those of the server too', () => {
  const d = draw(11, 4, Array.from({ length: 30 }, (_, i) => value(`v${i}`, [0], { of: 30, lateOf: 30 })), { more: 7, rest: { count: 2 } });
  holds(d);
  const last = d.c.boxes.at(-1)!;
  assert.equal(last.kind, 'more');
  assert.equal(d.c.boxes.length - 1 + (last as { count: number }).count, 37);
  // However many, the ribbons of a group leave from within its row.
  const row = d.p.late[0];
  assert.ok(d.c.ribbons.filter((r) => r.kind === 'late').every((r) => r.y0 >= row.y - 0.01 && r.y0 + r.w0 <= row.y + row.h + 0.01));
});

test('in a crowd, the folded late ones lead to the last box, and the folded calm ones to the rest by one ribbon', () => {
  const d = draw(400, 86, [value('near', [0]), value('far', [50])], { rest: { count: 9 } });
  holds(d);
  assert.deepEqual(boxes(d).filter(([k]) => k !== 'orphan'), [['value', 'near'], ['more', 1]]);
  const more = d.c.ribbons.filter((r) => r.kind === 'more');
  assert.equal(more.length, 1);
  assert.ok(Math.abs(more[0].y0 + more[0].w0 / 2 - d.p.lateFold!.c) < 0.1);
  assert.equal(d.c.ribbons.filter((r) => r.kind === 'calm').length, 1);
});

test('no calm one: the rest keeps its own room under the values', () => {
  const d = draw(5, 5, Array.from({ length: 5 }, (_, i) => value(`v${i}`, [i])), { rest: { count: 3 } });
  holds(d);
  assert.equal(d.c.rest!.h, 48);
  assert.equal(d.c.ribbons.filter((r) => r.kind === 'calm').length, 0);
});

test('its own abscissae, the hours under the curve', () => {
  const wide = draw(4, 2, []).c, narrow = draw(4, 2, [], { width: 971 }).c;
  assert.deepEqual([wide.x.n1, wide.x.a, wide.x.h0, wide.x.h1, wide.x.v0, wide.x.v1], [290, 306, 410, 721, 801, 1117]);
  assert.deepEqual([narrow.x.n1, narrow.x.a, narrow.x.h0, narrow.x.h1, narrow.x.v0], [262, 272, 356, 621, 681]);
  assert.deepEqual([wide.time.x0, wide.time.x1], [410, 721]);
});
