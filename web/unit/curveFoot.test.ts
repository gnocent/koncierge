// Unit tests of the register of the curves on screen, read by the control of the foot: `npm run test:unit`.
import assert from 'node:assert/strict';
import { registerHooks } from 'node:module';
import { test } from 'node:test';

// The sources import without the extension, as the bundler reads them.
registerHooks({
  resolve: (specifier, context, next) => {
    try {
      return next(specifier, context);
    } catch (e) {
      if (!specifier.startsWith('.')) throw e;
      return next(`${specifier}.ts`, context);
    }
  },
});
const { curveFoot, dateFoot } = await import('../src/lib/curveFoot.svelte.ts');

const id = () => Symbol();

test('with no curve there is nothing to offer and nothing refused', () => {
  assert.equal(curveFoot.any, false);
  assert.equal(curveFoot.habituel, false);
  assert.deepEqual(curveFoot.off, {});
});

test('a curve is there while it is recorded', () => {
  const remove = curveFoot.inscrire(id(), { off: { '1w': 'history' }, habituel: true });
  assert.equal(curveFoot.any, true);
  assert.equal(curveFoot.habituel, true);
  assert.deepEqual(curveFoot.off, { '1w': 'history' });
  remove();
  assert.equal(curveFoot.any, false);
  assert.deepEqual(curveFoot.off, {});
});

test('one curve that takes a shift is enough to offer it', () => {
  const a = curveFoot.inscrire(id(), { off: { '1d': 'young', '1w': 'history' }, habituel: false });
  const b = curveFoot.inscrire(id(), { off: { '1w': 'young' }, habituel: true });
  assert.deepEqual(curveFoot.off, { '1w': 'history' });
  assert.equal(curveFoot.habituel, true);
  a();
  b();
});

test('what every curve refuses is refused', () => {
  const off = { '1h': 'overlap', '1d': 'overlap', '1w': 'young' } as const;
  const a = curveFoot.inscrire(id(), { off, habituel: false });
  const b = curveFoot.inscrire(id(), { off, habituel: false });
  assert.deepEqual(curveFoot.off, off);
  assert.equal(curveFoot.habituel, false);
  a();
  b();
});

test('recording the same curve again replaces what it said, and the former removal does nothing', () => {
  const curve = id();
  const former = curveFoot.inscrire(curve, { off: { '1d': 'absent' }, habituel: false });
  const remove = curveFoot.inscrire(curve, { off: {}, habituel: true });
  assert.deepEqual(curveFoot.off, {});
  assert.equal(curveFoot.habituel, true);
  former();
  assert.equal(curveFoot.any, true);
  remove();
  assert.equal(curveFoot.any, false);
});

test('the screen read against a date is the last one that says so, and none once they are gone', () => {
  assert.equal(dateFoot.on, null);
  const first = dateFoot.declare({ recent: () => 1 });
  const second = dateFoot.declare({ recent: () => 2 });
  assert.equal(dateFoot.on?.recent(), 2);
  first();
  assert.equal(dateFoot.on?.recent(), 2);
  second();
  assert.equal(dateFoot.on, null);
});
