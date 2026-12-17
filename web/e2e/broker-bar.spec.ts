import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The bar of the sheet of a broker (0.40, lot 3, step 12): seven panes, a name, a state and the actions on one line, at 1440 and 1280 px. Whatever
// step of the fold the line needs, nothing is cut: the name, the seven panes and the buttons (a button is whole or reduced to its icon, never in between).
test.beforeEach(async ({ page }) => {
  await login(page);
});

const PANES = ['summary', 'description', 'replicas', 'health', 'restarts', 'config', 'activity'];
const overflows = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
const iconOf = (page: Page, id: string) => page.getByTestId(id).locator('svg').first().innerHTML();

for (const width of [1440, 1280]) {
  test.describe(`at ${width} px`, () => {
    test.use({ viewport: { width, height: 900 } });

    for (const id of [1, 2, 3]) {
      test(`the bar of broker ${id} holds on one line, nothing cut`, async ({ page }) => {
        await page.goto(`/c/demo/b/${id}`);
        await expect(page.getByTestId('broker-tab-activity')).toBeVisible();
        await expect(page.getByTestId('broker-leaders-action')).toBeVisible();

        // The name is whole.
        const h1 = await page.locator('.entete h1').first().evaluate((e) => ({ sw: e.scrollWidth, cw: e.clientWidth }));
        expect(h1.sw).toBeLessThanOrEqual(h1.cw + 1);

        // The seven panes are whole and inside the line of the panes.
        for (const v of PANES) await expect(page.getByTestId(`broker-tab-${v}`)).toBeVisible();
        const tabs = (await page.getByTestId('object-tabs').boundingBox())!;
        const last = (await page.getByTestId('broker-tab-activity').boundingBox())!;
        expect(last.x + last.width).toBeLessThanOrEqual(tabs.x + tabs.width + 1);
        const cutTabs = await page.locator('[data-testid^="broker-tab-"]').evaluateAll((els) => els.filter((e) => e.scrollWidth > e.clientWidth + 1).length);
        expect(cutTabs).toBe(0);

        // No action is cut: whole, or reduced to its icon.
        const acts = await page.getByTestId('action-bar').locator('.act').evaluateAll((els) =>
          els.map((e) => ({ id: e.getAttribute('data-testid'), icon: !!e.querySelector('svg') && e.getBoundingClientRect().width <= 36, whole: e.scrollWidth <= e.clientWidth + 1 })),
        );
        expect(acts.length).toBeGreaterThanOrEqual(6);
        for (const a of acts) expect(a.icon || a.whole, a.id ?? '').toBe(true);
        // The order of the fold: the main action gives up its words last, once the way up is its icon alone.
        const ready = acts.find((x) => x.id === 'broker-ready-action')!;
        expect(ready).toBeTruthy();
        if (ready.icon) await expect(page.locator('.entete .fil .dest')).toBeHidden();
        // The line itself is not cut.
        const line = await page.locator('.entete.objet').evaluate((e) => ({ sw: e.scrollWidth, cw: e.clientWidth }));
        expect(line.sw).toBeLessThanOrEqual(line.cw + 1);

        // The way up keeps its whole sentence for the bubble and the readers.
        const up = page.locator('.entete nav.crumbs a.up').first();
        await expect(up).toHaveAttribute('aria-label', /Zoom arrière|Zoom out/);
        expect(((await up.getAttribute('aria-label')) ?? '').length).toBeGreaterThan(12);

        expect(await overflows(page)).toBe(false);
      });
    }

    test('at a past date the bar holds on one line: the sentence of the actions is whole, or a clock with its sentence in the title', async ({ page }) => {
      await page.goto(`/c/demote/b/1?at=${Date.now() - 300_000}`);
      const past = page.getByTestId('actions-past');
      await expect(past).toBeVisible();
      await expect(page.getByTestId('broker-tab-activity')).toBeVisible();
      const line = await page.locator('.entete.objet').evaluate((e) => ({ sw: e.scrollWidth, cw: e.clientWidth }));
      expect(line.sw).toBeLessThanOrEqual(line.cw + 1);
      const h1 = await page.locator('.entete h1').first().evaluate((e) => ({ sw: e.scrollWidth, cw: e.clientWidth }));
      expect(h1.sw).toBeLessThanOrEqual(h1.cw + 1);
      expect(await page.locator('[data-testid^="broker-tab-"]').evaluateAll((els) => els.filter((e) => e.scrollWidth > e.clientWidth + 1).length)).toBe(0);
      const p = await past.evaluate((e) => ({ w: e.getBoundingClientRect().width, whole: e.scrollWidth <= e.clientWidth + 1, title: e.getAttribute('title') ?? '', text: (e.textContent ?? '').trim() }));
      expect(p.text.length).toBeGreaterThan(10);
      if (!p.whole) {
        expect(p.w).toBeLessThanOrEqual(36);
        expect(p.title).toBe(p.text);
      }
      expect(await overflows(page)).toBe(false);
    });

    test('the leaders action has an icon, and moving the replicas and draining do not share theirs', async ({ page }) => {
      await page.goto('/c/demo/b/1');
      await expect(page.getByTestId('broker-leaders-action')).toBeVisible();
      await expect(page.getByTestId('broker-leaders-action').locator('svg')).toHaveCount(1);
      const [move, drain] = [await iconOf(page, 'broker-move-action'), await iconOf(page, 'broker-drain-action')];
      expect(move).not.toBe('');
      expect(drain).not.toBe('');
      expect(move).not.toBe(drain);
    });
  });
}
