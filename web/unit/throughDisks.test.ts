// The disks of the Activity tab of a broker, a machine and a rack: `npm run test:unit`.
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
const { drawing, wholeSize, placeDisks } = await import('../src/pages/through/bands.ts');
const { fr } = await import('../src/lib/i18n/through.ts');

const catalogue = fr as Record<string, string>;
const t = (key: string, vars: Record<string, string | number> = {}) => Object.entries(vars).reduce((s, [k, v]) => s.replaceAll(`{${k}}`, String(v)), catalogue[key] ?? key);
const words = { t, tn: (key: string, n: number, vars = {}) => t(`${key}.${n <= 1 ? 'one' : 'other'}`, { ...vars, n }) } as never;
const plain = (v: unknown) => String(v).replace(/\s/g, ' ');

const TO = Date.UTC(2026, 11, 23, 12);
const FROM = TO - 4 * 3_600_000;
const G = 1024 ** 3;
const answer = (o: object = {}) => ({ at: TO, live: true, from: FROM, to: TO, cols: 4, flow: { written: [1, 1, 1, 1], read: [1, 1, 1, 1], copied: [], estimated: false }, ...o }) as never;
const draw = (o: object) => drawing({ scope: 'broker', name: '3', at: null, words, answer: answer(), ...o } as never);
const band = (d: ReturnType<typeof draw>, id: string) => d.bands.find((b) => b.id === id)!;
const rows = (d: ReturnType<typeof draw>) => band(d, 'disk').rows.map((r) => [plain(r.name), ...r.values.map(plain)]);
const disk = (id: number, cells: (number | null)[], total: number | null = 1024 * G) => ({ id, cells, now: cells.findLast((v) => v !== null) ?? null, total });

test('the size of a broker is the total the server adds up, unknown while one directory is not read', () => {
  assert.equal(wholeSize({ disk_size: 2 * G }), 2 * G);
  assert.equal(wholeSize({}), null);
});

test('a broker whose disk is not read stays, unknown, and the rack says no sum', () => {
  const disks = placeDisks([{ id: 1, total: G }, { id: 2, total: G }], [{ key: '1', cells: [G, G, G, G] }], 4);
  assert.deepEqual(disks.map((d) => [d.id, d.now]), [[1, G], [2, null]]);
  assert.deepEqual(rows(draw({ scope: 'rack', name: 'r', disks })).map((r) => r[1]), ['inconnu', 'inconnu']);
  assert.deepEqual(placeDisks([{ id: 1, total: G }], [], 4), []);
});

test('the disks of a machine are drawn on one scale', () => {
  const d = draw({ scope: 'machine', name: 'm', disks: [disk(1, [G, G, G, 10 * G]), disk(2, [G, G, G, G + 1], 2048 * G)] });
  assert.deepEqual(d.lines['disk:2'].reach, d.lines['disk:1'].reach);
  assert.deepEqual(d.lines['disk:1'].reach, { hi: 9 * G, lo: 0 });
  assert.equal(d.lines['disk:1'].total, 2048 * G);
});

test('a change says what was measured, an old measure its date', () => {
  assert.deepEqual(rows(draw({ disks: [disk(3, [G, G, G, 2 * G], 4 * G)] }))[0], ['en 4 h', '+1 Gio']);
  assert.deepEqual(rows(draw({ disks: [disk(3, [null, null, G, 2 * G], 4 * G)] }))[0], ['en 2 h', '+1 Gio']);
  const old = draw({ disks: [disk(3, [G, 2 * G, null, null], 4 * G)] });
  assert.deepEqual(rows(old), [['en 2 h', '+1 Gio'], ['occupé', '50 % de 4 Gio le 23/12']]);
});
