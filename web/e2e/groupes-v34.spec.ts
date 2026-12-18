import { test, expect, type Page } from '@playwright/test';
import { after, login, scenario } from './helpers';
import { view } from './frame-helpers';

// v34 C2.17: the screen of the groups against the criteria of the lot: four views in order with the table last, the six indicators,
// the drawer of the filters, the first screen in a window of 1440 x 900, 35 commands at most beside the frame, a long name, the empty
// list, a silent source, a date in the past. Every geometry is read from the boxes, no wait is fixed, no clock is read.
const CL = 'demo';
const LIST = `/c/${CL}/org?tab=groups`;
const LONG = 'a-consumer-group-whose-name-is-far-too-long-for-a-block-or-a-column-of-a-list-of-1280-pixels-wide';

async function open(page: Page, path = LIST, ready = 'org') {
  await login(page);
  await page.goto(path);
  await expect(page.getByTestId(ready).first()).toBeVisible();
}

const overflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);

test.describe('critères C2 : écran Groupes', () => {
  test('four views in order, the table last, the blocks by default and out of the address', async ({ page }) => {
    await open(page);
    await expect(page.getByTestId('org-as-blocks')).toHaveAttribute('aria-pressed', 'true');
    const xs: number[] = [];
    for (const id of ['blocks', 'time', 'topology', 'table']) xs.push((await page.getByTestId(`org-as-${id}`).boundingBox())!.x);
    expect(xs, 'blocks, time, topology, then the table').toEqual([...xs].sort((a, b) => a - b));
    expect(new Set(xs).size).toBe(4);
    for (const id of ['time', 'topology', 'table']) {
      await view(page, `org-as-${id}`);
      await expect(page).toHaveURL(new RegExp(`as=${id}`));
      await expect(page.getByTestId(`org-as-${id}`)).toHaveAttribute('aria-pressed', 'true');
    }
    await expect(page.getByTestId('org-groups')).toBeVisible();
    await view(page, 'org-as-blocks');
    await expect(page).not.toHaveURL(/as=/);
    await expect(page.getByTestId('org-blocks')).toBeVisible();
  });

  test('the indicators say what the cluster has, the figures are those of the API', async ({ page }) => {
    await open(page, LIST, 'summary-band');
    const total = ((await (await page.request.get(`/api/v1/clusters/${CL}/groups?limit=1`)).json()) as { total: number }).total;
    for (const id of ['groups', 'read', 'lag', 'trouble', 'idle', 'members']) {
      await expect(page.getByTestId(`summary-${id}`).locator('.fig')).not.toHaveText('', { timeout: 30_000 });
      await expect(page.getByTestId(`summary-${id}`).locator('a.go')).toHaveAttribute('href', /tab=groups/);
    }
    await expect(page.getByTestId('summary-groups').locator('.fig')).toHaveText(new RegExp(`^${total} consumer groups?$`), { timeout: 30_000 });
    await expect(page.getByTestId('summary-trouble').locator('.fig')).toHaveText(/^\d+ consumer groups?$/);
    await expect(page.getByTestId('summary-members').locator('.fig')).toHaveText(/^\d+ consumer groups?$/);
  });

  test('in the table, a column of the load that varies carries a mark, never a bare figure', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page, '/c/retard/org?tab=groups&as=table', 'org-group-trend');
    const cols = await page.locator('[data-testid="org-groups"] tbody td[data-col]').evaluateAll((tds) => {
      const by: Record<string, { texts: Set<string>; marks: number }> = {};
      for (const td of tds as HTMLElement[]) {
        if (!td.getClientRects().length) continue;
        const c = (by[td.dataset.col!] ??= { texts: new Set(), marks: 0 });
        c.texts.add((td.textContent ?? '').trim());
        if (td.querySelector('.barre, .fleche')) c.marks++;
      }
      return Object.entries(by).map(([id, c]) => ({ id, varies: c.texts.size > 1, marks: c.marks }));
    });
    for (const id of ['read', 'lag']) {
      const c = cols.find((x) => x.id === id);
      if (c?.varies) expect(c.marks, `column ${id} varies and carries no mark`).toBeGreaterThan(0);
    }
    expect(cols.some((c) => c.varies), 'some column varies').toBe(true);
  });

  test('the drawer opens, a block filters, the active filters are read with the drawer closed', async ({ page }) => {
    await open(page);
    await expect(page.getByTestId('filter-line')).toContainText('aucun filtre');
    await expect(page.getByTestId('filter-drawer')).toHaveCount(0);
    await page.getByTestId('filter-drawer-open').click();
    await expect(page.getByTestId('filter-drawer')).toBeVisible();
    await page.getByTestId('org-coordination-coordinated').click();
    await expect(page).toHaveURL(/coordination=coordinated/);
    await page.getByTestId('filter-drawer-close').click();
    await expect(page.getByTestId('filter-drawer')).toHaveCount(0);
    await expect(page.getByTestId('filter-line')).not.toContainText('aucun filtre');
    await expect(page.getByTestId('filter-line').locator('[data-testid^="org-chip-"]:not([data-testid$="-remove"])')).toHaveCount(1);
    await expect(page.getByTestId('org-chip-coordination')).toBeVisible();
    await page.getByTestId('org-chip-coordination-remove').click();
    await expect(page).not.toHaveURL(/coordination=/);
    await expect(page.getByTestId('filter-line')).toContainText('aucun filtre');
  });

  test('1440 x 900: the band and the actions are in the first screen, the blocks start in it', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page, LIST, 'summary-band');
    const band = (await page.getByTestId('summary-band').boundingBox())!;
    expect(band.y + band.height, 'bottom of the band').toBeLessThanOrEqual(900);
    const bar = (await page.getByTestId('action-bar').boundingBox())!;
    expect(bar.y + bar.height, 'bottom of the bar of actions').toBeLessThanOrEqual(900);
    await expect(page.getByTestId('org-blocks')).toBeVisible();
    const map = (await page.getByTestId('org-blocks').boundingBox())!;
    expect(map.y, 'top of the blocks').toBeLessThan(900);
  });

  test('1440 x 900: 35 commands at most in the screen, the content aside', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page, LIST, 'summary-band');
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      // v34 F2 (adapted): `org` now holds the filters, classes and notes; only the content (the blocks) stands aside.
      .evaluateAll((els) => els.filter((e) => !e.closest('[data-testid="org-blocks"]')).length);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(n).toBeGreaterThan(0);
  });

  test('1280 px: a group with a very long name changes the width of nothing, in the blocks and in the table', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await login(page);
    const real = (await (await page.request.get(`/api/v1/clusters/${CL}/groups?limit=1000`)).json()) as { items: Record<string, unknown>[] } & Record<string, unknown>;
    await page.route(`**/clusters/${CL}/groups?*`, (route) => route.fulfill({ json: { ...real, items: real.items.map((g, i) => (i === 0 ? { ...g, name: LONG } : g)) } }));
    await page.goto(`${LIST}&as=table`);
    await expect(page.getByTestId('org-groups').locator(`a[title="${LONG}"]`)).toBeVisible();
    expect(await overflow(page), 'the table pushes the page').toBeLessThanOrEqual(0);
    await page.goto(LIST);
    await expect(page.getByTestId('org-blocks')).toBeVisible();
    expect(await overflow(page), 'the blocks push the page').toBeLessThanOrEqual(0);
  });

  test('a search that matches nothing says so, and « Tout effacer » brings the groups back', async ({ page }) => {
    await open(page, `${LIST}&q=zzzzzzzz`, 'groups-empty');
    await expect(page.getByTestId('groups-empty')).toContainText('Aucun consumer group ne correspond à ces filtres');
    await page.getByTestId('groups-empty-clear').click();
    await expect(page).not.toHaveURL(/q=/);
    await expect(page.getByTestId('groups-empty')).toHaveCount(0);
    await expect(page.getByTestId('org-blocks')).toBeVisible();
  });

  test('a silent source: the pill is mute, the advice leads to the health page', async ({ page }) => {
    await login(page, 'ecoute');
    await expect
      .poll(async () => (await (await page.request.get('/api/v1/koncierge/health')).json()).clusters.find((c: { id: string }) => c.id === 'mute')?.cells.some((x: { level: string }) => x.level === 'warn' || x.level === 'bad'), { timeout: 120_000 })
      .toBe(true);
    await page.goto('/c/mute/org?tab=groups');
    await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'mute', { timeout: 30_000 });
    await expect(page.getByTestId('groups-advice-mute')).toBeVisible();
    await expect(page.getByTestId('groups-advice-mute-link')).toHaveAttribute('href', /\/koncierge\/health\?cluster=mute&source=/);
  });

  test('at a past date: the reading stays, the bytes per second are closed with their reason, the deadline column is gone', async ({ page }) => {
    await login(page);
    const s = await scenario(page);
    const at = after(s);
    await page.goto(`${LIST}&at=${at}`);
    await expect(page.getByTestId('org-blocks')).toBeVisible();
    await expect(page.getByTestId('summary-groups')).toBeVisible();
    await expect(page.getByTestId('org-state-date')).toBeVisible();
    await page.goto(`${LIST}&as=time&by=read&at=${at}`);
    await expect(page.getByTestId('org-time')).toBeVisible();
    await expect(page.getByTestId('org-unit-bytes')).toBeDisabled();
    await expect(page.getByTestId('org-unit-bytes')).toHaveAttribute('aria-label', /estimés qu’au présent/);
    await expect(page.getByTestId('org-unit-msg')).toBeEnabled();
    await page.goto(`${LIST}&as=table&at=${at}`);
    await expect(page.getByTestId('org-groups').locator('tbody tr').first()).toBeVisible();
    await expect(page.getByTestId('org-group-retention')).toHaveCount(0);
  });
});
