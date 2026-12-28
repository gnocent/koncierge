// The time axes across a change of hour in Europe/Paris: `npm run test:unit`. The zone is named, never that of the machine.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

const PREFS = "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };";
registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: PREFS, shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { zoneOffset } = await import('../src/lib/dashboardEvents.ts');
const { hourTicks } = await import('../src/lib/fil.ts');
const { friezeAxis } = await import('../src/lib/frieze.ts');
const { layoutCandles } = await import('../src/lib/dashboardCandles.ts');
const { ticks } = await import('../src/pages/versions/facts.ts');

const paris = (s: number) => zoneOffset(s * 1000, 'Europe/Paris');
const wall = (s: number) => new Date((s + paris(s) * 60) * 1000).toISOString().slice(11, 16);
// Six hours from 22:00 UTC the eve, over the change at 01:00 UTC.
const NIGHTS = [
  { name: '25 October 2026', from: Date.UTC(2026, 9, 24, 22) / 1000, hours: ['00:00', '01:00', '02:00', '03:00', '04:00'], at: [0, 1, 2, 4, 5] },
  { name: '29 March 2026', from: Date.UTC(2026, 2, 28, 22) / 1000, hours: ['23:00', '00:00', '01:00', '03:00', '04:00', '05:00'], at: [0, 1, 2, 3, 4, 5] },
];

for (const n of NIGHTS) {
  const SPAN = 6 * 3600;

  test(`hourTicks, ${n.name}`, () => {
    const got = hourTicks({ from: n.from, step: 60, cols: 360 }, paris, 360);
    assert.deepEqual(got.map((t) => t.label), n.hours);
    assert.deepEqual(got.map((t) => t.col / 60), n.at);
  });

  test(`friezeAxis, ${n.name}`, () => {
    const end = (n.from + 24 * 3600) * 1000;
    const got = friezeAxis({ from: n.from * 1000, end, now: end, a: 0, b: 2400, offsetMin: paris }).hours;
    assert.ok(got.length > 3);
    for (const m of got) assert.equal(m.label, wall(m.t));
  });

  test(`candles, ${n.name}`, () => {
    // Three days around the night: the marks are those of noon and midnight.
    const from = n.from - 86400, cells = Array.from({ length: 72 }, () => ({ o: 1, c: 2, lo: 1, hi: 2 }));
    const l = layoutCandles({ from, step: 3600, unit: 'messages', worse: 'up', points: '', cells }, { w: 1376, h: 456 }, { offset: (s) => paris(s) * 60 });
    assert.ok(l.ticks.length > 1);
    for (const k of l.ticks) assert.equal(k.hour, Number(wall(from + Math.round((k.x - l.plot.x) / l.plot.slot) * 3600).slice(0, 2)));
  });

  test(`ticks of the versions, ${n.name}`, () => {
    const got = ticks(n.from * 1000, (n.from + SPAN) * 1000, 600, (ms) => paris(ms / 1000) * 60_000);
    assert.deepEqual(got.map((t) => wall(t.t / 1000)), n.hours);
    assert.deepEqual(got.map((t) => (t.t / 1000 - n.from) / 3600), n.at);
  });
}
