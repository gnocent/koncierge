import { test, expect } from '@playwright/test';
import { login, scenario } from './helpers';
import { chosen, line } from './flow-panel';
import { goList, listLevel } from './frame-helpers';

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the zoom goes down from a broker to the messages of a partition, and comes back the same way', async ({ page }) => {
  await page.goto('/c/banc/b/1?tab=replicas');
  // A tile of the drawing opens its detail in the column, in the address.
  const tile = page.getByRole('button', { name: / p\d+, / }).first();
  await tile.click();
  await expect(page).toHaveURL(/lu=partition/);
  await expect(page.getByTestId('broker-replicas-detail')).toBeVisible();
  // The line of its topic leads to the topic, seen through this broker.
  const topic = decodeURIComponent(new URL(page.url()).searchParams.get('lu')!.replace(/^partition:/, '').replace(/\/\d+$/, ''));
  await page.getByTestId('broker-replicas-as-table').click();
  await page.getByTestId(`broker-replicas-line-${topic}`).click();
  await page.getByTestId('broker-replicas-detail').getByRole('link', { name: 'Topic', exact: true }).click();
  await expect(page).toHaveURL(/\/c\/banc\/t\/[^?]+\?broker=1$/);

  const crumbs = page.locator('nav.crumbs');
  await expect(crumbs.getByRole('link', { name: /Zoom arrière\s: broker 1/ })).toBeVisible();
  await expect(crumbs).toContainText('broker 1');
  // The topic opens on its Résumé: the lines of the partitions are on the pane Partitions.
  await page.getByTestId('topic-tab-partitions').click();
  // There the broker is a filter: the way up shows every partition again.
  const whole = crumbs.getByRole('link', { name: /Zoom arrière\s: topic / });
  await expect(whole).toHaveAttribute('href', /tab=partitions/);
  await expect(whole).not.toHaveAttribute('href', /broker=/);
  const line = page.locator('[data-testid^="partition-row-"]').first();
  const partition = (await line.getAttribute('data-testid'))!.replace('partition-row-', '');
  await line.click();
  // A click on a partition opens its detail in the column; its shortcut goes down to the messages.
  await expect(page).toHaveURL(new RegExp(`^(?=.*tab=partitions)(?=.*lu=partition(%3A|:)${partition}(&|$))(?=.*broker=1(&|$))`));
  await page.getByTestId(`partition-messages-${partition}`).click();
  await expect(page).toHaveURL(new RegExp(`tab=messages&partition=${partition}&broker=1$`));
  await expect(crumbs).toContainText(`partition ${partition}`);

  // The line of the object carries one link up only: from the partition to the topic, then from the topic to the broker.
  // The first tile is the first topic placed on the broker (not always `orders`): its name is the one of the page.
  await crumbs.getByRole('link', { name: /Zoom arrière\s: topic / }).click();
  await expect(page).toHaveURL(/\/c\/banc\/t\/[^?]+\?/);
  await expect(page).not.toHaveURL(/partition=/);
  await crumbs.getByRole('link', { name: /Zoom arrière\s: broker 1/ }).click();
  await expect(page).toHaveURL(/\/c\/banc\/b\/1$/);
});

test('back up the path of the flow, its level, its view and its search stay', async ({ page }) => {
  const crumbs = page.locator('nav.crumbs');
  const kept = (...keys: string[]) => keys.map((k) => new URL(page.url()).searchParams.get(k));
  // A zoom goes through the column on the right.
  await page.goto('/c/banc/flow?level=topics&q=orders');
  await line(page, 'topic', 'orders').click();
  await chosen(page).getByRole('button', { name: 'Ne montrer que lui' }).click();
  await expect(page).toHaveURL(/[?&]topic=orders/);
  // The zoomed object ends the way back, which stands for the title of the page.
  await expect(crumbs).toContainText('orders');
  await crumbs.getByRole('link', { name: 'Zoom arrière : Flux', exact: true }).click();
  await expect(page).not.toHaveURL(/[?&]topic=/);
  expect(kept('level', 'q')).toEqual(['topics', 'orders']);

  // The Broker axis has no line of a topic to choose: the zoomed address is opened, and the way up keeps the axis.
  await page.goto('/c/banc/flow?topic=orders&view=physical&q=orders');
  await crumbs.getByRole('link', { name: 'Zoom arrière : Flux', exact: true }).click();
  await expect(page).not.toHaveURL(/[?&]topic=/);
  expect(kept('view', 'q')).toEqual(['physical', 'orders']);
  await expect(page.getByTestId('flow-by-broker')).toHaveAttribute('aria-pressed', 'true');

  // From a family down to a topic, the family on the way back keeps them too.
  await page.goto('/c/banc/flow?q=orders');
  const family = page.getByTestId('flow-topic').first();
  const name = (await family.getAttribute('aria-label')) ?? '';
  await family.click();
  await chosen(page).getByRole('button', { name: 'Ouvrir cette famille' }).click();
  await expect(page).toHaveURL(new RegExp(`[?&]family=${name}`));
  await line(page, 'topic', 'orders').click();
  await chosen(page).getByRole('button', { name: 'Ne montrer que lui' }).click();
  await expect(page).toHaveURL(/[?&]topic=orders/);
  await crumbs.getByRole('link', { name: new RegExp(`^Zoom arrière : (\\S+ )*${name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}$`) }).click();
  await expect(page).not.toHaveURL(/[?&]topic=/);
  expect(kept('family', 'q')).toEqual([name, 'orders']);
});

test('the list of the partitions opens the messages of one', async ({ page }) => {
  await page.goto('/c/banc/t/orders?tab=partitions&form=table');
  await page.getByTestId('partition-row-2').click();
  await page.getByTestId('partition-messages-2').click();
  await expect(page).toHaveURL(/tab=messages&partition=2$/);
  await expect(page.locator('nav.crumbs')).toContainText('partition 2');
  await expect(page.locator('nav.crumbs').getByRole('link', { name: /Zoom arrière\s: topic orders/ })).toBeVisible();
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
  await page.goto('/c/banc/t/orders?tab=partitions');
  const drawing = page.getByTestId('topic-partitions').locator('svg.draw');
  await expect(drawing.locator('text', { hasText: /^rack / })).toHaveCount(3);
  // Three copies on the line of a partition, one of them crowned as its leader.
  await expect(page.getByTestId('partition-row-0').locator('rect.paper')).toHaveCount(3);
  await page.getByTestId('partition-row-0').click();
  await page.getByTestId('partition-inbroker-0').click();
  // The broker opens with the partition framed (U-81, v32).
  await expect(page).toHaveURL(/\/c\/banc\/b\/\d+\?lu=partition%3Aorders%2F0&tab=replicas$/);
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
  await expect(page.getByTestId(`board-broker-${id}`)).not.toHaveAttribute('data-adding', '0');
  await page.goto(`/c/demo/t/legacy-events?at=${at}&tab=partitions`);
  await expect(page.locator('[data-testid^="partition-row-"] rect[stroke="var(--series-1)"]').first()).toBeVisible();
});
