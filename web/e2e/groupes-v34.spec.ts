import { test, expect, type Page } from '@playwright/test';
import { after, login, scenario } from './helpers';
import { view } from './frame-helpers';

// v34 C2.17: the screen of the groups against the criteria of the lot: the drawing then the table, the figures,
// the drawer of the filters, the first screen in a window of 1440 x 900, 35 commands at most beside the frame, a long name, the empty
// list, a silent source, a date in the past. Every geometry is read from the boxes, no wait is fixed, no clock is read.
const CL = 'demo';
const LIST = `/c/${CL}/org?tab=groups`;
const LONG = 'a-consumer-group-whose-name-is-far-too-long-for-a-block-or-a-column-of-a-list-of-1280-pixels-wide';

async function open(page: Page, path = LIST, ready = 'groups-row') {
  await login(page);
  await page.goto(path);
  await expect(page.getByTestId(ready).first()).toBeVisible();
}

const overflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);

test.describe('critères C2 : écran Groupes', () => {
  test('two views, the table last, the drawing by default and out of the address', async ({ page }) => {
    await open(page);
    await expect(page.getByTestId('org-as-blocks')).toHaveAttribute('aria-pressed', 'true');
    const drawing = (await page.getByTestId('org-as-blocks').boundingBox())!;
    const table = (await page.getByTestId('org-as-table').boundingBox())!;
    expect(drawing.x, 'the drawing, then the table').toBeLessThan(table.x);
    await view(page, 'org-as-table');
    await expect(page).toHaveURL(/as=table/);
    await expect(page.getByTestId('org-groups')).toBeVisible();
    await view(page, 'org-as-blocks');
    await expect(page).not.toHaveURL(/as=/);
    await expect(page.getByTestId('groups-row').first()).toBeVisible();
  });

  test('the verdict counts the groups of the API, and the four figures lead to the list', async ({ page }) => {
    await open(page, LIST, 'summary-band');
    const total = ((await (await page.request.get(`/api/v1/clusters/${CL}/groups?limit=1`)).json()) as { total: number }).total;
    for (const id of ['lag', 'read', 'nomember', 'restless']) {
      await expect(page.getByTestId(`groups-top-${id}`).locator('b')).not.toHaveText('', { timeout: 30_000 });
      await expect(page.getByTestId(`groups-top-${id}`)).toHaveAttribute('href', /tab=groups/);
    }
    await expect(page.getByTestId('summary-band-verdict')).toContainText(new RegExp(`(sur ${total} |\\b${total} consumer groups?)`), { timeout: 30_000 });
  });

  test('in the table, a column of the load that varies carries a mark, never a bare figure', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page, '/c/retard/org?tab=groups&as=table', 'org-groups');
    await expect(page.locator('[data-testid="org-groups"] tbody tr').first()).toBeVisible();
    const cols = await page.locator('[data-testid="org-groups"] tbody td[data-col]').evaluateAll((tds) => {
      const by: Record<string, { texts: Set<string>; marks: number }> = {};
      for (const td of tds as HTMLElement[]) {
        if (!td.getClientRects().length) continue;
        const c = (by[td.dataset.col!] ??= { texts: new Set(), marks: 0 });
        c.texts.add((td.textContent ?? '').trim());
        if (td.querySelector('svg rect:not(.track)')) c.marks++;
      }
      return Object.entries(by).map(([id, c]) => ({ id, varies: c.texts.size > 1, marks: c.marks }));
    });
    // Read and produced are said as two figures side by side: the bar is that of the unread.
    const lag = cols.find((x) => x.id === 'lag');
    if (lag?.varies) expect(lag.marks, 'column lag varies and carries no mark').toBeGreaterThan(0);
    expect(cols.some((c) => c.varies), 'some column varies').toBe(true);
  });

  test('the drawer opens, a block filters, the active filters are read with the drawer closed', async ({ page }) => {
    await open(page);
    const tokens = page.getByTestId('filter-line').locator('[data-testid^="org-"][data-testid$="-retirer"]');
    await expect(tokens).toHaveCount(0);
    await expect(page.getByTestId('filter-drawer')).toHaveCount(0);
    await page.getByTestId('filter-drawer-open').click();
    await expect(page.getByTestId('filter-drawer')).toBeVisible();
    await page.getByTestId('org-coordination-coordinated').click();
    await expect(page).toHaveURL(/coordination=coordinated/);
    await page.getByTestId('filter-drawer-close').click();
    await expect(page.getByTestId('filter-drawer')).toHaveCount(0);
    await expect(tokens).toHaveCount(1);
    await page.getByTestId('org-coordination-coordinated-retirer').click();
    await expect(page).not.toHaveURL(/coordination=/);
    await expect(tokens).toHaveCount(0);
  });

  test('1440 x 900: the figures and the foot of the column are in the first screen, the drawing starts in it', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page);
    const band = (await page.getByTestId('summary-band').boundingBox())!;
    expect(band.y + band.height, 'bottom of the figures').toBeLessThanOrEqual(900);
    const flows = (await page.getByTestId('groups-flow-physical').boundingBox())!;
    expect(flows.y + flows.height, 'bottom of the link to the flows').toBeLessThanOrEqual(900);
    const first = (await page.getByTestId('groups-row').first().boundingBox())!;
    expect(first.y, 'top of the drawing').toBeLessThan(900);
  });

  test('1440 x 900: 35 commands at most in the screen', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page);
    const n = await page.getByTestId('screen').locator('button:visible, a:visible, input:visible, select:visible').count();
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(n).toBeGreaterThan(0);
  });

  test('1280 px: a group with a very long name changes the width of nothing, in the drawing and in the table', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await login(page);
    // The group renamed is one the drawing names (the calm ones past the first are folded into thin lines).
    await page.goto(LIST);
    const first = (await page.getByTestId('groups-row').first().getAttribute('aria-label'))!;
    const rename = (g: Record<string, unknown>) => (g.name === first ? { ...g, name: LONG } : g);
    for (const [path, rows] of [['groups', 'items'], ['consumers/board', 'rows']]) {
      await page.route(new RegExp(`/clusters/${CL}/${path}(\\?|$)`), async (route) => {
        const res = await route.fetch();
        const body = (await res.json()) as Record<string, Record<string, unknown>[] | undefined>;
        await route.fulfill({ response: res, json: body[rows] ? { ...body, [rows]: body[rows]!.map(rename) } : body });
      });
    }
    await page.goto(`${LIST}&as=table`);
    await expect(page.getByTestId('org-groups').locator(`a[title="${LONG}"]`)).toBeVisible();
    expect(await overflow(page), 'the table pushes the page').toBeLessThanOrEqual(0);
    await page.goto(LIST);
    await expect(page.locator(`[data-testid="groups-row"][aria-label="${LONG}"]`)).toBeVisible();
    expect(await overflow(page), 'the drawing pushes the page').toBeLessThanOrEqual(0);
  });

  test('a search that matches nothing says so, and « Tout effacer » brings the groups back', async ({ page }) => {
    await open(page, `${LIST}&q=zzzzzzzz`, 'groups-empty');
    await expect(page.getByTestId('groups-empty')).toContainText('Aucun consumer group ne correspond.');
    await page.getByTestId('groups-empty-clear').click();
    await expect(page).not.toHaveURL(/q=/);
    await expect(page.getByTestId('groups-empty')).toHaveCount(0);
    await expect(page.getByTestId('groups-row').first()).toBeVisible();
  });

  test('a silent source: the pill is mute, the advice leads to the health page', async ({ page }) => {
    await login(page, 'ecoute');
    await expect
      .poll(async () => (await (await page.request.get('/api/v1/koncierge/health')).json()).clusters.find((c: { id: string }) => c.id === 'mute')?.cells.some((x: { level: string }) => x.level === 'warn' || x.level === 'bad'), { timeout: 120_000 })
      .toBe(true);
    // 0.59: a silent cluster is judged on the state of its two sources; the mute broker of `mute` is not one, its offsets are served late.
    await page.route('**/api/v1/koncierge/health', async (route) => {
      const res = await route.fetch();
      const body = (await res.json()) as { clusters: { id: string; cells: { source: string; state: string }[] }[] };
      for (const c of body.clusters.find((x) => x.id === 'mute')!.cells) if (c.source === 'offsets') c.state = 'late';
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/mute/org?tab=groups');
    await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'mute', { timeout: 30_000 });
    await expect(page.getByTestId('groups-advice-mute')).toBeVisible();
    await expect(page.getByTestId('groups-advice-mute-link')).toHaveAttribute('href', /\/koncierge\/health\?cluster=mute&source=/);
  });

  test('at a past date: the reading stays, an old address of the view in time gives the drawing, the deadline column is gone', async ({ page }) => {
    await login(page);
    const s = await scenario(page);
    const at = after(s);
    await page.goto(`${LIST}&at=${at}`);
    await expect(page.getByTestId('groups-row').first()).toBeVisible();
    await expect(page.getByTestId('summary-band')).toBeVisible();
    await expect(page.getByTestId('org-state-date')).toBeVisible();
    await page.goto(`${LIST}&as=time&by=read&at=${at}`);
    await expect(page.getByTestId('groups-row').first()).toBeVisible();
    await expect(page).not.toHaveURL(/as=|by=/);
    await page.goto(`${LIST}&as=table&at=${at}`);
    await page.getByTestId('foot-unit-button').click();
    await expect(page.getByTestId('foot-unit-bytes')).toBeDisabled();
    await expect(page.getByTestId('foot-unit-bytes')).toHaveAttribute('aria-label', /qu’au présent/);
    await expect(page.getByTestId('org-groups').locator('tbody tr').first()).toBeVisible();
    await expect(page.getByTestId('org-group-retention')).toHaveCount(0);
  });
});
