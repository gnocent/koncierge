import { test, expect } from '@playwright/test';
import { login, scenario } from './helpers';
import { zoomOn } from './flow-panel';
import { goList, listLevel, openMenu } from './frame-helpers';

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the zoom goes down from a broker to the messages of a partition, and comes back the same way', async ({ page }) => {
  await page.goto('/c/banc/b/1?tab=replicas');
  const canvas = page.getByTestId('replica-canvas');
  await expect(canvas).toBeVisible();
  // The first tile of the first block, under its label.
  const box = await canvas.boundingBox();
  if (!box) throw new Error('no canvas');
  await page.mouse.move(box.x + 6, box.y + 24);
  await expect(page.getByTestId('replica-tip')).toBeVisible();
  await page.mouse.click(box.x + 6, box.y + 24);
  // Since the v34 (P2 b25) a click on a tile opens its detail in the column; the shortcut of the sheet goes down to the topic.
  await expect(page.getByTestId('replica-sheet')).toBeVisible();
  await expect(page).toHaveURL(/rep=/);
  await openMenu(page.getByTestId('replica-sheet'));
  await page.getByTestId('replica-sheet-topic').click();
  await expect(page).toHaveURL(/\/c\/banc\/t\/[^?]+\?broker=1$/);

  const crumbs = page.locator('nav.crumbs');
  await expect(crumbs.getByRole('link', { name: /Zoom arrière : broker 1/ })).toBeVisible();
  await expect(crumbs).toContainText('broker 1');
  // The topic opens on its Résumé: the tiles of the placement are on the pane Partitions.
  await page.getByTestId('topic-tab-partitions').click();
  const tile = page.locator('.part[data-partition]').first();
  const partition = await tile.getAttribute('data-partition');
  await tile.click();
  // Since the v34 (D3) a click on a partition opens its sheet in the column; its shortcut goes down to the messages.
  await expect(page).toHaveURL(new RegExp(`tab=partitions&partition=${partition}&broker=1$`));
  await page.getByTestId(`partition-messages-${partition}`).click();
  await expect(page).toHaveURL(new RegExp(`tab=messages&partition=${partition}&broker=1$`));
  await expect(crumbs).toContainText(`partition ${partition}`);

  // The line of the object carries one link up only: from the partition to the topic, then from the topic to the broker.
  // The first tile is the first topic placed on the broker (not always `orders`): its name is the one of the page.
  await crumbs.getByRole('link', { name: /Zoom arrière : topic / }).click();
  await expect(page).toHaveURL(/\/c\/banc\/t\/[^?]+\?/);
  await expect(page).not.toHaveURL(/partition=/);
  await crumbs.getByRole('link', { name: /Zoom arrière : broker 1/ }).click();
  await expect(page).toHaveURL(/\/c\/banc\/b\/1$/);
});

test('back up the path of the flow, its level, its view and its search stay', async ({ page }) => {
  await page.goto('/c/banc/flow?level=topics&view=physical&q=orders');
  await zoomOn(page, page.getByTestId('flow-node-t:orders'));
  await expect(page).toHaveURL(/[?&]topic=orders/);
  const crumbs = page.locator('nav.crumbs');
  // Human pass of the frame: the zoomed flow names its object once, as the title of the line of the object; the trail keeps the way up only.
  await expect(page.locator('[data-testid="screen"] .entete').getByRole('heading', { level: 1 })).toContainText('orders');
  await crumbs.getByRole('link', { name: 'Zoom arrière : Flux', exact: true }).click();
  await expect(page).not.toHaveURL(/[?&]topic=/);
  const kept = new URL(page.url()).searchParams;
  expect([kept.get('level'), kept.get('view'), kept.get('q')]).toEqual(['topics', 'physical', 'orders']);
  await expect(page.getByTestId('flow-view-physical')).toHaveAttribute('aria-pressed', 'true');

  // From a family down to a topic, the family on the way back keeps them too.
  await page.goto('/c/banc/flow?view=physical&q=orders');
  const family = page.locator('[data-testid^="flow-node-f:"]').first();
  const name = (await family.getAttribute('data-testid'))?.replace('flow-node-f:', '') ?? '';
  await zoomOn(page, family);
  await expect(page).toHaveURL(new RegExp(`[?&]family=${name}`));
  await zoomOn(page, page.getByTestId('flow-node-t:orders'));
  await expect(page).toHaveURL(/[?&]topic=orders/);
  await crumbs.getByRole('link', { name: new RegExp(`^Zoom arrière : (\\S+ )*${name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}$`) }).click();
  await expect(page).not.toHaveURL(/[?&]topic=/);
  const back = new URL(page.url()).searchParams;
  expect([back.get('family'), back.get('view'), back.get('q')]).toEqual([name, 'physical', 'orders']);
});

test('the list of the partitions opens the messages of one', async ({ page }) => {
  await page.goto('/c/banc/t/orders?tab=partitions&view=table');
  await page.getByTestId('partition-row-2').getByRole('link', { name: '2', exact: true }).click();
  await expect(page).toHaveURL(/tab=messages&partition=2$/);
  await expect(page.locator('nav.crumbs')).toContainText('partition 2');
  await expect(page.locator('nav.crumbs').getByRole('link', { name: /Zoom arrière : topic orders/ })).toBeVisible();
});

test('the menus stay in place when zooming, and the path comes under them', async ({ page }) => {
  await page.goto('/c/banc/t/orders?tab=placement');
  await expect(page.getByTestId('dom-donnees')).toHaveAttribute('aria-current', 'true');
  await expect(page.getByTestId('menu-band').getByTestId('org-tab-topics')).toHaveAttribute('aria-current', 'page');
  const crumbs = page.locator('nav.crumbs');
  await expect(listLevel(page, 'Topics')).toBeVisible();
  await page.goto('/c/banc/g/billing');
  await expect(page.getByTestId('dom-consommation')).toHaveAttribute('aria-current', 'true');
  await expect(page.getByTestId('menu-band').getByTestId('org-tab-groups')).toHaveAttribute('aria-current', 'page');
  await goList(page, 'Consumer groups');
  await expect(page).toHaveURL(/\/c\/banc\/org\?tab=groups$/);
  await expect(crumbs).toHaveCount(0);
});

test('the partitions of a topic are a grid of the brokers', async ({ page }) => {
  await page.goto('/c/banc/t/orders?tab=partitions&view=table');
  const grid = page.getByTestId('topic-partitions');
  await expect(grid.locator('.rack-head')).toHaveCount(3);
  await expect(page.getByTestId('partition-row-0').locator('.part[data-role="leader"]')).toHaveCount(1);
  await expect(page.getByTestId('partition-row-0').locator('.part[data-broker]')).toHaveCount(3);
  await page.getByTestId('partition-row-0').locator('.part[data-role="leader"]').click();
  // The broker opens with the partition framed (U-81, v32).
  await expect(page).toHaveURL(/\/c\/banc\/b\/\d+\?focus=orders%2F0$/);
});

test('a replica on its way has its own colour, on the map and on the topic', async ({ page }) => {
  // The scenario of `demo` brings replicas of legacy-events 8 minutes after the loss.
  const s = await scenario(page);
  let at = 0;
  let id = 0;
  for (let d = s.lost + 480_000; d < s.lost + 600_000 && !at; d += 5_000) {
    const m = await (await page.request.get(`/api/v1/clusters/demo/map?at=${Math.round(d)}`)).json();
    const b = m.racks.flatMap((c: any) => c.machines).flatMap((c: any) => c.brokers).find((c: any) => c.adding > 0);
    if (b) [at, id] = [Math.round(d), b.id];
  }
  expect(at).toBeGreaterThan(0);
  await page.goto(`/c/demo?at=${at}`);
  await expect(page.getByTestId(`map-broker-${id}`)).not.toHaveAttribute('data-adding', '0');
  await page.goto(`/c/demo/t/legacy-events?at=${at}&tab=placement`);
  await expect(page.locator('.part[data-role="adding"]').first()).toBeVisible();
});
