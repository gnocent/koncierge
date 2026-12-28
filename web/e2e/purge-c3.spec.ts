import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { topicAct } from './donnees-helpers';
import { groupUrl } from './conso-helpers';

// The purge up to the position of a group (lot C3a of v31) on `split31`. Previews only: nothing is run.
const T = '/c/split31/t';

test.beforeEach(async ({ page }) => {
  await login(page);
});

async function plan(page: Page, name: string, args: Record<string, unknown>) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const tk = await page.request.post('/api/v1/me/tokens', { data: { name: `c3p ${Date.now()}` }, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
  const bearer = (await tk.json()).token;
  const r = await page.request.post('/mcp', {
    data: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: { cluster: 'split31', ...args } } },
    headers: { Authorization: `Bearer ${bearer}` },
  });
  const res = (await r.json()).result;
  expect(res.isError ?? false, res.content[0].text).toBe(false);
  const url = new URL(JSON.parse(res.content[0].text).link);
  return url.pathname + url.search;
}

test.describe('borne', () => {
  test('the fourth bound: the groups of the topic in blocks, the positions frozen and dated, then the preview in bands', async ({ page }) => {
    await page.goto(`${T}/clics.web`);
    await topicAct(page, 'topic-purge-action');
    await expect(page.getByTestId('action-preview-button')).toBeDisabled();
    await page.getByTestId('purge-by-group').click();
    await page.getByTestId('purge-group-clics-agregation').click();
    await expect(page.getByTestId('purge-group-frozen')).toContainText('clics-agregation');
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('plan-purge-follows')).toContainText('clics-agregation');
    await expect(page.getByTestId('plan-purge-row').first()).toHaveAttribute('data-position', /\d+/);
    await expect(page.getByTestId('plan-purge-total')).toBeVisible();
  });
});

test.describe('groupe illisible', () => {
  test('a group that Koncierge may not describe is named, with the missing right', async ({ page }) => {
    await page.goto(`${T}/fraude.alertes`);
    await topicAct(page, 'topic-purge-action');
    await page.getByTestId('purge-by-group').click();
    await expect(page.getByTestId('purge-group-unreadable')).toContainText('1 consumer group');
    await expect(page.getByTestId('purge-group-unreadable')).toContainText('Describe');
  });
});

test.describe('lien plan_topic_purge', () => {
  test('a plan up to a group opens the purge on its fourth bound, the positions of the plan', async ({ page }) => {
    const path = await plan(page, 'plan_topic_purge', { topic: 'clics.web', group: 'clics-agregation' });
    await page.goto(path);
    await expect(page.getByTestId('purge-group-frozen')).toContainText('clics-agregation');
    // The positions are those of the plan, not read now: no date of reading is claimed.
    await expect(page.getByTestId('purge-group-frozen')).toContainText('portées par le plan');
    await expect(page).not.toHaveURL(/plan=/);
  });

  test('the detail of a topic of the group opens the purge on the group', async ({ page }) => {
    await page.goto(groupUrl('split31', 'clics-agregation', undefined, { lu: 'topic:clics.web' }));
    await page.getByTestId('group-topic-purge').click();
    await expect(page.getByTestId('purge-group-frozen')).toContainText('clics-agregation');
  });
});

test.describe('aperçu', () => {
  test('every purge is drawn in bands, with its three figures in text', async ({ page }) => {
    await page.goto(`${T}/clics.web`);
    await topicAct(page, 'topic-purge-action');
    await page.getByTestId('purge-keep-exact-open').click();
    await page.getByTestId('purge-keep-exact').fill('1000');
    await page.getByTestId('action-preview-button').click();
    const row = page.getByTestId('plan-purge-row').first();
    await expect(row).toHaveAttribute('data-start', /\d+/);
    await expect(row).toContainText('→');
    await expect(page.getByTestId('plan-purge-recomputed')).toBeVisible();
  });
});
