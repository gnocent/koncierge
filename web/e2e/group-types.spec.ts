import { readFileSync } from 'node:fs';
import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { showColumns } from './frame-helpers';
import { openFilters } from './conso-helpers';

// The consumers by type (v17, A6): the cluster `kafka4` has the four types of Kafka 4 (9 classic, 2 consumer, 1 streams, 3 share),
// `banc` classic groups only. The blocks « Type » exist for the types the list has, the column says the type and the
// protocol, a lag that the broker did not give is a dash with its cause.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const LONG = 'logistics-parcel-tracking-enrichment-carrier-customs-status-projector-eu-west-prod-03';

test('the options Type count the types, and the one taken is kept in the address', async ({ page }) => {
  await page.goto('/c/kafka4/org?tab=groups&as=table');
  await showColumns(page, 'org-groups', 'type');
  await openFilters(page);
  const counted = async () => {
    for (const [type, n] of [['classic', 9], ['consumer', 2], ['share', 3], ['streams', 1]] as const) await expect(page.getByTestId(`org-type-${type}`)).toContainText(`(${n})`);
  };
  await counted();
  const table = page.getByTestId('org-groups');
  await expect(table.locator('tbody tr')).toHaveCount(15);

  await page.getByTestId('org-type-share').click();
  await expect(page).toHaveURL(/[?&]type=share/);
  await expect(table.locator('tbody tr')).toHaveCount(3);
  await expect(table.locator('td[data-col="type"]')).toHaveText([/share/, /share/, /share/]);
  // The other types stay counted with their own option off: they are not zero.
  await counted();
  await expect(page.getByTestId('org-type-share-retirer')).toContainText('share');

  // The address holds it: the page read again shows the same.
  await page.reload();
  await expect(page.getByTestId('org-type-share-retirer')).toBeVisible();
  await expect(table.locator('tbody tr')).toHaveCount(3);

  await openFilters(page);
  await page.getByTestId('org-type-streams').click();
  await expect(page).toHaveURL(/[?&]type=streams/);
  await expect(table.locator('tbody tr')).toHaveCount(1);
  await expect(table.locator('tbody tr').first()).toContainText('prod-paiements-ordres-enrichment-app');

  // The token takes it off.
  await page.goto('/c/kafka4/org?tab=groups&as=table&type=consumer');
  await expect(table.locator('tbody tr')).toHaveCount(2);
  await page.getByTestId('org-type-consumer-retirer').click();
  await expect(page).not.toHaveURL(/type=/);
  await expect(table.locator('tbody tr')).toHaveCount(15);
});

test('the filter is in the drawing too, and a link with a type goes straight to it', async ({ page }) => {
  await page.goto('/c/kafka4/org?tab=groups&type=share');
  await expect(page.getByTestId('org-type-share-retirer')).toBeVisible();
  await expect(page.getByTestId('groups-row')).toHaveCount(3);
  await expect(page.locator('[data-testid="groups-row"][aria-label="notifications-mail-dispatch"]')).toBeVisible();
  await expect(page.locator('[data-testid="groups-row"][aria-label="fraud-scorer"]')).toHaveCount(0);
});

test('the column Type follows the name: the type as a badge, the protocol muted beside it, none for streams and for a manual assignment', async ({ page }) => {
  await page.goto('/c/kafka4/org?tab=groups&as=table');
  await showColumns(page, 'org-groups', 'type', 'coordination');
  const table = page.getByTestId('org-groups');
  await expect(table.locator('thead th:visible')).toContainText(['Consumer group', 'Type', 'Coordination']);
  const cell = (name: string) => table.locator('tbody tr', { hasText: name }).locator('td[data-col="type"]');
  await expect(cell('notifications-mail-dispatch').getByTestId('org-group-type')).toHaveAttribute('data-type', 'share');
  await expect(cell('notifications-mail-dispatch').getByTestId('org-group-type-badge')).toHaveText('share');
  await expect(cell('notifications-mail-dispatch').getByTestId('org-group-type-protocol')).toHaveText('simple');
  await expect(cell('inventory-sync').getByTestId('org-group-type')).toHaveAttribute('data-type', 'consumer');
  await expect(cell('inventory-sync').getByTestId('org-group-type-protocol')).toHaveText('uniform');
  await expect(cell('fraud-scorer').getByTestId('org-group-type-protocol')).toHaveText('cooperative-sticky');
  // An application of Kafka Streams from before KIP-1071 is a classic group of the protocol `stream`.
  await expect(cell('legacy-kstreams-reporting-app').getByTestId('org-group-type')).toHaveAttribute('data-type', 'classic');
  await expect(cell('legacy-kstreams-reporting-app').getByTestId('org-group-type-protocol')).toHaveText('stream');
  // No assignor: a streams group, and a group that assigns its partitions itself.
  await expect(cell('prod-paiements-ordres-enrichment-app').getByTestId('org-group-type')).toHaveAttribute('data-type', 'streams');
  await expect(cell('prod-paiements-ordres-enrichment-app').getByTestId('org-group-type-protocol')).toHaveCount(0);
  await expect(cell('flink-commandes-agregation').getByTestId('org-group-type-badge')).toHaveText('classic');
  await expect(cell('flink-commandes-agregation').getByTestId('org-group-type-protocol')).toHaveCount(0);
});

test('a name of 86 characters is written whole in the table, and in its tooltip, and the table stays in the page', async ({ page }) => {
  await page.goto('/c/kafka4/org?tab=groups&as=table');
  await showColumns(page, 'org-groups', 'type');
  const link = page.getByTestId('org-groups').getByRole('link', { name: LONG });
  await expect(link).toBeVisible();
  await expect(link).toHaveAttribute('title', LONG);
  // Whole (0.59): a long name breaks over two lines instead of being cut, within the room of its cell.
  await expect(link).toHaveText(LONG);
  expect(await link.evaluate((el) => el.scrollWidth <= el.parentElement!.clientWidth)).toBe(true);
  // The page does not scroll sideways. The row itself may be taller: the cell of the catch-up (v25) can
  // hold two lines (decision of 22/11).
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test('at 1440 px the table of the consumers does not widen the page: it scrolls in its panel', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/c/kafka4/org?tab=groups&as=table');
  await showColumns(page, 'org-groups', 'type');
  const table = page.getByTestId('org-groups');
  await expect(table.locator('tbody tr')).toHaveCount(15);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  // The last column is not cut off: the panel that holds the table scrolls to it.
  const last = table.locator('th:visible').last();
  await last.scrollIntoViewIfNeeded();
  const [box, view] = [await last.boundingBox(), page.viewportSize()!];
  expect(box!.x + box!.width).toBeLessThanOrEqual(view.width);
});

test('the lag that the broker did not give is a dash with its cause, never 0', async ({ page }) => {
  await page.goto('/c/kafka4/org?tab=groups&as=table&type=share');
  await showColumns(page, 'org-groups', 'type', 'lag_max');
  const row = page.getByTestId('org-groups').locator('tbody tr', { hasText: 'securite-alertes-triage' });
  // The boards of the groups write their dash short (lib/groupSay.ts).
  await expect(row.locator('td[data-col="lag"]')).toHaveText('–');
  await expect(row.locator('td[data-col="lag_max"]')).toHaveText('—');
  await row.locator('td[data-col="lag"]').hover();
  await expect(page.locator('#tip-bubble')).toContainText('Retard non lu : le compte de Koncierge n’a pas le droit Describe sur ce groupe');
  // A share group whose lag was read says it, the one without member as well.
  const read = page.getByTestId('org-groups').locator('tbody tr', { hasText: 'paiements-relances-batch' });
  await expect(read.locator('td[data-col="lag"]')).toHaveText('2 310');
});

test('the sort by type, and the export at the filter, carry the type', async ({ page }) => {
  await page.goto('/c/kafka4/org?tab=groups&as=table');
  await showColumns(page, 'org-groups', 'type');
  const table = page.getByTestId('org-groups');
  await page.getByTestId('sort-type').click();
  await expect(page).toHaveURL(/sort=type/);
  await expect(table.locator('tbody tr').first().locator('td[data-col="type"]')).toContainText('classic');
  await page.getByTestId('sort-type').click();
  await expect(page).toHaveURL(/dir=desc/);
  await expect(table.locator('tbody tr').first().locator('td[data-col="type"]')).toContainText('streams');

  // The file of the list at the filter of the screen: the type is a filter of the file, and a field of each line.
  await page.goto('/c/kafka4/org?tab=groups&as=table&type=share');
  await showColumns(page, 'org-groups', 'type');
  await expect(table.locator('tbody tr')).toHaveCount(3);
  await page.getByTestId('export-button').click();
  await page.getByTestId('export-format-json').click();
  await expect(page.getByTestId('export-filters')).toContainText('type=share');
  const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
  const got = JSON.parse(readFileSync(await download.path(), 'utf8')) as { filters: Record<string, unknown>; items: { name: string; type: string; protocol: string }[] };
  expect(got.filters).toMatchObject({ type: 'share' });
  expect(got.items.map((i) => [i.type, i.protocol])).toEqual([
    ['share', 'simple'],
    ['share', 'simple'],
    ['share', 'simple'],
  ]);
});

test('the header of a group says its type and its protocol, whichever the type', async ({ page }) => {
  for (const [name, type, protocol] of [
    ['inventory-sync', 'consumer', 'uniform'],
    ['fraud-scorer', 'classic', 'cooperative-sticky'],
    ['notifications-mail-dispatch', 'share', 'simple'],
    ['prod-paiements-ordres-enrichment-app', 'streams', undefined],
  ] as const) {
    await page.goto(`/c/kafka4/g/${name}`);
    await expect(page.getByTestId('state-pill')).toBeVisible();
    // The title of the name says both, between two « · »: a part with the type alone has no protocol.
    const said = protocol ? `${type} ${protocol}` : type;
    await expect(page.getByRole('heading', { level: 1 })).toHaveAttribute('title', new RegExp(`(^| · )${said}( · |$)`));
  }
});

test('a cluster with classic groups only has no block Type, and a type that it does not have falls back on all', async ({ page }) => {
  await page.goto('/c/banc/org?tab=groups&as=table');
  await expect(page.getByTestId('org-groups').locator('tbody tr').first()).toBeVisible();
  await openFilters(page);
  await expect(page.getByTestId('org-filters')).toBeVisible();
  // One type only: no filter at all, and not a block share or streams.
  await expect(page.getByTestId('org-type')).toHaveCount(0);
  await expect(page.getByTestId('org-type-share')).toHaveCount(0);
  await expect(page.getByTestId('org-type-streams')).toHaveCount(0);
  await showColumns(page, 'org-groups', 'type');
  const rows = await page.getByTestId('org-groups').locator('tbody tr').count();
  await expect(page.getByTestId('org-groups').locator('td[data-col="type"] [data-type="classic"]')).toHaveCount(rows);

  await page.goto('/c/banc/org?tab=groups&as=table&type=share');
  await expect(page).not.toHaveURL(/type=/);
  await expect(page.getByTestId('org-groups').locator('tbody tr')).toHaveCount(rows);
  await expect(page.getByTestId('org-no-match')).toHaveCount(0);
});
