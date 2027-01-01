import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The progress of a reading and its stop, seen for real: nothing is intercepted. `lent` is `small`
// whose simulated brokers take 150 ms for each fetch of 500 records, so that a reading of every partition with a filter that finds little
// lasts seconds. The chain is the screen, the server (its counters by partition, its stop) and the page that the stop gives back.
test.beforeEach(async ({ page }) => {
  await login(page);
});

test('a slow reading shows its progress by partition as it goes, and « Arrêter et garder » gives back what it found', async ({ page }) => {
  const from = Date.now() - 3_600_000;
  // The key k-999 is one message in a thousand: the reading finds a few a second and does not reach its 100 for some seconds.
  await page.goto(`/c/lent/t/clickstream?tab=messages&partition=all&from=${from}&key=k-999`);
  const progress: string[] = [];
  page.on('request', (r) => r.url().includes('/messages/progress?') && progress.push(r.url()));
  const stops: string[] = [];
  page.on('response', (r) => r.request().method() === 'DELETE' && r.url().includes('/messages/running/') && stops.push(`${r.status()} ${r.url()}`));
  await page.getByTestId('messages-read').click();

  // Past the first moments, the progress is asked and shown.
  await expect(page.getByTestId('messages-running')).toBeVisible({ timeout: 10_000 });
  const scanned = async () => Number((await page.getByTestId('messages-run-scanned').innerText()).replace(/\s/g, '').match(/(\d+)parcourus/)?.[1] ?? 0);
  await expect.poll(scanned, { timeout: 10_000 }).toBeGreaterThan(0);
  const first = await scanned();
  // It moves: what is counted grows while the reading goes on.
  await expect.poll(scanned, { timeout: 10_000 }).toBeGreaterThan(first);
  // Every partition has its column, which says what it went through and what it kept.
  const lanes = page.getByTestId('messages-lanes').locator('.lane');
  await expect(lanes).toHaveCount(12);
  await expect(lanes.first()).toHaveAttribute('title', /p0\s: .*\d.* parcourus, .*\d.* gardés/, { timeout: 10_000 });
  expect(progress.length).toBeGreaterThan(1);

  // Something has been found: the stop keeps it.
  const kept = page.getByTestId('messages-run-kept');
  await expect(kept).toContainText(/^[1-9]\d* /, { timeout: 10_000 });
  const said = Number((await kept.innerText()).match(/^\d+/)![0]);
  await expect(page.getByTestId('messages-stop')).toHaveText('Arrêter et garder');
  await page.getByTestId('messages-stop').click();

  // The request that was running gives its page, told as stopped by the person, with the messages it had found.
  await expect(page.getByTestId('messages-top')).toContainText('arrêtée par vous');
  await expect(page.getByTestId('messages-running')).toHaveCount(0);
  const found = Number((await page.getByTestId('messages-status').innerText()).match(/^\d+/)?.[0]);
  expect(found).toBeGreaterThanOrEqual(said);
  expect(found).toBeLessThan(100);
  const keys = await page.locator('[data-testid^="message-row-"] .key').allTextContents();
  expect(keys.length).toBeGreaterThan(0);
  for (const key of keys) expect(key).toContain('k-999');
  expect(stops).toEqual([expect.stringMatching(/^204 .*\/messages\/running\//)]);
});
