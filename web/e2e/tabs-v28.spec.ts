import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { domain } from './frame-helpers';

// The menu of a cluster (v28, lot 1, step 1): its order, one pictogram per tab, and no folding with the
// 18 tabs of a cluster that has them all. `atelier` opens all of them for an administrator.

const order = [
  'tab-overview',
  'tab-flow',
  'tab-org',
  'org-tab-topics',
  'org-tab-groups',
  'tab-messages',
  'tab-streams',
  'org-tab-teams',
  'org-tab-notes',
  'tab-events',
  'tab-alerts',
  'tab-operations',
  'tab-moves',
  'tab-replays',
  'tab-approvals',
  'tab-security',
  'tab-schemas',
  'tab-connect',
];

test.beforeEach(async ({ page }) => {
  await login(page);
});

// The v34 frame: the 18 screens are now behind five domains, in the order of the table of the tree.
test.describe('the five domains and their screens', () => {

  const domains: [string, string[]][] = [
    ['physique', ['tab-overview', 'tab-moves', 'tab-versions', 'tab-spread']],
    ['donnees', ['tab-org', 'org-tab-topics', 'tab-messages', 'tab-schemas']],
    ['consommation', ['tab-flow', 'org-tab-groups', 'tab-streams', 'tab-connect']],
    ['exploitation', ['tab-alerts', 'tab-events', 'tab-operations', 'tab-replays', 'tab-cleanup', 'tab-approvals', 'tab-checks', 'tab-journal']],
    ['organisation', ['org-tab-teams', 'tab-security', 'org-tab-notes']],
  ];

  test('five domains in the decided order, one pictogram each, and the screens of each in the order of the table', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto('/c/atelier/approvals');
    const doms = page.locator('nav.domains a');
    await expect(doms).toHaveCount(domains.length);
    expect(await doms.evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')))).toEqual(domains.map(([d]) => `dom-${d}`));
    const icons = await doms.evaluateAll((els) =>
      els.map((e) => ({ name: e.querySelector('[data-icon]')?.getAttribute('data-icon') ?? '', shapes: e.querySelectorAll('svg > *').length })),
    );
    expect(icons.every((i) => i.name && i.shapes > 0)).toBe(true);
    expect(new Set(icons.map((i) => i.name)).size).toBe(domains.length);

    const seen: string[] = [];
    for (const [id, screens] of domains) {
      // Approvals shows on a cluster that has requests, or on its own screen (as in the v33): the one of `atelier` is read from there.
      if (screens.includes('tab-approvals')) await page.goto('/c/atelier/approvals');
      else await domain(page, id);
      await expect(page.getByTestId(`dom-${id}`)).toHaveAttribute('aria-current', 'true');
      await expect.poll(() => page.locator('[data-testid="menu-band"] nav a').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')))).toEqual(screens);
      // Every entry of line 2 carries a pictogram.
      await expect.poll(() => page.locator('[data-testid="menu-band"] nav a').evaluateAll((els) => els.map((e) => e.querySelectorAll('[data-testid="tab-picto"], [data-testid="tab-note-icon"], [data-testid="tab-streams-icon"]').length))).toEqual(screens.map(() => 1));
      seen.push(...screens);
    }
    // The 18 screens of the v33 are all there, each in one domain.
    expect(new Set(seen).size).toBe(seen.length);
    for (const t of order) expect(seen, t).toContain(t);
  });

  // v34 (A3): Données opens on Familles (the first of its menu), and on Topics when no family gathers two topics.
  test('Données opens on Familles, and on Topics when no family gathers two topics', async ({ page }) => {
    // The families are answered here: the simulated clusters name their topics on one level, so each of them is a family of its own.
    const families = (items: { name: string; topics: number }[]) => ({ total: items.length, offset: 0, items });
    await page.route('**/api/v1/clusters/demo/families*', (route) => route.fulfill({ json: families([{ name: 'orders', topics: 3 }]) }));
    await page.route('**/api/v1/clusters/banc/families*', (route) => route.fulfill({ json: families([{ name: 'a', topics: 1 }, { name: 'b', topics: 1 }]) }));
    await page.goto('/c/demo');
    await expect(page.getByTestId('dom-donnees')).toHaveAttribute('href', /\/c\/demo\/org(\?(?!.*tab=)|$)/);
    await page.goto('/c/banc');
    await expect(page.getByTestId('dom-donnees')).toHaveAttribute('href', /\/c\/banc\/org\?.*tab=topics/);
  });

  for (const width of [1280, 1920]) {
    test(`the bar of the domains and line 2 hold on one line at ${width} px, and the page does not scroll sideways`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto('/c/atelier/approvals');
      const tops = (sel: string) => page.locator(sel).evaluateAll((els) => els.map((e) => Math.round(e.getBoundingClientRect().top)));
      await expect(page.locator('nav.domains a')).toHaveCount(5);
      await expect(page.locator('[data-testid="menu-band"] nav a')).toHaveCount(8);
      expect(new Set(await tops('nav.domains a')).size).toBe(1);
      expect(new Set(await tops('[data-testid="menu-band"] nav a')).size).toBe(1);
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    });
  }
});
