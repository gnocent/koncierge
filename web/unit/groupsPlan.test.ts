import { PHONE_CALM, PHONE_LATE } from '../src/pages/groups/plan.ts';
// The heights and the abscissae of the drawing of the list of consumer groups: `npm run test:unit`.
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
const { LINES, plan, written } = await import('../src/pages/groups/plan.ts');

const NOW = 2_000_000;
/** `late` first, the oldest first, as the server orders them. */
const rows = (n: number, late: number): BoardRow[] =>
  Array.from({ length: n }, (_, i) => ({ name: `g${i}`, state: 'Stable', members: 1, topics: 1, coordinator: 1, ...(i < late ? { behind: { lo: (n - i) * 60_000, age: (n - i) * 60_000 } } : {}) }));
const draw = (n: number, late: number, o: { width?: number; height?: number; ages?: Map<string, (number | null)[]> } = {}) =>
  plan({ rows: rows(n, late), ages: o.ages ?? new Map(), width: o.width ?? 1131, height: o.height ?? 568, from: NOW - 86_400, now: NOW, past: false, offsetMin: 0 });
type Drawn = ReturnType<typeof draw>;

/** Everything drawn, top to bottom. */
const blocks = (p: Drawn) => [...p.late, ...(p.lateFold ? [p.lateFold] : []), ...p.calm, ...(p.calmFold ? [p.calmFold] : [])];
function holds(p: Drawn) {
  let y = p.top;
  for (const b of blocks(p)) {
    assert.ok(b.y >= y - 0.01 && b.h > 0, `${b.y} after ${y}`);
    y = b.y + b.h;
    for (const l of 'lines' in b ? b.lines : []) assert.ok(l.y >= b.y && l.y + l.h <= b.y + b.h + 0.01);
  }
  assert.ok(y <= p.foot + 0.01, `${y} under ${p.foot}`);
  assert.ok(blocks(p).length <= LINES);
}

test('a few consumer groups: each has its line, the late ones tall', () => {
  const p = draw(4, 2);
  holds(p);
  assert.deepEqual([p.late.length, p.calm.length, p.lateFold, p.calmFold], [2, 2, null, null]);
  assert.deepEqual([p.tall, p.late[0].h, p.calm[0].h], [true, 96, 27]);
  assert.equal(p.ruleY, p.late[1].y + 96 + 6);
  assert.equal(p.late[0].c, p.top + 48);
});

test('eleven and nineteen: all named, the lines thinner as they are more', () => {
  const eleven = draw(11, 4), nineteen = draw(19, 9);
  holds(eleven);
  holds(nineteen);
  assert.deepEqual([eleven.late.length, eleven.calm.length, eleven.tall], [4, 7, true]);
  assert.deepEqual([nineteen.late.length, nineteen.calm.length, nineteen.tall, nineteen.calm[0].h], [9, 10, false, 18]);
});

test('four hundred, 86 late: the worst named, the others folded in forty lines at most', () => {
  const ages = new Map([['g399', [null, 120]], ['g90', [30, null]]]);
  const p = draw(400, 86, { ages });
  holds(p);
  assert.deepEqual([p.late.length, p.lateFold!.rows.length, p.calm.length, p.calmFold!.rows.length], [14, 72, 0, 314]);
  assert.ok(p.lateFold!.lines.length <= LINES && p.calmFold!.lines.length <= LINES);
  assert.equal(p.calmFold!.lines.flatMap((l) => l.rows).length, 314);
  // Those that had lag during the day come first among the calm ones; a line says the worst of its neighbours.
  assert.deepEqual(p.calmFold!.rows.slice(0, 2).map((r) => r.name), ['g399', 'g90']);
  assert.deepEqual(p.calmFold!.lines[0].ages, [30, 120]);
  assert.equal(p.calmFold!.hadLag, 1);
  const taller = draw(400, 86, { height: 850 });
  holds(taller);
  assert.ok(taller.late.length > 14);
});

test('one kind only: no rule, and the calm ones alone take the height', () => {
  const calm = draw(400, 0);
  holds(calm);
  assert.deepEqual([calm.late.length, calm.ruleY, calm.calmFold!.y, calm.calmFold!.h], [0, null, calm.top, calm.foot - calm.top]);
  const late = draw(100, 100);
  holds(late);
  assert.deepEqual([late.calmFold, late.ruleY], [null, null]);
});

test('the abscissae: closer under 1050 px, never under 900, and the hours between the two edges of the curve', () => {
  const wide = draw(4, 2), narrow = draw(4, 2, { width: 971 }), small = draw(4, 2, { width: 390, height: 100 });
  assert.deepEqual([wide.x.a, wide.x.h0, wide.x.h1, wide.x.e], [268, 372, 749, 1117]);
  assert.deepEqual([narrow.x.a, narrow.x.h0, narrow.x.h1, narrow.barW], [232, 330, 641, 80]);
  assert.deepEqual([small.w, small.h], [900, 360]);
  assert.ok(wide.time.hours.every((h) => h.x >= wide.x.h0 && h.x <= wide.x.h1));
  assert.deepEqual([wide.time.x0, wide.time.x1, wide.hoursY], [372, 749, 559]);
});

test('the height of a late row decides what it writes, and all of it stays in its frame', () => {
  for (const late of [4, 6, 9, 20]) {
    for (let height = 360; height <= 900; height += 10) {
      for (const l of draw(late + 5, late, { height }).late) {
        const w = written(l.h), half = l.h / 2 - 3;
        assert.equal(w.lines, l.h >= 58 ? 3 : l.h >= 40 ? 2 : 1, `${late} late, ${l.h}`);
        if (w.lines === 1) continue;
        assert.deepEqual([w.name.length, w.loss.length, w.reading.length], [w.lines, w.lines - 1, w.lines - 1]);
        // Baseline and ascent of every text, by its size; the descent is the same for all.
        const texts = [[w.name[0], 11], ...w.name.slice(1).map((y) => [y, 10]), [w.age[0], 14], [w.age[1], 10], ...w.reading.map((y) => [y, 10]), [w.loss[0], 11], ...w.loss.slice(1).map((y) => [y, 10]), [w.idle[0], 11], [w.idle[1], 10]];
        for (const [y, up] of texts) assert.ok(y - up >= -half && y + 3.5 <= half, `${late} late, row of ${l.h}: a text at ${y}`);
        assert.ok(w.reading[0] - 10 - (w.bars.y + 2 * w.bars.h + w.bars.gap) >= 4, `${late} late, row of ${l.h}: the reading touches its bars`);
        for (const top of [w.picto, w.bars.y, w.room]) assert.ok(top >= -half, `${late} late, row of ${l.h}: a mark at ${top}`);
      }
    }
  }
});

test('on a phone the drawing holds in the width and grows with what it says', () => {
  const rows = Array.from({ length: 60 }, (_, i) => ({ name: `g${i}`, lag: 1, behind: i < 30 ? { age: 600_000 } : { age: 0 } })) as never;
  const p = plan({ rows, ages: new Map(), width: 354, height: 0, from: 0, now: 86400, past: false, offsetMin: 0, phone: true });
  assert.equal(p.phone, true);
  assert.equal(p.w, 354);
  assert.equal(p.late.length, PHONE_LATE);
  assert.equal(p.lateFold!.rows.length, 30 - PHONE_LATE);
  assert.equal(p.calm.length, PHONE_CALM);
  assert.equal(p.calmFold!.rows.length, 30 - PHONE_CALM);
  assert.ok(p.x.e <= 354 && p.h > p.calmFold!.y + p.calmFold!.h);
});
