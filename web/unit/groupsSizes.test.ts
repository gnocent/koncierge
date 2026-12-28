// The tiles of the list of consumer groups seen by size: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { BoardRow } from '../src/lib/api/groups.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { sizes, TILES } = await import('../src/pages/groups/sizes.ts');

const row = (name: string, partitions: number | undefined, age?: number, family?: string): BoardRow =>
  ({ name, family, state: 'Stable', members: 1, topics: 1, coordinator: 1, partitions, ...(age === undefined ? {} : { behind: { lo: age, age } }) });
const W = 1100, H = 560;
type Box = { x: number; y: number; w: number; h: number };
const inside = (b: Box) => assert.ok(b.x >= 0 && b.y >= 0 && b.x + b.w <= W + 0.01 && b.y + b.h <= H + 0.01, JSON.stringify([b.x, b.y, b.w, b.h]));

test('a tile a group, its surface the partitions, one at least for a group with none', () => {
  const s = sizes({ rows: [row('small', 6), row('big', 48), row('none', 0), row('unknown', undefined)], width: W, height: H });
  assert.equal(s.kind, 'tiles');
  if (s.kind !== 'tiles') return;
  s.tiles.forEach(inside);
  assert.deepEqual(s.tiles.map((t) => t.row.name).slice(0, 2), ['big', 'small']);
  const area = (n: string) => { const t = s.tiles.find((t) => t.row.name === n)!; return t.w * t.h; };
  assert.ok(Math.abs(area('big') / area('small') - 8) < 0.01);
  assert.ok(Math.abs(area('none') - area('unknown')) < 0.01 && area('none') > 0);
});

test(`past ${TILES} groups, one tile a family: its squares, the late ones first and the oldest first, all inside`, () => {
  const rows = [
    ...Array.from({ length: 300 }, (_, i) => row(`sales.app-${i}`, 6, i === 7 ? 120_000 : i === 9 ? 900_000 : undefined, 'sales')),
    ...Array.from({ length: 100 }, (_, i) => row(`iot-app-${i}`, 3)),
  ];
  const s = sizes({ rows, width: W, height: H });
  assert.equal(s.kind, 'families');
  if (s.kind !== 'families') return;
  const [sales, iot] = s.families;
  assert.deepEqual([sales.name, sales.rows.length, sales.partitions, sales.late, sales.worst], ['sales', 300, 1800, 2, 900_000]);
  assert.deepEqual(sales.rows.slice(0, 2).map((r) => r.name), ['sales.app-9', 'sales.app-7']);
  assert.deepEqual([iot.name, iot.late, iot.worst], ['iot', 0, 0]);
  for (const f of s.families) {
    inside(f);
    assert.equal(f.squares.length, f.rows.length);
    for (const q of f.squares) assert.ok(q.x >= f.x && q.y >= f.y && q.x + q.size <= f.x + f.w + 0.01 && q.y + q.size <= f.y + f.h + 0.01, `${f.name} ${JSON.stringify(q)}`);
  }
});
