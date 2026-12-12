import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { crossingUrl, crossingTab, expectCrossingView } from './conso-helpers';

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
  test('the crossing opens on Retard, under the card of the group, the tabs of the group stay and the trail names the group then the topic', async ({ page }) => {
    test.setTimeout(150_000);
    await page.goto(crossingUrl(CLUSTER, GROUP, TOPIC));
    const verdict = page.getByTestId('crossing-verdict');
    await expect(verdict).toBeVisible({ timeout: 90_000 });
    // Retard is the pane shown: its tab is the current one, the other panes of the group stay reachable.
    await expect(page.getByTestId('group-view-topics')).toHaveAttribute('aria-current', 'page');
    for (const v of ['members', 'activity']) await expect(page.getByTestId(`group-view-${v}`)).toBeVisible();
    // The block of the topic is in the page of the group, under the card of the group (its state pill).
    const card = page.getByTestId('group-state');
    await expect(card).toBeVisible();
    await expect(page.getByTestId('crossing-title')).toHaveText(TOPIC);
    const above = (await card.boundingBox())!.y;
    const below = (await page.getByTestId('crossing-title').boundingBox())!.y;
    expect(above, 'the card of the group is above the block of the topic').toBeLessThan(below);
    expect(await page.getByTestId('screen').locator('[data-testid="crossing-title"]').count()).toBe(1);
    // The trail names the group, then the topic. Since the rest of L1a (the crossing is a part), the group is named by the
    // accessible name of the way up, first link of the trail, and no longer in its visible text (the h1 says it).
    const nav = page.locator('nav.crumbs').first();
    await expect(nav.locator('a.up')).toHaveAccessibleName(new RegExp(GROUP));
    const crumbs = (await nav.innerText()).replace(/\s+/g, ' ');
    expect(crumbs).toContain(TOPIC);
    expect(await nav.locator('a').first().evaluate((a) => a.classList.contains('up')), 'the way up comes before the topic').toBe(true);
    await expect(page).toHaveURL((u) => u.pathname === `/c/${CLUSTER}/g/${GROUP}/t/${TOPIC}`);
  });

  test('the views: tiles first, then Table, Flow, Time and Retention reached by click, each draws its block, the Table last of the switch', async ({ page }) => {
    test.setTimeout(240_000);
    await page.goto(crossingUrl(CLUSTER, GROUP, TOPIC));
    await expect(page.getByTestId('crossing-verdict')).toBeVisible({ timeout: 90_000 });
    // The opening view: the verdict, the ribbon and the tiles of the partitions.
    await expect(page.getByTestId('crossing-tiles')).toBeVisible({ timeout: 30_000 });
    await expectCrossingView(page, 'tiles');
    // The Table is the last view of the switch of the pane.
    const subs = await page.locator('[data-testid^="group-sub-"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')).filter((id) => !id!.endsWith('-icon')));
    expect(subs.length, 'sub-views of Retard').toBeGreaterThanOrEqual(4);
    expect(subs[subs.length - 1]).toBe('group-sub-messages');

    await crossingTab(page, 'partitions');
    await expectCrossingView(page, 'partitions');
    await expect(page.getByTestId('crossing-partition').first()).toBeVisible({ timeout: 30_000 });

    await crossingTab(page, 'flow');
    await expect(page.getByTestId('crossing-flow-view')).toBeVisible({ timeout: 30_000 });

    await crossingTab(page, 'timeline');
    await expectCrossingView(page, 'timeline');
    await expect(page.getByTestId('crossing-timeline')).toBeVisible({ timeout: 30_000 });

    await crossingTab(page, 'retention');
    await expectCrossingView(page, 'retention');
    await expect(page.getByTestId('group-retention')).toBeVisible({ timeout: 30_000 });
  });

  // 1440 x 900 without scrolling of the page: red by the product (254 px of page below the screen, 42 on the group without topic), kept apart with its measure.

  // The commands of the work zone, as the other screens of the v34 count them: not the rows, the nodes of the drawing, the menus and the column on the right.
  test('1440 x 900: 35 commands at most in the first screen, the rows and the nodes aside', async ({ page }) => {
    test.setTimeout(150_000);
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(crossingUrl(CLUSTER, GROUP, TOPIC));
    await expect(page.getByTestId('crossing-verdict')).toBeVisible({ timeout: 90_000 });
    await expect(page.getByTestId('crossing-tiles')).toBeVisible({ timeout: 30_000 });
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('tbody, [data-testid="group-sankey"], [data-testid="menu-band"], [data-testid="side-panel"]') && e.getBoundingClientRect().top < 900).length);
    expect(n, 'visible commands').toBeGreaterThan(0);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
  });

  test('an unknown topic says so in a phrase, the page is not blank and the tabs of the group stay', async ({ page }) => {
    test.setTimeout(150_000);
    await page.goto(crossingUrl(CLUSTER, GROUP, 'zzz-absent'));
    const said = page.getByTestId('crossing-unknown');
    await expect(said).toBeVisible({ timeout: 90_000 });
    await expect(said).toContainText('zzz-absent');
    await expect(page.getByTestId('group-view-topics')).toBeVisible();
    await expect(page.getByTestId('group-view-members')).toBeVisible();
    await expect(page.getByTestId('crossing-verdict')).toHaveCount(0);
  });

  test('a topic name of 180 characters does not make the block or the page overflow sideways', async ({ page }) => {
    test.setTimeout(150_000);
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(crossingUrl(LONG_CLUSTER, LONG_GROUP, LONG_TOPIC));
    const title = page.getByTestId('crossing-title');
    await expect(title).toBeVisible({ timeout: 90_000 });
    // The name is cut to fit: the bubble reads it whole.
    await expect(title).toHaveAttribute('title', LONG_TOPIC);
    const fit = await title.evaluate((el) => {
      const box = el.closest('[data-testid="screen"]') ?? document.documentElement;
      return { own: el.scrollWidth - el.clientWidth, parent: (el.parentElement?.scrollWidth ?? 0) - (el.parentElement?.clientWidth ?? 0), screen: box.scrollWidth - box.clientWidth };
    });
    expect(fit.parent, 'overflow of the head of the block').toBeLessThanOrEqual(0);
    expect(fit.screen, 'overflow of the screen').toBeLessThanOrEqual(0);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
  });
});
