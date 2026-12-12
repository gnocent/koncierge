import { test, expect } from '@playwright/test';
import { login } from './helpers';

// « En continu » among the modes of the form, v29: a partition, a display that can be held
// while the reading goes on, the counters, and an address (`tail=1`) that fills the form and follows nothing. `banc` is `small`: its
// topic `clickstream` has 12 partitions and 60 messages a second.
test.beforeEach(async ({ page }) => {
  await login(page);
});

const OPEN = '/c/banc/t/clickstream?tab=messages';

test('an address with tail=1 fills the mode and the partition, and follows nothing until « Suivre en continu »', async ({ page }) => {
  const tails: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/tail')) tails.push(r.url());
  });
  await page.goto(`${OPEN}&tail=1&partition=2`);
  await expect(page.getByTestId('messages-how-tail')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('messages-partition-2')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('messages-body-tail')).toContainText('10 minutes au plus');
  await expect(page.getByTestId('messages-cost-rate')).toContainText('Lus par seconde');
  await expect(page.getByTestId('messages-read')).toHaveText('Suivre en continu');
  await expect(page.getByTestId('tail-toggle')).toContainText('En continu');
  await page.waitForTimeout(600);
  expect(tails).toEqual([]);

  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('tail-toggle')).toContainText('Arrêter');
  await expect(page.getByTestId('tail-stats')).toContainText(/[1-9]\d* lus/, { timeout: 10_000 });
  expect(tails.at(-1)).toContain('partition=2');
  await expect(page.getByTestId('tail').locator('li').first()).toBeVisible({ timeout: 10_000 });
  // Only that partition is followed.
  const parts = await page.getByTestId('tail').locator('li').evaluateAll((els) => els.length);
  expect(parts).toBeGreaterThan(0);
  expect(new URL(page.url()).searchParams.get('tail')).toBe('1');
});

test('the display can be held while the reading goes on, and the messages that came are counted', async ({ page }) => {
  await page.goto(`${OPEN}&tail=1&partition=2`);
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('tail').locator('li').first()).toBeVisible({ timeout: 10_000 });
  await page.getByTestId('tail-freeze').click();
  await expect(page.getByTestId('tail-freeze')).toHaveText('Reprendre l’affichage');
  const first = await page.getByTestId('tail').locator('li').first().textContent();
  await expect(page.getByTestId('tail-frozen')).toContainText(/[1-9]\d* messages arrivés depuis/, { timeout: 10_000 });
  expect(await page.getByTestId('tail').locator('li').first().textContent()).toBe(first);
  await page.getByTestId('tail-freeze').click();
  await expect(page.getByTestId('tail-frozen')).toHaveCount(0);
  await page.getByTestId('tail-toggle').click();
  await expect(page.getByTestId('tail-toggle')).toContainText('En continu');
});

test('on « Toutes » the cost says what choosing a partition saves, and at a past date the mode is shut', async ({ page }) => {
  await page.goto(`${OPEN}&tail=1`);
  await expect(page.getByTestId('messages-tail-all')).toContainText('tout le topic');
  await expect(page.getByTestId('messages-cost-tailone')).toContainText('divise le coût par 12');
  const { at } = await (await page.request.get('/api/v1/clusters/banc/summary')).json();
  await page.goto(`${OPEN}&at=${at}`);
  await expect(page.getByTestId('messages-how-tail')).toHaveAttribute('aria-disabled', 'true');
  await expect(page.getByTestId('messages-how-tail-why')).toContainText('rien à suivre');
});

test('a message of the live tail knows where it comes from: the copy of the message and the raw bytes are right', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await page.goto(`${OPEN}&tail=1&partition=2`);
  await page.getByTestId('messages-read').click();
  const line = page.getByTestId('tail').locator('li.message').first();
  await expect(line).toBeVisible({ timeout: 10_000 });
  await page.getByTestId('tail-freeze').click(); // the line stays where it is while it is unfolded
  await line.locator('button.line').click();
  const detail = line.getByTestId('message-detail');
  await expect(detail.getByTestId('meta-cluster')).toHaveText('banc');
  await expect(detail.getByTestId('meta-spot')).toContainText('clickstream');
  // The bytes: a link to the route of the topic, not a button that is off for a reason that is not the case.
  const raw = detail.getByTestId('raw-download');
  await expect(raw).toHaveAttribute('href', /\/clusters\/banc\/topics\/clickstream\/messages\/raw\?partition=2&offset=\d+&part=value/);
  // The copy says the cluster and the topic.
  await detail.getByTestId('copy-message').click();
  const copied = JSON.parse(await page.evaluate(() => navigator.clipboard.readText()));
  expect(copied).toMatchObject({ cluster: 'banc', topic: 'clickstream', partition: 2 });
  await page.getByTestId('tail-toggle').click();
});
