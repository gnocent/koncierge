import { test, expect } from '@playwright/test';
import { spanOf, spanParam } from '../src/lib/fleetAddress';

// The span of the strip of the summary (v35), in the address, outside the browser.
const q = (s: string) => new URLSearchParams(s);

test.describe('the span of the strip, read from the address and written back', () => {
  test('span=7d is a week, anything else (or nothing) is 24 h', () => {
    expect(spanOf(q(''))).toBe('24h');
    expect(spanOf(q('span=7d'))).toBe('7d');
    expect(spanOf(q('span=24h'))).toBe('24h');
    expect(spanOf(q('span=30d'))).toBe('24h');
    expect(spanOf(q('as=controle&span=7d'))).toBe('7d');
  });

  test('24 h, the default, leaves no parameter; a week writes it', () => {
    expect(spanParam('24h')).toBeNull();
    expect(spanParam('7d')).toBe('7d');
  });

  test('what is written is read back', () => {
    for (const s of ['24h', '7d'] as const) {
      const p = spanParam(s);
      expect(spanOf(q(p ? `span=${p}` : ''))).toBe(s);
    }
  });
});
