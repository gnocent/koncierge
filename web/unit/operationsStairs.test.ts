// The stairs of In progress: the scale, the lines, the crowd and the place of the sentences: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';
import type { OperationsLive, OperationUnit, UnitDef } from '../src/lib/api/operations.ts';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { stairs } = await import('../src/pages/operations/live/stairs.ts');
const { asRead } = await import('../src/pages/operations/live/top.ts');
const { fr } = await import('../src/lib/i18n/operationsBoard.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? `?${key}`);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { n, ...vars }) } as never;

const NOW = Date.UTC(2026, 11, 23, 4, 0);
const MIN = 60_000;
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');

function live(defs: UnitDef[], units: Partial<OperationUnit>[], more: Partial<OperationsLive> = {}): OperationsLive {
  return {
    at: NOW, every_ms: 5000, ended: 0,
    operation: { operation: { id: 1, unit: defs[0].kind, start: NOW - 20 * MIN, started: NOW - 20 * MIN, end: NOW + 40 * MIN, state: 'active' }, state: 'active', defs, units } as never,
    ...more,
  };
}
const broker = (b: number, machine?: string): UnitDef => ({ id: `${b}`, kind: 'broker', brokers: [b], rack: b % 2 ? 'a' : 'b', ...(machine ? { machine } : {}) });
const draw = (l: OperationsLive, height = 300) => stairs({ live: l, now: NOW, x0: 200, x1: 1200, height, textWidth: (s) => s.length * 7, words })!;

const three = () =>
  live(
    [broker(1), broker(2), broker(3)],
    [
      { unit: '1', state: 'checked', down: NOW - 18 * MIN, back: NOW - 14 * MIN, synced: NOW - 12 * MIN, checks: { at: NOW - 11 * MIN } as never },
      { unit: '2', state: 'catching_up', down: NOW - 6 * MIN, back: NOW - 2 * MIN },
      { unit: '3', state: 'pending' },
    ],
    {
      forecast: { end_ms: NOW + 14 * MIN, units: [{ unit: '2', synced: NOW + 2 * MIN, checked: NOW + 3 * MIN }, { unit: '3', down: NOW + 4 * MIN, back: NOW + 8 * MIN, synced: NOW + 12 * MIN, checked: NOW + 14 * MIN }] },
      impact: { '2': { missing: { left: 6, of: 15 }, leaders: 5 } },
    },
  );

test('one line per unit on one clock: measured, then forecast', () => {
  const s = draw(three());
  assert.deepEqual(s.rows.map((r) => r.segs.map((g) => g.kind)), [['down', 'catching', 'checked'], ['down', 'catching', 'expected'], ['expected']]);
  assert.equal(s.t0, NOW - 22 * MIN);
  assert.equal(s.t1, NOW + 41.5 * MIN);
  assert.equal(s.deadline?.at, NOW + 40 * MIN);
  assert.equal(s.done?.at, NOW + 14 * MIN);
  assert.ok(s.nowX! > 200 && s.nowX! < s.deadline!.x);
  assert.ok(s.ticks.length > 1 && s.ticks.every((v) => v.x >= 200 && v.x <= 1200));
  assert.deepEqual(s.rows.map((r) => [r.word, r.tone]), [['contrôlé', 'mute'], ['rattrape', 'run'], ['à venir', 'mute']]);
  assert.equal(plain(s.rows[1].note?.text), '6 réplicas sur 15 à rattraper, ISR entier vers 04:02');
  assert.equal(plain(s.rows[2].note?.text), 'vers 04:04');
  assert.equal(s.rows[1].step?.ahead, false);
  assert.equal(s.rows[2].step, undefined);
  assert.equal(s.rowH, 56);
  assert.equal(s.partial, '1 broker sur 3, le 2e pas encore contrôlé');
  assert.equal(s.height, 3 * 56 + 22);
});

test('no forecast: nothing is drawn ahead, the late unit is waited for', () => {
  const l = three();
  l.operation!.units![1] = { unit: '2', state: 'down', down: NOW - 12 * MIN } as never;
  l.forecast = { late: { unit: '2', since: NOW - 12 * MIN, usual_ms: 4 * MIN } };
  const s = draw(l);
  assert.deepEqual(s.rows[2].segs, []);
  assert.equal(plain(s.rows[2].note?.text), 'attend le retour du broker 2');
  assert.match(plain(s.rows[1].note?.text), /^arrêté depuis 12 min.*4 min.*d’ordinaire$/);
  assert.equal(s.rows[1].tone, 'bad');
  assert.equal(s.done, undefined);
});

test('a sentence with no room after its bar goes before it', () => {
  const l = three();
  const s = stairs({ live: l, now: NOW, x0: 200, x1: 1200, height: 300, textWidth: () => 900, words })!;
  assert.equal(s.rows[1].note?.end, true);
  assert.equal(s.rows[1].note?.x, s.rows[1].segs[0].x - 10);
});

test('frozen: measured up to the latest capture, then a hole', () => {
  const s = draw({ ...three(), stale: true, at: NOW - 3 * MIN });
  assert.equal(s.rows[1].segs.at(-1)?.kind, 'gap');
  assert.deepEqual(s.rows[2].segs, []);
});

test('a broker away outside the operation is a line of its own', () => {
  const s = draw({ ...three(), seen_open: [{ from: NOW - 3 * MIN, restarts: [{ broker: 9, down: NOW - 3 * MIN, state: 'down' }], alerts: { sent: 1, open: 1 } }] });
  assert.equal(s.rows.length, 4);
  assert.equal(s.rows[3].tone, 'bad');
  assert.equal(s.rows[3].note?.text, 'hors de l’opération');
});

test('a crowd is gathered by machine, the running one unfolded', () => {
  const defs = Array.from({ length: 12 }, (_, i) => broker(i + 1, `host-${Math.floor(i / 3)}`));
  const units = defs.map((d, i) => (i < 3 ? { unit: d.id, state: 'checked' as const, down: NOW - 10 * MIN, back: NOW - 8 * MIN } : i === 3 ? { unit: d.id, state: 'down' as const, down: NOW - MIN } : { unit: d.id, state: 'pending' as const }));
  const s = draw(live(defs, units));
  assert.deepEqual(s.rows.map((r) => r.name), ['host-0', 'broker 4', 'broker 5', 'broker 6', 'host-2', 'host-3']);
  assert.equal(s.rows[0].word, '3 sur 3');
  assert.equal(s.rows[0].brokers.length, 3);
});

test('nothing to draw', () => assert.equal(stairs({ live: { every_ms: 5000, ended: 0 }, now: NOW, x0: 0, x1: 100, height: 100, textWidth: () => 0, words }), null));

test('a unit left to review has no check mark, and its sentence starts after it', () => {
  const l = three();
  l.operation!.units![0] = { ...l.operation!.units![0], state: 'worse' };
  const row = draw(l).rows[0];
  const last = row.segs.at(-1)!;
  assert.equal(last.kind, 'review');
  assert.ok(last.w >= 26);
  assert.ok(!row.note || row.note.end || row.note.x >= last.x + last.w);
});

test('back with a whole ISR, not judged: it is not said to be catching up', () => {
  const l = three();
  l.operation!.units![1].synced = NOW - MIN;
  l.impact = { '2': { missing: { left: 0, of: 15 }, leaders: 5 } };
  const row = draw(l).rows[1];
  assert.equal(row.word, 'contrôle en cours');
  assert.equal(row.note!.text, 'revenu, contrôle en cours');
  // Copies out of the ISR again: it catches up.
  l.impact = { '2': { missing: { left: 2, of: 15 }, leaders: 5 } };
  assert.equal(draw(l).rows[1].word, 'rattrape');
});

test('a load that did not answer: the old forecasts leave the drawing', () => {
  const kinds = (failed: boolean) => draw(asRead(three(), failed)).rows.flatMap((r) => r.segs.map((g) => g.kind));
  assert.ok(kinds(false).includes('expected'));
  assert.ok(!kinds(true).includes('expected'));
  assert.equal(draw(asRead(three(), true)).done, undefined);
});

test('the unit not checked yet is named by its rank, not by the count the plural takes over', () => {
  // As the real `tn`: its `n` is the count.
  const real = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;
  const s = stairs({ live: three(), now: NOW, x0: 200, x1: 1200, height: 300, textWidth: (x) => x.length * 7, words: real })!;
  assert.equal(s.partial, '1 broker sur 3, le 2e pas encore contrôlé');
});

test('a stop of a minute before a deadline four hours away is still a bar, the next one after it', () => {
  const l = three();
  l.operation!.operation.end = NOW + 4 * 3600_000;
  l.operation!.units![0]!.down = NOW - 600_000;
  l.operation!.units![0]!.back = NOW - 599_000;
  const segs = draw(l).rows[0]!.segs;
  assert.ok(segs.every((g) => g.w >= 6));
  assert.ok(segs.every((g, i) => i === 0 || g.x >= segs[i - 1]!.x + segs[i - 1]!.w - 0.001));
  assert.equal(segs[0]!.from, NOW - 600_000);
});
