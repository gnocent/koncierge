import { expect, test, type Page } from '@playwright/test';
import { login } from './helpers';
import { writesCase, type Case } from './writes-cases';

// The first paragraph of « Que faire ? » of a topic when writes are slow (step 16b of 0.61). The route `writes` is replaced by the answers of
// `writesCase`, on the cluster `agents`; the topic is clickstream (12 partitions, 3 copies each).
async function open(page: Page, kind: Case, extra = '') {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.route('**/api/v1/clusters/agents/writes*', (route) => route.fulfill({ json: writesCase(kind, Date.now()) }));
  const read = page.waitForResponse('**/api/v1/clusters/agents/writes*');
  await page.goto(`/c/agents/t/clickstream${extra}`);
  await read;
  await expect(page.getByRole('complementary', { name: 'Colonne de droite' }).getByRole('heading', { name: 'clickstream' })).toBeVisible();
}

test.describe('the slow writes in « Que faire ? » of a topic', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('a broker named: the topic waits for it, with the way to its Health', async ({ page }) => {
    await open(page, 'slow');
    const line = page.getByTestId('topic-writes-slow');
    await expect(line).toContainText(/Écrire ici attend broker\s5\sdepuis\s\d\d:\d\d\s:\s\d+\spartitions?\ssur\s12\sy\s(a|ont)\sune\scopie\./);
    await expect(page.getByRole('listitem').filter({ has: line }).getByRole('link')).toHaveAttribute('href', /\/c\/agents\/b\/5\?.*tab=health.*by=write|\/c\/agents\/b\/5\?.*by=write.*tab=health/);
  });

  test('no broker named: the slow brokers that lead partitions of the topic, with the way to the map', async ({ page }) => {
    await open(page, 'unnamed');
    const line = page.getByTestId('topic-writes-slow');
    await expect(line).toContainText(/Écrire ici passe par\s\d+\sbrokers\slents\sdepuis\s\d\d:\d\d\s:\s\d+\spartitions?\ssur\s12\sy\ssont?\sécrites?\./);
    await expect(page.getByRole('listitem').filter({ has: line }).getByRole('link')).toHaveAttribute('href', /by=write/);
  });

  test('writes that are fine: nothing is said', async ({ page }) => {
    await open(page, 'calm');
    await expect(page.getByTestId('topic-writes-slow')).toHaveCount(0);
  });
});
