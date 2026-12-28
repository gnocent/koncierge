import { expect, test } from '@playwright/test';
import { login } from './helpers';
import { groupUrl } from './conso-helpers';

// Retard of a group (0.57, redrawn in 0.59): the row of axes says which explains the lag, and the drawing opens on it.
// `lente` plays the Paris cluster of the video: eta-predictor-consumer (8 members, 4 machines) reads half as fast on its machine 0 for
// its last 3 hours, so the lag sits on the partitions of one machine, which also share their rack with another machine.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const GROUP = 'eta-predictor-consumer';

// The replay of 15 days takes minutes on this machine: the lag of the group is there once it has caught up with the present and the slow machine has read half as fast for 3 hours.
async function waitForLag(page: import('@playwright/test').Page) {
  await expect
    .poll(async () => (await (await page.request.get(`/api/v1/clusters/lente/groups/${GROUP}`)).json()).summary?.lag ?? 0, { timeout: 600_000, intervals: [5_000] })
    .toBeGreaterThan(5000);
}

const values = (page: import('@playwright/test').Page) => page.getByTestId('group-lag-value');
const lines = (page: import('@playwright/test').Page) => page.getByTestId('group-lag-line');

test('the drawing opens grouped by the machine, the axis that explains the lag, and changes its grouping', async ({ page }) => {
  test.setTimeout(720_000);
  await waitForLag(page);
  await page.goto(groupUrl('lente', GROUP, 'topics'));
  // The machine is chosen with no `by` in the address, and says how many of its values are late.
  await expect(page.getByTestId('group-by-host')).toHaveAttribute('aria-pressed', 'true', { timeout: 60_000 });
  expect(new URL(page.url()).searchParams.get('by')).toBeNull();
  await expect(page.getByTestId('group-by-host')).toContainText('1 sur 4');
  await expect(values(page)).toHaveCount(4);
  await expect(page.locator('[data-testid="group-lag-value"][data-red]')).toHaveCount(1);

  // Another grouping: the address follows, each axis says its late values, and the boxes are those of the axis.
  const valuesOf = async (by: string) => {
    await expect(page.getByTestId(`group-by-${by}`)).toContainText(/\d+ sur \d+/);
    await page.getByTestId(`group-by-${by}`).click();
    await expect(page).toHaveURL(new RegExp(`by=${by}`));
    await expect(page.getByTestId(`group-by-${by}`)).toHaveAttribute('aria-pressed', 'true');
    await expect(values(page).first()).toBeVisible();
    return values(page).evaluateAll((els) => els.map((e) => e.getAttribute('data-key')));
  };
  expect((await valuesOf('client_rack')).length).toBeGreaterThan(0);
  expect((await valuesOf('broker')).length).toBeGreaterThan(1);
  // One topic read: nothing to compare, and every line is of it.
  await expect(page.getByTestId('group-by-topic')).toBeDisabled();
  expect(await lines(page).evaluateAll((els) => [...new Set(els.map((e) => e.getAttribute('data-topic')))])).toEqual(['shipments.tracking-events.v1']);
});

test('rates, lag, age, projection and the day of each partition by axis', async ({ page }) => {
  test.setTimeout(720_000);
  await waitForLag(page);
  // Rates, lag and age over the period are those of the Activity.
  await page.goto(groupUrl('lente', GROUP, 'flow'));
  await expect(page.getByTestId('group-activity')).toBeVisible({ timeout: 60_000 });
  await expect(page.getByTestId('group-top-share')).toContainText('msg/s');
  await expect(page.getByTestId('group-top-age')).toContainText(/\d+ (s|min|h|j)/);
  await expect(page.getByTestId('group-lag')).toContainText(/\d/);
  // On the Lag tab: the age of each late partition in the drawing, and the projection in the figures.
  await page.goto(groupUrl('lente', GROUP, 'topics'));
  await expect(page.locator('[data-testid="group-lag-line"][data-state="late"]').first()).toContainText(/\d+ (s|min|h|j)/, { timeout: 60_000 });
  await expect(page.getByTestId('group-lag-catch')).toBeVisible();
  // The day of each partition, under the values of the axis: the machines, then the brokers.
  await page.goto(groupUrl('lente', GROUP, 'topics', { form: 'table' }));
  await expect(page.getByTestId('lag-table-subtotal')).toHaveCount(4, { timeout: 60_000 });
  await expect(page.getByTestId('group-lag-row').first().locator('td[data-col="day"] svg')).toBeVisible({ timeout: 60_000 });
  await page.goto(groupUrl('lente', GROUP, 'topics', { form: 'table', by: 'broker' }));
  await expect(page.getByTestId('lag-table-subtotal').first()).toBeVisible({ timeout: 60_000 });
});

test('a group with no lag names no axis', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing', 'topics'));
  await expect(lines(page).first()).toBeVisible({ timeout: 60_000 });
  // No axis says late values, none is red, and no sentence gives a lead for a lag that is not there.
  for (const chip of await page.locator('[data-testid^="group-by-"]:not([data-testid="group-by-line"])').all()) await expect(chip).not.toContainText(/ sur /);
  await expect(page.locator('[data-testid="group-lag-value"][data-red]')).toHaveCount(0);
  await expect(page.getByTestId('group-lag-card')).not.toContainText(/piste à suivre|lead to follow/);
});
