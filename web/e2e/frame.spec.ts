import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { screenPaths, unnamedButtons } from './frame-helpers';

// The top of every tab of a cluster is the same: the band of time, the tabs, then the
// band of figures at the same height and the bar of the view under it, so that nothing moves from one to the other.
test.use({ viewport: { width: 1500, height: 950 } });

test.beforeEach(async ({ page }) => {
  await login(page);
});

// `figures`: the band of figures of the screen, which comes first under the title line (0.56); the bar of the view, the line of choice of 0.59, stands under it.
// No `bar`: the screens whose row of the view went up into the bar of actions of the header (d17, d18): the bar of actions is proved by `frame-barre.spec.ts`.
// `rest`: the card that takes the place of the figures when the screen has nothing to count (the reassignments where nothing was ever asked, which depends on the server).
const screens: { path: string; off: boolean; figures: string; bar?: string; rest?: string }[] = [
  { path: '', off: false, figures: 'summary-band', bar: 'board-line' },
  { path: '/flow', off: false, figures: 'flow-band', bar: 'flow-by-line' },
  { path: '/org', off: false, figures: 'summary-band', bar: 'org-by-line' },
  { path: '/org?tab=topics', off: false, figures: 'summary-band', bar: 'org-by-line' },
  { path: '/org?tab=groups', off: false, figures: 'summary-band', bar: 'groups-by-line' },
  { path: '/events', off: false, figures: 'events-indicators', bar: 'events-view-line' },
  { path: '/alerts', off: true, figures: 'alerts-indicators' },
  { path: '/moves', off: true, figures: 'moves-indicators', rest: 'moves-empty' },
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
  // The line of choice of the map keeps its choice of views, and no action.
  await expect(page.getByTestId('board-line').getByTestId('board-view-drawing')).toBeVisible();
  await expect(page.getByTestId('board-line').getByTestId('cluster-rebalance-action')).toHaveCount(0);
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

  // Adapted in 0.56 (screen landmarks, mock-up validated on 21 December): the band of figures moved above the bar of the view,
  // so the bar no longer stands at one height on every screen. The rule becomes: line 2 and the band of figures at the same
  // place on every screen, the bar of the view right under the band, at the same height everywhere.
  test('every screen of a cluster has line 2 and its band of figures at the same place, the bar of the view under the band', async ({ page }) => {
    const seen: { path: string; menu: number; figures?: number; under: number; bar?: { y: number; height: number } }[] = [];
    for (const s of screens) {
      await page.goto(`/c/atelier${s.path}`);
      const band = page.getByTestId('time-band');
      const figures = page.getByTestId(s.figures);
      const bar = s.bar ? page.getByTestId(s.bar) : null;
      await expect(band).toBeVisible();
      await expect(s.rest ? figures.or(page.getByTestId(s.rest)) : figures, s.path).toBeVisible();
      const resting = !!s.rest && (await page.getByTestId(s.rest).count()) > 0;
      if (bar) await expect(bar, s.path).toBeVisible();
      await expect(band, s.path).toHaveAttribute('data-off', String(s.off));
      await expect(page.getByTestId('time-band-off')).toHaveCount(s.off ? 1 : 0);
      const menu = await page.getByTestId('menu-band').boundingBox();
      const fig = resting ? null : await figures.boundingBox();
      const box = bar ? await bar.boundingBox() : null;
      if (!menu || (!resting && !fig) || (bar && !box)) throw new Error(`nothing drawn on ${s.path}`);
      seen.push({ path: s.path, menu: menu.y, figures: fig?.y, under: fig ? fig.y + fig.height : 0, bar: box ? { y: box.y, height: box.height } : undefined });
    }
    const [first] = seen;
    for (const s of seen) {
      expect(Math.abs(s.menu - first.menu), `line 2 of ${s.path}`).toBeLessThan(1);
      if (s.figures !== undefined) expect(Math.abs(s.figures - first.figures!), `band of figures of ${s.path}`).toBeLessThan(1);
      if (!s.bar || !first.bar) continue;
      // Under the band, at most the line of counts that goes with it (Flow) between them.
      expect(s.bar.y, `bar of ${s.path} under its band`).toBeGreaterThanOrEqual(s.under - 1);
      expect(s.bar.y - s.under, `bar of ${s.path} right under its band`).toBeLessThan(56);
      expect(Math.abs(s.bar.height - first.bar.height), `height of the bar of ${s.path}`).toBeLessThan(1);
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

  test('with the band unfolded, one Escape folds it and leaves the choice of the drawing, the next one takes the choice back', async ({ page }) => {
    await page.goto('/c/atelier/org?tab=groups&by=host');
    await page.getByTestId('groups-box').first().click();
    await expect(page).toHaveURL(/lu=/);
    const pill = page.getByTestId('band-pill');
    await pill.click();
    await expect(pill).toHaveAttribute('aria-expanded', 'true');
    await page.keyboard.press('Escape');
    await expect(pill).toHaveAttribute('aria-expanded', 'false');
    await expect(page).toHaveURL(/lu=/);
    await page.keyboard.press('Escape');
    await expect(page).not.toHaveURL(/lu=/);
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

// 0.59, step 6c: the line of an object holds in the window at every width, and a button may lose its drawing, never its name.
for (const width of [390, 1024, 1280, 1440]) {
  // A cluster open to actions: a consumer group nothing can be done to has an empty bar, the photo and the export are at the foot of the column.
  for (const [what, path] of [['consumer group', '/c/atelier/g/analytics'], ['topic', '/c/atelier/t/orders']] as const) {
    test(`the bar of a ${what} holds in a window of ${width} px, every button with its name`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto(path);
      const bar = page.getByTestId('action-bar');
      await expect(page.getByTestId('object-tabs')).toBeVisible();
      await expect(bar.locator('.act').first()).toBeVisible();
      await expect
        .poll(() => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), { message: 'the page is not wider than the window' })
        .toBeLessThanOrEqual(0);
      expect(await unnamedButtons(bar), 'buttons without a visible name').toEqual([]);
      // Under 800 px the line of the object has its three rows.
      if (width < 800) await expect(page.locator('[data-testid="screen"] .entete.objet')).toHaveAttribute('data-n', '7');
      // The current pane is in sight in its line.
      const tabs = (await page.getByTestId('object-tabs').boundingBox())!;
      const current = (await page.getByTestId('object-tabs').locator('[aria-current="page"], [aria-pressed="true"]').boundingBox())!;
      expect(current.x).toBeGreaterThanOrEqual(tabs.x - 1);
      expect(current.x + current.width).toBeLessThanOrEqual(tabs.x + tabs.width + 1);
    });
  }
}

// The bar of a broker holds its three acts alone (0.59: photo and export went to the foot of the column): it goes under the name only where the line lacks room.
// Its way up being the magnifier, one row holds from 1280 px on.
for (const width of [1200, 1280, 1440, 1600]) {
  const two = width === 1200;
  const title = two ? 'two rows: the panes on the row of the name, the actions under it' : 'one row: the panes and the actions on the row of the name';
  test(`a broker at ${width} px has ${title}`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    const p = screenPaths().find((x) => x.id === 'broker' && !x.exemple)!;
    await page.goto(p.path);
    const line = page.locator('[data-testid="screen"] .entete.objet');
    const bar = page.getByTestId('action-bar');
    await expect(bar.locator('.act').first()).toBeVisible();
    if (two) await expect(line).toHaveAttribute('data-n', '6');
    else await expect(line).not.toHaveAttribute('data-n', /^[67]$/);
    expect((await line.boundingBox())!.height).toBeLessThanOrEqual(two ? 84 : 56);
    const name = (await line.locator('h1').boundingBox())!;
    const tabs = (await page.getByTestId('object-tabs').boundingBox())!;
    expect(tabs.y, 'the panes are on the row of the name').toBeLessThan(name.y + name.height);
    const actions = (await bar.boundingBox())!;
    if (two) expect(actions.y, 'the actions are under it').toBeGreaterThanOrEqual(name.y + name.height);
    else expect(actions.y, 'the actions are on the row of the name').toBeLessThan(name.y + name.height);
    expect(await unnamedButtons(bar), 'buttons without a visible name').toEqual([]);
  });
}
