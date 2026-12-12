import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { streamUrl } from './conso-helpers';

// Lot E4, step 34: the machines of `orders-enricher` of the preset streams33 (figure 2b): one row by instance of the last pass, a bar of
// what it reads, its threads on a click. No wait on the clock: the counts are those of the band above, read from the same page.

test('the machines open under the band, one row by instance, each with its bar and its threads', async ({ page }) => {
  await login(page);
  await page.goto(streamUrl('streams33', 'orders-enricher', 'members'));
  const band = page.getByTestId('stream-band-count');
  await expect(band).toBeVisible({ timeout: 120000 });
  const n = Number(((await band.textContent()) ?? '').match(/^(\d+)/)?.[1]);
  expect(n).toBeGreaterThan(0);
  await expect(page.getByTestId('stream-instances')).toHaveCount(0);
  await page.getByTestId('stream-band-toggle').click();
  await expect(page.getByTestId('stream-instances')).toBeVisible();
  if (n <= 12) {
    const rows = page.getByTestId('stream-instance');
    await expect(rows).toHaveCount(n);
    await expect(rows.first().getByTestId('stream-instance-reads')).toContainText(/\d+ partitions? lues?, \d+ de repartition/);
    const w = await rows.first().getByTestId('stream-bar-read').getAttribute('width');
    expect(Number(w)).toBeGreaterThan(0);
    await expect(page.getByTestId('stream-threads')).toHaveCount(0);
    await rows.first().getByTestId('stream-instance-toggle').click();
    await expect(page.getByTestId('stream-threads')).toBeVisible();
  } else {
    await expect(page.getByTestId('stream-silhouettes')).toBeVisible();
    await expect(page.getByTestId('stream-silhouette')).toHaveCount(8);
  }
  await page.getByTestId('stream-band-toggle').click();
  await expect(page.getByTestId('stream-instances')).toHaveCount(0);
});

// Step 34b: after a departure, what each machine received is hatched and the absent one says what it carried. The history of the
// preset may show no departure: the spec then asserts only that nothing is drawn (no invention).
test('after a departure the bars say what was received and the absent machine what it carried', async ({ page }) => {
  await login(page);
  await page.goto(streamUrl('streams33', 'orders-enricher', 'members'));
  await expect(page.getByTestId('stream-band-count')).toBeVisible({ timeout: 120000 });
  await page.getByTestId('stream-band-toggle').click();
  await expect(page.getByTestId('stream-instances')).toBeVisible();
  const carried = page.getByTestId('stream-instance-carried');
  if ((await carried.count()) > 0) {
    await expect(carried.first()).toContainText(/partie entre .* ; elle portait \d+ \+ \d+ partitions/);
    await expect(page.getByTestId('stream-bar-received').first()).toBeVisible();
  } else {
    await expect(page.getByTestId('stream-bar-received')).toHaveCount(0);
  }
});

// Step 34c: the state "Date passée" of figure 2c: the instances of a past date, and the written reason why nothing is judged.
test('at a past date the machines of that date are drawn with the reason that nothing is judged', async ({ page }) => {
  await login(page);
  // the cluster replays its own clock: the live answer says it
  const live = await (await page.request.get('/api/v1/clusters/streams33/streams')).json();
  const at = live.at - 2 * 60_000;
  await page.goto(streamUrl('streams33', 'orders-enricher', 'members', { at: String(at) }));
  await page.getByTestId('stream-band-toggle').click({ timeout: 120000 });
  await expect(page.getByTestId('stream-instances')).toBeVisible({ timeout: 120000 });
  await expect(page.getByTestId('stream-past')).toContainText('Non jugé à une date passée');
  await expect(page.getByTestId('stream-no-habit')).toHaveCount(0);
  await expect(page.getByTestId('stream-instance-absent')).toHaveCount(0);
});
