import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The period of the foot reaches every curve (0.59): over an hour or six, a view asks for columns of five minutes at the finest, the pace of
// what is kept. Finer, a curve is drawn in separate sticks and the last value reads as unknown. And its axis has hours, not « maintenant » alone.
const VIEWS = [
  ['the history of a broker', '/c/demo/b/1?tab=activity'],
  ['the health of a broker', '/c/demo/b/1?tab=health'],
  ['the health of a machine', '/c/demo/m/kafka-a?pane=health'],
  ['the consumer groups', '/c/demo/org?tab=groups&by=group'],
  ['the history of a topic', '/c/demo/t/clickstream?tab=activity'],
  ['the time of the topics', '/c/demo/org?tab=topics&by=size&as=time'],
] as const;

for (const [name, url] of VIEWS) {
  test(`${name} over an hour and over six: no column finer than what is kept, and hours on the axis`, async ({ page }) => {
    await login(page);
    for (const win of ['1h', '6h']) {
      const thin: string[] = [];
      const seen = (r: { url(): string }) => {
        const q = new URL(r.url()).searchParams;
        const [n, from, to] = ['cols', 'from', 'to'].map((k) => Number(q.get(k)));
        if (n > 1 && to > from && (to - from) / n < 299_000) thin.push(r.url());
      };
      page.on('request', seen);
      await page.goto(`${url}&win=${win}`);
      await expect(page.locator('svg text', { hasText: /^\s*\d\d:\d\d\s*$/ }).first(), win).toBeVisible({ timeout: 20_000 });
      page.off('request', seen);
      expect(thin, win).toEqual([]);
    }
  });
}
