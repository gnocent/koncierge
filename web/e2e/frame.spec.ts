import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The top of every tab of a cluster is the same: the band, the tabs, then the
// bar of the view at the same height, so that nothing moves from one to the other.
test.use({ viewport: { width: 1500, height: 950 } });

test.beforeEach(async ({ page }) => {
  await login(page);
});

// `bar: false`: the screens whose row of the view went up into the bar of actions of the header (d17, d18): no `viewbar` here, the bar of actions is proved by `frame-barre.spec.ts`.
const screens: { path: string; off: boolean; bar?: false }[] = [
  { path: '', off: false },
  { path: '/flow', off: false },
  { path: '/org', off: false },
  { path: '/org?tab=topics', off: false },
  { path: '/org?tab=groups', off: false },
  { path: '/events', off: false, bar: false }, // the band of figures of E2 heads the screen, above the bar of the view: line 2 only is compared
  { path: '/alerts', off: true, bar: false },
  { path: '/moves', off: true, bar: false },
];

test('the actions of the overview stand on the right of the header, on the line of the title', async ({ page }) => {
  await page.goto('/c/atelier');
  // boundingBox() does not wait for the actions to be drawn: wait for them first.
  await expect(page.getByTestId('cluster-leaders-action')).toBeVisible();
  await expect(page.getByTestId('cluster-rebalance-action')).toBeVisible();
  const header = page.getByTestId('action-bar').locator('xpath=ancestor::*[contains(@class,"entete")][1]');
  const head = await header.boundingBox();
  const bar = await page.getByTestId('action-bar').boundingBox();
  const title = await page.locator('main h1').boundingBox();
  const leaders = await page.getByTestId('cluster-leaders-action').boundingBox();
  const rebalance = await page.getByTestId('cluster-rebalance-action').boundingBox();
  if (!head || !bar || !leaders || !rebalance || !title) throw new Error('no header, no bar or no action');
  // The bar ends at the edge of the content of the header (its side padding is 16 px), after the title and the actions it holds.
  expect(head.x + head.width - (bar.x + bar.width)).toBeLessThan(20);
  expect(bar.x).toBeGreaterThan(title.x + title.width);
  expect(rebalance.x).toBeLessThan(leaders.x);
  expect(Math.abs(rebalance.y - leaders.y)).toBeLessThan(1);
  expect(Math.abs(rebalance.y + rebalance.height / 2 - (title.y + title.height / 2))).toBeLessThan(12);
  // The view bar of the map keeps its choice of views, and no action.
  await expect(page.getByTestId('viewbar').getByTestId('map-view')).toBeVisible();
  await expect(page.getByTestId('viewbar').getByTestId('cluster-rebalance-action')).toHaveCount(0);
});

test('the content is as wide as 2 400 px at most, on a window of 2560 or 3840 px', async ({ page }) => {
  for (const width of [2560, 3840]) {
    await page.setViewportSize({ width, height: 1200 });
    await page.goto('/c/atelier');
    await expect(page.getByTestId('time-band')).toBeVisible();
    const main = await page.locator('main').boundingBox();
    expect(main?.width, `${width} px`).toBeGreaterThan(2300);
    expect(main?.width, `${width} px`).toBeLessThanOrEqual(2400);
  }
});

// The same two proofs on the v34 frame: line 2 (`menu-band`) replaces the row of tabs, and stands at the same place on every screen.
test.describe('the top of every screen', () => {

  test('every screen of a cluster has the band, line 2 and the bar of the view at the same place', async ({ page }) => {
    const seen: { path: string; menu: number; bar: number; height: number }[] = [];
    const withBar = screens.filter((s) => s.bar !== false);
    for (const s of screens) {
      await page.goto(`/c/atelier${s.path}`);
      const band = page.getByTestId('time-band');
      const bar = page.getByTestId('viewbar');
      await expect(band).toBeVisible();
      if (s.bar !== false) await expect(bar).toBeVisible();
      await expect(band, s.path).toHaveAttribute('data-off', String(s.off));
      await expect(page.getByTestId('time-band-off')).toHaveCount(s.off ? 1 : 0);
      const menu = await page.getByTestId('menu-band').boundingBox();
      const box = s.bar === false ? menu : await bar.boundingBox();
      if (!menu || !box) throw new Error(`nothing drawn on ${s.path}`);
      seen.push({ path: s.path, menu: menu.y, bar: box.y, height: box.height });
    }
    const [first] = seen;
    for (const s of seen) {
      expect(Math.abs(s.menu - first.menu), `line 2 of ${s.path}`).toBeLessThan(1);
      if (!withBar.some((w) => w.path === s.path)) continue;
      expect(Math.abs(s.bar - first.bar), `bar of ${s.path}`).toBeLessThan(1);
      expect(Math.abs(s.height - first.height), `height of the bar of ${s.path}`).toBeLessThan(1);
    }
  });

  test('the band is folded in the foot, a pill and a micro-frieze; the pill unfolds it above the foot, Escape folds it', async ({ page }) => {
    await page.goto('/c/atelier');
    const foot = page.getByTestId('foot');
    const band = foot.getByTestId('time-band');
    const pill = band.getByTestId('band-pill');
    await expect(pill).toBeVisible();
    await expect(pill).toHaveAttribute('aria-expanded', 'false');
    await expect(pill).toContainText('Maintenant');
    await expect(band.getByTestId('band-mini')).toBeVisible();
    await expect(band.getByTestId('play')).toHaveCount(0);
    const size = page.viewportSize();
    const f = await foot.boundingBox();
    if (!f || !size) throw new Error('nothing drawn');
    expect(f.height).toBeCloseTo(48, 0);
    expect(f.y + f.height).toBeCloseTo(size.height, 0);
    await pill.click();
    await expect(pill).toHaveAttribute('aria-expanded', 'true');
    await expect(band.getByTestId('play')).toBeVisible();
    const deck = await band.getByTestId('play').boundingBox();
    if (!deck) throw new Error('band not drawn');
    expect(deck.y + deck.height).toBeLessThanOrEqual(f.y + 1);
    await page.keyboard.press('Escape');
    await expect(pill).toHaveAttribute('aria-expanded', 'false');
    await expect(band.getByTestId('play')).toHaveCount(0);
  });

  test('line 2 stays at the same place on the page of a topic, where the path takes the second line', async ({ page }) => {
    const at = async (path: string) => {
      await page.goto(path);
      await expect(page.getByTestId('menu-band').locator('nav.line')).toBeVisible();
      return (await page.getByTestId('menu-band').boundingBox())?.y ?? -1;
    };
    const cluster = await at('/c/banc');
    const topic = await at('/c/banc/t/orders');
    // A1: the panes are on the line of the object (a topic with no parent has no way up to draw); line 2 is where it is on every screen of the domain.
    await expect(page.getByTestId('object-tabs')).toBeVisible();
    expect(Math.abs(topic - cluster)).toBeLessThan(1);
  });
});
