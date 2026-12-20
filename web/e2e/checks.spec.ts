import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The screen « Contrôles » (/c/{id}/checks), on the real server and its simulated clusters. `suite` replays 24 h and gives a min_isr_one
// finding, `wide` is sound on the six checks (`demo` has a min_isr_one finding), `dense` has family_outlier findings, `topics32` has checks that are not judged.
// « Rien lu » and « relevé ancien » are produced by no cluster: only these two cases intercept the route, said at their test.

const IDS = ['broker_config_differs', 'listeners_differ', 'unclean_election', 'min_isr_one', 'auto_create', 'family_outlier'];
const SHOTS = process.env.CHECKS_SHOTS ? 'captures/v052-controles' : '';

async function open(page: Page, cluster: string, query = '') {
  await page.goto(`/c/${cluster}/checks${query}`);
  await expect(page.getByTestId('checks-tiles')).toBeVisible({ timeout: 45_000 });
  await expect(page.getByTestId('checks-summary')).toBeVisible();
}

async function report(page: Page, cluster: string) {
  const r = await (await page.request.get(`/api/v1/clusters/${cluster}/checks`)).json();
  console.log(`CHECKS ${cluster}: ${JSON.stringify({ at: r.at, live: r.live, skipped: r.skipped, n: (r.findings ?? []).length, findings: (r.findings ?? []).slice(0, 3) })}`);
  return r;
}

async function shot(page: Page, name: string) {
  if (!SHOTS) return;
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.waitForTimeout(500);
  await page.screenshot({ path: `${SHOTS}/${name}.png`, fullPage: true });
}

test.describe('contrôles', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(120_000);
    await login(page);
  });

  test('suite: six tiles, the first one at fault is chosen, a click on another tile moves the address and the mark', async ({ page }) => {
    await open(page, 'suite');
    const r = await report(page, 'suite');
    for (const id of IDS) await expect(page.getByTestId(`checks-tile-${id}`)).toBeVisible();
    await expect(page.locator('[data-testid^="checks-tile-"][data-testid$="-detail"]')).toHaveCount(6);
    const first = IDS.find((id) => (r.findings ?? []).some((f: { check: string }) => f.check === id));
    expect(first).toBeTruthy();
    await expect(page.getByTestId('checks-detail')).toHaveAttribute('data-check', first!);
    await expect(page.getByTestId(`checks-tile-${first}`)).toHaveAttribute('data-chosen', 'true');
    await expect(page.getByTestId(`checks-tile-${first}-detail`)).not.toHaveText('');
    await expect(page.getByTestId('checks-legend')).toContainText('à traiter');
    await expect(page.getByTestId('checks-legend')).toContainText('non jugé');
    await expect(page.getByTestId('checks-legend').locator('[data-level]')).toHaveCount(5);
    // No action button in « Que faire ? »: the remediation is told for later.
    const todo = page.getByTestId('checks-todo');
    await expect(todo).toContainText('Que faire ?');
    await expect(todo.getByRole('button')).toHaveCount(0);
    await expect(page.getByTestId('checks-remedy')).toContainText('plus tard');
    await shot(page, 'nominal');
    const other = IDS.find((id) => id !== first)!;
    await page.getByTestId(`checks-tile-${other}`).click();
    await expect(page).toHaveURL(new RegExp(`control=${other}`));
    await expect(page.getByTestId('checks-detail')).toHaveAttribute('data-check', other);
    await expect(page.getByTestId(`checks-tile-${other}`)).toHaveAttribute('data-chosen', 'true');
    await expect(page.getByTestId(`checks-tile-${first}`)).not.toHaveAttribute('data-chosen', 'true');
  });

  test('the address alone opens a check', async ({ page }) => {
    await open(page, 'suite', '?control=auto_create');
    await expect(page.getByTestId('checks-detail')).toHaveAttribute('data-check', 'auto_create');
    await expect(page.getByTestId('checks-tile-auto_create')).toHaveAttribute('data-chosen', 'true');
  });

  test('dense: the family outliers list their findings and the cards of « Que faire ? » are capped', async ({ page }) => {
    await open(page, 'dense');
    const r = await report(page, 'dense');
    const n = (r.findings ?? []).filter((f: { check: string }) => f.check === 'family_outlier').length;
    expect(n).toBeGreaterThan(0);
    await expect(page.getByTestId('checks-detail')).toHaveAttribute('data-check', /.+/);
    await page.getByTestId('checks-tile-family_outlier').click();
    await expect(page.getByTestId('checks-detail')).toHaveAttribute('data-check', 'family_outlier');
    await expect(page.getByTestId('checks-findings').locator('li')).toHaveCount(n);
    await expect(page.getByTestId('checks-card')).toHaveCount(Math.min(n, 6));
    if (n > 6) await expect(page.getByTestId('checks-more')).toBeVisible();
    await expect(page.getByTestId('checks-todo').getByRole('button')).toHaveCount(0);
    // The axis: one card per family and setting (at most 4 drawn, the rest counted), each with its dots or its bands.
    const groups = new Set<string>(((r.findings ?? []) as { check: string; family: string; key: string }[]).filter((f) => f.check === 'family_outlier').map((f) => `${f.family}|${f.key}`));
    const cardsN = page.getByTestId('checks-family');
    await expect(cardsN).toHaveCount(Math.min(groups.size, 4));
    if (groups.size > 4) await expect(page.getByTestId('checks-family-more')).toBeVisible();
    await expect(page.getByTestId('checks-family-axis')).toBeVisible();
    // A retention is drawn on the axis (dots, one cluster of the majority); another setting as bands.
    const retention = cardsN.filter({ has: page.locator('[data-testid="checks-family-majority"]') });
    const bandsN = cardsN.filter({ has: page.locator('[data-testid="checks-family-band"]') });
    expect((await retention.count()) + (await bandsN.count())).toBe(await cardsN.count());
    if ((await retention.count()) > 0) expect(await page.getByTestId('checks-family-dot').count()).toBeGreaterThan(0);
    if ((await bandsN.count()) > 0) await expect(bandsN.first().locator('[data-majority="true"]')).toHaveCount(1);
    await shot(page, 'familles');
  });

  test('large: the points past the cap are counted, not drawn', async ({ page }) => {
    await open(page, 'large');
    const r = await report(page, 'large');
    const fs = ((r.findings ?? []) as { check: string; key: string; total: number; objects: string[] }[]).filter((f) => f.check === 'family_outlier');
    expect(fs.length).toBeGreaterThan(0);
    await page.getByTestId('checks-tile-family_outlier').click();
    await expect(page.getByTestId('checks-detail')).toHaveAttribute('data-check', 'family_outlier');
    await expect(page.getByTestId('checks-family')).toHaveCount(Math.min(new Set(fs.map((f) => `${(f as { family?: string }).family}|${f.key}`)).size, 4));
    // No cluster of dots draws more than 30 points; what is over is counted in a block, never drawn.
    const clusters = page.getByTestId('checks-family-outlier');
    for (let i = 0; i < (await clusters.count()); i++) {
      const c = clusters.nth(i);
      const dots = await c.getByTestId('checks-family-dot').count();
      const total = Number(await c.getAttribute('data-total'));
      expect(dots).toBeLessThanOrEqual(30);
      const hidden = c.getByTestId('checks-family-hidden');
      if (total > dots) await expect(hidden).toHaveAttribute('data-hidden', String(total - dots));
      else await expect(hidden).toHaveCount(0);
    }
    await shot(page, 'familles-large');
  });

  // Not run by the agent that wrote it (the machine was saturated): to be run with the e2e passes.
  test('suite: min_isr_one draws a triad for __consumer_offsets with its 50 partitions', async ({ page }) => {
    await open(page, 'suite', '?control=min_isr_one');
    await expect(page.getByTestId('checks-detail')).toHaveAttribute('data-check', 'min_isr_one');
    const triad = page.locator('[data-testid="checks-triad"][data-topic="__consumer_offsets"]');
    await expect(triad).toBeVisible();
    await expect(triad).toHaveAttribute('data-partitions', '50');
    await expect(triad).toContainText('50 partitions');
    await shot(page, 'triades');
  });

  test('wide: all is well, the six names and the sentence', async ({ page }) => {
    await open(page, 'wide');
    await report(page, 'wide');
    await expect(page.getByTestId('checks-clear')).toContainText('Les six contrôles ont été jugés');
    await expect(page.getByTestId('checks-detail')).toHaveCount(0);
    await shot(page, 'tout-va-bien');
  });

  test('drift: the settings that differ and the listener of one broker, each in the grid of the brokers', async ({ page }) => {
    await open(page, 'drift');
    const r = await report(page, 'drift');
    const n = (check: string) => (r.findings ?? []).filter((f: { check: string }) => f.check === check).length;
    expect(n('broker_config_differs')).toBeGreaterThan(0);
    expect(n('listeners_differ')).toBe(1);
    await expect(page.getByTestId('checks-tile-broker_config_differs')).toContainText(String(n('broker_config_differs')));
    await page.getByTestId('checks-tile-broker_config_differs').click();
    await expect(page.getByTestId('checks-detail')).toHaveAttribute('data-check', 'broker_config_differs');
    await expect(page.getByTestId('checks-broker-grid')).toBeVisible();
    await expect(page.getByTestId('checks-grid-row').filter({ has: page.locator('xpath=self::*[@data-key="log.retention.hours"]') })).toHaveCount(1);
    await expect(page.getByTestId('checks-grid-broker')).toHaveCount(12);
    await shot(page, 'brokers');
    await page.getByTestId('checks-tile-listeners_differ').click();
    await expect(page.getByTestId('checks-detail')).toHaveAttribute('data-check', 'listeners_differ');
    await expect(page.getByTestId('checks-tile-listeners_differ')).toContainText('1');
    await expect(page.getByTestId('checks-broker-grid')).toBeVisible();
    await shot(page, 'listeners');
  });

  test('topics32: a check not judged says so in its tile and in the detail', async ({ page }) => {
    await open(page, 'topics32');
    const r = await report(page, 'topics32');
    expect((r.skipped ?? []).length).toBeGreaterThan(0);
    const tile = page.locator('[data-testid^="checks-tile-"][data-niveau="mute"]').first();
    await expect(tile).toBeVisible();
    await expect(tile).toContainText('non jugé');
    const id = ((await tile.getAttribute('data-testid')) ?? '').replace('checks-tile-', '');
    await tile.click();
    await expect(page.getByTestId('checks-unjudged')).toBeVisible();
    await expect(page.getByTestId('checks-unjudged')).toContainText('non jugé');
    expect(IDS).toContain(id);
    await shot(page, 'non-juge');
  });

  // Nothing read and an old reading are produced by no cluster: the route of the checks is answered by a changed copy of the real answer.
  test('nothing read: the six names hatched, and an old reading says its age', async ({ page }) => {
    await page.route('**/api/v1/clusters/wide/checks', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      await route.fulfill({ response: res, json: { ...body, findings: [], skipped: IDS.map((check) => ({ check, reason: 'config_unread', detail: '' })), live: false } });
    });
    await page.route('**/api/v1/clusters/wide/config/gaps*', (route) => route.fulfill({ status: 404, json: {} }));
    await open(page, 'wide');
    await expect(page.getByTestId('checks-nothing')).toContainText('aucun contrôle n’est jugé');
    await expect(page.getByTestId('checks-old')).toContainText('Relevé ancien');
    await expect(page.locator('[data-testid^="checks-tile-"][data-niveau="mute"]')).toHaveCount(6);
  });
});
