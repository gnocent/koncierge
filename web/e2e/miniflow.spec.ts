import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { crossingUrl } from './conso-helpers';

// The small flows beside the lists: who writes, the topic, who reads; and
// for the reading of a topic by a group, down to its partitions and the
// consumers that hold them.
test.describe('small flows', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1500, height: 950 });
    await login(page, 'lecteur');
  });

  test('the consumers of a topic: what is produced, a band for each group, the table', async ({ page }) => {
    await page.goto('/c/demo/t/orders?tab=consumers');
    const drawing = page.getByTestId('topic-consumers');
    await expect(drawing).toBeVisible();
    await expect(page.getByTestId('consumers-produced')).toContainText('msg/s');
    for (const g of ['billing', 'analytics']) await expect(page.getByTestId(`consumer-${g}`)).toBeVisible();
    await expect(page.locator('[data-testid^="consumer-"][data-testid$="billing"]')).toHaveCount(1);
    await page.getByTestId('consumers-form-table').click();
    await expect(page).toHaveURL(/[?&]form=table/);
    await expect(page.getByTestId('consumers')).toBeVisible();
    await page.getByTestId('consumers-form-drawing').click();
    await expect(page).not.toHaveURL(/[?&](form|view)=/);
    await page.getByTestId('consumer-billing').click();
    await page.getByTestId('consumers-crossing').click();
    // The reading of the topic by the group is the pane Retard of the group, kept to that topic.
    await expect(page).toHaveURL((u) => u.pathname === '/c/demo/g/billing' && u.searchParams.get('view') === 'topics' && u.searchParams.get('q') === 'orders');
  });

  test('the reading of a topic by a group: the table or the drawing, and the flow with its members', async ({ page }) => {
    await page.goto(crossingUrl('demo', 'billing', 'orders', 'partitions'));
    // The table, then the drawing of the same pane: one at a time, the six partitions of the topic in each.
    await expect(page).toHaveURL((u) => u.pathname === '/c/demo/g/billing' && u.searchParams.get('view') === 'topics' && u.searchParams.get('form') === 'table' && u.searchParams.get('q') === 'orders');
    const rows = page.getByTestId('group-lag-row');
    await expect(rows).toHaveCount(6);
    await expect(page.getByTestId('group-lag-line')).toHaveCount(0);
    await page.getByTestId('group-form-map').click();
    const drawn = page.getByTestId('group-lag-line');
    await expect(drawn).toHaveCount(6);
    await expect(rows).toHaveCount(0);
    for (const l of await drawn.all()) await expect(l).toHaveAttribute('data-topic', 'orders');
    // The flow of this group and this topic, with its consumers: its partitions and its members, and no other topic.
    await page.getByTestId('group-view-description').click();
    await expect(page).toHaveURL((u) => u.searchParams.get('q') === 'orders');
    const flow = page.getByTestId('group-sankey');
    await expect(flow).toContainText('orders');
    await expect(flow.getByTestId('group-sankey-topic')).toHaveCount(1);
    // A partition is drawn twice, on its broker and at its member: six distinct ones.
    const kept = flow.getByTestId('group-desc-partition');
    await expect.poll(async () => new Set(await kept.evaluateAll((n) => n.map((e) => e.getAttribute('data-partition')))).size).toBe(6);
    expect(await flow.getByTestId('group-desc-member').count()).toBeGreaterThanOrEqual(1);
    // The drawing takes the width of its block (the figures above it give it).
    const [box, top] = await Promise.all([flow.boundingBox(), page.getByTestId('group-description-top').boundingBox()]);
    expect(box?.width).toBeGreaterThanOrEqual((top?.width ?? Infinity) * 0.9);
  });

  test('the flow of a group: producers, its topics, its consumers, its members with their ways out', async ({ page }) => {
    await page.goto('/c/demo/g/billing');
    // The page opens on Activité; the flow with the detail of the consumers is the drawing of Description.
    await expect(page.getByTestId('group-view-flow')).toHaveAttribute('aria-current', 'page');
    await page.getByTestId('group-view-description').click();
    const flow = page.getByTestId('group-sankey');
    await expect(flow).toContainText('producteur');
    await expect(flow.locator('[data-testid="group-sankey-topic"][data-node="orders"]')).toBeVisible();
    await expect(page.getByRole('heading', { level: 1 })).toContainText('billing');
    const members = flow.getByTestId('group-desc-member');
    expect(await members.count()).toBeGreaterThanOrEqual(1);
    // A click on a member opens its detail in place: its partitions, its page among the members, and its machine.
    const id = (await members.first().getAttribute('data-member'))!;
    await members.first().click();
    const detail = page.getByTestId('object-detail');
    await expect(detail).toContainText(id);
    await expect(detail.locator('dt', { hasText: /^Partitions$/ })).toBeVisible();
    await expect(detail.getByRole('link', { name: 'Membres', exact: true })).toHaveAttribute('href', /\/c\/demo\/g\/billing\?(?=.*view=members)(?=.*lu=member)/);
    await expect(detail.getByTestId('group-leader-link')).toContainText('Consumer groups voisins');
    await expect(detail.getByTestId('group-leader-link')).toHaveAttribute('href', /\/c\/demo\b/);
    await expect(page.getByTestId('group-flow-physical')).toHaveAttribute('href', /\/c\/demo\/flow\?.*group=billing/);
    await expect(page).toHaveURL((u) => u.pathname === '/c/demo/g/billing' && u.searchParams.get('view') === 'description');
    // A click on a topic stays in the flow of the group; its detail leads to the reading of that topic.
    await flow.locator('[data-testid="group-sankey-topic"][data-node="orders"]').click();
    await expect(detail).toContainText('orders');
    await expect(page).toHaveURL((u) => u.pathname === '/c/demo/g/billing' && u.searchParams.get('view') === 'description');
    await detail.getByRole('link', { name: /retard/i }).click();
    await expect(page).toHaveURL((u) => u.pathname === '/c/demo/g/billing' && u.searchParams.get('view') === 'topics' && u.searchParams.get('lu') === 'topic:orders');
    await expect(page.getByTestId('group-lag-line').first()).toHaveAttribute('data-topic', 'orders');
  });

  test('a question about the groups of a topic opens its flow', async ({ page }) => {
    await page.getByTestId('assistant-toggle').click();
    await page.getByTestId('assistant-input').fill('Quels groupes lisent orders ?');
    await page.getByTestId('assistant-input').press('Enter');
    await expect(page.getByTestId('assistant-assistant')).toContainText('Deux groupes lisent orders');
    await expect(page.locator('[data-anchor="flow"].anchor-hl')).toBeVisible();
    await expect(page).toHaveURL(/\/c\/demo\/t\/orders\?tab=consumers$/);
    await expect(page.getByTestId('topic-consumers')).toBeVisible();
  });
});

// The actions of a reading, for an operator, on a cluster open to them.
test('the actions of a reading stand in the bar of the header, its tabs stay in the content', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 950 });
  await login(page);
  await page.goto(crossingUrl('atelier', 'billing', 'orders'));
  // The tabs are those of the group, in the content, and the actions are in the bar.
  await expect(page.getByTestId('group-view-topics')).toBeVisible();
  await expect(page.getByRole('toolbar').getByTestId('group-view-topics')).toHaveCount(0);
  const bar = page.getByRole('toolbar');
  for (const a of ['reset', 'align', 'transfer', 'remove']) await expect(bar.getByTestId(`group-action-${a}`)).toBeVisible();
  await expect(page.getByTestId('viewbar').locator('[data-testid^="group-action-"]')).toHaveCount(0);
  // The purge up to the position of the group is the act of the reading itself: it is in the detail of the topic.
  await page.getByTestId('group-view-flow').click();
  await page.getByTestId('object-detail').getByTestId('group-topic-purge').click();
  await expect(page).toHaveURL((u) => u.pathname === '/c/atelier/t/orders');
  await expect(page.getByTestId('purge-group-frozen')).toContainText('billing');
});
