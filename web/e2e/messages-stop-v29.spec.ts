import { test, expect, type Route } from '@playwright/test';
import { login } from './helpers';
import { openReading } from './messages-ask';

// What a reading says when it stops, v29, for one partition as for every one: the budget
// that cut it, that nothing was found and that it proves little, the size of what it went through, and the export that says what to do.
// The simulator never reaches a budget: the pages are written here, as in messages.spec.ts.
test.beforeEach(async ({ page }) => {
  await login(page);
});

const ORDERS = '/c/demo/t/orders?tab=messages&partition=2&offset=0&value=rare';
const serve = (page: import('@playwright/test').Page, body: Record<string, unknown>) =>
  page.route('**/topics/orders/messages*', (route: Route) => route.fulfill({ json: { items: [], from: 0, next: 200000, scanned: 200000, stopped: 'scan', ...body } }));

test('a budget used up on one partition says that the rest was not read, as it does on every partition', async ({ page }) => {
  await serve(page, {});
  await openReading(page, ORDERS);
  await expect(page.getByTestId('messages-budget')).toBeVisible();
  await expect(page.getByTestId('messages-budget')).toContainText('La lecture s’est arrêtée avant d’avoir couvert la fenêtre');
  await expect(page.getByTestId('messages-budget')).toContainText('budget de messages parcourus atteint');
  await expect(page.getByTestId('messages-budget')).toContainText('la suite de la partition n’a pas été lue');
  await expect(page.getByTestId('messages-budget')).toContainText('filtrez davantage');
  // One « Continuer », the one of the line of the page.
  await expect(page.getByTestId('messages-next')).toHaveCount(1);
});

test('a filter that finds nothing says that it proves little, and the size gone through is said as it is counted', async ({ page }) => {
  await serve(page, { stopped: 'limit', scanned: 500, scanned_bytes: 4_500_000 });
  await openReading(page, ORDERS);
  await expect(page.getByTestId('messages-budget')).toHaveCount(0);
  await expect(page.getByTestId('messages-empty-advice')).toContainText('ne prouve pas qu’aucun message ne correspond plus loin');
  await expect(page.getByTestId('messages-empty-advice')).toContainText('500 messages');
  await expect(page.getByTestId('messages-scanned-bytes')).toContainText('Taille des messages parcourus, décompressée : 4,3 MiB');
});

test('the export of « Toutes » says to pick a partition', async ({ page }) => {
  await page.goto('/c/banc/t/clickstream?tab=messages');
  const button = page.getByTestId('export-button');
  await expect(button).toBeDisabled();
  await expect(button).toHaveAttribute('title', /Sur « Toutes », l’export lit une seule partition : choisissez-en une, puis exportez/);
});
