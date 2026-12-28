import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// Alerts › Channels (0.59). `serve.sh` has no channel: the empty screen is read as it is, a channel down is posed.
const CHANNELS = '/c/banc/alerts?view=channels';

async function pose(page: Page) {
  await page.route('**/api/v1/alerts?*', async (route) => {
    if (route.request().method() !== 'GET') return route.fallback();
    const hook = { channel: 'webhook', kind: 'webhook', destination: 'itsm.exemple.local', min_severity: 'warn', reminder_ms: 0, type: 'generic', max_per_hour: 0, header_names: [] };
    await route.fulfill({ json: { items: [], silences: [], channels: ['webhook'], min_duration_ms: 120_000, public_url: '', channel_settings: [hook] } });
  });
  const failing = { since: Date.now() - 600_000, reason: 'timeout', tries: 2, max: 5 };
  await page.route('**/api/v1/messages/outgoing*', (route) => route.fulfill({ json: { channels: [{ id: 'webhook', kind: 'webhook', sent: 0, held: 0, days: [], state: 'failing', failing }], mails: [], reserved: false } }));
}

test.beforeEach(async ({ page }) => {
  test.setTimeout(120_000);
  await login(page);
});

test('without a channel the screen says it and offers no trial', async ({ page }) => {
  await page.goto(CHANNELS);
  await expect(page.getByTestId('alert-channels-none')).toBeVisible({ timeout: 45_000 });
  await expect(page.getByTestId('channel-try')).toHaveCount(0);
});

test('a channel down says why, a trial answers, and the column leads to what was sent', async ({ page }) => {
  await pose(page);
  await page.route('**/api/v1/alerts/channels/test', (route) => route.fulfill({ json: { ok: false, duration_ms: 15000, reason: 'timeout' } }));
  await page.goto(CHANNELS);
  await expect(page.getByTestId('channels-drawing').getByTestId('channel-failing')).toContainText('délai dépassé', { timeout: 45_000 });
  await page.getByTestId('channel-try').click();
  await expect(page.getByTestId('channel-result')).toHaveAttribute('data-ok', 'false');
  await page.getByTestId('channel-sent').click();
  await expect(page).toHaveURL(/\/courriers\?.*ch=webhook/);
});
