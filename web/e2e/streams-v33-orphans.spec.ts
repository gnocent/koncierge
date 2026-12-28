import { test, expect } from '@playwright/test';
import { login } from './helpers';

// Lot E4, step 39c (figures 5b and 5c): the orphan internal topics, on the real answer of the preset streams33 (nothing of it is written by hand). The
// preset replays 72 hours: that is less than 7 days of readings, so the list must say that it cannot judge and how many days there are, and list no
// topic; the judged states (the shelf, "none") and the partial reading are proved in Go on fixed dates, no cluster of serve.sh produces them.

type Orphans = { judged: boolean; reason: string | null; history_days: number; items: { topic: string }[] } | null;

test('with less than 7 days of readings the list says how many there are and names no orphan', async ({ page }) => {
  test.setTimeout(240_000);
  await login(page);
  let orphans: Orphans = null;
  await expect
    .poll(
      async () => {
        orphans = (await (await page.request.get('/api/v1/clusters/streams33/streams')).json()).orphans;
        return orphans !== null;
      },
      { timeout: 120000 },
    )
    .toBe(true);
  expect(orphans!.judged).toBe(false);
  expect(orphans!.reason).toBe('short_history');
  expect(orphans!.items).toHaveLength(0);

  await page.goto('/c/streams33/streams?lu=orphans');
  await expect(page.getByTestId('stream-row').first()).toBeVisible({ timeout: 120000 });
  const say = page.getByTestId('streams-orphans-unjudged');
  await expect(say).toBeVisible({ timeout: 60000 });
  await expect(say).toHaveText(`Il faut 7 jours de relevés ; il y en a ${orphans!.history_days}.`);
  await expect(say).toHaveAttribute('data-reason', 'short_history');
  await expect(page.getByTestId('streams-orphan')).toHaveCount(0);
  await expect(page.getByTestId('streams-orphans-none')).toHaveCount(0);
  // Nothing here deletes: no "Préparer" button.
  await expect(page.getByRole('button', { name: /Préparer/ })).toHaveCount(0);
});
