import { test, expect } from '@playwright/test';
import { fleetViewOf, openedOf, viewParams } from '../src/lib/fleetAddress';

// The address of the home of the fleet (v34, lot H1), outside the browser.
const q = (s: string) => new URLSearchParams(s);

test.describe('the view and the open cluster of the home, read from the address and written back', () => {
  test('as=table wins, then dense=1, else Control (v35 R1: the default view; the old as=synthese leads there too)', () => {
    expect(fleetViewOf(q(''))).toBe('controle');
    expect(fleetViewOf(q('as=synthese'))).toBe('controle');
    expect(fleetViewOf(q('as=full'))).toBe('full');
    expect(fleetViewOf(q('dense=1'))).toBe('dense');
    expect(fleetViewOf(q('as=table'))).toBe('table');
    expect(fleetViewOf(q('as=table&dense=1'))).toBe('table');
    expect(fleetViewOf(q('dense=0&as=cards'))).toBe('controle');
  });

  test('the view at its default leaves no parameter, the others write theirs', () => {
    expect(viewParams('controle')).toEqual({ dense: null, as: null });
    expect(viewParams('full')).toEqual({ dense: null, as: 'full' });
    expect(viewParams('dense')).toEqual({ dense: '1', as: null });
    expect(viewParams('table')).toEqual({ dense: null, as: 'table' });
  });

  test('the open cluster is the cluster parameter, or null', () => {
    expect(openedOf(q('cluster=flotte'))).toBe('flotte');
    expect(openedOf(q(''))).toBeNull();
    expect(openedOf(q('cluster='))).toBeNull();
  });
});

// The six indicators of the home.
