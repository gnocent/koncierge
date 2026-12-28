// Whether the head of a screen holds on its line; without a page, a character is measured 7.5 px wide.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

registerHooks({
  resolve: (specifier, context, next) => {
    if (specifier.endsWith('/prefs.svelte') || specifier === './prefs.svelte') return { url: "data:text/javascript,export const prefs = { lang: 'fr', zone: 'utc' };", shortCircuit: true };
    const bare = specifier.startsWith('.') && !specifier.endsWith('.ts') && context.parentURL?.includes('/src/');
    return next(bare ? `${specifier}.ts` : specifier, context);
  },
});
const { lineFits } = await import('../src/lib/topFit.ts');

const verdict = { niveau: 'mute' as const, nom: 'x'.repeat(20), texte: 'court' };
const figure = { valeur: 'x'.repeat(10), libelle: 'x'.repeat(14) };

test('each tile takes the wider of its two lines, plus its margins', () => {
  // 2 + (33 + 150) + 5 × (25 + 105) = 835
  const five = Array.from({ length: 5 }, () => figure);
  assert.equal(lineFits(verdict, five, 835), true);
  assert.equal(lineFits(verdict, five, 834), false);
});

test('a sixth figure is not drawn, and the verdict keeps to its share', () => {
  assert.equal(lineFits(verdict, Array.from({ length: 9 }, () => figure), 835), true);
  assert.equal(lineFits({ ...verdict, nom: 'x'.repeat(60) }, [figure, figure, figure], 1000), false);
  assert.equal(lineFits({ ...verdict, nom: 'x'.repeat(60) }, [figure], 1000), true);
});
