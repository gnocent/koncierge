import { test, expect } from '@playwright/test';
import { login } from './helpers';

// Lot E4, step 38b: the lag of the last hour as a small curve on the card (figure 1a) and the return of an instance in the table (figure 1b), on the
// preset streams33 and on what the server answers (nothing is written by hand): the screen is checked against the same answer.

type Item = { name: string; state: string; lag_known: boolean; lag_hour?: number[] | null; back?: { lo_ms: number; hi_ms: number } | null };

async function list(page: import('@playwright/test').Page, until: (items: Item[]) => boolean): Promise<Item[]> {
  let items: Item[] = [];
  await expect
    .poll(
      async () => {
        items = (await (await page.request.get('/api/v1/clusters/streams33/streams')).json()).items;
        return until(items);
      },
      { timeout: 120000 },
    )
    .toBe(true);
  return items;
}

test('a card draws the curve of the last hour when the server gives one, and none otherwise', async ({ page }) => {
  await login(page);
  const items = await list(page, (l) => l.some((i) => (i.lag_hour?.length ?? 0) >= 2));
  await page.goto('/c/streams33/streams');
  for (const i of items) {
    const card = page.locator(`[data-testid="stream-row"][data-app="${i.name}"]`);
    await expect(card).toBeVisible();
    await expect(card.getByTestId('stream-curve')).toHaveCount(i.lag_known && (i.lag_hour?.length ?? 0) >= 2 ? 1 : 0);
    await expect(card).toContainText('Retard, 1 h');
  }
});

test('the table says the return of an instance, or that it is not known, or that the application is stopped', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  const items = await list(page, (l) => l.length > 0);
  await page.goto('/c/streams33/streams?as=table');
  for (const i of items) {
    const cell = page.locator(`[data-testid="stream-table-row"][data-app="${i.name}"]`).getByTestId('stream-table-back');
    if (i.state === 'Empty' || i.state === 'Dead') await expect(cell).toHaveText('—');
    else if (!i.back) await expect(cell).toHaveText('inconnu');
    else await expect(cell).toHaveText(/^\d+( (s|min))?( à \d+ (s|min)|[^à]*)$|^\d+ à \d+ (s|min)$|^\d+ h/);
  }
});
