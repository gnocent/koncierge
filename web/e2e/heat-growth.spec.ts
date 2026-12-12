import { test, expect } from '@playwright/test';
import { growthScale, maxAbs, signed } from '../src/lib/growthScale';

// The scale of the growth (v32 C3b, step 23): symmetric around nothing, the same colours above and under it, the same last step at ± the greatest figure.

const text = (v: number) => `${v}`;

test('the scale of the growth is symmetric: the same step for a gain and a fall of the same size, neutral at nothing', () => {
  const s = growthScale(100, text);
  expect(s.kind).toBe('growth');
  expect(s.cls(0)).toBe('bn');
  for (const v of [1, 10, 37, 50, 99, 100, 250]) expect(s.cls(v).replace('bu', '')).toBe(s.cls(-v).replace('bd', ''));
  expect(s.cls(100)).toBe('bu23');
  expect(s.cls(-100)).toBe('bd23');
  expect(s.cls(250)).toBe('bu23');
  expect(s.cls(1)).toBe('bu0');
  expect(s.cls(-1)).toBe('bd0');
  expect(s.cls(50)).toBe('bu12');
  expect(s.ticks.map((k) => [k.at, k.text])).toEqual([[1, '+ 100'], [0.5, '0'], [0, '− 100']]);
});

test('a scale with nothing to draw colours nothing', () => {
  expect(growthScale(0, text).cls(5)).toBe('bn');
  expect(growthScale(0, text).cls(-5)).toBe('bn');
});

test('the greatest figure is taken in absolute value, nulls out; a figure is signed with a space', () => {
  expect(maxAbs([[1, null, -7], null, [3, 5]])).toBe(7);
  expect(maxAbs([])).toBe(0);
  expect(signed(212, text)).toBe('+ 212');
  expect(signed(-90, text)).toBe('− 90');
  expect(signed(0, text)).toBe('0');
});
