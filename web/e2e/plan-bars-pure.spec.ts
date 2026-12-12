import { test, expect } from '@playwright/test';
import { numeric, pair, same, shared } from '../src/lib/planBars';

// The numbers behind the bars of a plan (v34, lot G), outside the browser.
test.describe('numeric: what is a quantity', () => {
  test('integers, decimals and the unlimited -1', () => {
    expect(numeric('604800000')).toBe(604800000);
    expect(numeric(' 12 ')).toBe(12);
    expect(numeric('0.5')).toBe(0.5);
    expect(numeric('-1')).toBe(-1);
    expect(numeric(3)).toBe(3);
  });

  test('a word, a unit, a list or nothing is not a quantity', () => {
    expect(numeric('delete')).toBeNull();
    expect(numeric('1 Mio')).toBeNull();
    expect(numeric('1,2')).toBeNull();
    expect(numeric('delete,compact')).toBeNull();
    expect(numeric('')).toBeNull();
    expect(numeric(null)).toBeNull();
    expect(numeric(undefined)).toBeNull();
    expect(numeric(Number.NaN)).toBeNull();
  });
});

test.describe('shared: the scale of a plan', () => {
  test('the largest value, without the unlimited and the absent ones', () => {
    expect(shared([3, 12, 9])).toBe(12);
    expect(shared([-1, 5, null, undefined])).toBe(5);
    expect(shared([])).toBe(0);
    expect(shared([-1, null])).toBe(0);
  });
});

test.describe('pair: the two widths of a row', () => {
  test('on the scale of the row, the larger value is the full bar', () => {
    expect(pair(604800000, 259200000)).toEqual({ before: 1, after: 259200000 / 604800000 });
    expect(pair(2, 8)).toEqual({ before: 0.25, after: 1 });
  });

  test('on the common scale of the plan', () => {
    expect(pair(3, 5, 10)).toEqual({ before: 0.3, after: 0.5 });
    // A scale smaller than the row's own never overflows the bar.
    expect(pair(3, 5, 4)).toEqual({ before: 0.6, after: 1 });
  });

  test('the unlimited is a full bar, an absent value an empty one', () => {
    expect(pair(-1, 50)).toEqual({ before: 1, after: 1 });
    expect(pair(null, 5)).toEqual({ before: 0, after: 1 });
    expect(pair(5, null, 10)).toEqual({ before: 0.5, after: 0 });
  });

  test('two zeros, or nothing at all, draw nothing', () => {
    expect(pair(0, 0)).toEqual({ before: 0, after: 0 });
    expect(pair(null, null)).toEqual({ before: 0, after: 0 });
  });
});

test.describe('same: a row where nothing changes', () => {
  test('the same value or the same text', () => {
    expect(same('2', '2')).toBe(true);
    expect(same(2, '2')).toBe(true);
    expect(same(' delete ', 'delete')).toBe(true);
    expect(same(null, undefined)).toBe(true);
  });

  test('a different value, or a value against nothing', () => {
    expect(same('delete', 'delete,compact')).toBe(false);
    expect(same('2', null)).toBe(false);
    expect(same(3, 5)).toBe(false);
  });
});
