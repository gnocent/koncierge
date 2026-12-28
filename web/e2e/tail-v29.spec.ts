import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { openPiece } from './messages-ask';

// « En continu » among the modes of the form, v29: a partition, a display that can be held
// while the reading goes on, the counters, and an address (`tail=1`) that fills the form and follows nothing. `banc` is `small`: its
// topic `clickstream` has 12 partitions and 60 messages a second.
test.beforeEach(async ({ page }) => {
  await login(page);
});

const OPEN = '/c/banc/t/clickstream?tab=messages';

test('an address with tail=1 fills the mode and the partition, and follows nothing until « Lire »', async ({ page }) => {
  const tails: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/tail')) tails.push(r.url());
  });
  await page.goto(`${OPEN}&tail=1&partition=2`);
  await expect(page.getByTestId('messages-say-what')).toContainText('en continu');
  await expect(page.getByTestId('messages-say-what')).toContainText('10 min au plus');
  await expect(page.getByTestId('messages-say-partitions')).toContainText(/p2\s*12 partitions/);
  await expect(page.getByTestId('messages-cost')).toHaveAttribute('title', /Lus par seconde/);
  await expect((await openPiece(page, 'what')).getByTestId('messages-how-tail')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('messages-read')).toHaveText('Lire');
  await page.waitForTimeout(600);
  expect(tails).toEqual([]);

  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('messages-read')).toHaveText('Arrêter');
  await expect(page.getByTestId('tail-stats')).toContainText(/[1-9]\d*/, { timeout: 10_000 });
  await expect(page.getByTestId('tail-stats')).toContainText('messages lus');
  expect(tails.at(-1)).toContain('partition=2');
  const rows = page.getByTestId('tail').locator('[data-testid^="message-row-"]');
  await expect(rows.first()).toBeVisible({ timeout: 10_000 });
  // Only that partition is followed.
  await expect(page.getByTestId('tail').locator('[data-testid^="message-row-"]:not([data-testid^="message-row-2-"])')).toHaveCount(0);
  expect(new URL(page.url()).searchParams.get('tail')).toBe('1');
});

test('the display can be held while the reading goes on, and the messages that came are counted', async ({ page }) => {
  await page.goto(`${OPEN}&tail=1&partition=2`);
  await page.getByTestId('messages-read').click();
  const rows = page.getByTestId('tail').locator('[data-testid^="message-row-"]');
  await expect(rows.first()).toBeVisible({ timeout: 10_000 });
  await page.getByTestId('tail-freeze').click();
  await expect(page.getByTestId('tail-freeze')).toHaveAttribute('aria-pressed', 'true');
  const first = await rows.first().getAttribute('data-testid');
  const top = page.getByTestId('messages-top');
  await expect(top).toContainText('Affichage figé');
  await expect(top).toContainText(/[1-9]\d* messages arrivés depuis/, { timeout: 10_000 });
  expect(await rows.first().getAttribute('data-testid')).toBe(first);
  await page.getByTestId('tail-freeze').click();
  await expect(top).not.toContainText('messages arrivés depuis');
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('messages-read')).toHaveText('Lire');
  await expect(top).toContainText('Suivi arrêté');
});

test('on « Toutes » the cost says what choosing a partition saves, and at a past date the follow is shut', async ({ page }) => {
  await page.goto(`${OPEN}&tail=1`);
  await expect(page.getByTestId('messages-say-partitions')).toContainText('toutes');
  await expect(page.getByTestId('messages-cost')).toHaveAttribute('title', /Choisir une partition divise le coût par 12/);
  const { at } = await (await page.request.get('/api/v1/clusters/banc/summary')).json();
  await page.goto(`${OPEN}&tail=1&at=${at}`);
  await expect(page.getByTestId('messages-read')).toBeDisabled();
  await expect(page.getByTestId('messages-read')).toHaveAttribute('title', /rien à suivre/);
});

test('a message of the live tail knows where it comes from: the copy of the message and the raw bytes are right', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await page.goto(`${OPEN}&tail=1&partition=2`);
  await page.getByTestId('messages-read').click();
  const row = page.getByTestId('tail').locator('[data-testid^="message-row-"]').first();
  await expect(row).toBeVisible({ timeout: 10_000 });
  await page.getByTestId('tail-freeze').click(); // the row stays where it is while it is chosen
  await row.click();
  const detail = page.getByTestId('message-detail');
  await expect(detail.getByRole('heading')).toContainText('p2');
  // The bytes: a link to the route of the topic, not a button that is off for a reason that is not the case.
  await detail.getByRole('button', { name: 'Octets' }).click();
  const raw = detail.getByTestId('raw-download');
  await expect(raw).toHaveAttribute('href', /\/clusters\/banc\/topics\/clickstream\/messages\/raw\?partition=2&offset=\d+&part=value/);
  // The copy says the cluster and the topic.
  await detail.getByTestId('copy-menu').click();
  await detail.getByTestId('copy-message').click();
  const copied = JSON.parse(await page.evaluate(() => navigator.clipboard.readText()));
  expect(copied).toMatchObject({ cluster: 'banc', topic: 'clickstream', partition: 2 });
  await page.getByTestId('messages-read').click();
});
