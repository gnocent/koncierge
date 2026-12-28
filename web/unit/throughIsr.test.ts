// The replicas out of the ISR of a rack, on its Activity tab: `npm run test:unit`.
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
const { drawing } = await import('../src/pages/through/bands.ts');
const { addedIsr } = await import('../src/pages/through/isr.ts');
const { fr } = await import('../src/lib/i18n/through.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? key);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');

const TO = Date.UTC(2026, 11, 23, 12);
const FROM = TO - 4 * 3_600_000;
const answer = { at: TO, live: true, from: FROM, to: TO, cols: 4, flow: { written: [1, 1, 1, 1], read: [1, 1, 1, 1], copied: [], estimated: false }, brokers: [1, 2, 3, 4].map((id) => ({ id, machine: 'm', leaders: 1, written: [1, 1, 1, 1], read: [1, 1, 1, 1], estimated: false })) } as never;
const draw = (isr?: (number | null)[]) => drawing({ scope: 'rack', name: 'r', at: null, words, answer, isr } as never);

test('the replicas out of the ISR of the brokers of a rack add up, and an unmeasured column stays unmeasured', () => {
  assert.deepEqual(addedIsr([{ cells: [1, null, 0, null] }, { cells: [2, null, null, null] }], 4), [3, null, 0, null]);
});

test('a rack that had replicas out of the ISR draws their band, with its most and its now', () => {
  const d = draw([0, 27, 3, 0]);
  const band = d.bands.find((b) => b.id === 'isr')!;
  assert.equal(band.name, 'Hors ISR');
  assert.equal(plain(band.sub), 'de ses 4 brokers');
  assert.deepEqual(band.rows.map((r) => [r.name, r.values[0], r.level]), [['maintenant', '0', undefined], ['au plus en 4 h', '27', 'warn']]);
  assert.deepEqual(d.lines.isr.up, [0, 27, 3, 0]);
  assert.equal(d.lines.isr.most, 27);
  const read = band.read!(1, undefined, undefined) as { value: string; name: string }[];
  assert.deepEqual(read.map((r) => [r.name, r.value]), [['Hors ISR', '27']]);
});

test('no band when none was out of the ISR in the period, nor when it is not measured', () => {
  assert.equal(draw([0, 0, 0, 0]).bands.some((b) => b.id === 'isr'), false);
  assert.equal(draw([null, null, null, null]).bands.some((b) => b.id === 'isr'), false);
  assert.equal(draw().bands.some((b) => b.id === 'isr'), false);
});
