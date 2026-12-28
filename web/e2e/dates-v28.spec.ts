import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { timeline } from './frame-helpers';

// The zone of the dates and the live tail (v28, lot 6 bis, C22.1, T19.3, T11.35). The browser is in Paris: the offset is
// UTC+02:00 in summer, UTC+01:00 in winter, and the night of 29 March 2026 the clock skips 02:00 to 03:00.
test.use({ timezoneId: 'Europe/Paris' });

const GAP = '2026-03-29T02:30';
const AFTER = '2026-03-29T03:30';

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the band of time says the offset of its date beside the field, and the zone in a bubble', async ({ page }) => {
  const winter = Date.UTC(2026, 0, 15, 12);
  const summer = Date.UTC(2026, 6, 15, 12);
  await page.goto(`/c/atelier/org?at=${winter}`);
  await timeline(page);
  const zone = page.getByTestId('band-zone');
  await expect(zone).toHaveText('UTC+01:00');
  await page.goto(`/c/atelier/org?at=${summer}`);
  await timeline(page);
  await expect(zone).toHaveText('UTC+02:00');
  await zone.hover();
  await expect(page.getByRole('tooltip')).toContainText('Europe/Paris');
});

test('a missing hour is said in the page, on the band and on the comparison, not in a tooltip alone', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  const at = Date.UTC(2026, 2, 28, 12);
  await page.goto(`/c/atelier/org?at=${at}`);
  await timeline(page);
  const field = page.getByTestId('time-band').locator('input[type="datetime-local"]');
  const controls = page.getByTestId('time-band').locator('.row.controls');
  await expect(page.getByTestId('band-gap')).toHaveCount(0);
  const bar = await controls.boundingBox();
  await field.fill(GAP);
  await expect(page.getByTestId('band-gap')).toContainText('Cette heure n’existe pas');
  // The note is under the bar, which stays as it was: one line, at the same height, and the note below it.
  const withNote = await controls.boundingBox();
  const note = await page.getByTestId('band-gap').boundingBox();
  expect(withNote!.height).toBe(bar!.height);
  expect(note!.y).toBeGreaterThanOrEqual(withNote!.y + withNote!.height - 1);
  // One line: the centres of its controls are at the same height (they differ in size, not in line).
  const centres = await controls.locator('input, button').evaluateAll((els) => els.map((e) => e.getBoundingClientRect().top + e.getBoundingClientRect().height / 2));
  expect(Math.max(...centres) - Math.min(...centres)).toBeLessThan(6);
  await field.fill(AFTER);
  await expect(page.getByTestId('band-gap')).toHaveCount(0);

  const [from, to] = [Date.UTC(2026, 2, 28, 12), Date.UTC(2026, 2, 30, 12)];
  await page.goto(`/c/demo/compare?from=${from}&to=${to}`);
  await expect(page.getByTestId('compare-gap')).toHaveCount(0);
  await page.getByTestId('compare-dates-open').click();
  await page.getByTestId('compare-from').fill(GAP);
  await expect(page.getByTestId('compare-gap')).toContainText('Cette heure n’existe pas');
  await page.getByTestId('compare-from').fill(AFTER);
  await expect(page.getByTestId('compare-gap')).toHaveCount(0);
});

test('the live tail says that it is connecting until the server opens the stream, and a click then stops it', async ({ page }) => {
  // The stream is held back: the connection is being made.
  let release: () => void = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  let opened = 0;
  await page.route('**/api/v1/clusters/banc/topics/clickstream/tail*', async (route) => {
    opened++;
    await held;
    await route.continue().catch(() => {});
  });
  await page.goto('/c/banc/t/clickstream?tab=messages&tail=1');
  const go = page.getByTestId('messages-read');
  const verdict = page.getByRole('group', { name: 'Verdict' });
  await go.click();
  await expect(verdict).toContainText('Connexion…');
  await expect(verdict).not.toContainText('En continu');
  // A click while it connects stops it: nothing was opened, the button offers to read again.
  await expect(go).toContainText('Arrêter');
  await go.click();
  await expect(go).toContainText('Lire');
  await expect(verdict).toContainText('Suivi arrêté');
  expect(opened).toBeGreaterThan(0);
  release();
});

test('once the server has opened the stream the screen says it is live, and the button says Stop', async ({ page }) => {
  let release: () => void = () => {};
  const held = new Promise<void>((resolve) => (release = resolve));
  await page.route('**/api/v1/clusters/banc/topics/clickstream/tail*', async (route) => {
    await held;
    await route.continue();
  });
  await page.goto('/c/banc/t/clickstream?tab=messages&tail=1');
  const go = page.getByTestId('messages-read');
  const verdict = page.getByRole('group', { name: 'Verdict' });
  await go.click();
  await expect(verdict).toContainText('Connexion…');
  release();
  await expect(verdict).toContainText('En continu');
  await expect(go).toContainText('Arrêter');
  await expect(page.getByTestId('tail').locator('[data-testid^="message-row-"]').first()).toBeVisible({ timeout: 10_000 });
  await go.click();
  await expect(go).toContainText('Lire');
});
