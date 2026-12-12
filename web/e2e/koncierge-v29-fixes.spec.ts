import { test, expect } from '@playwright/test';
import { login } from './helpers';

// Corrections of the review of lot I1: the pastille keeps the eye and the word "Surveillance" at every width (the other elements give way), and the
// agents of collection are a row of squares, one per broker, in the detail of the cell.

test.beforeEach(() => {
  test.setTimeout(150_000);
});

for (const width of [700, 899, 1000, 1280, 1500]) {
  test(`the pastille begins with the eye and the word Surveillance at ${width} px, and the line does not overflow`, async ({ page }) => {
    await login(page, 'sain');
    await page.setViewportSize({ width, height: 800 });
    await page.goto('/c/atelier');
    const badge = page.getByTestId('health-badge');
    await expect(badge).toBeVisible();
    await expect(badge.locator('svg')).toBeVisible();
    await expect(badge.locator('.lbl')).toBeVisible();
    await expect(badge.locator('.lbl')).toHaveText('Surveillance');
    // Under 900 px the word of the state goes to the bubble; the label for the readers of screens still says it.
    if (width < 900) await expect(badge.locator('.txt')).toBeHidden();
    else await expect(badge.locator('.txt')).toBeVisible();
    await expect(badge).toHaveAttribute('aria-label', /Surveillance.*/);
    // The pastille is whole: its box is as wide as its content.
    const fits = await badge.evaluate((el) => el.scrollWidth <= el.clientWidth + 1);
    expect(fits).toBe(true);
    const header = await page.locator('header').first().evaluate((el) => el.scrollWidth <= el.clientWidth);
    expect(header).toBe(true);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  });
}

test('the search is an icon on a narrow window, and opens when it has the focus', async ({ page }) => {
  await login(page, 'sain');
  await page.setViewportSize({ width: 800, height: 800 });
  await page.goto('/c/atelier');
  const input = page.getByTestId('search-input');
  const narrow = await input.boundingBox();
  expect(narrow?.width).toBeLessThan(48);
  await input.focus();
  await expect.poll(async () => (await input.boundingBox())?.width ?? 0).toBeGreaterThan(150);
  await page.keyboard.type('atel');
  await expect(page.getByTestId('search-input')).toHaveValue('atel');
});

test('the agents of collection are a row of squares, one per broker, the silent one apart', async ({ page }) => {
  await login(page, 'ecoute');
  await expect
    .poll(
      async () => {
        const r = await page.request.get('/api/v1/koncierge/health');
        if (!r.ok()) return false;
        const h = await r.json();
        const c = h.clusters.find((x: { id: string }) => x.id === 'agents')?.cells.find((x: { source: string }) => x.source === 'agents');
        return !!c && c.state === 'partial' && Array.isArray(c.agents) && c.agents.length > 1;
      },
      { timeout: 120_000, intervals: [1000] },
    )
    .toBe(true);
  await page.goto('/koncierge/health');
  await page.getByTestId('health-cell-agents-agents').click();
  const row = page.getByTestId('health-agents');
  await expect(row).toBeVisible();
  const squares = row.locator('.sq');
  expect(await squares.count()).toBeGreaterThan(1);
  await expect(row.locator('.sq.silent').first()).toBeVisible();
  await expect(row.locator('.sq.ok').first()).toBeVisible();
});
