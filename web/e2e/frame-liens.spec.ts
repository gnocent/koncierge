import { test, expect } from '@playwright/test';
import { screenPaths } from './frame-helpers';
import { login } from './helpers';

// The links of the frame keep what the person chose: the date (`at`) and the window (`win`) on every link of line 1 and of line 2, folded or not;
// the display and the measure of a list (`as`, `by`) on the links to a list, not on the others nor on those of the domains (they do not mean the same from a domain to another).
const LINKS = '[data-testid="menu-band"] a[href], [data-testid^="dom-"][href]';

async function hrefs(page: import('@playwright/test').Page): Promise<string[]> {
  await expect(page.locator(LINKS).first()).toBeAttached();
  return page.locator(LINKS).evaluateAll((els) => els.map((e) => e.getAttribute('href') ?? ''));
}

test.describe('the links of the frame keep the date and the window', () => {
  test.use({ viewport: { width: 1280, height: 900 } });

  // Every address of a cluster in `screenPaths()`: line 1 (the domains) and line 2 (the menu, its folded entries are in the DOM).
  for (const p of screenPaths().filter((s) => s.cluster)) {
    test(`${p.path} (${p.id}, ${p.compte}): every link of line 1 and of line 2 carries at and win`, async ({ page }) => {
      await login(page, p.compte);
      await page.goto(`${p.path}${p.path.includes('?') ? '&' : '?'}at=1700000000000&win=6h`);
      await expect(page.getByTestId('screen')).toHaveCount(1);
      const all = await hrefs(page);
      expect(all.length).toBeGreaterThan(1);
      for (const h of all) {
        const q = new URL(h, 'http://x').searchParams;
        expect(q.get('at'), h).toBe('1700000000000');
        expect(q.get('win'), h).toBe('6h');
      }
    });
  }
});

test.describe('the links of the frame keep the display and the measure of a list', () => {
  test.use({ viewport: { width: 1280, height: 900 } });

  // The lists are opened with `as` and `by`: the links to a list (`/org`) keep them, the domains and the other links of line 2 do not.
  for (const list of ['/c/atelier/org?tab=topics', '/c/atelier/org?tab=groups']) {
    test(`${list} with as and by: the links to a list keep them, the domains and the others do not`, async ({ page }) => {
      await login(page);
      await page.goto(`${list}&as=table&by=size`);
      await expect(page.getByTestId('screen')).toHaveCount(1);
      const doms = await page.locator('[data-testid^="dom-"][href]').evaluateAll((els) => els.map((e) => e.getAttribute('href') ?? ''));
      expect(doms.length).toBe(5);
      for (const h of doms) {
        const q = new URL(h, 'http://x').searchParams;
        expect(q.has('as'), h).toBe(false);
        expect(q.has('by'), h).toBe(false);
      }
      const own = await page.locator('[data-testid="menu-band"] a[href]').evaluateAll((els) => els.map((e) => e.getAttribute('href') ?? ''));
      expect(own.length).toBeGreaterThan(0);
      let lists = 0;
      for (const h of own) {
        const u = new URL(h, 'http://x');
        if (u.pathname.endsWith('/org')) {
          lists++;
          expect(u.searchParams.get('as'), h).toBe('table');
          expect(u.searchParams.get('by'), h).toBe('size');
        } else {
          expect(u.searchParams.has('as'), h).toBe(false);
          expect(u.searchParams.has('by'), h).toBe(false);
        }
      }
      expect(lists, 'line 2 has links to a list').toBeGreaterThan(0);
    });
  }
});
