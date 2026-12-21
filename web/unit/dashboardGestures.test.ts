// The rule of the gestures: replays internal/dashboard/testdata/gestes.json (the cases of the server) and the arrow steps.
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { fileURLToPath } from 'node:url';
import { insert, moveTo, remove, resizeTo, stepMove, stepResize } from '../src/lib/dashboardGestures.ts';
import type { Bounds, Cell, Outcome } from '../src/lib/dashboardGestures.ts';

type Gesture = { op: string; id: string; form?: string; col?: number; row?: number; w?: number; h?: number };
type Case = {
  name: string;
  forms: Bounds;
  blocks: Cell[];
  gesture: Gesture;
  want?: { id: string; col: number; row: number; w: number; h: number }[];
  refuse?: string;
};

const path = fileURLToPath(new URL('../../internal/dashboard/testdata/gestes.json', import.meta.url));
const cases: Case[] = JSON.parse(readFileSync(path, 'utf8'));

function apply(c: Case): Outcome {
  const g = c.gesture;
  switch (g.op) {
    case 'move':
      return moveTo(c.blocks, g.id, g.col as number, g.row as number);
    case 'resize':
      return resizeTo(c.blocks, c.forms, g.id, g.w as number, g.h as number);
    case 'remove':
      return remove(c.blocks, g.id);
    case 'insert': {
      const cell = { id: g.id, form: g.form as string, w: g.w as number, h: g.h as number, col: 0, row: 0 };
      const pos = g.col !== undefined && g.row !== undefined ? { col: g.col, row: g.row } : undefined;
      return insert(c.blocks, c.forms, cell, pos);
    }
  }
  throw new Error(`unknown op ${g.op} in "${c.name}"`);
}

test('gestes.json has at least 40 cases', () => {
  assert.ok(cases.length >= 40, `only ${cases.length} cases`);
});

for (const c of cases) {
  test(c.name, () => {
    const before = JSON.stringify(c.blocks);
    const got = apply(c);
    assert.equal(JSON.stringify(c.blocks), before, 'the input is not modified');
    if (c.refuse !== undefined) {
      assert.ok(!Array.isArray(got), 'a refusal is expected');
      assert.equal((got as { refuse: string }).refuse, c.refuse);
      return;
    }
    assert.ok(Array.isArray(got), `no refusal expected, got ${JSON.stringify(got)}`);
    const want = c.want as NonNullable<Case['want']>;
    assert.equal(got.length, want.length);
    want.forEach((w, i) => {
      const g = got[i];
      assert.deepEqual({ id: g.id, col: g.col, row: g.row, w: g.w, h: g.h }, w, `cell ${i}`);
    });
  });
}

const bounds: Bounds = {
  ind: { min: { w: 2, h: 1 }, max: { w: 4, h: 2 }, default: { w: 3, h: 1 } },
  line: { min: { w: 4, h: 2 }, max: { w: 12, h: 4 }, default: { w: 6, h: 3 } },
};
const at = (id: string, col: number, row: number, w = 4, h = 1, form = 'ind'): Cell => ({ id, form, w, h, col, row });

test('step move: arrow down under a taller neighbour, the block passes under it', () => {
  const cells = [at('A', 0, 0), at('B', 0, 1, 4, 2)];
  assert.deepEqual(stepMove(cells, 'A', 'down'), { col: 0, row: 2 });
});

test('step move: edge of the grid gives null', () => {
  const cells = [at('A', 0, 0)];
  assert.equal(stepMove(cells, 'A', 'left'), null);
  assert.equal(stepMove(cells, 'A', 'up'), null);
  assert.equal(stepMove([at('A', 8, 0)], 'A', 'right'), null);
});

test('step move: swap of two neighbours (the one above goes down onto the other, which takes its place)', () => {
  const cells = [at('A', 0, 0), at('B', 0, 1)];
  assert.deepEqual(stepMove(cells, 'A', 'down'), { col: 0, row: 1 });
  const out = moveTo(cells, 'A', 0, 1) as Cell[];
  assert.deepEqual(out.map((c) => `${c.id}:${c.col},${c.row}`), ['B:0,0', 'A:0,1']);
});

test('step move: side by side, the arrow goes to the next cell and the neighbour is pushed below', () => {
  const cells = [at('A', 0, 0), at('B', 4, 0)];
  assert.deepEqual(stepMove(cells, 'A', 'right'), { col: 1, row: 0 });
});

test('step move: an intermediate cell refused (16 rows exceeded) is skipped, the next accepted one is returned', () => {
  // A at col 1..3 would push the 15-row B down to 17 rows (refused); at col 8 it overlaps nothing.
  const cells = [at('A', 0, 0, 4, 2), at('B', 4, 0, 4, 15)];
  assert.deepEqual(moveTo(cells, 'A', 1, 0), { refuse: 'rows' });
  assert.deepEqual(stepMove(cells, 'A', 'right'), { col: 8, row: 0 });
});

test('step resize: bounds of the form, edge of the grid, normal steps', () => {
  const cells = [at('A', 0, 0, 3, 1)];
  assert.deepEqual(stepResize(cells, bounds, 'A', 'right'), { w: 4, h: 1 });
  assert.deepEqual(stepResize(cells, bounds, 'A', 'down'), { w: 3, h: 2 });
  assert.deepEqual(stepResize(cells, bounds, 'A', 'left'), { w: 2, h: 1 });
  assert.equal(stepResize(cells, bounds, 'A', 'up'), null); // h 1 is the minimum
  assert.equal(stepResize([at('A', 0, 0, 4, 2)], bounds, 'A', 'right'), null); // max w
  assert.equal(stepResize([at('A', 10, 0, 2, 1, 'line')], bounds, 'A', 'right'), null); // right edge (and below the min of the form)
});

test('step move: every cell tried refused gives {refuse: rows}, not null', () => {
  // B (8 columns, 15 rows) is pushed to 17 rows whatever the cell A takes on the right.
  const cells = [at('A', 0, 0, 4, 2), at('B', 4, 0, 8, 15)];
  assert.deepEqual(stepMove(cells, 'A', 'right'), { refuse: 'rows' });
});

test('step resize: a growth that needs a 17th row gives {refuse: rows}; a bound of the form stays null', () => {
  const cells = [at('A', 0, 0, 4, 1), at('B', 0, 1, 12, 15, 'line')];
  assert.deepEqual(stepResize(cells, bounds, 'A', 'down'), { refuse: 'rows' });
  assert.equal(stepResize(cells, bounds, 'A', 'right'), null); // max w of the form
});
