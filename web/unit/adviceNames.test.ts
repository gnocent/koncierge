import { test } from 'node:test';
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { fr } from '../src/lib/i18n/spreadScreen.ts';
import { advice, moveSaid } from '../src/pages/spread/facts.ts';

registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };", shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});

const t = (key: keyof typeof fr, params: Record<string, string | number>) => fr[key].replace(/\{(\w+)\}/g, (_, k: string) => String(params[k]));
const pct = (v: number) => `${Math.round(v * 100)} %`;

test('a processor under amber is no reason to move: nothing presses, and the names are cited', () => {
  assert.deepEqual(moveSaid({ id: 3, cpu: 0.05 }, 'web.clicks', t, pct), {
    texte: 'Rien d’urgent : son processeur est à 5 %. Pour l’alléger, déplacer une partition de web.clicks du broker 3.',
    names: ['broker 3', 'web.clicks'],
  });
  assert.equal(moveSaid({ id: 3, cpu: 0.05 }, undefined, t, pct).texte, 'Rien d’urgent : son processeur est à 5 %. Pour l’alléger, déplacer une partition du broker 3.');
});

test('a busy or unread processor keeps the move', () => {
  assert.equal(moveSaid({ id: 3, cpu: 0.8 }, 'web.clicks', t, pct).texte, 'Déplacer une partition chargée du broker 3 : son processeur est à 80 %.');
  assert.equal(moveSaid({ id: 3, cpu: undefined }, undefined, t, pct).texte, 'Déplacer une partition chargée du broker 3.');
});

test('the Teams advice cites the group it names', async () => {
  const { advice } = await import('../src/pages/teams/top.ts');
  const names: string[] = [];
  const words = { t: (k: string, p?: { group?: string }) => `${k} ${p?.group ?? ''}`, tn: (k: string) => k };
  advice({ summary: { none: 0 }, none: {}, teams: [{}], past: false, open: { worst: { group: 'billing', age_s: 90 } }, words, names } as never);
  assert.deepEqual(names, ['billing']);
});

test('the Notes advice cites the object to write about', async () => {
  const { advice } = await import('../src/pages/notes/top.ts');
  const names: string[] = [];
  const words = { t: (k: string) => k, tn: (k: string) => k };
  advice({ board: {}, writes: true, past: false, mute: false, opened: { stale: { kind: 'gone', name: 'orders' } }, words, names } as never);
  assert.deepEqual(names, ['orders']);
});

test('the Versions advice says « le broker 12 », and dates the mix with what follows « depuis »', async () => {
  const { versionsFacts } = await import('../src/lib/physique/versions.ts');
  const catalogue = (await import('../src/lib/i18n/versionsScreen.ts')).fr;
  assert.equal(catalogue['versionsScreen.climb.advice.forgotten'].replace('{who}', catalogue['versionsScreen.theBroker'].replace('{id}', '12')), 'Finir la montée par le broker 12.');
  const spans = (line: string) => [{ from: 100, to: 0, line, source: 'features' }];
  const v = { brokers: [{ broker: 1, spans: spans('4.0') }, { broker: 2, spans: spans('3.9') }] };
  const f = versionsFacts(v as never, 1000, undefined, { at: () => 'at', since: () => 'le 23/12 à 23:25', age: () => '' });
  assert.equal(f.mixedSince, 'le 23/12 à 23:25');
});

test('a disk or a red level is never said not to press for an idle processor', () => {
  for (const [measure, level] of [['disk', 'bad'], ['disk', undefined], ['bytes_in', 'bad']] as const) {
    const to = advice({ worst: { id: 3, measure, cell: { value: 0.95, level } }, racks: [{ lines: [{ id: 3, rack: 'a', cells: { cpu: { value: 0.2 } } }] }], empty: [] } as never);
    assert.equal(to?.kind, 'move');
    assert.equal(moveSaid(to as never, undefined, t, pct).texte, 'Déplacer une partition chargée du broker 3.', `${measure} ${level}`);
  }
});
