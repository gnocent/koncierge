import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { openMenu } from './frame-helpers';
import { crossingUrl, crossingTab, expectCrossingView } from './conso-helpers';

// The small flows beside the lists: who writes, the topic, who reads; and
// for the reading of a topic by a group, down to its partitions and the
// consumers that hold them.
test.describe('small flows', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1500, height: 950 });
    await login(page, 'lecteur');
  });

  test('the consumers of a topic: producers, the topic, its groups', async ({ page }) => {
    await page.goto('/c/demo/t/orders?tab=consumers');
    const flow = page.getByTestId('topic-miniflow');
    await expect(flow).toBeVisible();
    await expect(flow).toContainText('Producteurs');
    await expect(flow).toContainText('Consumer groups');
    await expect(page.getByTestId('topic-miniflow-node-producers')).toHaveAttribute('data-col', '0');
    await expect(page.getByTestId('topic-miniflow-node-topic')).toContainText('orders');
    for (const g of ['billing', 'analytics']) await expect(page.getByTestId(`topic-miniflow-node-g:${g}`)).toHaveAttribute('data-col', '2');
    await expect(page.locator('[data-testid="topic-miniflow-link"][data-source="topic"]')).toHaveCount(2);
    await expect(page.locator('[data-testid="topic-miniflow-link"][data-source="producers"][data-target="topic"]')).toHaveCount(1);
    // The flow stands above the lines, one a group, and a group opens its reading.
    const lines = await page.getByTestId('consumers-lines').boundingBox();
    const box = await flow.boundingBox();
    expect(lines && box && lines.y > box.y + box.height).toBe(true);
    await expect(page.getByTestId('consumers-indicators')).toBeVisible();
    await expect(page.getByTestId('consumer-line-billing')).toBeVisible();
    await page.getByTestId('consumers-view-table').click();
    await expect(page).toHaveURL(/view=table/);
    await expect(page.getByTestId('consumers')).toBeVisible();
    await page.getByTestId('consumers-view-flow').click();
    await expect(page).not.toHaveURL(/view=/);
    await page.getByTestId('topic-miniflow-node-g:billing').click();
    await expect(page).toHaveURL(/\/c\/demo\/g\/billing\/t\/orders/);
  });

  test('the reading of a topic by a group: the table or the flow in tabs, the actions on the right', async ({ page }) => {
    await page.goto(crossingUrl('demo', 'billing', 'orders', 'partitions'));
    // The table in its tab, the flow in its own (the one the page opens on).
    await expectCrossingView(page, 'partitions');
    await expect(page.getByTestId('crossing-partitions')).toBeVisible();
    await expect(page.getByTestId('crossing-flowchart')).toHaveCount(0);
    await crossingTab(page, 'flow');
    await expectCrossingView(page, 'flow');
    await expect(page.getByTestId('crossing-partitions')).toHaveCount(0);
    // The flow of the page Flux, zoomed on this group and this topic, with the detail of the consumers: its partitions and its members,
    // and no other group.
    const flow = page.getByTestId('crossing-flowchart');
    await expect(flow).toBeVisible();
    await expect(flow).toContainText('Partitions');
    const parts = flow.locator('[data-testid^="flow-node-pa:orders/"]');
    await expect(parts).toHaveCount(6);
    await expect(flow.locator('[data-testid="flow-link"][data-kind="partition"]')).toHaveCount(6);
    await expect(flow.locator('[data-testid^="flow-node-g:"]')).toHaveCount(1);
    await expect(flow.getByTestId('flow-node-g:billing')).toBeVisible();
    expect(await flow.locator('[data-testid^="flow-node-m:billing/"]').count()).toBeGreaterThanOrEqual(1);
    // The flow takes the width of its block (v34: the page of the group has its margins, so no longer 1200 px of the screen).
    const [box, facts] = await Promise.all([flow.boundingBox(), page.getByTestId('crossing-facts').boundingBox()]);
    expect(box?.width).toBeGreaterThanOrEqual((facts?.width ?? Infinity) * 0.9);
  });

  test('the flow of a group: producers, its topics, its consumers, its members with their ways out', async ({ page }) => {
    await page.goto('/c/demo/g/billing');
    // The flow is the first tab of the page of a group, the one it opens on; the flow with the detail of the consumers is behind the block « Partitions et membres ».
    await expect(page.getByTestId('group-view-flow')).toHaveAttribute('aria-current', 'page');
    await page.getByTestId('group-view-description').click();
    await page.getByTestId('group-flow-block-partitions').click();
    const flow = page.getByTestId('group-flowchart');
    await expect(flow).toBeVisible();
    await expect(flow.getByTestId('flow-node-t:orders')).toBeVisible();
    await expect(flow.getByTestId('flow-node-g:billing')).toBeVisible();
    const members = flow.locator('[data-testid^="flow-node-m:billing/"]');
    expect(await members.count()).toBeGreaterThanOrEqual(1);
    // A click on a member opens its panel in place, with its two ways out: its partitions, and its machine.
    await members.first().locator('.name').click();
    await expect(page.getByTestId('flow-panel')).toBeVisible();
    await expect(page.getByTestId('flow-panel-exit-parts')).toContainText('Voir ses partitions');
    await expect(page.getByTestId('flow-panel-exit-parts')).toHaveAttribute('href', /\/c\/demo\/g\/billing\/t\/orders\?.*view=partitions.*member=/);
    await expect(page.getByTestId('flow-panel-exit-machine')).toContainText('Sa machine');
    await expect(page.getByTestId('flow-panel-exit-machine')).toHaveAttribute('href', /\/c\/demo\/flow\?.*group=billing.*view=physical/);
    await expect(page).toHaveURL(/\/c\/demo\/g\/billing(\?|$)/);
    // A click on a topic stays in the flow of the group; « Zoomer ici » is the flow of the crossing.
    await flow.getByTestId('flow-node-t:orders').locator('.name').click();
    await expect(page.getByTestId('flow-panel')).toContainText('orders');
    await openMenu(page.getByTestId('flow-panel'));
    await page.getByTestId('flow-panel-zoom').click();
    await expect(page).toHaveURL(/\/c\/demo\/g\/billing\/t\/orders/);
    await expect(page.getByTestId('crossing-flowchart')).toBeVisible();
  });

  test('a question about the groups of a topic opens its flow', async ({ page }) => {
    await page.getByTestId('assistant-toggle').click();
    await page.getByTestId('assistant-input').fill('Quels groupes lisent orders ?');
    await page.getByTestId('assistant-input').press('Enter');
    await expect(page.getByTestId('assistant-assistant')).toContainText('Deux groupes lisent orders');
    await expect(page.locator('[data-anchor="flow"].anchor-hl')).toBeVisible();
    await expect(page).toHaveURL(/\/c\/demo\/t\/orders\?tab=consumers$/);
    await expect(page.getByTestId('topic-miniflow')).toBeVisible();
  });
});

// The actions of a reading, for an operator, on a cluster open to them.
test('the actions of a reading stand in the bar of the header, its tabs stay in the content', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 950 });
  await login(page);
  await page.goto(crossingUrl('atelier', 'billing', 'orders'));
  // v34: the tabs are those of the group, in the content, and the actions of the reading are in the bar.
  await expect(page.getByTestId('group-view-topics')).toBeVisible();
  await expect(page.getByRole('toolbar').getByTestId('group-view-topics')).toHaveCount(0);
  const bar = page.getByRole('toolbar');
  await expect(bar.getByTestId('crossing-action-purge')).toBeVisible();
  await expect(bar.locator('[data-testid^="crossing-action-"]')).not.toHaveCount(1);
  await expect(page.getByTestId('viewbar').locator('[data-testid^="crossing-action-"]')).toHaveCount(0);
});
