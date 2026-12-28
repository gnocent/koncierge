import { test, expect } from '@playwright/test';
import { view } from './frame-helpers';
import { login } from './helpers';

// The bricks of the frame (`components/frame`), on their page `/_briques`: keyboard, `aria`, one primary action, the dangerous ones apart,
// the bubble of a long label, the wrap without a menu. Nothing here depends on a clock or on the order of the tests.
test.describe('the bricks of the frame', () => {
  test.use({ viewport: { width: 1280, height: 900 } });

  test.beforeEach(async ({ page }) => {
    await login(page);
    await page.goto('/_briques');
    await expect(page.getByTestId('bricks-title')).toBeVisible();
  });

  const ex = (page: import('@playwright/test').Page, id: string) => page.getByTestId(`bricks-${id}`);

  test('the action bar is a toolbar and the arrows move the focus along it, round the ends', async ({ page }) => {
    const bar = ex(page, 'actionbar-nominal').getByRole('toolbar');
    await expect(bar).toHaveCount(1);
    await page.getByTestId('bricks-act-create').first().focus();
    await page.keyboard.press('ArrowRight');
    await expect(ex(page, 'actionbar-nominal').getByTestId('bricks-act-refresh')).toBeFocused();
    await page.keyboard.press('ArrowLeft');
    await expect(ex(page, 'actionbar-nominal').getByTestId('bricks-act-create')).toBeFocused();
    await page.keyboard.press('ArrowLeft');
    await expect(ex(page, 'actionbar-nominal').getByTestId('bricks-act-purge')).toBeFocused();
    await page.keyboard.press('ArrowRight');
    await expect(ex(page, 'actionbar-nominal').getByTestId('bricks-act-create')).toBeFocused();
  });

  test('a bar has one primary action at most', async ({ page }) => {
    await expect(ex(page, 'actionbar-nominal').locator('.act.primary')).toHaveCount(1);
    await expect(ex(page, 'actionbar-nominal').getByTestId('bricks-act-create')).toHaveClass(/primary/);
    for (const id of ['actionbar-long', 'actionbar-closed']) await expect(ex(page, id).locator('.act.primary')).toHaveCount(0);
  });

  test('the dangerous actions come after the separator, and nothing else does', async ({ page }) => {
    const bar = ex(page, 'actionbar-nominal').getByRole('toolbar');
    await expect(bar.getByRole('separator')).toHaveCount(1);
    const order = await bar.evaluate((el) => {
      const kids = [...el.children];
      const at = kids.findIndex((k) => k.getAttribute('role') === 'separator');
      return { at, before: kids.slice(0, at).map((k) => k.classList.contains('danger')), after: kids.slice(at + 1).map((k) => k.getAttribute('data-testid')) };
    });
    expect(order.at).toBeGreaterThan(0);
    expect(order.before.some(Boolean)).toBe(false);
    expect(order.after).toEqual(['bricks-act-delete', 'bricks-act-purge']);
    await expect(ex(page, 'actionbar-nominal').locator('.act.danger')).toHaveCount(2);
  });

  test('a long label is cut on the button and said whole in the bubble', async ({ page }) => {
    const long = ex(page, 'actionbar-long').getByTestId('bricks-act-long');
    const shown = (await long.textContent()) ?? '';
    const full = (await long.getAttribute('aria-label')) ?? '';
    expect(full).toMatch(/partition/i);
    expect(shown.length).toBeLessThan(full.length);
    await long.hover();
    await expect(page.locator('#tip-bubble')).toBeVisible();
    await expect(page.locator('#tip-bubble')).toHaveText(full);
    await expect(long).toHaveAttribute('aria-description', full);
  });

  test('a closed action is grey, aria-disabled, says why, and does nothing', async ({ page }) => {
    const closed = ex(page, 'actionbar-closed').getByTestId('bricks-act-closed');
    await expect(closed).toHaveAttribute('aria-disabled', 'true');
    await expect(closed).toHaveClass(/closed/);
    await expect(closed).toHaveAttribute('aria-description', /(lecture seule|read-only)/i);
    await closed.focus();
    await expect(page.locator('#tip-bubble')).toHaveText(/(lecture seule|read-only)/i);
    // An open action carries no aria-disabled.
    await expect(ex(page, 'actionbar-closed').getByTestId('bricks-act-refresh')).not.toHaveAttribute('aria-disabled', /.*/);
  });

  test('the bar wraps on several rows when the room is short, with no menu', async ({ page }) => {
    const wrap = ex(page, 'actionbar-wrap');
    await expect(wrap.getByRole('toolbar')).toHaveCount(1);
    const rows = await wrap.locator('button.act').evaluateAll((els) => new Set(els.map((e) => Math.round(e.getBoundingClientRect().top))).size);
    expect(rows).toBeGreaterThan(1);
    await expect(wrap.locator('button.act')).toHaveCount(8);
    for (const b of await wrap.locator('button.act').all()) await expect(b).toBeVisible();
    await expect(wrap.locator('[aria-haspopup]')).toHaveCount(0);
    await expect(wrap.locator('[role="menu"]')).toHaveCount(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  });

  test('an empty bar is still a toolbar with no button', async ({ page }) => {
    await page.getByTestId('bricks-pane-empty').click();
    await expect(ex(page, 'actionbar-empty').getByRole('toolbar')).toHaveCount(1);
    await expect(ex(page, 'actionbar-empty').locator('button, a')).toHaveCount(0);
  });

  test('the pane tabs mark the pane in view with aria-current, and only that one', async ({ page }) => {
    const nav = ex(page, 'panetabs-nominal');
    await expect(nav.getByTestId('bricks-tab-partitions')).toHaveAttribute('aria-current', 'page');
    await expect(nav.getByTestId('bricks-tab-overview')).not.toHaveAttribute('aria-current', /.*/);
    await expect(nav.getByTestId('bricks-tab-config')).not.toHaveAttribute('aria-current', /.*/);
    await expect(nav.locator('[aria-current="page"]')).toHaveCount(1);
  });

  test('the view switch follows the click and the keyboard with aria-pressed', async ({ page }) => {
    const sw = ex(page, 'viewswitch-nominal');
    const pressed = async () => sw.locator('button').evaluateAll((els) => els.map((e) => e.getAttribute('aria-pressed')));
    expect(await pressed()).toEqual(['true', 'false', 'false']);
    await view(sw, 'bricks-view-queue');
    expect(await pressed()).toEqual(['false', 'true', 'false']);
    await sw.getByTestId('bricks-view-table').focus();
    await page.keyboard.press('Enter');
    expect(await pressed()).toEqual(['false', 'false', 'true']);
    await sw.getByTestId('bricks-view-messages').focus();
    await page.keyboard.press('Space');
    expect(await pressed()).toEqual(['true', 'false', 'false']);
  });

  test('Escape closes the filter drawer and gives the focus back to its button', async ({ page }) => {
    const open = ex(page, 'filterline-nominal').getByTestId('filter-drawer-open');
    await expect(open).toHaveAttribute('aria-expanded', 'false');
    await expect(page.getByTestId('filter-drawer')).toHaveCount(0);
    await open.click();
    await expect(page.getByTestId('filter-drawer')).toBeVisible();
    await expect(open).toHaveAttribute('aria-expanded', 'true');
    await page.keyboard.press('Escape');
    await expect(page.getByTestId('filter-drawer')).toHaveCount(0);
    await expect(open).toBeFocused();
    await expect(open).toHaveAttribute('aria-expanded', 'false');
  });

  test('Escape closes the filter drawer whatever holds the focus', async ({ page }) => {
    const open = ex(page, 'filterline-nominal').getByTestId('filter-drawer-open');
    await open.click();
    await expect(page.getByTestId('filter-drawer')).toBeVisible();
    await page.evaluate(() => (document.activeElement as HTMLElement).blur());
    await expect(page.getByTestId('filter-drawer').locator(':focus')).toHaveCount(0);
    await page.keyboard.press('Escape');
    await expect(page.getByTestId('filter-drawer')).toHaveCount(0);
    await expect(open).toBeFocused();
  });
});

// v35 F: an indicator whose value is not known shows a dash, quieter, and its bubble says why; never a zero.
test('an unavailable indicator shows a dash and says why in its bubble', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await login(page);
  await page.goto('/_briques');
  const off = page.getByTestId('bricks-indicators-off');
  await expect(off).toBeVisible();
  for (const id of ['lag', 'rate']) {
    const tile = off.getByTestId(`bricks-ind-${id}`);
    await expect(tile).toHaveAttribute('data-indisponible', 'true');
    await expect(tile.locator('.fig')).toHaveText('—');
    await expect(tile.locator('.mot, .tendance, .draw')).toHaveCount(0);
  }
  await expect(off.getByTestId('bricks-ind-topics')).not.toHaveAttribute('data-indisponible', 'true');
  await expect(off.getByTestId('bricks-ind-topics').locator('.fig')).toHaveText('1 284');
});

// v35 F: at 1280 px no label of the strip of indicators is cut (neither sideways nor by a clamp of lines).
test.describe('labels of the strip whole at 1280 px', () => {
  test.use({ viewport: { width: 1280, height: 800 } });
  for (const path of ['/c/demo/g/billing?view=members', '/c/retard/org?tab=groups', '/c/demo/flow']) {
    test(`no label cut on ${path}`, async ({ page }) => {
      await login(page);
      await page.goto(path);
      // The joined strip of the screens of 0.59 (verdict and figures), or the band of tiles.
      const strip = page.locator('nav.joined, .band.indicateurs').first();
      await expect(strip).toBeVisible({ timeout: 30_000 });
      await expect(strip.locator('.tile, .figure').first()).toBeVisible();
      const cut = await strip.locator('.name, .verdict > b, .verdict > span, .figure > span:not(.mot)').evaluateAll((ls) =>
        (ls as HTMLElement[]).filter((l) => l.scrollWidth > l.clientWidth || l.scrollHeight > l.clientHeight + 1).map((l) => l.textContent),
      );
      expect(cut, 'labels cut').toEqual([]);
      expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth), 'sideways').toBeLessThanOrEqual(0);
    });
  }
});

// v59 L0.10: the pieces of lot 0, one example of each.
test.describe('the pieces of the screens of 0.59', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await login(page);
    await page.goto('/_briques');
    await expect(page.getByTestId('bricks-title')).toBeVisible();
  });

  test('each piece is shown, and a line of choice with nothing to choose draws nothing', async ({ page }) => {
    for (const id of ['verdict-verdict', 'choice-line', 'card', 'table', 'empty-action', 'empty-plain']) await expect(page.getByTestId(`bricks-${id}`)).toBeVisible();
    await expect(page.getByTestId('bricks-choiceline-single').locator('*')).toHaveCount(0);
    await expect(page.getByTestId('bricks-empty-plain').locator('button, a')).toHaveCount(0);
    await page.getByTestId('bricks-empty-clear').click();
    await expect(page.getByTestId('bricks-empty-count')).toHaveText('1');
  });

  test('the table sorts both ways, takes the row clicked and hides a column', async ({ page }) => {
    const table = page.getByTestId('bricks-table');
    const first = table.locator('tbody tr td:first-child').first();
    await expect(first).toHaveText('topic-01');
    await table.getByTestId('sort-name').click();
    await expect(first).toHaveText('topic-20');
    await table.getByTestId('sort-name').click();
    await expect(first).toHaveText('topic-01');
    const row = table.locator('tbody tr').nth(2);
    await expect(row).toHaveAttribute('aria-selected', 'false');
    await row.locator('td').nth(1).click();
    await expect(row).toHaveAttribute('aria-selected', 'true');
    await expect(table.locator('th[data-head="owner"]')).toBeVisible();
    await page.getByTestId('bricks-table-columns').click();
    await page.getByTestId('bricks-table-column-owner').uncheck();
    await expect(table.locator('th[data-head="owner"], td[data-col="owner"]')).toHaveCount(0);
  });

  for (const width of [1280, 390]) {
    test(`the page is not wider than the window at ${width} px`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await expect(page.getByTestId('bricks-table')).toBeVisible();
      await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
    });
  }
});

// v59 L0.12: the buttons of the foot of the column on the right.
test.describe('the foot of the column', () => {
  const open = async (page: import('@playwright/test').Page, width: number) => {
    await page.setViewportSize({ width, height: 900 });
    await login(page);
    await page.goto('/_briques');
    await expect(page.getByTestId('side-foot')).toBeVisible();
  };

  for (const width of [1440, 1280]) {
    test(`it stands at the bottom of the column, in the window, at ${width} px`, async ({ page }) => {
      await open(page, width);
      const column = (await page.getByTestId('side-panel').boundingBox())!;
      const foot = (await page.getByTestId('side-foot').boundingBox())!;
      expect(column.width).toBeLessThanOrEqual(261);
      expect(Math.abs(column.y + column.height - (foot.y + foot.height))).toBeLessThanOrEqual(1);
      expect(foot.y + foot.height).toBeLessThanOrEqual(900);
      expect(await page.getByTestId('side-foot').evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0);
    });
  }

  test('it follows the content at 390 px and does not widen the page', async ({ page }) => {
    await open(page, 390);
    const column = (await page.getByTestId('side-panel').boundingBox())!;
    const content = (await page.getByTestId('bricks-pane-body').boundingBox())!;
    expect(column.y).toBeGreaterThanOrEqual(content.y + content.height - 1);
    await expect(page.getByTestId('side-foot')).toHaveCSS('position', 'static');
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  });

  test('the open assistant takes its place, and gives it back', async ({ page }) => {
    await open(page, 1440);
    await page.getByTestId('assistant-toggle').click();
    await expect(page.getByTestId('assistant-panel')).toBeVisible();
    await expect(page.getByTestId('side-foot')).toHaveCount(0);
    await page.getByTestId('assistant-toggle').click();
    await expect(page.getByTestId('side-foot')).toBeVisible();
  });
});
