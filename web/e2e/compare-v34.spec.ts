import { test, expect } from '@playwright/test';
import { login, scenario } from './helpers';
import { todo } from './frame-helpers';

// v34 P6: the before / after, on the page. Its pure parts are in `unit/compareModel.test.ts`.
test.describe('the state of the comparison, on the page', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  test('two dates the wrong way round, nothing changed, a machine lost', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo/compare?from=${s.healed}&to=${s.lost}`);
    await expect((await todo(page)).getByTestId('compare-advice-order')).toBeVisible();
    await page.goto(`/c/demo/compare?from=${s.healed + 500}&to=${s.healed + 1_000}`);
    await expect(page.getByTestId('compare-empty')).toBeVisible();
    await page.goto(`/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 20_000}`);
    // The machine was lost and is back since: the second date is past, the loss is said and no gesture is advised.
    await expect(page.getByTestId('compare-figures-verdict')).toHaveAttribute('data-niveau', 'bad');
    await expect(page.getByTestId('compare-left')).toHaveText('4');
    await expect(page.locator('[data-testid^="compare-advice-left-"]')).toHaveCount(0);
  });
  test('the blocks of the dates set the first date back from the second, the free date follows, the way back is there', async ({ page }) => {
    const s = await scenario(page);
    const to = s.healed + 5_000;
    await page.goto(`/c/demo/compare?from=${to - 3_600_000}&to=${to}`);
    await page.getByTestId('compare-dates-open').click();
    await expect(page.getByTestId('compare-before-1h')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('compare-before-6h').click();
    await expect(page).toHaveURL(new RegExp(`from=${to - 6 * 3_600_000}`));
    await expect(page.getByTestId('compare-before-6h')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('compare-from')).not.toHaveValue('');
    await expect(page.getByTestId('compare-back-racks')).toBeVisible();
    await page.getByTestId('compare-after-now').click();
    await expect(page).not.toHaveURL(/to=/);
  });
});

test.describe('the drawing of the comparison, on the page', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  test('by rack by default: every broker of the racks, the one gone said in words; the moves are drawn as arcs, the table is the other view', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 20_000}`);
    const racks = page.getByTestId('compare-by-rack');
    await expect(racks).toBeVisible();
    await expect(racks.locator('[data-testid^="compare-broker-"]').first()).toBeVisible();
    await expect(racks.getByText('parti', { exact: true }).first()).toBeVisible();
    await expect(page.getByTestId('compare-view-racks')).toHaveAttribute('aria-pressed', 'true');
    await expect(racks.getByTestId('compare-moves')).toBeAttached();
    // The table of the partitions is the other view.
    await page.getByTestId('compare-view-table').click();
    await expect(page).toHaveURL(/view=table/);
    await expect(page.getByTestId('compare-partitions').or(page.getByTestId('compare-partitions-none'))).toBeVisible();
    await expect(page.getByTestId('compare-moves')).toHaveCount(0);
  });
});

test.describe('the sheet and the bar of the comparison, on the page', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  test('a click on a broker opens its sheet at both dates, a second click closes it; the play action is the primary one of the bar', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 20_000}`);
    const first = page.getByTestId('compare-by-rack').locator('[data-testid^="compare-broker-"]').first();
    await first.click();
    await expect(page.getByTestId('compare-sheet')).toBeVisible();
    await expect(page.getByTestId('compare-sheet-replicas')).toContainText('→');
    await expect(page).toHaveURL(/open=b\d+/);
    await page.getByTestId('compare-sheet-close').click();
    await expect(page.getByTestId('compare-sheet')).toHaveCount(0);
    await expect(page.getByTestId('compare-play')).toHaveAttribute('href', /play_from=\d+&play_to=\d+|play_to=\d+&play_from=\d+/);
  });
});

test.describe('the awkward states of the comparison (w13)', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  test('a topic of 80 characters is cut in its list, not past the page', async ({ page }) => {
    const s = await scenario(page);
    const name = `t${'x'.repeat(78)}z`;
    await page.route('**/api/v1/clusters/demo/diff?*', async (route) => {
      const r = await route.fetch();
      const body = await r.json();
      body.topics_created = { total: 1, items: [name] };
      await route.fulfill({ response: r, json: body });
    });
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(`/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 20_000}`);
    const list = page.getByTestId('compare-topics');
    await expect(list).toContainText(name);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
    expect(await list.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  });
  test('a cluster whose broker falls silent: the source is said mute, the brokers named', async ({ page }) => {
    test.setTimeout(150_000);
    await expect
      .poll(
        async () => {
          const r = await page.request.get('/api/v1/clusters/mute/brokers');
          if (!r.ok()) return false;
          return !!((await r.json()).brokers as { id: number; stale_since?: number }[] | undefined)?.find((b) => b.id === 7)?.stale_since;
        },
        { timeout: 90_000, intervals: [1000] },
      )
      .toBe(true);
    // The default « before » (one hour back) precedes the first capture of `mute`, which starts with the server: « no capture » would win.
    // The date is the first capture, read from the summary of the clusters.
    const items = (await (await page.request.get('/api/v1/clusters')).json()).items as { id: string; history_from?: number }[];
    const first = items.find((c) => c.id === 'mute')?.history_from ?? 0;
    expect(first, 'first capture of mute').toBeGreaterThan(0);
    await page.goto(`/c/mute/compare?from=${first}`);
    await expect((await todo(page)).getByTestId('compare-advice-mute')).toBeVisible({ timeout: 30_000 });
    await expect((await todo(page)).getByTestId('compare-advice-mute')).toContainText('7');
  });
});

test.describe('criteria of the comparison (w15)', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  test('1440 x 900: the band and the drawing are in the first screen, the page holds in 1 350 px, 35 commands at most (the objects of the drawing do not count, rule 3 and 13)', async ({ page }) => {
    const s = await scenario(page);
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(`/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 20_000}`);
    await expect(page.getByTestId('compare-by-rack')).toBeVisible();
    const bottoms = await page.evaluate(() => ['compare-figures', 'compare-drawing'].map((id) => document.querySelector(`[data-testid="${id}"]`)!.getBoundingClientRect().bottom));
    expect(bottoms[0], 'bottom of the band').toBeLessThanOrEqual(900);
    expect(bottoms[1], 'bottom of the drawing').toBeLessThanOrEqual(900);
    expect(await page.evaluate(() => document.documentElement.scrollHeight), 'height of the page').toBeLessThanOrEqual(1350);
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('[data-testid="menu-band"], [data-testid="side-panel"], [data-testid="compare-by-rack"]') && e.getBoundingClientRect().top < 900).length);
    expect(n, 'visible commands').toBeGreaterThan(0);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
  });
  test('no bare value: each figure of the band says what it counts', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 20_000}`);
    const figures = page.getByTestId('compare-figures');
    await expect(figures).toBeVisible();
    // Four brokers gone: how many, what they held, the leaders that moved. Each says what it counts under its value.
    for (const id of ['left', 'held', 'leaders']) await expect(page.getByTestId(`compare-ind-${id}`)).toBeVisible();
    const bare = await figures.locator('.figure').evaluateAll((els) => els.filter((e) => !/\p{L}/u.test((e.querySelector(':scope > span')?.textContent ?? '').trim())).map((e) => e.getAttribute('data-testid')));
    expect(bare).toEqual([]);
    await expect(figures.locator('.figure')).toHaveCount(3);
  });
});

test('the sheet of the comparison gives its ways out, and its cross closes it', async ({ page }) => {
  await login(page);
  const s = await scenario(page);
  await page.goto(`/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 5_000}&open=b1`);
  const sheet = page.getByTestId('compare-sheet');
  await expect(sheet).toBeVisible();
  await expect(sheet.getByTestId('compare-sheet-moves')).toBeVisible();
  await expect(page.getByTestId('compare-sheet-events')).toBeVisible();
  await sheet.getByTestId('compare-sheet-close').click();
  await expect(sheet).toHaveCount(0);
});
