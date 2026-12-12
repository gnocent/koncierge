import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { todo } from './frame-helpers';

// v34, lot H3: the state of the settings screen and the page refused to an account that is not a super administrator.
// The overview is the real answer of the server, changed in the one field the case needs (a restart asked, a section whose application
// failed): the real cases write to the database the other specs share. Nothing here depends on the hour.
const OVERVIEW = /\/api\/v1\/settings$/;

async function pose(page: Page, change: (o: Record<string, any>) => void) {
  await page.route(OVERVIEW, async (route) => {
    const res = await route.fetch();
    const o = await res.json();
    change(o);
    await route.fulfill({ response: res, json: o });
  });
}

test('a restart asked is the state of the screen, with its advice, and the banner stays at the head of the body', async ({ page }) => {
  await login(page, 'supa');
  await pose(page, (o) => {
    o.restart_required = true;
    o.from_yaml = false;
    o.fallback = undefined;
  });
  await page.goto('/settings');
  await expect(page.getByTestId('settings-view-sections')).toBeVisible();
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'warn');
  const box = await todo(page);
  await expect(box).toContainText('systemctl restart koncierge');
  await expect(page.getByTestId('settings-restart')).toBeVisible();
});

test('a section whose application failed is the state of the screen, in the worst level', async ({ page }) => {
  await login(page, 'supa');
  await pose(page, (o) => {
    o.from_yaml = false;
    const one = o.sections.find((s: any) => s.where === 'database');
    o.sections = o.sections.map((s: any) => (s === one ? { ...s, state: 'failed', reason: 'e2e' } : s));
  });
  await page.goto('/settings');
  await expect(page.getByTestId('settings-apply-failed')).toBeVisible();
  await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'bad');
});

test('the page refused to an operator is in the frame, with no views and no state', async ({ page }) => {
  await login(page, 'admin');
  await page.goto('/settings');
  await expect(page.getByTestId('settings-notfound')).toContainText('Page introuvable.');
  await expect(page.getByTestId('screen')).toBeVisible();
  await expect(page.locator('[data-testid^="settings-view-"]')).toHaveCount(0);
  await expect(page.getByTestId('state-pill')).toHaveCount(0);
  await expect(page.getByTestId('menu-band')).toHaveCount(0);
});

// H3.20: the criteria of the settings at 1440 x 900. The commands are those of the work zone: the menu of the sections is counted
// (it is the screen's own), the objects of the drawing are not. A long section (clusters, alerts) is measured and its figure is
// printed, not asserted: the budget of 35 is the deviation recorded in the closing note of H3.
const COMMANDS = 'button:visible, a:visible, input:visible, select:visible, textarea:visible';
async function commands(page: Page) {
  return page.getByTestId('screen').locator(COMMANDS).evaluateAll((els) => els.length);
}

test.describe('1440 x 900', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page, 'supa');
  });

  test('a short section begins on the first screen and holds 35 commands at most, the menu of the sections counted', async ({ page }) => {
    test.setTimeout(120_000);
    await page.goto('/settings?section=teams');
    const menu = page.getByTestId('settings-sections');
    await expect(menu).toBeVisible();
    expect((await menu.boundingBox())!.y, 'the menu of the sections begins on the first screen').toBeLessThan(900);
    const form = page.getByTestId('settings-tab-form');
    await expect(form).toBeVisible();
    expect((await form.boundingBox())!.y, 'the form begins on the first screen').toBeLessThan(900);
    const n = await commands(page);
    console.log(`H3.20 commands teams: ${n}`);
    expect(n, 'visible commands').toBeGreaterThan(0);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  });

  test('the long sections are measured (the figure is the deviation to the charter, not a failure)', async ({ page }) => {
    test.setTimeout(180_000);
    for (const s of ['alerts', 'clusters', 'assistant', 'masking']) {
      await page.goto(`/settings?section=${s}`);
      await expect(page.getByTestId('settings-sections')).toBeVisible();
      console.log(`H3.20 commands ${s}: ${await commands(page)}`);
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth), `${s}: no horizontal scroll`).toBe(true);
    }
  });
});

// The captures of H3.20 at 1280 and 1500: taken only on demand (KONCIERGE_CAPTURES_H3=1), from the real simulator.
test.describe('captures', () => {
  test.skip(!process.env.KONCIERGE_CAPTURES_H3, 'the captures are taken with KONCIERGE_CAPTURES_H3=1');
  test('the settings at 1280 and 1500', async ({ page }) => {
    test.setTimeout(240_000);
    await login(page, 'supa');
    for (const [w, h] of [[1280, 800], [1500, 900]] as const) {
      await page.setViewportSize({ width: w, height: h });
      for (const [name, path] of [
        ['sections', '/settings?section=teams'],
        ['clusters', '/settings?section=clusters'],
        ['alerts', '/settings?section=alerts'],
        ['yaml', '/settings?section=alerts&tab=yaml'],
        ['versions', '/settings?view=versions'],
        ['exchange', '/settings?view=exchange'],
      ] as const) {
        await page.goto(path);
        await expect(page.getByTestId('settings-view-sections')).toBeVisible();
        await page.screenshot({ path: `../captures/v34-H3/${w}-${name}.png`, fullPage: true });
      }
    }
  });
});
