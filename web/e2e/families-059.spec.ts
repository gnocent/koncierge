import { test, expect, type Page } from '@playwright/test';
import { login, scenario } from './helpers';

// The Families screen of v0.59: the verdict and figures, one basin for each family, the time and the table, the empty cluster.

test.beforeEach(async ({ page }) => {
  await login(page);
});

type Family = { name: string; topics: number; bytes: number; readers?: { stopped?: boolean; age_s?: number }[] };
const families = async (page: Page, cluster: string) => (await (await page.request.get(`/api/v1/clusters/${cluster}/families?limit=1000`)).json()) as { total: number; families?: Family[]; items?: Family[] } & Record<string, unknown>;
const listed = (l: { items?: Family[] }) => l.items ?? [];
const UNIT = /(?:Kio|Mio|Gio|Tio|Pio|(?<![A-Za-z])o)\b/;

test('the verdict names the biggest family and the figures stand on one line, without overflow at 1280 px', async ({ page }) => {
  await scenario(page);
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/c/demo/org?tab=families');
  const band = page.getByTestId('summary-band');
  const biggest = [...listed(await families(page, 'demo'))].sort((a, b) => b.bytes - a.bytes)[0];
  await expect(band).toContainText(`${biggest.name} : `);
  for (const id of ['size', 'produced', 'read', 'late']) await expect(page.getByTestId(`summary-${id}`)).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
});

test('the verdict counts the families the cluster has, not those of the page it read', async ({ page }) => {
  const real = await families(page, 'demo');
  await page.route('**/clusters/demo/families?*', (route) => route.fulfill({ json: { ...real, total: 5000 } }));
  await page.goto('/c/demo/org?tab=families');
  await expect(page.getByTestId('summary-band')).toContainText(/5.000/);
});

test('at a past date the surface is the partitions, the bytes being of the present only', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo/org?tab=families&at=${s.healed + 20_000}`);
  await expect(page.getByTestId('summary-band')).toContainText('partitions');
});

test('a click on a basin chooses it, and the column leads to its topics and its flows', async ({ page }) => {
  await scenario(page);
  await page.goto('/c/demo/org?tab=families');
  const basin = page.getByTestId('family-map').locator('[data-testid^="org-family-"]').last();
  const name = ((await basin.getAttribute('data-testid')) ?? '').replace('org-family-', '');
  await basin.click();
  await expect(basin).toHaveAttribute('aria-pressed', 'true');
  await expect(page).toHaveURL(/lu=family/);
  await expect(page.getByTestId('family-detail-flows')).toHaveAttribute('href', new RegExp(`family=${encodeURIComponent(name).replace(/\./g, '\\.')}`));
  await page.getByTestId('family-detail-topics').click();
  await expect(page).toHaveURL(/tab=topics/);
  await expect(page.locator('[data-testid="critere"][data-param="family"]')).toContainText(name);
});

test('the view over time has one row for each family, and the table sorts its sizes and says them in their bubble', async ({ page }) => {
  await scenario(page);
  const first = listed(await families(page, 'demo'))[0];
  await page.goto('/c/demo/org?tab=families&as=time');
  await expect(page.getByTestId(`org-time-${first.name}`)).toBeVisible({ timeout: 30_000 });
  await page.goto('/c/demo/org?tab=families&as=table');
  const cells = page.getByTestId('org-families').locator('td[data-col="bytes"]');
  await expect(cells.first()).toBeVisible({ timeout: 30_000 });
  const texts = (await cells.allTextContents()).map((x) => x.trim()).filter((x) => UNIT.test(x));
  expect(texts.length).toBeGreaterThan(2);
  // Each size in its own unit, from the biggest down; the bubble says the same figure, with its share.
  const values = texts.map((x) => Number(x.match(/^[\d\s]+(?:,\d+)?/)![0].replace(/\s/g, '').replace(',', '.')) * 1024 ** ['o', 'Kio', 'Mio', 'Gio', 'Tio', 'Pio'].indexOf(x.match(UNIT)![0]));
  expect(values, texts.join(' | ')).toEqual([...values].sort((a, b) => b - a));
  await cells.first().hover();
  await expect(page.getByRole('tooltip')).toHaveText(new RegExp(`^${texts[0]}, 100 %`));
});

test('the map starts in the first screen, with 35 commands at most around it', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/c/kafka4/org?tab=families');
  await expect(page.getByTestId('family-map')).toBeVisible();
  expect((await page.getByTestId('family-map').boundingBox())!.y).toBeLessThan(900);
  const n = await page
    .getByTestId('screen')
    .locator('button:visible, a:visible, input:visible, select:visible')
    .evaluateAll((els) => els.filter((e) => !e.closest('[data-testid="family-map"]')).length);
  expect(n).toBeGreaterThan(0);
  expect(n).toBeLessThanOrEqual(35);
});

test('an empty cluster says what to do, without figures nor axes', async ({ page }) => {
  // `atelier` is open to actions: an empty cluster proposes its first topic only where one may be created.
  const real = await families(page, 'atelier');
  await page.route('**/clusters/atelier/families?*', (route) => route.fulfill({ json: { ...real, total: 0, items: [], groups: 0 } }));
  await page.goto('/c/atelier/org?tab=families');
  await expect(page.getByTestId('org-nothing')).toBeVisible();
  await expect(page.getByTestId('families-advice')).toContainText('Créer un premier topic');
  await expect(page.getByTestId('topics-empty-create')).toBeVisible();
  await expect(page.getByTestId('summary-band')).toHaveCount(0);
  await expect(page.getByTestId('org-by-size')).toHaveCount(0);
  await expect(page.getByTestId('state-pill')).toBeHidden();
});

test('an old address of the growth opens the size in time', async ({ page }) => {
  await scenario(page);
  await page.goto('/c/demo/org?tab=families&by=growth');
  await expect(page.getByTestId('org-time')).toBeVisible();
  await expect(page).not.toHaveURL(/by=growth/);
  await expect(page.getByTestId('org-by-growth')).toHaveCount(0);
});

test('the time view follows the period of the foot: 7 days ask for 7 days', async ({ page }) => {
  await scenario(page);
  const asked = page.waitForRequest((r) => /org-heat/.test(r.url()) && r.url().includes('of=families'));
  await page.goto('/c/demo/org?tab=families&as=time&win=7d');
  const u = new URL((await asked).url());
  expect((Number(u.searchParams.get('to')) - Number(u.searchParams.get('from'))) / 86_400_000).toBeCloseTo(7, 0);
  await expect(page.getByTestId('org-time')).toBeVisible();
});

test('the title offers to create a topic', async ({ page }) => {
  await scenario(page);
  // A cluster open to actions: the others do not offer it.
  await page.goto('/c/atelier/org?tab=families');
  await page.getByTestId('topic-create-action').click();
  await expect(page.getByTestId('topic-create-action')).toHaveAttribute('aria-pressed', 'true');
});

test('Explain opens the zones of the screen, the families among them', async ({ page }) => {
  await scenario(page);
  await page.goto('/c/demo/org?tab=families');
  await page.getByTestId('aide-bouton').first().click();
  await expect(page.getByTestId('aide-bulle')).toBeVisible();
  await expect(page.locator('[data-anchor="familles"]').first()).toBeVisible();
});

test('on Débit and on Retard the same family has not the same drawing, and its curve says a rate in messages and in bytes', async ({ page }) => {
  await scenario(page);
  // The family read late: on Retard it draws its age, which the other families do not.
  const late = listed(await families(page, 'demo')).find((f) => (f.readers ?? []).some((r) => !r.stopped && (r.age_s ?? 0) >= 60));
  expect(late).toBeTruthy();
  const basin = page.getByTestId(`org-family-${late!.name}`);
  await page.goto('/c/demo/org?tab=families&by=produced');
  // A steady rate draws a flat line, which has no height: it is there, and its bubble opens from where it is read, at its end.
  const curve = basin.locator('[data-curve="v"]').first();
  await expect(curve).toBeAttached({ timeout: 30_000 });
  // What the bubble says, and not the line itself: a server just started has a few minutes to draw, flat in both.
  const said = async () => {
    const read = await basin.locator('g:has(> [data-curve="v"])').first().boundingBox();
    await page.mouse.move(read!.x + read!.width - 4, read!.y + read!.height / 2);
    return page.getByTestId('readout');
  };
  await expect(await said()).toContainText(/msg\/s\s*≈\s*[\d,]+\s*.io\/s/);
  await page.goto('/c/demo/org?tab=families&by=lag');
  await expect(curve).toBeAttached({ timeout: 30_000 });
  await expect(await said()).toContainText(/Plus ancien non lu\s*\d+/);
  await expect(page.getByTestId('readout')).not.toContainText('msg/s');
});
