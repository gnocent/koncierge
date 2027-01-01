import { test, expect, type Route } from '@playwright/test';
import { login } from './helpers';
import { openReading } from './messages-ask';
import { todo } from './frame-helpers';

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
  // The dates of what was gone through, as the server gives them: where the reading stopped, in the day.
  const hour = 3_600_000;
  await serve(page, { scanned_first: Date.now() - 6 * hour, scanned_last: Date.now() - 5 * hour });
  await openReading(page, ORDERS);
  await expect(page.getByTestId('messages-budget')).toBeVisible();
  await expect(page.getByTestId('messages-budget')).toContainText('Arrêt à');
  await expect(page.getByTestId('messages-budget')).toContainText('limite de messages parcourus atteinte');
  await expect(page.getByTestId('messages-top')).toContainText('lecture incomplète');
  // What follows the stop is drawn as not read.
  await expect(page.getByTestId('messages-empty')).toContainText('pas lu');
  await expect(await todo(page)).toContainText('Continuer, ou resserrer la lecture.');
  // One « Continuer », the one of the line of the page.
  await expect(page.getByTestId('messages-next')).toHaveCount(1);
});

test('a filter that finds nothing says that it proves little, and the size gone through is said as it is counted', async ({ page }) => {
  await serve(page, { stopped: 'limit', scanned: 500, scanned_bytes: 4_500_000 });
  await openReading(page, ORDERS);
  await expect(page.getByTestId('messages-budget')).toHaveCount(0);
  await expect(page.getByTestId('messages-top')).toContainText('500 jugés');
  await expect(page.getByTestId('messages-scanned-bytes')).toContainText('Taille des messages parcourus, décompressée : 4,3 Mio');
  await expect(page.getByTestId('messages-empty-advice')).toContainText('ne prouve pas qu’aucun message ne correspond plus loin');
  await expect(page.getByTestId('messages-empty-advice')).toContainText('500 messages');
});

test('the export of « Toutes » says to pick a partition', async ({ page }) => {
  await openReading(page, '/c/banc/t/clickstream?tab=messages');
  await page.getByTestId('messages-export').locator('summary').click();
  const button = page.getByTestId('export-button');
  await expect(button).toBeDisabled();
  await expect(button).toHaveAttribute('title', /Sur «\sToutes\s», l’export lit une seule partition\s: choisissez-en une, puis exportez/);
});
