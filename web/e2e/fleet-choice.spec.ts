import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The choice of a cluster on the home of the fleet: nothing is chosen on arrival, Escape and a click in the void take it back,
// the address keeps it. Every check is on a named cluster of serve.sh.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const card = (page: Page, id: string) => page.getByTestId(`fleet-block-${id}`).getByRole('button').first();
const detail = (page: Page, id: string) => page.getByTestId(`fleet-detail-${id}`);

test('nothing is chosen on arrival: the column says what to do, the photo and the note wait for a cluster', async ({ page }) => {
  await page.goto('/');
  await expect(page.getByTestId('fleet-card')).toBeVisible();
  await expect(page.getByTestId('fleet-points')).toBeVisible({ timeout: 60_000 });
  await expect(page.locator('[data-testid^="fleet-detail-"][data-testid$="-flotte"], [data-testid="fleet-back"]')).toHaveCount(0);
  await expect(page.getByTestId('fleet-photo-toggle')).toHaveCount(0);
  await expect(page.getByTestId('object-annotate')).toHaveCount(0);
  await expect(page.getByTestId('export-button')).toBeVisible();
  expect(new URL(page.url()).searchParams.get('cluster')).toBeNull();
});

test('a click chooses, a reload keeps it, Escape takes it back, and a second click enters', async ({ page }) => {
  test.setTimeout(150_000);
  await page.goto('/?q=banc');
  await expect(page.getByTestId('fleet-block-banc')).toBeVisible({ timeout: 60_000 });
  // a filter that leaves one cluster does not choose it
  await expect(page.getByTestId('fleet-back')).toHaveCount(0);
  await card(page, 'banc').click();
  await expect(detail(page, 'banc')).toBeVisible();
  await expect(page).toHaveURL(/cluster=banc/);
  // the photo and the note are on the cluster chosen
  await expect(page.getByTestId('fleet-photo-toggle')).toBeVisible();
  await expect(page.getByTestId('object-annotate')).toBeVisible();
  await page.reload();
  await expect(detail(page, 'banc')).toBeVisible({ timeout: 60_000 });
  // Escape in the field of the search is the field's: the choice stays
  const search = page.getByTestId('fleet-search');
  await search.focus();
  await page.keyboard.press('Escape');
  await expect(detail(page, 'banc')).toBeVisible();
  await search.blur();
  await page.locator('body').press('Escape');
  await expect(detail(page, 'banc')).toHaveCount(0);
  await expect(page).not.toHaveURL(/cluster=/);
  await expect(page.getByTestId('fleet-points')).toBeVisible();
  // the second click enters
  await card(page, 'banc').click();
  await expect(detail(page, 'banc')).toBeVisible();
  await card(page, 'banc').click();
  await expect(page).toHaveURL(/\/c\/banc/);
});

test('the button « Tout le parc » and a click in the void take the choice back; the address keeps it for a link', async ({ page }) => {
  await page.goto('/?cluster=banc');
  await expect(detail(page, 'banc')).toBeVisible({ timeout: 60_000 });
  await page.getByTestId('fleet-back').click();
  await expect(detail(page, 'banc')).toHaveCount(0);
  await expect(page).not.toHaveURL(/cluster=/);
  // the keyboard goes on from the card left
  await expect(card(page, 'banc')).toBeFocused();
  await page.goto('/?cluster=banc');
  await expect(detail(page, 'banc')).toBeVisible({ timeout: 60_000 });
  const box = await page.locator('.drawing').first().boundingBox();
  expect(box).not.toBeNull();
  // the top margin of the drawing holds no card
  await page.mouse.click(box!.x + box!.width / 2, box!.y + 3);
  await expect(detail(page, 'banc')).toHaveCount(0);
});

test('Escape closes the list of the clusters first, and the choice stays', async ({ page }) => {
  await page.goto('/?cluster=banc');
  await expect(detail(page, 'banc')).toBeVisible({ timeout: 60_000 });
  const picker = page.getByTestId('cluster-toggle');
  await picker.click();
  await expect(picker).toHaveAttribute('aria-expanded', 'true');
  await page.keyboard.press('Escape');
  await expect(picker).toHaveAttribute('aria-expanded', 'false');
  await expect(detail(page, 'banc')).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(detail(page, 'banc')).toHaveCount(0);
});

test('the table chooses too, and Escape takes it back', async ({ page }) => {
  await page.goto('/?as=table');
  const row = page.getByTestId('fleet-table-row-banc');
  await expect(row).toBeVisible({ timeout: 60_000 });
  await expect(page.getByTestId('fleet-back')).toHaveCount(0);
  await page.goto('/?as=table&cluster=banc');
  await expect(detail(page, 'banc')).toBeVisible({ timeout: 60_000 });
  await page.locator('body').press('Escape');
  await expect(detail(page, 'banc')).toHaveCount(0);
});
