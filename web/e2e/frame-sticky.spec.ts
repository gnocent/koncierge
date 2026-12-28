import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The lines that stick (the menu line and the header line of a screen) are opaque: the mesh of the application is behind the
// page, and what scrolls under a line must not be read through it.
const alphaOf = (css: string): number => {
  if (css === 'transparent') return 0;
  const m = css.match(/^rgba?\(([^)]+)\)$/);
  if (!m) return NaN;
  const parts = m[1].split(/[ ,/]+/).filter(Boolean);
  return parts.length > 3 ? Number(parts[3]) : 1;
};

async function lines(page: Page) {
  return page.evaluate(() => {
    const pick = (el: Element | null) => (el ? { bg: getComputedStyle(el).backgroundColor, h: el.getBoundingClientRect().height } : null);
    const screen = document.querySelector('[data-testid="screen"]');
    return { menu: pick(document.querySelector('[data-testid="menu-band"]')), head: pick(screen?.querySelector(':scope > .entete') ?? null) };
  });
}

for (const scheme of ['light', 'dark'] as const) {
  for (const [name, path] of [['topic sheet', '/c/demo/t/clickstream'], ['topics screen', '/c/large/org?tab=topics&as=table']] as const) {
    test(`the sticky lines are opaque after a scroll: ${name}, ${scheme}`, async ({ page }) => {
      // Under 700 px of height a screen flows: above, these two hold in the window and nothing passes under their lines.
      await page.setViewportSize({ width: 1500, height: 600 });
      await page.emulateMedia({ colorScheme: scheme });
      await login(page);
      await page.goto(path);
      await expect(page.getByTestId('screen')).toBeVisible();
      await expect(page.locator('html')).toHaveAttribute('data-theme', scheme);
      const before = await lines(page);
      expect(before.menu).not.toBeNull();
      expect(before.head).not.toBeNull();
      // The content is read: there is something to scroll.
      await expect.poll(() => page.evaluate(() => document.scrollingElement!.scrollHeight - window.innerHeight), { timeout: 20_000 }).toBeGreaterThan(100);
      await page.mouse.move(700, 400);
      await page.mouse.wheel(0, 900);
      await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(0);
      const after = await lines(page);
      for (const l of [after.menu, after.head]) expect(alphaOf(l!.bg)).toBe(1);
      expect(after.head!.h).toBe(before.head!.h);
      expect(after.menu!.h).toBe(before.menu!.h);
    });
  }
}

// The pill of the time band (the clock of the foot) says what it does through the bubble of the application, never through a native `title`.
test('the clock of a past date has no native title and speaks through the bubble of the application', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 900 });
  await login(page);
  await page.goto(`/c/demo?at=${Date.now() - 3_600_000}`);
  const pill = page.getByTestId('foot').getByTestId('band-pill');
  await expect(pill).toBeVisible();
  await expect(pill).not.toContainText('Maintenant');
  await expect(pill).not.toHaveAttribute('title', /.*/);
  await pill.hover();
  await expect(page.locator('#tip-bubble')).toBeVisible();
  await expect(page.locator('#tip-bubble')).not.toBeEmpty();
});
