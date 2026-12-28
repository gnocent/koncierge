import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The screen « Contrôles » (/c/{id}/checks), on the real server and its simulated clusters. `suite` replays 24 h and gives a min_isr_one
// finding, `wide` is sound on the six checks (`demo` has a min_isr_one finding), `dense` has family_outlier findings, `topics32` has checks that are not judged.
// « Rien lu » and « relevé ancien » are produced by no cluster: only these two cases intercept the route, said at their test.

const IDS = ['broker_config_differs', 'listeners_differ', 'unclean_election', 'min_isr_one', 'auto_create', 'family_outlier'];
const SHOTS = process.env.CHECKS_SHOTS ? 'captures/v052-controles' : '';

async function open(page: Page, cluster: string, query = '') {
  await page.goto(`/c/${cluster}/checks${query}`);
  await expect(page.getByTestId('checks-drawing')).toBeVisible({ timeout: 45_000 });
  await expect(page.getByTestId('checks-side')).toBeVisible();
}

// The row of a check is pressed by a click on its name, at the left of the drawing.
const row = (page: Page, id: string) => page.getByTestId(`checks-row-${id}`);
const head = (page: Page, id: string) => row(page, id).getByRole('button').first();
const NAMES: Record<string, string> = { broker_config_differs: 'Réglages des brokers', listeners_differ: 'Listeners', auto_create: 'Création automatique', unclean_election: 'Élection non propre', min_isr_one: 'Une seule copie exigée', family_outlier: 'Écart dans une famille' };
const sideTitle = (page: Page) => page.getByTestId('checks-side').getByRole('heading');

async function report(page: Page, cluster: string) {
  const r = await (await page.request.get(`/api/v1/clusters/${cluster}/checks?population=1`)).json();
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

  test('suite: six rows, the gravest finding is read on the right, a click on a row moves the address and the mark', async ({ page }) => {
    await open(page, 'suite');
    const r = await report(page, 'suite');
    for (const id of IDS) await expect(row(page, id)).toContainText(NAMES[id]);
    await expect(page.locator('[data-testid^="checks-row-"]')).toHaveCount(6);
    // What is read without a choice is the finding the drawing puts first: its name is in the column.
    const f = (r.findings ?? []).find((v: { check: string }) => v.check === 'min_isr_one') as { scope: string; objects: string[] };
    expect(f).toBeTruthy();
    await expect(page.getByTestId('checks-side')).toContainText(f.scope === 'topic' ? f.objects[0] : NAMES.min_isr_one);
    // The legend names the levels that are drawn, and only those.
    await expect(page.getByTestId('checks')).toContainText((f as { severity?: string }).severity === 'severe' ? 'à traiter' : 'à surveiller');
    await expect(page.getByTestId('checks')).toContainText('contrôlé et passé');
    // No action button in « Que faire ? »: it says what to do and nothing writes.
    await expect(page.getByTestId('checks-advice')).not.toBeEmpty();
    await expect(page.getByTestId('side-todo').getByRole('button')).toHaveCount(0);
    await shot(page, 'nominal');
    for (const id of ['auto_create', 'min_isr_one']) {
      await head(page, id).click();
      await expect(page).toHaveURL(new RegExp(`control=${id}`));
      await expect(sideTitle(page)).toContainText(NAMES[id]);
      await expect(head(page, id)).toHaveAttribute('aria-pressed', 'true');
    }
    await expect(head(page, 'auto_create')).toHaveAttribute('aria-pressed', 'false');
  });

  test('the links of the box leave the date of the address: the controls are of the present', async ({ page }) => {
    await open(page, 'suite', `?control=min_isr_one&at=${Date.now() - 3_600_000}`);
    await page.getByTestId('checks-side-list').locator('button').first().click();
    // The box of the links stands at the foot of the column, out of the sheet.
    const links = page.getByTestId('side-panel').getByTestId('around').locator('a');
    await expect(links.first()).toBeVisible();
    for (const href of await links.evaluateAll((els) => els.map((e) => e.getAttribute('href')!))) expect(href).not.toContain('at=');
  });

  test('the address alone opens a check', async ({ page }) => {
    await open(page, 'suite', '?control=auto_create');
    await expect(sideTitle(page)).toContainText(NAMES.auto_create);
    await expect(head(page, 'auto_create')).toHaveAttribute('aria-pressed', 'true');
  });

  test('dense: each family apart is a box, its topics apart are listed on the right, no button writes', async ({ page }) => {
    await open(page, 'dense');
    const r = await report(page, 'dense');
    const fs = ((r.findings ?? []) as { check: string; family: string; key: string; objects: string[] }[]).filter((f) => f.check === 'family_outlier');
    expect(fs.length).toBeGreaterThan(0);
    const boxes = page.getByTestId('checks-family');
    await expect(boxes.first()).toBeVisible();
    // One box per family and setting; what does not fit is counted in one last box.
    const groups = new Set(fs.map((f) => `${f.family}|${f.key}`));
    const shown = await boxes.count();
    if (shown < groups.size) await expect(page.getByTestId('checks-families-more').first()).toBeVisible();
    else expect(shown).toBe(groups.size);
    await boxes.first().click();
    await expect(page).toHaveURL(/[?&]lu=family(%3A|:)/);
    const family = decodeURIComponent(new URL(page.url()).searchParams.get('lu')!).replace('family:', '');
    const apart = fs.filter((f) => f.family === family).flatMap((f) => f.objects);
    await expect(sideTitle(page)).toContainText(family);
    await expect(page.getByTestId('checks-side-list').locator('li')).toHaveCount(apart.length);
    await expect(page.getByTestId('checks-side-list')).toContainText(apart[0]);
    await expect(page.getByTestId('side-todo').getByRole('button')).toHaveCount(0);
    await shot(page, 'familles');
  });

  test('large: the families past the room are counted, and the row lists them all', async ({ page }) => {
    await open(page, 'large');
    const r = await report(page, 'large');
    const fs = ((r.findings ?? []) as { check: string; family: string; key: string }[]).filter((f) => f.check === 'family_outlier');
    expect(fs.length).toBeGreaterThan(0);
    const groups = new Set(fs.map((f) => `${f.family}|${f.key}`));
    const boxes = page.getByTestId('checks-family');
    await expect(boxes.first()).toBeVisible();
    expect(await boxes.count()).toBeLessThanOrEqual(Math.min(groups.size, 12));
    if ((await boxes.count()) < groups.size) await expect(page.getByTestId('checks-families-more').first()).toBeVisible();
    await head(page, 'family_outlier').click();
    await expect(page.getByTestId('checks-side-list').locator('li')).toHaveCount(r.population.families.length);
    await shot(page, 'familles-large');
  });

  test('suite: min_isr_one names __consumer_offsets with its 50 partitions', async ({ page }) => {
    await open(page, 'suite', '?control=min_isr_one');
    await expect(sideTitle(page)).toContainText(NAMES.min_isr_one);
    await expect(page.getByTestId('checks-copies')).toContainText('__consumer_offsets');
    await expect(page.getByTestId('checks-copies')).toContainText('50 partitions');
    await expect(page.getByTestId('checks-side-list')).toContainText('__consumer_offsets');
    await shot(page, 'triades');
  });

  test('wide: all is well, the six names and the sentence', async ({ page }) => {
    await open(page, 'wide');
    const r = await report(page, 'wide');
    expect(r.findings ?? []).toHaveLength(0);
    for (const id of IDS) await expect(row(page, id)).toContainText(NAMES[id]);
    await expect(page.getByTestId('checks-band')).toContainText('Rien ne s’écarte');
    await expect(page.getByTestId('checks-band')).toContainText(/6\s*contrôles passés/);
    await shot(page, 'tout-va-bien');
  });

  test('drift: the settings that differ and the listener of one broker, each in the row of the brokers', async ({ page }) => {
    await open(page, 'drift');
    const r = await report(page, 'drift');
    const found = (check: string) => ((r.findings ?? []) as { check: string; key: string; objects: string[] }[]).filter((f) => f.check === check);
    expect(found('broker_config_differs').length).toBeGreaterThan(0);
    expect(found('listeners_differ')).toHaveLength(1);
    for (const id of ['broker_config_differs', 'listeners_differ']) {
      const apart = new Set(found(id).flatMap((f) => f.objects));
      const brokers = page.getByTestId(`checks-brokers-${id}`);
      await expect(brokers.locator('[data-tile]')).toHaveCount(12);
      await expect(brokers.locator('[data-tile="bad"], [data-tile="warn"], [data-tile="info"]')).toHaveCount(apart.size);
      await head(page, id).click();
      await expect(page).toHaveURL(new RegExp(`control=${id}`));
      for (const f of found(id)) await expect(page.getByTestId('checks-side-list')).toContainText(f.key);
      await shot(page, id);
    }
  });

  test('topics32: a check not judged says so in its row and in the column', async ({ page }) => {
    await open(page, 'topics32');
    const r = await report(page, 'topics32');
    expect((r.skipped ?? []).length).toBeGreaterThan(0);
    const id: string = r.skipped[0].check;
    expect(IDS).toContain(id);
    await expect(row(page, id)).toContainText(/non (jugé|lu)/i);
    await head(page, id).click();
    await expect(page.getByTestId('checks-side')).toContainText(/non (jugé|lu)/i);
    await shot(page, 'non-juge');
  });

  // Nothing read and an old reading are produced by no cluster: the route of the checks is answered by a changed copy of the real answer.
  test('nothing read: no check is judged, the six names stay, and an old reading says its hour', async ({ page }) => {
    await page.route('**/api/v1/clusters/wide/checks?*', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      const checks = body.checks.map((c: object) => ({ ...c, state: 'unjudged', judged: 0 }));
      const population = { ...body.population, brokers: body.population.brokers.map((b: object) => ({ ...b, config: 'unread', apart: [] })) };
      await route.fulfill({ response: res, json: { ...body, checks, population, findings: [], skipped: IDS.map((check) => ({ check, reason: 'config_unread', detail: '' })), live: false } });
    });
    await open(page, 'wide');
    for (const id of IDS) await expect(row(page, id)).toContainText(NAMES[id]);
    await expect(page.getByTestId('checks-band')).toContainText('Aucun contrôle jugé');
    await expect(page.getByTestId('checks-band')).not.toContainText('Rien ne s’écarte');
    await expect(page.getByTestId('state-pill')).toContainText('Relevé ancien');
    await expect(page.getByTestId('checks-figure-read')).toContainText(/\d\d:\d\d/);
    await expect(page.locator('[data-tile="good"]')).toHaveCount(0);
  });
});
