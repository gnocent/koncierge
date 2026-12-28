import { test, expect } from '@playwright/test';
import { login } from './helpers';

// v34 P5c, v0.59 D6: the screen of the gaps. Its computed rules are in unit/spreadFacts.test.ts.
import type { Page } from '@playwright/test';

const brokers = (page: Page) => page.locator('[data-testid^="spread-broker-"]');
const racks = (page: Page) => page.locator('[data-testid^="spread-rack-"]');
const tableRows = (page: Page) => page.getByTestId('spread-table').locator('tbody tr');
test.describe('the page of the gaps', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('the address shows the brokers and the mean; by rack, the racks; its entry of line 2 is the current one; a change of measure keeps the address of the screen', async ({ page }) => {
    await page.goto('/c/jbod/spread?measure=replicas');
    await expect(brokers(page)).toHaveCount(6, { timeout: 60_000 });
    await expect(page.getByTestId('spread-mean-replicas')).toContainText('moy.');
    await expect(page.getByTestId('tab-spread')).toHaveAttribute('aria-current', 'page');
    await page.goto('/c/jbod/spread');
    await page.getByTestId('spread-head-leaders').click({ timeout: 60_000 });
    await expect(page).toHaveURL(/\/c\/jbod\/spread\?.*measure=leaders/);
    expect(page.url()).not.toContain('map=');
    await expect(page.getByTestId('spread-mean-leaders')).toBeVisible();
    await page.goto('/c/jbod/spread?measure=replicas&by=rack');
    await expect(racks(page)).toHaveCount(3, { timeout: 60_000 });
  });

  test('the state says what the figures lack: no agent, no figure at all, and the advice names it', async ({ page }) => {
    // The same simulated cluster as atelier, where no test acts: a partition moved there puts a broker out of the others.
    await page.goto('/c/contextes/spread?measure=cpu');
    await expect(brokers(page).first()).toContainText('pas collecté', { timeout: 60_000 });
    await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'mute');
    await expect(page.getByTestId('side-todo')).toContainText('Processeur et mémoire : aucun agent configuré.');
  });

  test('the drawing says who stands out from the median: each cell carries its side, the legend says the threshold, the detail the gap', async ({ page }) => {
    await page.setViewportSize({ width: 1500, height: 900 });
    await page.goto('/c/jbod/spread');
    await expect(brokers(page)).toHaveCount(6, { timeout: 60_000 });
    const sides = await page.locator('[data-testid^="spread-cell-"][data-testid$="-replicas"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-out')));
    // A broker lost or empty has a band across its line instead of figures.
    const gone = await brokers(page).evaluateAll((els) => els.filter((e) => ['lost', 'fenced', 'empty'].includes(e.getAttribute('data-state') ?? '')).length);
    expect(sides.length).toBeGreaterThan(0);
    expect(sides).toHaveLength(6 - gone);
    expect(sides.every((l) => ['', 'over', 'under'].includes(l ?? 'none'))).toBe(true);
    await expect(page.getByTestId('spread').locator('.legende')).toContainText('2 fois plus');
    await page.locator('[data-testid^="spread-broker-"][data-state="ok"]').first().click();
    await expect(page.getByTestId('spread-gap')).toContainText('%');
  });

  test('a click on a broker opens its detail, a second click opens the page of the broker, Escape closes it, its link leads to the broker, the advice stays, a rack leads to its zoom', async ({ page }) => {
    await page.setViewportSize({ width: 1500, height: 900 });
    await page.goto('/c/jbod/spread?measure=replicas');
    await expect(brokers(page)).toHaveCount(6, { timeout: 60_000 });
    const first = brokers(page).first();
    const key = (await first.getAttribute('data-testid'))!.replace('spread-broker-', '');
    await first.click();
    const detail = page.getByTestId('spread-detail');
    await expect(detail).toContainText(`broker ${key}`);
    await expect(first).toHaveAttribute('aria-pressed', 'true');
    await expect(page).toHaveURL(new RegExp(`[?&]b=${key}`));
    expect(page.url()).toContain('/spread');
    await expect(page.getByTestId('side-todo')).toBeVisible();
    await first.click();
    await expect(page).toHaveURL(new RegExp(`/c/jbod/b/${key}`));
    await page.goBack();
    await expect(first).toHaveAttribute('aria-pressed', 'true');
    await expect(page).toHaveURL(new RegExp(`[?&]b=${key}`));
    await page.keyboard.press('Escape');
    await expect(first).toHaveAttribute('aria-pressed', 'false');
    await expect(page).not.toHaveURL(/[?&]b=/);
    await first.click();
    await page.getByTestId('around').locator(`a[href*="/b/${key}"]`).first().click();
    await expect(page).toHaveURL(new RegExp(`/c/jbod/b/${key}`));
    await page.goto('/c/jbod/spread?measure=replicas&by=rack');
    await expect(racks(page)).toHaveCount(3, { timeout: 60_000 });
    await page.locator('[data-testid^="spread-open-rack-"]').first().click();
    await expect(page).toHaveURL(/\/c\/jbod\/rack\//);
  });

  test('the block opens on the drawing; as=table shows the broker, the rack, the seven measures, the settings and one row per broker, a row opens the detail', async ({ page }) => {
    await page.setViewportSize({ width: 1500, height: 900 });
    await page.goto('/c/jbod/spread?measure=replicas');
    await expect(brokers(page)).toHaveCount(6, { timeout: 60_000 });
    await expect(page.getByTestId('spread-view-bars')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('spread-view-table').click();
    await expect(page).toHaveURL(/as=table/);
    await expect(tableRows(page)).toHaveCount(6, { timeout: 60_000 });
    await expect(page.locator('[data-testid="spread-table"] thead th')).toHaveCount(10);
    await expect(tableRows(page).first().locator('td')).toHaveCount(10);
    await tableRows(page).first().click();
    await expect(page.getByTestId('spread-detail')).toBeVisible();
    await page.getByTestId('spread-view-bars').click();
    expect(page.url()).not.toContain('as=');
    await expect(brokers(page)).toHaveCount(6);
  });

  // v34 P5d j3: the block of the configurations that differ, on a posed answer of the route.
  const GAPS = '**/api/v1/clusters/jbod/brokers/config-gaps*';
  const posed = (gaps: object[], tracked = 30) => ({ at: 1, live: true, tracked, brokers: 6, compared: [1, 2, 3, 4, 5, 6], read_at: 1, gaps });

  test('two keys differ: the figure counts the two keys and leads to the check of the settings', async ({ page }) => {
    await page.route(GAPS, (route) =>
      route.fulfill({
        json: posed([
          { key: 'log.retention.hours', majority: '168', differ: [{ broker: 2, value: '24' }] },
          { key: 'num.io.threads', majority: '8', differ: [{ broker: 2, value: '16' }, { broker: 5, value: '', absent: true }] },
        ]),
      }),
    );
    await page.goto('/c/jbod/spread?measure=replicas');
    const cfg = page.getByTestId('spread-ind-cfg');
    await expect(cfg).toContainText('2 réglages', { timeout: 60_000 });
    await expect(cfg).toContainText('diffèrent sur 30');
    await expect(cfg).toHaveAttribute('data-niveau', 'warn');
    await expect(cfg).toHaveAttribute('href', /\/c\/jbod\/checks\?.*control=broker_config_differs/);
    await cfg.click();
    await expect(page).toHaveURL(/\/c\/jbod\/checks\?.*control=broker_config_differs/);
  });

  test('no difference: the figure says the settings are alike and still leads to the check', async ({ page }) => {
    await page.route(GAPS, (route) => route.fulfill({ json: posed([], 12) }));
    await page.goto('/c/jbod/spread?measure=replicas');
    const cfg = page.getByTestId('spread-ind-cfg');
    await expect(cfg).toContainText('12 réglages', { timeout: 60_000 });
    await expect(cfg).toContainText('pareils');
    await expect(cfg).not.toHaveAttribute('data-niveau', /warn|bad/);
    await expect(cfg).toHaveAttribute('href', /\/c\/jbod\/checks\?.*control=broker_config_differs/);
  });

  test('the route fails: the figure is a dash, the way to the check stays and the rest of the screen stays', async ({ page }) => {
    await page.route(GAPS, (route) => route.fulfill({ status: 500, json: { error: 'boom' } }));
    await page.goto('/c/jbod/spread?measure=replicas');
    const cfg = page.getByTestId('spread-ind-cfg');
    await expect(cfg).toHaveAttribute('data-indisponible', 'true', { timeout: 60_000 });
    await expect(cfg).toHaveAttribute('href', /control=broker_config_differs/);
    await expect(brokers(page)).toHaveCount(6);
  });

  // v34 P5d j4: the mixed versions, on a posed answer of the route.
  const VERSIONS = '**/api/v1/clusters/jbod/versions*';
  const span = (patch: string) => [{ from: 1, to: 0, line: patch.split('.').slice(0, 2).join('.'), patch, source: 'agent' }];
  const broker = (id: number, spans: object[] | null) => ({ broker: id, host: `h${id}`, spans, stops: null });

  test('two versions: a block per broker in its colour, the sentence says the mix, the link leads to Versions', async ({ page }) => {
    await page.route(VERSIONS, (route) =>
      route.fulfill({ json: { from: 1, to: 0, mixed_since: Date.now() - 3600_000, brokers: [broker(1, span('3.9.0')), broker(2, span('3.9.0')), broker(3, span('3.8.1'))], groups: [] } }),
    );
    await page.goto('/c/jbod/spread?measure=replicas&b=1');
    await expect(page.locator('[data-testid="spread-versions-strip"] .blk')).toHaveCount(3, { timeout: 60_000 });
    await expect(page.getByTestId('spread-versions-line')).toContainText('1 × 3.8.1');
    const cls = await page.locator('[data-testid="spread-versions-strip"] .blk').evaluateAll((els) => els.map((e) => e.className.replace('svelte-', '').split(' ').filter((c) => /^r\d$/.test(c))[0]));
    expect(cls[0]).toBe(cls[1]);
    expect(cls[2]).not.toBe(cls[0]);
    await page.getByTestId('spread-versions-link').click();
    await expect(page).toHaveURL(/\/c\/jbod\/versions/);
  });

  test('one version: the figure of the settings says the same version everywhere', async ({ page }) => {
    await page.route(GAPS, (route) => route.fulfill({ json: posed([], 12) }));
    await page.route(VERSIONS, (route) => route.fulfill({ json: { from: 1, to: 0, brokers: [broker(1, span('3.9.0')), broker(2, span('3.9.0'))], groups: [] } }));
    await page.goto('/c/jbod/spread?measure=replicas&b=1');
    await expect(page.getByTestId('spread-ind-cfg')).toContainText('tous en 3.9.0', { timeout: 60_000 });
    await expect(page.getByTestId('spread-versions')).toHaveCount(0);
    await expect(page.getByTestId('spread-ind-ver')).toHaveCount(0);
  });

  test('versions not read: the sentence says no version is known, no block is coloured, with no broker chosen', async ({ page }) => {
    await page.route(VERSIONS, (route) => route.fulfill({ json: { from: 1, to: 0, brokers: [broker(1, null), broker(2, null)], groups: [] } }));
    await page.goto('/c/jbod/spread?measure=replicas');
    await expect(page.locator('[data-testid="spread-versions-strip"] .blk.unread')).toHaveCount(2, { timeout: 60_000 });
    await expect(page.getByTestId('spread-versions-line')).toContainText(/Aucune version lue|No version read/);
    await expect(page.getByTestId('spread-versions')).not.toContainText('Versions mélangées');
  });
  // v0.59: the line of figures, the verdict first; its figures are links.
  test('the line of figures starts with the verdict and its figures are links: the settings lead to the check, the versions to Versions', async ({ page }) => {
    await page.route(GAPS, (route) => route.fulfill({ json: posed([{ key: 'a', majority: '1', differ: [{ broker: 2, value: '5' }] }, { key: 'b', majority: '1', differ: [{ broker: 3, value: '5' }] }], 30) }));
    await page.route(VERSIONS, (route) => route.fulfill({ json: { from: 1, to: 0, mixed_since: Date.now() - 3600_000, brokers: [broker(1, span('3.9.0')), broker(2, span('3.8.1'))], groups: [] } }));
    await page.goto('/c/jbod/spread?measure=replicas');
    await expect(page.getByTestId('spread-indicators-verdict')).not.toBeEmpty({ timeout: 60_000 });
    await expect(page.getByTestId('spread-ind-cfg')).toContainText('2 réglages');
    await expect(page.getByTestId('spread-ind-cfg')).toHaveAttribute('href', /\/c\/jbod\/checks\?.*control=broker_config_differs/);
    await expect(page.getByTestId('spread-ind-ver')).toContainText('2 versions');
    await page.getByTestId('spread-ind-ver').click();
    await expect(page).toHaveURL(/\/c\/jbod\/versions/);
  });

  test('a figure that cannot be said is a dash or says why: no versions read, no configuration read', async ({ page }) => {
    await page.route(GAPS, (route) => route.fulfill({ status: 500, json: { error: 'boom' } }));
    await page.route(VERSIONS, (route) => route.fulfill({ json: { from: 1, to: 0, brokers: [broker(1, null)], groups: [] } }));
    await page.goto('/c/jbod/spread?measure=replicas');
    const cfg = page.getByTestId('spread-ind-cfg');
    await expect(cfg).toHaveAttribute('data-indisponible', 'true', { timeout: 60_000 });
    await expect(cfg).toContainText('—');
    await expect(page.getByTestId('spread-versions-line')).toContainText('Aucune version lue', { timeout: 60_000 });
    await expect(page.getByTestId('spread-ind-ver')).toHaveCount(0);
  });
  // v34 P5d j7: the awkward states.
  test('1280 px: a very long key that differs holds in the detail of its broker, the page does not scroll sideways', async ({ page }) => {
    const long = 'log.cleaner.some.really.long.key.that.goes.on.and.on.and.on.xx';
    await page.route(GAPS, (route) => route.fulfill({ json: posed([{ key: long, majority: '1', differ: [{ broker: 2, value: '5' }] }]) }));
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto('/c/jbod/spread?measure=replicas&b=2');
    const detail = page.getByTestId('spread-detail');
    await expect(detail).toContainText(long, { timeout: 60_000 });
    await expect(page.getByTestId('spread-ind-cfg')).toBeVisible();
    const [sw, cw] = await detail.evaluate((el) => [el.scrollWidth, el.clientWidth]);
    expect(sw).toBe(cw);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  });

  test('at a past date the screen reads the gaps and the versions at that date, and says nothing is live', async ({ page }) => {
    const at = Date.now() - 60_000;
    const asked: string[] = [];
    await page.route(GAPS, (route) => {
      asked.push(route.request().url());
      return route.fulfill({ json: posed([], 12) });
    });
    await page.goto(`/c/jbod/spread?measure=replicas&at=${at}`);
    await expect(page.getByTestId('spread-ind-cfg')).toContainText('12 réglages', { timeout: 60_000 });
    expect(asked.length).toBeGreaterThan(0);
    expect(asked[0]).toContain(`at=${at}`);
    await expect(page.getByTestId('spread-indicators')).toBeVisible();
    await expect(page.getByTestId('config-refresh')).toHaveCount(0);
  });
});

// v34 P5d j13: the criteria of the screen of the gaps. A limit that does not hold is not relaxed: the test is a `test.fixme` with the measure.
test.describe('the criteria of the screen of the gaps', () => {
  const GAPS = '**/api/v1/clusters/jbod/brokers/config-gaps*';
  const posed = (gaps: object[], tracked = 30) => ({ at: 1, live: true, tracked, brokers: 6, compared: [1, 2, 3, 4, 5, 6], read_at: 1, gaps });
  const two = [
    { key: 'log.retention.hours', majority: '168', differ: [{ broker: 2, value: '24' }] },
    { key: 'num.io.threads', majority: '8', differ: [{ broker: 2, value: '16' }, { broker: 5, value: '', absent: true }] },
  ];
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('1440 x 900: the line of figures and the drawing are in the first screen, the page holds in 1 350 px, 35 commands at most', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.route(GAPS, (route) => route.fulfill({ json: posed(two) }));
    await page.goto('/c/jbod/spread?measure=replicas');
    await expect(brokers(page)).toHaveCount(6, { timeout: 60_000 });
    await expect(page.getByTestId('spread-indicators')).toBeVisible();
    await expect(page.getByTestId('spread-ind-cfg')).toContainText('2 réglages');
    const bottoms = await page.evaluate(() => ['spread-indicators', 'spread'].map((id) => document.querySelector(`[data-testid="${id}"]`)!.getBoundingClientRect().bottom));
    expect(bottoms[0], 'bottom of the line of figures').toBeLessThanOrEqual(900);
    expect(bottoms[1], 'bottom of the drawing').toBeLessThanOrEqual(900);
    expect(await page.evaluate(() => document.documentElement.scrollHeight), 'height of the page').toBeLessThanOrEqual(1350);
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('tbody, [data-testid="menu-band"], [data-testid="side-panel"]') && e.getBoundingClientRect().top < 900).length);
    expect(n, 'visible commands').toBeGreaterThan(0);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
  });

  for (const width of [1280, 1500]) {
    test(`${width} px: the detail of a broker holds in its column`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await page.goto('/c/jbod/spread?measure=replicas&b=1');
      await expect(page.getByTestId('spread-detail')).toContainText('broker 1', { timeout: 60_000 });
      const [sw, cw] = await page.getByTestId('spread-detail').evaluate((el) => [el.scrollWidth, el.clientWidth]);
      expect(sw).toBe(cw);
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
    });
  }

  test('no bare value: a figure of the line and of the table says what it is', async ({ page }) => {
    await page.route(GAPS, (route) => route.fulfill({ json: posed(two) }));
    await page.goto('/c/jbod/spread?measure=replicas');
    await expect(brokers(page)).toHaveCount(6, { timeout: 60_000 });
    await expect(page.getByTestId('spread-ind-cfg')).toContainText('2 réglages');
    const words = /\p{L}/u;
    const figures = await page.locator('[data-testid^="spread-ind-"]').allInnerTexts();
    expect(figures.length).toBeGreaterThan(0);
    for (const f of figures) expect(words.test(f), `the figure « ${f} » has words`).toBe(true);
    await page.getByTestId('spread-view-table').click();
    await expect(tableRows(page)).toHaveCount(6);
    // A cell of a table is a figure: the head of its column says of what.
    const heads = await page.locator('[data-testid="spread-table"] thead th').allInnerTexts();
    expect(heads.length).toBeGreaterThan(0);
    for (const h of heads) expect(words.test(h), 'a head of the table has words').toBe(true);
    await expect(page.locator('[data-testid="spread-table"] th[data-head="replicas"]')).toContainText('Réplicas');
  });

  test('the detail chosen in the table is closed by its cross, for a finger that has no empty to touch', async ({ page }) => {
    await page.route(GAPS, (route) => route.fulfill({ json: posed(two) }));
    await page.goto('/c/jbod/spread?measure=replicas&as=table&b=2');
    await page.getByTestId('spread-detail-close').click();
    await expect(page).not.toHaveURL(/[?&]b=/);
    await expect(page.getByTestId('spread-detail-close')).toHaveCount(0);
  });

  test('the old address ?map=spread&measure=replicas&by=rack arrives on the screen with its parameters', async ({ page }) => {
    await page.goto('/c/jbod?map=spread&measure=replicas&by=rack');
    await expect(page).toHaveURL(/\/c\/jbod\/spread\?/);
    expect(page.url()).toContain('measure=replicas');
    expect(page.url()).toContain('by=rack');
    expect(page.url()).not.toContain('map=');
    await expect(page.getByTestId('spread-by-rack')).toHaveAttribute('aria-pressed', 'true', { timeout: 60_000 });
    await expect(racks(page)).toHaveCount(3);
  });

  test('one line per broker on the drawing, and the settings that differ lead to the check of the brokers settings', async ({ page }) => {
    await page.route(GAPS, (route) => route.fulfill({ json: posed(two) }));
    await page.goto('/c/jbod/spread?measure=replicas');
    await expect(brokers(page)).toHaveCount(6, { timeout: 60_000 });
    await expect(page.getByTestId('spread-ind-cfg')).toHaveAttribute('href', /\/c\/jbod\/checks\?.*control=broker_config_differs/);
  });
});

test('the detail of a broker offers its ways out at once, without a menu', async ({ page }) => {
  await login(page);
  await page.setViewportSize({ width: 1500, height: 900 });
  await page.goto('/c/jbod/spread?measure=replicas');
  await expect(brokers(page)).toHaveCount(6, { timeout: 60_000 });
  await brokers(page).first().click();
  const detail = page.getByTestId('spread-detail');
  await expect(page.getByTestId('around').getByRole('link', { name: /Broker/ }).first()).toBeVisible();
  await expect(page.getByTestId('around').getByRole('link', { name: 'dans le temps' })).toBeVisible();
  await expect(detail.locator('[role="menu"]')).toHaveCount(0);
});

test('the settings that differ lead to the check of the brokers\' settings of the same cluster', async ({ page }) => {
  await login(page);
  await page.goto('/c/jbod/spread?measure=replicas');
  const link = page.getByTestId('spread-ind-cfg');
  await expect(link).toHaveAttribute('href', /\/c\/jbod\/checks\?.*control=broker_config_differs/, { timeout: 60_000 });
  await link.click();
  await expect(page).toHaveURL(/\/c\/jbod\/checks\?.*control=broker_config_differs/);
  await expect(page.getByTestId('checks-side')).toBeVisible({ timeout: 45_000 });
  await expect(page.getByTestId('checks-row-broker_config_differs').getByRole('button').first()).toHaveAttribute('aria-pressed', 'true');
});
