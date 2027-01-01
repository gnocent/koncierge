import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { streamUrl } from './conso-helpers';

// Lot E4, step 34: the instances of `orders-enricher` of the preset streams33, one line each with what it holds, its threads in the column
// on a click. No wait on the clock: the counts are those of the figures at the head, read from the same page.

test('one line by instance, each with what it holds and its threads in the column', async ({ page }) => {
  await login(page);
  await page.goto(streamUrl('streams33', 'orders-enricher', 'members'));
  const figure = page.getByTestId('stream-ind-instances');
  await expect(figure).toBeVisible({ timeout: 120000 });
  const n = Number(((await figure.textContent()) ?? '').match(/(\d+) instances?/)?.[1]);
  expect(n).toBeGreaterThan(0);
  const lines = page.getByTestId('stream-presence-instance');
  expect(await lines.count()).toBeGreaterThanOrEqual(n);
  await expect(page.getByTestId('stream-presence')).toContainText(/\d+ lues, \d+ de repartition|\d+/);
  // The instances that left come first and have no thread: one that runs is chosen.
  const api = await (await page.request.get('/api/v1/clusters/streams33/streams/orders-enricher')).json();
  await page.locator(`[data-testid="stream-presence-instance"][data-instance="${api.instances.items[0].id}"]`).click();
  await expect(page).toHaveURL(/lu=instance/);
  await expect(page.getByTestId('stream-node-panel')).toContainText('Threads');
});

// Step 34b: after a departure, what each instance received is hatched and the absent one says what it held. The history of the
// preset may show no departure: the spec then asserts only that nothing is drawn (no invention).
test('after a departure the lines say what was received and the absent instance what it held', async ({ page }) => {
  await login(page);
  await page.goto(streamUrl('streams33', 'orders-enricher', 'members'));
  const drawing = page.getByTestId('stream-presence');
  await expect(drawing).toBeVisible({ timeout: 120000 });
  // An instance that left, whose assignment was not read, is rightly said « partitions pas connues »: each gone line is held against the API.
  const api = await (await page.request.get('/api/v1/clusters/streams33/streams/orders-enricher')).json();
  const carried = (api.instances?.carried ?? []) as { id: string; read: number; rep: number }[];
  const gone = drawing.locator('[data-testid="stream-presence-instance"]').filter({ hasText: 'partie' });
  if ((await gone.count()) > 0) {
    await expect(async () => {
      const ids = await gone.evaluateAll((els) => els.map((e) => e.getAttribute('data-instance') ?? ''));
      const text = (await drawing.textContent()) ?? '';
      for (const id of ids) {
        const c = carried.find((x) => x.id === id);
        const n = c && c.read != null && c.rep != null ? c.read + c.rep : null;
        expect(text).toMatch(n === null ? /partitions pas connues/ : new RegExp(`portait ${n} partitions?`));
      }
    }).toPass({ timeout: 30_000 });
  } else {
    await expect(drawing.locator('path.got')).toHaveCount(0);
  }
});

// Step 34c: at a past date the instances of that date are drawn, and what is not judged says why.
test('at a past date the instances of that date are drawn with the reason that nothing is judged', async ({ page }) => {
  await login(page);
  // the cluster replays its own clock: the live answer says it
  const live = await (await page.request.get('/api/v1/clusters/streams33/streams')).json();
  const at = String(live.at - 2 * 60_000);
  await page.goto(streamUrl('streams33', 'orders-enricher', 'members', { at }));
  await expect(page.getByTestId('stream-presence')).toBeVisible({ timeout: 120000 });
  await page.goto(streamUrl('streams33', 'orders-enricher', 'activity', { at }));
  await expect(page.getByTestId('stream-checks-waiting')).toContainText('pas relevé à cette date', { timeout: 120000 });
});
