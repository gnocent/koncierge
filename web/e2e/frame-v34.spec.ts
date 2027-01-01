import { test, expect } from '@playwright/test';
import { hasLine2, prefs, screenPaths } from './frame-helpers';
import { login } from './helpers';

// The v34 frame: the same template on every route, whatever the screen.
test.describe('the frame of the v34', () => {
  test.use({ viewport: { width: 1280, height: 900 } });

  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  // A cluster that is not configured says so under a title of its own: the name taken from the address.
  test('/c/nimporte: the banner of the unknown cluster has one h1, the name of the address', async ({ page }) => {
    await page.goto('/c/nimporte');
    await expect(page.locator('main .banner.warn')).toHaveCount(1);
    await expect(page.locator('main h1')).toHaveCount(1);
    await expect(page.locator('main h1')).toHaveText('nimporte');
  });

  // The list of clusters that cannot be read is not "not configured": it is said, and read again at the click.
  test('a list of clusters that cannot be read is said so, and read again at the click', async ({ page }) => {
    await page.route('**/api/v1/clusters', (r) => r.abort());
    await page.goto('/c/atelier');
    await expect(page.getByTestId('cluster-list-failed')).toBeVisible();
    await expect(page.getByTestId('cluster-unknown')).toHaveCount(0);
    await page.unroute('**/api/v1/clusters');
    await page.getByTestId('cluster-list-retry').click();
    await expect(page.getByTestId('cluster-list-failed')).toHaveCount(0);
    await expect(page.getByTestId('cluster-unknown')).toHaveCount(0);
    await expect(page.getByTestId('menu-band')).toBeVisible();
  });

  // A phone drives the tool too: the page never scrolls sideways (what does not fit scrolls in its own line).
  for (const width of [600, 420]) {
    for (const path of ['/c/atelier', '/c/atelier/org']) {
      test(`${path} at ${width} px: the page has no horizontal scroll`, async ({ page }) => {
        await page.setViewportSize({ width, height: 800 });
        await page.goto(path);
        await expect(page.getByTestId('screen')).toHaveCount(1);
        await expect(page.getByTestId('menu-band')).toHaveCount(1);
        expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
      });
    }
  }

  // The place the preferences leave goes to the domains: the five words are read on line 1 at 1280 px, on one line, with no scroll.
  test('the five labels of line 1 are visible at 1280 px, on one line, without sideways scroll', async ({ page }) => {
    await page.goto('/c/atelier');
    await expect(page.getByTestId('screen')).toHaveCount(1);
    const ys: number[] = [];
    for (const d of ['physique', 'donnees', 'consommation', 'exploitation', 'organisation']) {
      const link = page.getByTestId(`dom-${d}`);
      const label = link.locator('.lbl');
      await expect(label).toBeVisible();
      await expect(label).not.toBeEmpty();
      const box = await label.boundingBox();
      expect(box && box.width > 8 && box.height > 8, `${d} ${JSON.stringify(box)}`).toBe(true);
      ys.push(box!.y);
    }
    expect(Math.max(...ys) - Math.min(...ys)).toBeLessThan(4);
    const m = await page.evaluate(() => {
      const bar = document.querySelector('nav.domains')!;
      const h = document.querySelector('header.ln1')!;
      return {
        bar: [bar.scrollWidth, bar.clientWidth],
        header: [h.scrollWidth, h.clientWidth],
        doc: [document.documentElement.scrollWidth, document.documentElement.clientWidth],
        kids: Array.from(h.children).map((c) => `${c.className || c.tagName}:${Math.round(c.getBoundingClientRect().width)}`),
      };
    });
    const cn = await page.getByTestId('cluster-toggle').evaluate((b) => {
      // The width of the text itself against that of its box, in fractions of a pixel: an ellipsis comes from a tenth of a pixel missing.
      const n = b.querySelector('.cn')!;
      const r = document.createRange();
      r.selectNodeContents(n);
      const text = r.getBoundingClientRect().width;
      const box = n.getBoundingClientRect().width;
      return { w: b.getBoundingClientRect().width, cut: text > box + 0.01, name: [text, box] };
    });
    const search = await page.locator('header.ln1 .search').boundingBox();
    expect(cn.w > 40 && !cn.cut, JSON.stringify({ cn, m })).toBe(true);
    expect(search && search.width >= 100, JSON.stringify({ search, m })).toBe(true);
    expect(m.bar[0] <= m.bar[1] && m.header[0] <= m.header[1] && m.doc[0] <= m.doc[1], JSON.stringify(m)).toBe(true);
    // The header is cut at its edge: its last control, the account, must be inside the window, not cut away.
    const account = await page.locator('header.ln1 details.user > summary').boundingBox();
    expect(account && account.x + account.width <= 1280, JSON.stringify(account)).toBe(true);
  });

  // The narrowest window that keeps the words: they are read, and nothing is pushed out of line 1.
  test('at 1240 px the five labels are still read and the account stays inside the window', async ({ page }) => {
    await page.setViewportSize({ width: 1240, height: 900 });
    await page.goto('/c/atelier');
    await expect(page.getByTestId('screen')).toHaveCount(1);
    for (const d of ['physique', 'donnees', 'consommation', 'exploitation', 'organisation']) {
      const box = await page.getByTestId(`dom-${d}`).locator('.lbl').boundingBox();
      expect(box && box.width > 8 && box.height > 8, `${d} ${JSON.stringify(box)}`).toBe(true);
    }
    const account = await page.locator('header.ln1 details.user > summary').boundingBox();
    expect(account && account.x + account.width <= 1240, JSON.stringify(account)).toBe(true);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  });

  // The menu of the account opens over the panel of the assistant: a preference is still chosen while the assistant is open.
  test('the assistant open, the zone is still chosen in the menu of the account', async ({ page }) => {
    await page.goto('/c/atelier');
    await page.getByTestId('assistant-toggle').click();
    await expect(page.getByTestId('assistant-panel')).toBeVisible();
    await prefs(page).zone('utc');
    await expect(page.getByTestId('zone-utc')).toHaveAttribute('aria-pressed', 'true');
    await prefs(page).zone('local');
    await expect(page.getByTestId('zone-local')).toHaveAttribute('aria-pressed', 'true');
  });

  // The header is cut at its edge on a phone: what the cut must not take away is still reachable, the menu of the account and the cluster.
  test('at 420 px the menu of the account opens inside the screen and the cluster can be chosen', async ({ page }) => {
    await page.setViewportSize({ width: 420, height: 800 });
    await page.goto('/c/atelier');
    await expect(page.getByTestId('screen')).toHaveCount(1);
    await page.locator('header.ln1 details.user > summary').click();
    await prefs(page).openZone();
    const box = await page.locator('header.ln1 details.user .menu').boundingBox();
    expect(box && box.x >= 0 && box.x + box.width <= 420, JSON.stringify(box)).toBe(true);
    await page.locator('header.ln1 details.user > summary').click();
    await page.getByTestId('cluster-toggle').click();
    await expect(page.getByTestId('cluster-panel')).toBeVisible();
    await page.getByTestId('cluster-pick-atelier').click();
    await expect(page.getByTestId('cluster-panel')).toHaveCount(0);
  });
});

// The template of the frame, on every address of the table.
test.describe('the template of the frame on every screen', () => {
  test.use({ viewport: { width: 1280, height: 900 } });

  // One address per screen of the table without `lot`, and one per example (X2 to X6) whose line 2 changes: `screenPaths()`, each with its account.
  // The page of the sign-in has no frame (a person not signed in), it is not here. The accounts differ, so each test signs in for itself.
  for (const p of screenPaths()) {
    test(`${p.path} (${p.id}, ${p.compte}): the screen of its line, one line 2 at most, one h1, the column or the rail, no horizontal scroll`, async ({ page }) => {
      await login(page, p.compte);
      await page.goto(p.path);
      // The assistant to add a cluster is a full-screen page with its rail of steps (v0.58): no screen of the frame, no line 2, no column.
      if (p.id === 'assistant-cluster') {
        await expect(page.getByTestId('wizard-page')).toHaveCount(1);
        await expect(page.getByTestId('wizard-rail')).toHaveCount(1);
        await expect(page.getByTestId('menu-band')).toHaveCount(0);
        await expect(page.locator('main h1')).toHaveCount(1);
        expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
        return;
      }
      await expect(page.getByTestId('screen')).toHaveCount(1);
      await expect(page.getByTestId('screen')).toHaveAttribute('data-screen', p.id);
      await expect(page.getByTestId('menu-band')).toHaveCount(hasLine2(p) ? 1 : 0);
      await expect(page.locator('main h1')).toHaveCount(1);
      await expect(page.getByTestId('side-panel')).toHaveCount(1);
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
      expect(overflow).toBeLessThanOrEqual(0);
    });
  }
});

/** The reading of the fleet, whatever its span and its order. */
const isFleet = (u: URL) => u.pathname === '/api/v1/fleet';
test.describe('a list of clusters that cannot be read, on the home and the audit', () => {
  test('the home of a super administrator says it, with no doors and no empty fleet; the click reads again', async ({ page }) => {
    await login(page, 'supa');
    await page.route('**/api/v1/clusters', (r) => r.abort());
    await page.route(isFleet, (r) => r.abort());
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto('/');
    await expect(page.getByTestId('cluster-list-failed')).toBeVisible();
    expect((await page.getByTestId('cluster-list-failed').boundingBox())!.height, 'height of the banner').toBeLessThan(90);
    await expect(page.getByTestId('doors-demo')).toHaveCount(0);
    await expect(page.getByTestId('fleet-none')).toHaveCount(0);
    await page.unroute('**/api/v1/clusters');
    await page.unroute(isFleet);
    await page.getByTestId('cluster-list-retry').click();
    await expect(page.getByTestId('cluster-list-failed')).toHaveCount(0);
    await expect(page.getByTestId('doors-demo')).toHaveCount(0);
    await expect(page.getByTestId('fleet-card').first()).toBeVisible();
  });

  // The list fails and the fleet answers: the screen says it did not read the list, and describes no fleet.
  test('the home with a list that cannot be read and a fleet that answers has no figures, no right column and no export', async ({ page }) => {
    await login(page, 'supa');
    await page.route('**/api/v1/clusters', (r) => r.abort());
    // The fleet is read and given to the screen before anything is said of what it does not draw.
    const answered = page.waitForResponse((r) => isFleet(new URL(r.url())) && r.ok());
    await page.goto('/');
    await (await answered).finished();
    await page.evaluate(() => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))));
    await expect(page.getByTestId('cluster-list-failed')).toBeVisible();
    await expect(page.getByTestId('fleet-card')).toHaveCount(0);
    await expect(page.getByTestId('fleet-points')).toHaveCount(0);
    await expect(page.getByTestId('export-button')).toHaveCount(0);
  });

  test('the audit of an operator says the list cannot be read, and is not a refusal of access', async ({ page }) => {
    await login(page, 'alice');
    await page.route('**/api/v1/clusters', (r) => r.abort());
    await page.goto('/audit');
    await expect(page.getByTestId('cluster-list-failed')).toBeVisible();
    await expect(page.getByTestId('audit-denied')).toHaveCount(0);
    await expect(page.getByTestId('journal-denied')).toHaveCount(0);
    await expect(page.getByTestId('audit-indicators')).toHaveCount(0);
    await expect(page.getByTestId('audit-filters')).toHaveCount(0);
  });
});
