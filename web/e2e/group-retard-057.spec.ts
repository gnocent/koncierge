import { expect, test } from '@playwright/test';
import { login } from './helpers';
import { groupUrl } from './conso-helpers';

// 0.57, Retard of a group: the radiography ranks the axes the partitions can be read by, and the map opens on the most telling one.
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

test('Carte: opens grouped by the machine, the radiography ranks that axis first, and the map changes its grouping', async ({ page }) => {
  test.setTimeout(720_000);
  await waitForLag(page);
  await page.goto(groupUrl('lente', GROUP, 'topics'));
  await expect(page.getByTestId('group-radiography')).toBeVisible({ timeout: 60_000 });
  // The radiography: the machine heads the axes, and its sentence names it.
  await expect(page.getByTestId('group-radiography-axis').first()).toHaveAttribute('data-axis', 'host');
  await expect(page.getByTestId('group-radiography-sentence')).toBeVisible();
  // The map opens by that axis with no `by` in the address.
  expect(new URL(page.url()).searchParams.get('by')).toBeNull();
  await expect(page.getByTestId('group-by-host')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('group-axis-map')).toBeVisible();
  const hosts = await page.getByTestId('group-axis-map-block').count();
  expect(hosts).toBe(4);

  // Another grouping: the address follows and the blocks are those of the axis.
  const blocksOf = async (by: string) => {
    await page.getByTestId(`group-by-${by}`).click();
    await expect(page).toHaveURL(new RegExp(`by=${by}`));
    await expect(page.getByTestId(`group-by-${by}`)).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('group-axis-map-block').first()).toBeVisible();
    return page.getByTestId('group-axis-map-block').evaluateAll((els) => els.map((e) => e.getAttribute('data-value')));
  };
  const racks = await blocksOf('client_rack');
  expect(racks.length).toBeGreaterThan(0);
  const brokers = await blocksOf('broker');
  expect(brokers.length).toBeGreaterThan(1);
  const topics = await blocksOf('topic');
  expect(topics).toEqual(['shipments.tracking-events.v1']);
});

test('Trajectoire: rates, lag, age, projection and the heat map by axis', async ({ page }) => {
  test.setTimeout(720_000);
  await waitForLag(page);
  await page.goto(groupUrl('lente', GROUP, 'topics', { sub: 'trajectory' }));
  await expect(page.getByTestId('group-trajectory')).toBeVisible({ timeout: 60_000 });
  await expect(page.getByTestId('group-trajectory-rates')).toBeVisible();
  await expect(page.getByTestId('group-trajectory-lag')).toBeVisible();
  await expect(page.getByTestId('group-trajectory-projection')).toBeVisible();
  // The age of the oldest message not read is the line of the second scale of the same drawing.
  await expect(page.getByTestId('group-trajectory').getByText(/^(âge|age) /)).toBeVisible();
  // The heat map: a row for each value of the axis (here the machines).
  await expect(page.getByTestId('group-trajectory-heat')).toBeVisible();
  await expect(page.getByTestId('group-trajectory-heat-group').first()).toBeVisible();
  await page.goto(groupUrl('lente', GROUP, 'topics', { sub: 'trajectory', by: 'broker' }));
  await expect(page.getByTestId('group-trajectory-heat-group').first()).toBeVisible();
});

test('a group with no lag names no axis', async ({ page }) => {
  await page.goto(groupUrl('demo', 'billing', 'topics'));
  await expect(page.getByTestId('group-axis-map')).toBeVisible({ timeout: 60_000 });
  await expect(page.getByTestId('group-radiography-excess')).toHaveCount(0);
  // No lag to localise: the radiography may state what the members share (here one machine), never a lead for the lag.
  await expect(page.getByTestId('group-radiography-sentence')).toBeVisible();
  await expect(page.getByTestId('group-radiography-sentence')).not.toContainText(/piste à suivre|lead to follow/);
});
