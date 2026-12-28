import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The Flow tab of a connector (0.59): the sink `audit-sink` of `pilote`, as it is and as a posed answer where it reads nothing.
const FLOW = '/c/pilote/connect/main/audit-sink?view=flow';

test.beforeEach(async ({ page }) => {
  test.setTimeout(120_000);
  await login(page);
});

test('a topic of the drawing is chosen, and the column leads to its page', async ({ page }) => {
  await page.goto(FLOW);
  const node = page.getByTestId('connector-flow-node').first();
  await expect(node).toBeVisible({ timeout: 45_000 });
  await node.click();
  await expect(node).toHaveAttribute('aria-pressed', 'true');
  const sheet = page.getByTestId('connector-node-sheet');
  const topic = (await sheet.getAttribute('data-node'))!;
  await sheet.getByTestId('connector-node-topic').click();
  await expect(page).toHaveURL(new RegExp(`/c/pilote/t/${topic}`));
});

test('a sink that reads nothing while messages wait says both', async ({ page }) => {
  await page.route((url) => url.pathname === '/api/v1/clusters/pilote/connect/main/audit-sink', async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const flows = body.flows.map((f: object) => ({ ...f, readers: undefined, readers_total: undefined, sink: { read: true, read_rate: 0, lag: 500, at: Date.now() } }));
    await route.fulfill({ response: res, json: { ...body, flows } });
  });
  await page.goto(FLOW);
  // With no reader in the answer, no topic is told before one is chosen.
  await page.getByTestId('connector-flow-node').first().click({ timeout: 45_000 });
  await expect(page.getByTestId('connector-node-rate')).toHaveText('rien');
  await expect(page.getByTestId('connector-node-lag')).toHaveText('500');
});
