import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { crossingUrl } from './conso-helpers';

// v34 C3b.26: a topic open in the page of the group. Real data of the simulator (clusters `gestes` and `topics30`), no answer written by hand.
// No clock, no wait on a duration, no order of the cases.

test.beforeEach(async ({ page }) => {
  await login(page);
});

// The group billing-sink of the cluster gestes reads the topic orders.
const CLUSTER = 'gestes';
const GROUP = 'billing-sink';
const TOPIC = 'orders';
// The group of the preset topics30 that reads the topic of 180 characters (internal/sim/topics30.go).
const LONG_CLUSTER = 'topics30';
const LONG_GROUP = 'application-de-rapprochement-comptable-des-reglements-interbancaires-europe-ouest';
const LONG_TOPIC =
  'entreprise.domaine-paiements.flux-temps-reel.transactions-interbancaires.reglements-differes.environnement-production.region-europe-ouest.version-2026-11-majeure.partition-logiques';

test.describe('a topic open in the page of the group', () => {
  const lines = (page: Page) => page.getByTestId('group-lag-line');
  const param = (page: Page, k: string) => new URL(page.url()).searchParams.get(k);
  /** The former address of the crossing, read at its place: the lag of the group, filtered on the topic. */
  async function open(page: Page, cluster = CLUSTER, group = GROUP, topic = TOPIC) {
    await page.goto(crossingUrl(cluster, group, topic));
    await expect.poll(() => new URL(page.url()).pathname, { timeout: 90_000 }).toBe(`/c/${cluster}/g/${encodeURIComponent(group)}`);
  }

  test('the former address of a topic opens Retard filtered on it, under the pill of the group, and the tabs of the group stay', async ({ page }) => {
    test.setTimeout(150_000);
    await open(page);
    await expect(lines(page).first()).toBeVisible({ timeout: 90_000 });
    expect([param(page, 'view'), param(page, 'q'), param(page, 'lu')]).toEqual(['topics', TOPIC, `topic:${TOPIC}`]);
    // Retard is the pane shown: its tab is the current one, the other panes of the group stay reachable.
    await expect(page.getByTestId('group-view-topics')).toHaveAttribute('aria-current', 'page');
    for (const v of ['members', 'activity']) await expect(page.getByTestId(`group-view-${v}`)).toBeVisible();
    // The group is named above the drawing, the topic by the filter and by the detail of the column.
    await expect(page.getByRole('heading', { level: 1 })).toHaveText(GROUP);
    const above = (await page.getByTestId('state-pill').boundingBox())!.y;
    const below = (await page.getByTestId('group-lag-card').boundingBox())!.y;
    expect(above, 'the pill of the group is above the drawing of the topic').toBeLessThan(below);
    await expect(page.getByTestId('group-filter-topic')).toHaveValue(TOPIC);
    await expect(page.getByTestId('object-detail').getByRole('heading')).toHaveText(TOPIC);
    expect(new Set(await lines(page).evaluateAll((els) => els.map((e) => e.getAttribute('data-topic'))))).toEqual(new Set([TOPIC]));
  });

  test('the readings of the topic by click: drawing, table, Description, Activité and the retention of a partition', async ({ page }) => {
    test.setTimeout(150_000);
    await open(page);
    await expect(lines(page).first()).toBeVisible({ timeout: 90_000 });
    // The table is the last form of the switch.
    const forms = await page.locator('[data-testid^="group-form-"]:not([data-testid$="-icon"])').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')));
    expect(forms).toEqual(['group-form-map', 'group-form-table']);
    await lines(page).first().click();
    await expect(page.getByTestId('object-detail')).toContainText('Face à la rétention');
    await page.getByTestId('group-form-table').click();
    await expect.poll(() => param(page, 'form')).toBe('table');
    await expect(page.getByTestId('group-lag-card').getByRole('table')).toBeVisible();
    await page.getByTestId('group-view-description').click();
    await expect(page.getByTestId('group-sankey')).toBeVisible({ timeout: 30_000 });
    await page.getByTestId('group-view-flow').click();
    await expect(page.getByTestId('activity-flux')).toBeVisible({ timeout: 30_000 });
    expect(param(page, 'q')).toBe(TOPIC);
  });

  // The commands of the work zone, as the other screens of the v34 count them: not the rows, the nodes of the drawing, the menus and the column on the right.
  test('1440 x 900: 35 commands at most in the first screen, the rows and the nodes aside', async ({ page }) => {
    test.setTimeout(150_000);
    await page.setViewportSize({ width: 1440, height: 900 });
    await open(page);
    await expect(lines(page).first()).toBeVisible({ timeout: 90_000 });
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('tbody, svg.draw, [data-testid="menu-band"], [data-testid="side-panel"]') && e.getBoundingClientRect().top < 900).length);
    expect(n, 'visible commands').toBeGreaterThan(0);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
  });

  test('an unknown topic says so in a phrase, the page is not blank and the tabs of the group stay', async ({ page }) => {
    test.setTimeout(150_000);
    await open(page, CLUSTER, GROUP, 'zzz-absent');
    const said = page.getByTestId('group-lag-nothing');
    await expect(said).toBeVisible({ timeout: 90_000 });
    await expect(said).toContainText('zzz-absent');
    await expect(page.getByTestId('group-view-topics')).toBeVisible();
    await expect(page.getByTestId('group-view-members')).toBeVisible();
    await expect(lines(page)).toHaveCount(0);
    await page.getByTestId('group-filter-topic-clear').click();
    await expect(lines(page).first()).toBeVisible();
  });

  test('a topic name of 180 characters does not make the block or the page overflow sideways', async ({ page }) => {
    test.setTimeout(150_000);
    await page.setViewportSize({ width: 1280, height: 900 });
    await open(page, LONG_CLUSTER, LONG_GROUP, LONG_TOPIC);
    await expect(lines(page).first()).toBeVisible({ timeout: 90_000 });
    // The name is whole in the filter; in the detail it is cut to fit and its bubble reads it whole.
    await expect(page.getByTestId('group-lag-filter')).toHaveValue(LONG_TOPIC);
    const title = page.getByTestId('object-detail').getByRole('heading');
    await title.hover();
    await expect(page.locator('#tip-bubble')).toContainText(LONG_TOPIC);
    for (const id of ['object-detail', 'group-lag-card', 'screen']) {
      expect(await page.getByTestId(id).evaluate((el) => el.scrollWidth - el.clientWidth), `overflow of ${id}`).toBeLessThanOrEqual(0);
    }
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  });
});
