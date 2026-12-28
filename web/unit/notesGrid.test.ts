// Where the objects of the notes stand, from none to a crowd: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { GridObject, Layout } from '../src/pages/notes/grid.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { layout, gridObjects, goneByName, second, tag, LEVELS, TOLDS } = await import('../src/pages/notes/grid.ts');

const size = { width: 664, height: 568, chosen: null };
/** `n` objects, every level and column in turn; `calm` of them out of ten are calm. */
const many = (n: number, calm = 0): GridObject[] =>
  Array.from({ length: n }, (_, i) => ({ kind: 'topic', name: `t${i}`, level: i % 10 < calm ? 'calm' : LEVELS[i % 3], told: TOLDS[Math.floor(i / 3) % 3] }));

/** Nothing leaves the card, and every object is drawn or counted. */
function sound(l: Layout, n: number, height = size.height) {
  for (const b of l.bands) assert.ok(b.y >= 38 && b.y + b.h <= height - 46 + 0.01, `band ${b.level}: ${b.y}+${b.h}`);
  for (const c of l.chips) assert.ok(c.h > 0 && c.cy - c.h / 2 >= 38 && c.cy + c.h / 2 <= height - 46, `chip ${c.o.name} at ${c.cy}`);
  for (const s of l.squares) assert.ok(s.side > 0 && s.y + s.side <= height - 46, `square ${s.o.name} at ${s.y}`);
  assert.equal(l.chips.length + l.squares.length + l.more.reduce((a, m) => a + m.n, 0), n);
}

test('none', () => {
  const l = layout([], size);
  assert.deepEqual([l.crowd, l.bands, l.chips, l.at], [false, [], [], null]);
});

test('23 objects are all labels', () => {
  const l = layout(many(23), size);
  sound(l, 23);
  assert.deepEqual([l.crowd, l.chips.length, l.more.length, l.squares.length], [false, 23, 0, 0]);
});

test('200 are labels, 201 are a crowd', () => {
  const at = layout(many(200, 8), size);
  sound(at, 200);
  assert.equal(at.crowd, false);
  assert.equal(at.squares.length, 0);
  const over = layout(many(201, 8), size);
  sound(over, 201);
  assert.equal(over.crowd, true);
  assert.ok(over.squares.length);
});

test('200 alerts leave the calm objects their lines', () => {
  const l = layout([...many(150).map((o): GridObject => ({ ...o, level: 'alert' })), { kind: 'topic', name: 'quiet', level: 'calm', told: 'ok' }], size);
  sound(l, 151);
  assert.equal(l.bands.length, 2);
});

test('3 000 objects', () => {
  for (const height of [568, 752]) sound(layout(many(3000, 9), { ...size, height }), 3000, height);
});

test('the object opened is drawn, even from far down its cell', () => {
  for (const n of [120, 3000]) {
    const objects = many(n, 8);
    const last = objects.at(-1)!;
    const l = layout(objects, { ...size, chosen: `topic:${last.name}` });
    assert.ok([...l.chips, ...l.squares].some((c) => c.chosen), `${n}`);
    assert.ok(l.at);
  }
});

test('the deleted come with the calm, to be read again', () => {
  const [g, o] = gridObjects({ levels_known: true, objects: [{ kind: 'group', name: 'g' }], gone: [{ kind: 'topic', name: 'old', at: 1, notes: [4] }] });
  assert.deepEqual([g.kind, g.level, g.told, o.level, o.told], ['gone', 'calm', 'stale', 'calm', 'none']);
});

test('what an alert says under its name', () => {
  const t = (key: string, vars: Record<string, string | number> = {}) => `${key}${Object.values(vars).map((v) => ` ${v}`).join('')}`;
  const o = (more: Partial<GridObject>): GridObject => ({ kind: 'group', name: 'g', level: 'alert', told: 'none', ...more });
  assert.match(second(o({ stopped: true, since: Date.UTC(2026, 11, 11) }), t), /^fi\.cell\.stoppedSince 11\/12$/);
  assert.match(second(o({ age_s: 7200, cause: 'flow' }), t), /^fi\.cell\.late 2 h/);
  assert.equal(second(o({ kind: 'topic', age_s: 5, cause: 'under_min_isr' }), t), 'alerts.kind.under_min_isr');
  assert.equal(second(o({ cause: 'flow' }), t), 'fi.cell.behind');
  assert.equal(second(o({ cause: 'something_new' }), t), 'fi.cell.alert');
  assert.equal(tag(o({ since: 0 }), 3_600_000, t), '1 h 00');
  assert.equal(tag(o({ told: 'ok', stopped: true }), 0, t), '');
});

test('a topic and a consumer group of one name: the date and the kind of the latest deletion', () => {
  const gone = [
    { kind: 'topic' as const, name: 'a', at: 10, notes: [1] },
    { kind: 'group' as const, name: 'a', at: 20, notes: [2] },
  ];
  assert.deepEqual(goneByName(gone), [{ kind: 'group', name: 'a', at: 20, notes: [1, 2] }]);
  assert.deepEqual(goneByName([...gone].reverse()), [{ kind: 'group', name: 'a', at: 20, notes: [2, 1] }]);
});

test('levels not read: no object is filed as calm', () => {
  const board = { objects: [{ kind: 'topic' as const, name: 'a' }, { kind: 'topic' as const, name: 'b', level: 'alert' as const }], gone: [{ kind: 'topic' as const, name: 'old', at: 1 }] };
  assert.deepEqual(gridObjects(board).map((o) => o.level), ['unread', 'unread', 'alert']);
  assert.deepEqual(layout(gridObjects(board), size).bands.map((b) => b.level), ['alert', 'unread']);
  assert.deepEqual(gridObjects({ ...board, levels_known: true }).map((o) => o.level), ['calm', 'calm', 'alert']);
});
