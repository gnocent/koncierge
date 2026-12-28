import { test, expect } from '@playwright/test';
import { screenPaths } from './frame-helpers';
import { login } from './helpers';

// The foot of the frame: the time band folded in it (a pill and a micro-frieze) on every cluster screen, nothing outside a cluster.
test.describe('the foot of the frame', () => {
  test.use({ viewport: { width: 1280, height: 900 } });

  for (const p of screenPaths()) {
    if (p.cluster) {
      test(`${p.path} (${p.id}, ${p.compte}): the pill and the micro-frieze are in the foot, and the room at the bottom is the height of the foot`, async ({ page }) => {
        await login(page, p.compte);
        await page.goto(p.path);
        await expect(page.getByTestId('foot')).toHaveCount(1);
        await expect(page.getByTestId('foot').getByTestId('band-pill')).toBeVisible();
        await expect(page.getByTestId('foot').getByTestId('band-mini')).toBeVisible();
        // Greyed, the pill says why.
        if ((await page.getByTestId('time-band').getAttribute('data-off')) === 'true') {
          const why = page.getByTestId('time-band-off');
          await expect(why).toBeVisible();
          expect((await why.textContent())?.trim().length).toBeGreaterThan(0);
        }
        const { room, foot } = await page.evaluate(() => ({
          room: parseFloat(getComputedStyle(document.body).paddingBottom),
          foot: document.querySelector('[data-testid="foot"]')!.getBoundingClientRect().height,
        }));
        expect(foot).toBeGreaterThan(0);
        expect(room).toBe(foot);
      });
    } else {
      test(`${p.path} (${p.id}, ${p.compte}): no foot, no pill, no micro-frieze and no room at the bottom of the document`, async ({ page }) => {
        await login(page, p.compte);
        await page.goto(p.path);
        // The assistant to add a cluster is a full page without the frame of the screens.
        await expect(page.getByTestId(p.id === 'assistant-cluster' ? 'wizard-page' : 'screen')).toHaveCount(1);
        await expect(page.getByTestId('foot')).toHaveCount(0);
        await expect(page.getByTestId('band-pill')).toHaveCount(0);
        await expect(page.getByTestId('band-mini')).toHaveCount(0);
        expect(await page.evaluate(() => parseFloat(getComputedStyle(document.body).paddingBottom))).toBe(0);
      });
    }
  }

});

// The named cases: one account, the viewport of the 1280 px.
test.describe('the foot of the frame, named cases', () => {
  test.use({ viewport: { width: 1280, height: 900 } });
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('the screens that grey the band say why in the pill row', async ({ page }) => {
    // The journal takes a date on its drawing: it greys the band on its table only.
    for (const path of ['/c/atelier/alerts', '/c/atelier/journal?as=table']) {
      await page.goto(path);
      await expect(page.getByTestId('time-band')).toHaveAttribute('data-off', 'true');
      await expect(page.getByTestId('time-band-off')).toBeVisible();
      await expect(page.getByTestId('time-band-off')).not.toHaveText('');
    }
  });

  // The map of 36 brokers of the large cluster ends above the foot in 1280 x 850: since 0.42 the band keeps its tiles of 150 px
  // on two rows at 1280 px (decision of the 18/12: whole values rather than one row of cut ones), 800 px of height no longer hold it.
  test('/c/large at 1280 x 850: the 36th tile ends above the foot', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 850 });
    await page.goto('/c/large');
    await expect(page.locator('[data-testid^="board-broker-"]')).toHaveCount(36);
    const bottom = await page.getByTestId('board-broker-36').evaluate((e) => e.getBoundingClientRect().bottom);
    const top = await page.getByTestId('foot').evaluate((e) => e.getBoundingClientRect().top);
    expect(bottom, `tile ${bottom}, foot ${top}`).toBeLessThanOrEqual(top);
  });
});
