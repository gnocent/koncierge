import { test, expect } from '@playwright/test';
import { login } from './helpers';

// v28, lot 1: what stays on top (the header, then the menu of the cluster, a bubble under the band of the date), and the cluster in the header.
test.beforeEach(async ({ page }) => {
  await login(page);
});

test('outside a cluster there is no band for the menu', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Clusters', level: 1 })).toBeVisible();
  await expect(page.getByTestId('menu-band')).toHaveCount(0);
  await page.goto('/audit');
  await expect(page.locator('header').first()).toBeVisible();
  await expect(page.getByTestId('menu-band')).toHaveCount(0);
});

test('the list of the clusters says a cut identifier whole in a bubble', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  // The block of the cluster is the one of the full view (`?as=full`): the default view is the Control tiles.
  await page.goto('/?as=full');
  await expect(page.locator('.fleet-block').first()).toBeVisible();
  const ids = page.locator('.fleet-block .id');
  const cut = await ids.evaluateAll((els) => els.filter((e) => e.scrollWidth > e.clientWidth + 1).map((e) => e.textContent ?? ''));
  // controllers-down, manualnoflux…: the clusters of the run with a long identifier.
  expect(cut.length).toBeGreaterThan(0);
  // Exact text: `hasText` is a substring match and 'controllers-down' would catch 'controllers-down2'.
  const exact = (id: string) => ids.filter({ hasText: new RegExp('^\\s*' + id.replace(/[.*+?^${}()|[\]\\]/g, '\\$&') + '\\s*$') }).first();
  for (const id of cut) await expect(exact(id)).toHaveAttribute('aria-description', id);
  // The list is drawn again by a collect: an element replaced under a pointer that does not move gets no mouseenter, so the pointer leaves and comes back until the bubble is there.
  await expect(async () => {
    await page.mouse.move(0, 0);
    await exact(cut[0]).hover({ timeout: 2000 });
    await expect(page.locator('.tip-bubble:visible')).toHaveText(cut[0], { timeout: 1500 });
  }).toPass({ timeout: 15000 });
});

// The v34 frame: line 1 (the header and the domains), line 2 (the screens of the domain) and the header of the screen stay stuck.
test.describe('what stays on top', () => {

  test('line 1, line 2 and the header of the screen stick one under the other when the page scrolls', async ({ page }) => {
    await page.goto('/c/atelier');
    const header = page.locator('header').first();
    const menu = page.getByTestId('menu-band');
    const entete = page.locator('main h1').locator('..');
    await expect(menu.locator('nav.line')).toBeVisible();
    await expect(page.locator('nav.domains')).toBeVisible();
    await page.evaluate(() => {
      const filler = document.createElement('div');
      filler.style.height = '4000px';
      // Inside the screen: line 2 sticks in it, and a filler outside would let it go at the end of the screen.
      document.querySelector('[data-testid="screen"] .contenu')?.append(filler);
      window.scrollTo(0, 1500);
    });
    await expect.poll(async () => page.evaluate(() => window.scrollY)).toBeGreaterThan(1000);
    const h = await header.boundingBox();
    const m = await menu.boundingBox();
    const line = await menu.locator('nav.line').boundingBox();
    const e = await entete.boundingBox();
    if (!h || !m || !line || !e) throw new Error('nothing drawn');
    expect(h.y).toBeCloseTo(0, 0);
    // No gap: line 2 touches line 1, and the header of the screen touches line 2.
    expect(Math.abs(m.y - (h.y + h.height))).toBeLessThan(1);
    expect(Math.abs(e.y - (m.y + m.height))).toBeLessThan(1);
    expect(line.y).toBeGreaterThanOrEqual(m.y);
    expect(line.y + line.height).toBeLessThanOrEqual(m.y + m.height);
    // The foot, with the band of the date in it, stays at the bottom of the window.
    const foot = await page.getByTestId('foot').boundingBox();
    const size = page.viewportSize();
    if (!foot || !size) throw new Error('no foot');
    expect(foot.y + foot.height).toBeCloseTo(size.height, 0);
    await expect(page.getByTestId('foot').getByTestId('time-band')).toBeVisible();
  });

  test('outside a cluster there are no domains', async ({ page }) => {
    await page.goto('/');
    await expect(page.getByRole('heading', { name: 'Clusters', level: 1 })).toBeVisible();
    await expect(page.locator('nav.domains')).toHaveCount(0);
    await expect(page.getByTestId('menu-band').locator('a')).toHaveCount(0);
    await page.goto('/audit');
    await expect(page.locator('header').first()).toBeVisible();
    await expect(page.locator('nav.domains')).toHaveCount(0);
    await expect(page.getByTestId('menu-band').locator('a')).toHaveCount(0);
  });

  test('the cluster is in the header, with its identifier and its badges; a long name is cut, the title of the screen is the h1', async ({ page }) => {
    const long = 'Cluster de production du site principal, région nord, répliqué sur trois datacenters pour la reprise';
    await page.route(/\/api\/v1\/clusters(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.items = body.items.map((c: { id: string }) => (c.id === 'demo' ? { ...c, name: long } : c));
      await route.fulfill({ response: res, json: body });
    });
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto('/c/demo');
    const toggle = page.getByTestId('cluster-toggle');
    await expect(toggle).toContainText('Cluster de production');
    // The name is no longer a title: the h1 is the one of the screen, in `main`.
    await expect(page.getByRole('heading', { level: 1 })).toHaveText('Racks et brokers');
    await expect(page.locator('main h1')).toHaveCount(1);
    await expect(toggle.locator('.cn')).toHaveText(long);
    await expect(toggle).toContainText('demo');
    await expect(toggle).toContainText('simulé');
    await expect(page.getByTestId('cluster-readonly')).toBeVisible();
    const fits = await page.locator('header').first().evaluate((el) => el.scrollWidth <= el.clientWidth);
    expect(fits).toBe(true);
    const name = toggle.locator('.cn');
    expect(await name.evaluate((el) => el.scrollWidth > el.clientWidth)).toBe(true);
    const chip = await toggle.boundingBox();
    const ro = await page.getByTestId('cluster-readonly').boundingBox();
    const id = await toggle.locator('.cid').boundingBox();
    if (!chip || !ro || !id) throw new Error('nothing drawn');
    expect(ro.x + ro.width).toBeLessThanOrEqual(chip.x + chip.width);
    expect(id.x + id.width).toBeLessThanOrEqual(ro.x);
    await name.hover();
    await expect(page.locator('.tip-bubble')).toHaveText(long);
    await expect(page.getByTestId('menu-band').locator('nav.line')).toBeVisible();
  });

  test('past the width line 2 of Exploitation scrolls sideways, with a fade on the edge that hides links', async ({ page }) => {
    await page.setViewportSize({ width: 600, height: 800 });
    await page.goto('/c/atelier/approvals');
    const scroller = page.getByTestId('menu-scroller');
    await expect(page.getByTestId('tab-approvals')).toBeVisible();
    const fade = (side: 'fl' | 'fr') => scroller.evaluate((el, s) => el.style.getPropertyValue(`--${s}`), side);
    const size = await scroller.evaluate((el) => ({ scroll: el.scrollWidth, shown: el.clientWidth }));
    expect(size.scroll).toBeGreaterThan(size.shown);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
    await scroller.evaluate((el) => (el.scrollLeft = 0));
    await expect.poll(() => fade('fl')).toBe('0px');
    await expect.poll(() => fade('fr')).toBe('56px');
    await scroller.evaluate((el) => (el.scrollLeft = el.scrollWidth));
    await expect.poll(() => fade('fl')).toBe('56px');
    await expect.poll(() => fade('fr')).toBe('0px');
  });
});
