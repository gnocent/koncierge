import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The Configuration tab of a topic (0.59): what is really kept, in time and in place, and the choice of the line kept in the address.
test('what is kept is drawn, and the choice of the line is kept in the address', async ({ page }) => {
  await login(page);
  await page.goto('/c/demo/t/orders?tab=config');
  await expect(page.getByTestId('topic-settings-top-verdict')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('topic-settings').locator('svg.draw')).toBeVisible({ timeout: 30_000 });
  await expect(page.locator('[data-testid^="topic-kept-"]').first()).toBeVisible();

  await page.getByTestId('topic-tab-access').click();
  await expect(page).toHaveURL(/[?&]view=access/);
  await page.getByTestId('config-view-settings').click();
  await expect(page).not.toHaveURL(/[?&]view=/);
});

// `demo` is read only on the server of the suite: the form is opened on `atelier`, open to actions. Nothing is written.
test('the pencil of the chosen setting and the way back to the default open the form, nothing written', async ({ page }) => {
  await login(page);
  await page.goto('/c/atelier/t/orders?tab=config&form=table&lu=setting:retention.ms');
  await expect(page.getByTestId('config-chain-retention.ms-1')).toBeVisible({ timeout: 30_000 });
  await page.getByTestId('config-pen-retention.ms').click();
  await expect(page.getByTestId('config-key-0')).toHaveValue('retention.ms');
  await page.goto('/c/atelier/t/orders?tab=config&form=table');
  await page.getByTestId('config-edit').click();
  await expect(page.getByTestId('config-key-0')).toHaveValue('');
});

test('a plan of the assistant opens the form filled', async ({ page }) => {
  await login(page);
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const tk = await page.request.post('/api/v1/me/tokens', { data: { name: `c2 ${Date.now()}` }, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
  const r = await page.request.post('/mcp', {
    data: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'plan_topic_config', arguments: { cluster: 'atelier', topic: 'orders', set: { 'retention.ms': '86400000' } } } },
    headers: { Authorization: `Bearer ${(await tk.json()).token}` },
  });
  const url = new URL(JSON.parse((await r.json()).result.content[0].text).link);
  await page.goto(url.pathname + url.search);
  await expect(page.getByTestId('config-key-0')).toHaveValue('retention.ms');
  await expect(page.getByTestId('config-value-0')).toHaveValue('86400000');
});

test('a reader is told why nothing can be changed, and has no pencil', async ({ page }) => {
  await login(page, 'lecteur');
  await page.goto('/c/demo/t/orders?tab=config');
  await expect(page.getByTestId('topic-settings-top-verdict')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('config-edit')).toBeDisabled();
  await expect(page.getByTestId('config-reader-only')).toContainText('Lecture seule');
  await expect(page.locator('[data-testid^="config-pen-"]')).toHaveCount(0);
});
