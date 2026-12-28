import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { domain, screen, view } from './frame-helpers';

// The cleanup screen (0.50), first part: the page, the delays, the views and the drawing of checkable rows, on the server as it is.
// `cleanup` is the preset cleanup replayed over 40 days (serve.sh): at 7 days a topic never written, one emptied by its retention, two that
// stopped being written and a group without member; at 30 days the same without the first; at 90 days only the topic that nobody reads is left.
// `tidy` is the demo replayed over 10 days: nothing to clean at 7 days, too short a history for 30. `banc` has just been watched.
// Set MENAGE_SHOTS to a folder to keep the full-page captures (light theme, 1280 px).

const SHOTS = process.env.MENAGE_SHOTS;

test.beforeEach(async ({ page }) => {
  test.setTimeout(120_000);
  await login(page);
});

/** Opens the screen of a cluster by its address and waits until the replay has given it its history (the tile of the observed days). */
async function open(page: Page, id: string, query = '', observed = /(?<!\d)[1-9]\d* jours?/) {
  await page.goto(`/c/${id}/cleanup${query}`);
  await expect(page.getByTestId('menage-tile-observed')).toContainText(observed, { timeout: 90_000 });
}

// The drawing: one row per object, its box apart (only what can go has one).
const row = (page: Page, name: string) => page.locator(`[data-testid="menage-row"][data-name="${name}"]`);
const tick = (page: Page, name: string) => page.locator(`[data-testid="menage-tick"][data-name="${name}"]`);
const ticks = (page: Page) => page.getByTestId('menage-tick');
const checked = (page: Page) => page.locator('[data-testid="menage-tick"][aria-checked="true"]');
const verdict = (page: Page) => page.getByTestId('menage-indicators-verdict');
// The reason of each object that can go, said under its name in the table.
const reasons = (page: Page, reason: string) => page.getByTestId('menage-table-reason').filter({ hasText: reason });

test('the screen opens from the tree and by its address, with its identity line and its four tiles', async ({ page }) => {
  await page.goto('/c/cleanup');
  await domain(page, 'exploitation');
  await screen(page, 'tab-cleanup');
  await expect(page).toHaveURL(/\/c\/cleanup\/cleanup$/);
  await expect(page.getByRole('heading', { name: 'Ménage', level: 1 })).toBeVisible();
  await expect(page.getByTestId('menage-tile-observed')).toContainText(/(39|40) jours/, { timeout: 90_000 });
  await expect(page.getByTestId('menage-tile-observed')).toContainText('relevé de');
  await expect(page.getByTestId('menage-tile-observed')).not.toContainText('offsets'); // the simulated brokers do not declare offsets.retention.minutes: said by nothing
  // What can go and what it gives back, then what is held, what still serves and since when it is watched.
  await expect(verdict(page)).toContainText('4 objets peuvent partir');
  await expect(verdict(page)).toContainText('rendus, sur');
  for (const id of ['held', 'kept', 'observed']) await expect(page.getByTestId(`menage-tile-${id}`)).toBeVisible();
  await expect(ticks(page)).toHaveCount(4); // three topics and one group out of what is listed
  await expect(page.locator('[data-testid="menage-row"][data-ready="true"]')).toHaveCount(4);
  await expect(checked(page)).toHaveCount(0); // nothing is checked at first

  await open(page, 'cleanup');
  await expect(page.getByTestId('menage-gates')).toBeVisible();
});

test('the delay and the view are in the address, and change the content', async ({ page }) => {
  await open(page, 'cleanup');
  await expect(page).not.toHaveURL(/idle=/); // 30 days is the default: not written
  await expect(page.getByTestId('menage-idle-30')).toHaveAttribute('aria-pressed', 'true');
  await expect(tick(page, 'geo.vehicle-positions')).toHaveAttribute('aria-checked', 'false');
  await view(page, 'menage-view-table');
  await expect(reasons(page, 'Plus écrit')).toHaveCount(2);
  await expect(reasons(page, 'Jamais écrit')).toHaveCount(0);

  await page.getByTestId('menage-idle-7').click();
  await expect(page).toHaveURL(/idle=7/);
  await expect(page.getByTestId('menage-idle-7')).toHaveAttribute('aria-pressed', 'true');
  await expect(reasons(page, 'Jamais écrit')).toHaveCount(1);
  await view(page, 'menage-view-map');
  await expect(row(page, 'pricing.promo-campaigns-2027')).toBeVisible();

  await page.getByTestId('menage-idle-90').click();
  await expect(page).toHaveURL(/idle=90/);
  await expect(verdict(page)).toContainText('Trop tôt pour le dire'); // 40 days observed: nothing can be said at 90
  await expect(ticks(page)).toHaveCount(0); // no topic, no group can go
  await view(page, 'menage-view-table');
  await expect(reasons(page, 'Plus écrit')).toHaveCount(0);

  await page.getByTestId('menage-idle-30').click();
  await expect(page).not.toHaveURL(/idle=/);

  await view(page, 'menage-view-timeline');
  await expect(page).toHaveURL(/as=time/);
  await expect(page.getByTestId('menage-view-timeline')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('menage-frieze')).toBeVisible();
  await view(page, 'menage-view-map');
  await expect(page).not.toHaveURL(/as=/);
  await expect(page.getByTestId('menage-gates')).toBeVisible();

  await page.goto('/c/cleanup/cleanup?idle=7&as=table');
  await expect(page.getByTestId('menage-idle-7')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('menage-view-table')).toHaveAttribute('aria-pressed', 'true');

  // The values of the old addresses (the assistant wrote `frieze`) are translated.
  for (const old of ['timeline', 'frieze']) {
    await page.goto(`/c/cleanup/cleanup?as=${old}`);
    await expect(page).toHaveURL(/as=time(?!line)/);
    await expect(page.getByTestId('menage-frieze')).toBeVisible();
  }
});

test('the map: candidates are hatched and checkable, the others grey, the rest outside the map as pills', async ({ page }) => {
  await open(page, 'cleanup');
  await expect(checked(page)).toHaveCount(0);
  const geo = tick(page, 'geo.vehicle-positions');
  const stock = tick(page, 'inventory.stock-adjustments');

  // A candidate: a checkbox, checked by a click then by the keyboard.
  await expect(geo).toHaveAttribute('role', 'checkbox');
  await expect(geo).toHaveAttribute('aria-checked', 'false');
  await expect(row(page, 'geo.vehicle-positions')).toHaveAttribute('data-ready', 'true');
  await geo.click();
  await expect(geo).toHaveAttribute('aria-checked', 'true');
  await geo.click();
  await expect(geo).toHaveAttribute('aria-checked', 'false');
  await stock.focus();
  await page.keyboard.press('Space');
  await expect(stock).toHaveAttribute('aria-checked', 'true');
  await page.keyboard.press('Enter');
  await expect(stock).toHaveAttribute('aria-checked', 'false');

  // A topic that still serves is counted, not proposed; a held one has its row and its cause, no checkbox.
  await expect(row(page, 'clickstream')).toHaveCount(0);
  await expect(tick(page, 'clickstream')).toHaveCount(0);
  await expect(page.getByTestId('menage-tile-kept')).toContainText(/[1-9]\d* topics?/);
  const held = page.locator('[data-testid="menage-row"][data-ready="false"]').first();
  await expect(held).toBeVisible();
  await expect(tick(page, (await held.getAttribute('data-name'))!)).toHaveCount(0);
  await expect(page.getByTestId('menage-cause').first()).toBeVisible();
  await held.click();
  await expect(checked(page)).toHaveCount(0);

  // What has no surface has its row too, checked in the same way; so have the groups.
  const empty = tick(page, 'reports.quarterly-2025q3');
  await empty.click();
  await expect(empty).toHaveAttribute('aria-checked', 'true');
  const group = tick(page, 'stock-reconciler');
  await row(page, 'stock-reconciler').click();
  await expect(page.getByTestId('menage-chosen')).toContainText('Dernière activité');
  await group.click();
  await expect(group).toHaveAttribute('aria-checked', 'true');
  await expect(checked(page)).toHaveCount(2);

  // A new delay takes away what is no longer a candidate: nothing stays checked that the page does not offer.
  await page.getByTestId('menage-idle-90').click();
  await expect(verdict(page)).toContainText('Trop tôt pour le dire');
  await expect(checked(page)).toHaveCount(0);
});

test('a long name is cut on the tile and said whole in its title', async ({ page }) => {
  await open(page, 'cleanup', '?idle=7');
  await expect(row(page, 'pricing.promo-campaigns-2027').locator('title')).toHaveText('pricing.promo-campaigns-2027');
  // Every row of the drawing carries its whole name in its title, whatever its text shows.
  for (const n of ['geo.vehicle-positions', 'inventory.stock-adjustments']) await expect(row(page, n).locator('title')).toHaveText(n);
  const rows = page.getByTestId('menage-row');
  for (let i = 0; i < (await rows.count()); i++) await expect(rows.nth(i).locator('title')).toContainText((await rows.nth(i).getAttribute('data-name'))!);
});

test('the pages with nothing to give say why: nothing to clean, history too short', async ({ page }) => {
  // Ten days of the demo: nothing can go. Three topics are held because their last write has no date: said as such,
  // and « Rien à nettoyer » is not claimed while something is held without being known.
  await open(page, 'tidy', '?idle=7');
  await expect(verdict(page)).toContainText('Rien à proposer');
  await expect(page.getByTestId('menage-tile-held')).toContainText('3 objets');
  await expect(page.getByTestId('menage-tile-unknown')).toContainText('3');
  // The three held are not said to serve: 6 topics, 3 held and 3 that serve.
  await expect(page.getByTestId('menage-tile-kept')).toContainText('3 topics');
  await expect(page.getByTestId('menage-cause').filter({ hasText: 'écriture non datée' })).toHaveCount(3);
  await expect(page.getByTestId('menage-nothing')).toHaveCount(0);
  await expect(ticks(page)).toHaveCount(0);
  await expect(page.getByTestId('menage-short')).toHaveCount(0);
  await shot(page, 'rien-a-proposer');

  await page.getByTestId('menage-idle-30').click();
  await expect(verdict(page)).toContainText('Trop tôt pour le dire');
  await expect(page.getByTestId('menage-nothing')).toHaveCount(0);
  await shot(page, 'historique-trop-court');

  // Just watched: too short at the smallest delay too.
  await open(page, 'banc', '?idle=7', /(?<!\d)0 jour/);
  await expect(verdict(page)).toContainText('Trop tôt pour le dire');
  await expect(ticks(page)).toHaveCount(0);
});

test('captures of the map at 7, 30 and 90 days', async ({ page }) => {
  await open(page, 'cleanup', '?idle=7');
  await shot(page, 'carte-7j');
  await page.getByTestId('menage-idle-30').click();
  await expect(ticks(page)).toHaveCount(4);
  await shot(page, 'carte-30j');
  await page.getByTestId('menage-idle-90').click();
  await expect(verdict(page)).toContainText('Trop tôt pour le dire');
  await shot(page, 'carte-90j');
});

// The timeline and the table (0.50, step 4): the same candidates as the map (at 30 days: three topics and one group), checked by the same keys.
test('the timeline: one line per candidate, topics then groups, a bar to check, the marks of the delay and of the reading', async ({ page }) => {
  await open(page, 'cleanup');
  await view(page, 'menage-view-timeline');
  await expect(page).toHaveURL(/as=time/);
  const rows = page.getByTestId('menage-frieze-row');
  const going = rows.filter({ has: page.getByTestId('menage-frieze-pick') });
  await expect(going).toHaveCount(4);
  await expect(going.and(page.locator('[data-kind="topic"]'))).toHaveCount(3);
  await expect(going.and(page.locator('[data-kind="group"]'))).toHaveCount(1);
  await expect(page.getByTestId('menage-frieze-delay')).toContainText('30 jours');
  await expect(page.getByTestId('menage-frieze-now')).toContainText('maintenant');
  await expect(page.getByTestId('menage-frieze-now').locator('title')).toHaveText(/\d/); // the date of the reading
  await expect(going.first().locator('rect.bar.go')).toHaveCount(1);
  await expect(checked(page)).toHaveCount(0);

  // Checking a line by its box adds it to the column of the selection, its bar chooses the object; the same key as on the map.
  const geo = rows.filter({ hasText: 'geo.vehicle-positions' });
  await geo.getByTestId('menage-frieze-pick').click();
  await expect(geo).toHaveAttribute('data-checked', 'true');
  await expect(page.getByTestId('menage-selection-name')).toHaveText(['geo.vehicle-positions']);
  await geo.getByTestId('menage-frieze-pick').click();
  await expect(page.getByTestId('menage-selection-item')).toHaveCount(0);
  await geo.getByTestId('menage-frieze-bar').click();
  await expect(page.getByTestId('menage-chosen')).toHaveAttribute('data-name', 'geo.vehicle-positions');
  await rows.filter({ hasText: 'stock-reconciler' }).getByTestId('menage-frieze-pick').click();
  await expect(page.getByTestId('menage-selection-count')).toContainText('1 objet');
  await page.getByTestId('menage-view-map').click();
  await expect(tick(page, 'stock-reconciler')).toHaveAttribute('aria-checked', 'true');

  await page.getByTestId('menage-view-timeline').click();
  await shot(page, 'frise');
});

test('the table: one line per candidate, a box to check, sortable headings, links to the sheets', async ({ page }) => {
  await open(page, 'cleanup');
  await view(page, 'menage-view-table');
  await expect(page).toHaveURL(/as=table/);
  const rows = page.getByTestId('menage-table-row');
  const going = rows.filter({ has: page.getByTestId('menage-table-pick') });
  await expect(going).toHaveCount(4);
  await expect(going.and(page.locator('[data-kind="group"]'))).toHaveCount(1);
  await expect(rows.filter({ hasText: 'stock-reconciler' }).getByTestId('menage-table-link-group')).toHaveAttribute('href', /\/c\/cleanup\/g\/stock-reconciler$/);
  await expect(rows.filter({ hasText: 'geo.vehicle-positions' }).getByTestId('menage-table-link-topic')).toHaveAttribute('href', /\/c\/cleanup\/t\/geo\.vehicle-positions$/);

  // A click on a heading sorts on it, a second one reverses.
  const names = page.getByTestId('menage-table-name');
  await page.getByTestId('menage-table-sort-name').click();
  const asc = await names.allTextContents();
  expect(asc).toEqual([...asc].sort((a, b) => a.localeCompare(b)));
  await page.getByTestId('menage-table-sort-name').click();
  expect(await names.allTextContents()).toEqual([...asc].reverse());

  // Checking a line adds it to the column of the selection.
  await rows.filter({ hasText: 'geo.vehicle-positions' }).getByTestId('menage-table-pick').click();
  await expect(page.getByTestId('menage-selection-name')).toHaveText(['geo.vehicle-positions']);
  await expect(rows.filter({ hasText: 'geo.vehicle-positions' })).toHaveAttribute('data-checked', 'true');
  await page.getByTestId('menage-view-map').click();
  await expect(tick(page, 'geo.vehicle-positions')).toHaveAttribute('aria-checked', 'true');

  await page.getByTestId('menage-view-table').click();
  await shot(page, 'tableau');
});

// The frame of a capture (1280 px, light theme): it reloads the page, so a state held by the page (the selection) is set after it.
async function frame(page: Page) {
  if (!SHOTS) return;
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.evaluate(() => localStorage.setItem('koncierge.theme', 'light'));
  await page.reload();
  await expect(page.getByTestId('menage-tile-observed')).toBeVisible();
}

async function snap(page: Page, name: string) {
  if (!SHOTS) return;
  await page.waitForTimeout(900);
  await page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true });
}

async function shot(page: Page, name: string) {
  await frame(page);
  await snap(page, name);
}

// The column of the selection (0.50, step 5). `cleanup` is open to actions and submits none of them to approval: the preparation of a
// deletion is therefore refused by the server (409 approval_not_required) and nothing is deleted, which is what this test affirms.
test('the selection column lists what is checked, the total, the links; preparing a deletion is refused where no approval is asked, and deletes nothing', async ({ page }) => {
  await open(page, 'cleanup');
  await frame(page);
  const col = page.getByTestId('menage-selection');
  await expect(page.getByTestId('menage-chosen')).toBeVisible(); // the first object that can go, shown, not ticked
  await expect(page.getByTestId('menage-selection-item')).toHaveCount(0);
  await expect(page.getByTestId('menage-prepare')).toHaveCount(0); // nothing checked: no button

  await tick(page, 'geo.vehicle-positions').click();
  await tick(page, 'stock-reconciler').click();
  await expect(page.getByTestId('menage-selection-count')).toContainText('2 objets');
  const names = col.getByTestId('menage-selection-name');
  await expect(names).toHaveText(['geo.vehicle-positions', 'stock-reconciler']);
  await expect(col.getByTestId('menage-selection-link-topic')).toHaveAttribute('href', /\/c\/cleanup\/t\/geo\.vehicle-positions$/);
  await expect(col.getByTestId('menage-selection-link-group')).toHaveAttribute('href', /\/c\/cleanup\/g\/stock-reconciler$/);
  await expect(col.getByTestId('menage-selection-total')).toContainText('1 consumer group');
  await snap(page, 'selection');

  // Unchecking from the column unchecks the tile.
  await col.getByTestId('menage-selection-uncheck').first().click();
  await expect(tick(page, 'geo.vehicle-positions')).toHaveAttribute('aria-checked', 'false');
  await tick(page, 'geo.vehicle-positions').click();
  await expect(names).toHaveCount(2);

  await page.getByTestId('menage-prepare').click();
  const results = col.getByTestId('menage-selection-result');
  await expect(results).toHaveCount(2);
  for (const r of await results.all()) await expect(r).toHaveAttribute('data-state', 'notRequired');
  await expect(results.first()).toContainText('tout de suite');
  await expect(names).toHaveCount(2); // nothing was done: both stay checked
  await expect(tick(page, 'geo.vehicle-positions')).toHaveAttribute('aria-checked', 'true');

  // The topic and the group still exist.
  const topics = await (await page.request.get('/api/v1/clusters/cleanup/topics?limit=500')).text();
  expect(topics).toContain('geo.vehicle-positions');
  const groups = await (await page.request.get('/api/v1/clusters/cleanup/groups?limit=500')).text();
  expect(groups).toContain('stock-reconciler');
});

test('a reader is told why the preparation is not offered', async ({ page }) => {
  // `lecteur` is a reader of every cluster (serve.sh).
  await page.context().clearCookies();
  await login(page, 'lecteur');
  await open(page, 'cleanup');
  await tick(page, 'geo.vehicle-positions').click();
  await expect(page.getByTestId('menage-selection-closed')).toBeVisible();
  await expect(page.getByTestId('menage-prepare')).toHaveCount(0);
});
