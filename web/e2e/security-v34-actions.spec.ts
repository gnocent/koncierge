import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { securityView, view } from './frame-helpers';
import { baseURL } from './ports';

// v34 O2: the gestures of Security live in the bar of the screen, on the four views. Each is the v33 button moved: same identifier,
// same condition (the operator of a cluster open to changes, nobody else), same form and same guard-rails behind it.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const VIEWS = ['flow', 'accounts', 'quotas', 'table'];

async function token(page: Page): Promise<string> {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const r = await page.request.post('/api/v1/me/tokens', {
    data: { name: `security-v34-actions ${Date.now()}` },
    headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' },
  });
  return (await r.json()).token;
}

test('O2.2 "New ACL" is in the bar on the four views, once, and opens the form', async ({ page }) => {
  await page.goto('/c/atelier/security');
  for (const v of VIEWS) {
    await securityView(page, v);
    await expect(page.getByTestId('acl-new')).toHaveCount(1);
    await expect(page.getByTestId('action-bar').getByTestId('acl-new')).toBeVisible();
    await expect(page.getByTestId('security-acl-actions').getByTestId('acl-new')).toHaveCount(0);
  }
  await page.getByTestId('acl-new').click();
  await expect(page.getByTestId('action-panel')).toBeVisible();
  // The shortcuts of the producer and of the consumer are the choices of the form, and only there.
  await expect(page.getByTestId('acl-new-producer')).toHaveCount(1);
  await page.getByTestId('acl-new-consumer').click();
  await expect(page.getByTestId('acl-topic')).toBeVisible();
});

test('O2.2 a plan of the assistant opened on the flow fills the form, nothing is written before the person confirms', async ({ page }) => {
  const bearer = await token(page);
  const who = `e2e-flow-${Date.now()}`;
  const r = await page.request.post('/mcp', {
    data: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'plan_acl', arguments: { cluster: 'atelier', recipe: 'consumer', principal: who, topic: 'orders', group: `${who}-g` } } },
    headers: { Authorization: `Bearer ${bearer}` },
  });
  const link = JSON.parse((await r.json()).result.content[0].text).link as string;
  const url = new URL(link);
  await page.goto(url.pathname + url.search);
  await expect(page.getByTestId('security-view-flow')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('acl-who')).toHaveValue(`User:${who}`);
  await expect(page.getByTestId('acl-new-consumer')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('acl-topic')).toHaveValue('orders');
  await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'acl.create');
  const n = (await (await page.request.get(`/api/v1/clusters/atelier/security/acls?principal=${who}&limit=1`)).json()).total as number;
  expect(n).toBe(0);
});

test('O2.3 "Remove ACLs" is closed with its reason while nothing is ticked, follows the selection from one view to another, and needs the preview', async ({ page }) => {
  await page.goto('/c/atelier/security');
  const del = page.getByTestId('acls-delete');
  for (const v of VIEWS) {
    await securityView(page, v);
    await expect(del).toHaveCount(1);
    await expect(del).toHaveAttribute('aria-disabled', 'true');
  }
  await page.getByTestId('security-tab-acls').click();
  await view(page, 'security-view-table');
  await del.click({ force: true });
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(del).toHaveAttribute('aria-description', /Tableau|Table/);

  // Create one entry to take.
  const who = `e2e-rm-${Date.now()}`;
  await page.getByTestId('acl-new').click();
  await page.getByTestId('acl-who').fill(who);
  await page.getByTestId('acl-name').fill('orders');
  await page.getByTestId('acl-operations-Read').click();
  await page.getByTestId('action-preview-button').click();
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await page.getByTestId('security-principal-filter').fill(who);
  await expect(page.getByTestId('acl-row')).toHaveCount(1);

  await page.getByTestId('acl-row').first().getByTestId('acl-select').check();
  for (const v of ['flow', 'table']) {
    await securityView(page, v);
    await expect(del).not.toHaveAttribute('aria-disabled', 'true');
    await expect(del).toContainText('1');
  }
  await del.click();
  // The preview comes first: no ACL is gone until the person confirms, and the entries are the ticked ones.
  await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'acl.delete');
  await expect(page.getByTestId('plan-acl-binding')).toHaveCount(1);
  await page.getByTestId('action-cancel').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  const total = async () => (await (await page.request.get(`/api/v1/clusters/atelier/security/acls?principal=${who}&limit=1`)).json()).total as number;
  expect(await total()).toBe(1);
  await del.click();
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  expect(await total()).toBe(0);
});

test('O2.4 "Account" is in the bar on the four views: a new one without an account open, the password of the one open; the secret is shown once, above the form', async ({ page }) => {
  const name = `e2e-bar-${Date.now()}`;
  await page.goto('/c/atelier/security?tab=users');
  for (const v of VIEWS) {
    await securityView(page, v);
    await expect(page.getByTestId('action-bar').getByTestId('user-new')).toBeVisible();
    await expect(page.getByTestId('user-password')).toHaveCount(0);
  }
  await page.getByTestId('security-tab-users').click();
  await view(page, 'security-view-table');
  await page.getByTestId('user-new').click();
  await page.getByTestId('scram-user').fill(name);
  await page.getByTestId('action-preview-button').click();
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('secret')).toBeVisible();
  const row = page.locator(`[data-testid="user-row"][data-user="${name}"]`);
  await expect(row).toBeVisible();
  // A row without a link opens the account: the bar then changes its password, and the secret stays above the form.
  await row.locator('td').nth(1).click();
  await expect(page.getByTestId('user-new')).toHaveCount(0);
  await page.getByTestId('user-password').click();
  await expect(page.getByTestId('action-panel')).toBeVisible();
  const secret = await page.getByTestId('secret').boundingBox();
  const form = await page.getByTestId('action-panel').boundingBox();
  expect(secret!.y).toBeLessThan(form!.y);
  await page.getByTestId('action-cancel').click();
  await page.getByTestId('user-delete').click();
  await page.getByTestId('action-preview-button').click();
  await page.getByTestId('action-typed').fill(name);
  await page.getByTestId('action-confirm').click();
  await expect(row).toHaveCount(0);
});

test('O2.5 "Remove an account" is closed with its reason while no account is open, and needs the name typed again', async ({ page }) => {
  await page.goto('/c/atelier/security?tab=users');
  const del = page.getByTestId('user-delete');
  for (const v of VIEWS) {
    await securityView(page, v);
    await expect(del).toHaveCount(1);
    await expect(del).toHaveAttribute('aria-disabled', 'true');
  }
  await del.click({ force: true });
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(del).toHaveAttribute('aria-description', /compte|account/i);
  await expect(page.getByTestId('user-row').first().getByTestId('user-delete')).toHaveCount(0);
});

test('O2.6, O2.7 "Quota" is in the bar on the four views: set without a quota open, change the one open; "Remove the quota" is closed with its reason otherwise', async ({ page }) => {
  await page.goto('/c/atelier/security?tab=quotas');
  const del = page.getByTestId('quota-delete');
  for (const v of VIEWS) {
    await securityView(page, v);
    await expect(page.getByTestId('action-bar').getByTestId('quota-new')).toBeVisible();
    await expect(page.getByTestId('quota-change')).toHaveCount(0);
    await expect(del).toHaveAttribute('aria-disabled', 'true');
  }
  await del.click({ force: true });
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(del).toHaveAttribute('aria-description', /quota/i);
  await page.getByTestId('quota-new').click();
  await expect(page.getByTestId('action-panel')).toBeVisible();
});

test('O2.9 a principal opened from the flow, accounts not read: "Account" creates, "Remove an account" is closed with its reason', async ({ page }) => {
  await page.goto('/c/atelier/security?open=p:User:x');
  await expect(page.getByTestId('action-bar')).toBeVisible();
  await expect(page.getByTestId('user-new')).toHaveCount(1);
  await expect(page.getByTestId('user-password')).toHaveCount(0);
  const del = page.getByTestId('user-delete');
  await expect(del).toHaveAttribute('aria-disabled', 'true');
  await expect(del).toHaveAttribute('aria-description', /compte|account/i);
  await page.getByTestId('user-new').click();
  await expect(page.getByTestId('action-panel')).toBeVisible();
  await expect(page.getByTestId('scram-user')).toBeVisible();
});

test('O2 review: an account opened on the Accounts part is no longer aimed at from another part', async ({ page }) => {
  await page.goto('/c/atelier/security?tab=users');
  await view(page, 'security-view-table');
  await page.getByTestId('user-row').first().locator('td').nth(1).click();
  await expect(page.getByTestId('user-password')).toHaveCount(1);
  await expect(page.getByTestId('user-delete')).not.toHaveAttribute('aria-disabled', 'true');
  await page.getByTestId('security-tab-acls').click();
  await expect(page.getByTestId('user-password')).toHaveCount(0);
  await expect(page.getByTestId('user-new')).toHaveCount(1);
  await expect(page.getByTestId('user-delete')).toHaveAttribute('aria-disabled', 'true');
});

test('O2.9 without actions.security, or for a reader, no gesture and no tick on the four views; the export stays', async ({ page, browser }) => {
  const gestures = ['acl-new', 'acls-delete', 'user-new', 'user-password', 'user-delete', 'quota-new', 'quota-change', 'quota-delete', 'acl-select', 'acl-select-all'];
  async function none(p: Page, path: string) {
    await p.goto(path);
    for (const v of VIEWS) {
      await securityView(p, v);
      for (const g of gestures) await expect(p.getByTestId(g)).toHaveCount(0);
      await expect(p.getByTestId('action-bar').getByTestId('export-button')).toHaveCount(1);
    }
  }
  for (const c of ['wide', 'banc']) await none(page, `/c/${c}/security`);
  const ctx = await browser.newContext({ baseURL, locale: 'fr-FR' });
  const reader = await ctx.newPage();
  await login(reader, 'lecteur');
  await none(reader, '/c/atelier/security');
  await ctx.close();
});

test('O2.9 the bar holds its seven entries on one line at 1280 px', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/c/atelier/security');
  const bar = page.getByTestId('action-bar');
  await expect(bar).toBeVisible();
  const ys: number[] = [];
  for (const g of ['acl-new', 'acls-delete', 'user-new', 'user-delete', 'quota-new', 'quota-delete']) {
    const b = await page.getByTestId(g).boundingBox();
    expect(b, g).not.toBeNull();
    ys.push(Math.round(b!.y));
  }
  const exp = await bar.getByTestId('export-button').boundingBox();
  expect(exp).not.toBeNull();
  ys.push(Math.round(exp!.y));
  expect(Math.max(...ys) - Math.min(...ys)).toBeLessThan(8);
});
