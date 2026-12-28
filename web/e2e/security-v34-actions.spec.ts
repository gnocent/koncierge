import { test, expect, type Page } from '@playwright/test';
import { openFilters } from './donnees-helpers';
import { login } from './helpers';
import { panel, view } from './frame-helpers';
import { baseURL } from './ports';

// The gestures of Security (0.59): each part has its one creation in the bar of the screen, what changes or removes an object stands in
// the detail of the object, and the ACLs ticked are removed at the foot of their table. A gesture without an object is absent, save at
// that foot. Same identifiers, same condition (the operator of a cluster open to changes, nobody else), same forms and guard-rails.

test.beforeEach(async ({ page }) => {
  await login(page);
});

// Every view of the screen: the two parts with a drawing and a table, and the quotas, which have one; with the creation each offers.
const VIEWS = [
  { tab: 'acls', view: 'security-view-flow', create: 'acl-new' },
  { tab: 'acls', view: 'security-view-table', create: 'acl-new' },
  { tab: 'users', view: 'security-view-accounts', create: 'user-new' },
  { tab: 'users', view: 'security-view-table', create: 'user-new' },
  { tab: 'quotas', view: '', create: 'quota-new' },
];
const CREATIONS = ['acl-new', 'user-new', 'quota-new'];

async function show(page: Page, v: (typeof VIEWS)[number]) {
  await panel(page, `security-tab-${v.tab}`);
  if (v.view) await view(page, v.view);
}

const openAccount = (page: Page) => page.getByTestId('user-row').first().locator('td').nth(1).click();

async function token(page: Page): Promise<string> {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const r = await page.request.post('/api/v1/me/tokens', {
    data: { name: `security-v34-actions ${Date.now()}` },
    headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' },
  });
  return (await r.json()).token;
}

test('O2.2 "New ACL" is in the bar on the views of the ACLs, once, and opens the form; the other parts offer their own creation', async ({ page }) => {
  await page.goto('/c/atelier/security');
  for (const v of VIEWS) {
    await show(page, v);
    await expect(page.getByTestId('action-bar').getByTestId(v.create)).toBeVisible();
    for (const g of CREATIONS) await expect(page.getByTestId(g)).toHaveCount(g === v.create ? 1 : 0);
  }
  await panel(page, 'security-tab-acls');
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

test('O2.3 "Remove ACLs" is absent from the drawing and closed with its reason at the foot of the table while nothing is ticked, follows the selection from one view to another, and needs the preview', async ({ page }) => {
  await page.goto('/c/atelier/security');
  const del = page.getByTestId('acls-delete');
  await expect(page.getByTestId('security-view-flow')).toHaveAttribute('aria-pressed', 'true');
  await expect(del).toHaveCount(0);
  await view(page, 'security-view-table');
  await expect(del).toBeDisabled();
  await del.click({ force: true });
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(del.locator('..')).toHaveAttribute('title', /Tableau|Table/);

  // Create one entry to take.
  const who = `e2e-rm-${Date.now()}`;
  await page.getByTestId('acl-new').click();
  await page.getByTestId('acl-who').fill(who);
  await page.getByTestId('acl-name').fill('orders');
  await page.getByTestId('acl-operations-Read').click();
  await page.getByTestId('action-preview-button').click();
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await openFilters(page);
  await page.getByTestId('security-principal-filter').fill(who);
  await expect(page.getByTestId('acl-row')).toHaveCount(1);

  await page.getByTestId('acl-row').first().getByTestId('acl-select').check();
  await expect(del).toBeEnabled();
  await expect(del).toContainText('1');
  // To the drawing and back: the entry stays ticked.
  await view(page, 'security-view-flow');
  await expect(del).toHaveCount(0);
  await view(page, 'security-view-table');
  await expect(page.getByTestId('acl-row').first().getByTestId('acl-select')).toBeChecked();
  await expect(del).toBeEnabled();
  await expect(del).toContainText('1');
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

test('O2.4 "Account" a new one from the bar on the views of the accounts, the password from the detail of the one open; the secret is shown once, above the form', async ({ page }) => {
  const name = `e2e-bar-${Date.now()}`;
  await page.goto('/c/atelier/security?tab=users');
  for (const v of VIEWS.filter((x) => x.tab === 'users')) {
    await show(page, v);
    await expect(page.getByTestId('action-bar').getByTestId('user-new')).toBeVisible();
    await expect(page.getByTestId('action-bar').getByTestId('user-password')).toHaveCount(0);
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
  // A row without a link opens the account: its detail changes its password, and the secret stays above the form.
  await row.locator('td').nth(1).click();
  await expect(page.getByTestId('action-bar').getByTestId('user-password')).toHaveCount(0);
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

test('O2.5 "Remove an account" stands in the detail of the open account only, never in the bar or on a row, and needs the name typed again', async ({ page }) => {
  await page.goto('/c/atelier/security?tab=users');
  const del = page.getByTestId('user-delete');
  for (const v of VIEWS.filter((x) => x.tab === 'users')) {
    await show(page, v);
    await expect(page.getByTestId('action-bar').getByTestId('user-delete')).toHaveCount(0);
  }
  await expect(page.getByTestId('user-row').first()).toBeVisible();
  await expect(page.getByTestId('user-row').first().getByTestId('user-delete')).toHaveCount(0);
  await openAccount(page);
  await del.click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-typed')).toBeVisible();
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
  await page.getByTestId('action-cancel').click();
});

test('O2.6, O2.7 "Quota": set from the bar of the quotas; change and "Remove the quota" from the detail of the one open only, never in the bar', async ({ page }) => {
  await page.goto('/c/atelier/security?tab=quotas');
  await expect(page.getByTestId('action-bar').getByTestId('quota-new')).toBeVisible();
  await expect(page.getByTestId('quota-row').first()).toBeVisible();
  await expect(page.getByTestId('action-bar').getByTestId('quota-change')).toHaveCount(0);
  await expect(page.getByTestId('action-bar').getByTestId('quota-delete')).toHaveCount(0);
  await page.getByTestId('quota-row').first().click();
  await expect(page.getByTestId('quota-change')).toHaveCount(1);
  await expect(page.getByTestId('quota-delete')).toHaveCount(1);
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await page.getByTestId('quota-new').click();
  await expect(page.getByTestId('action-panel')).toBeVisible();
});

test('O2.9 a principal opened from the flow, accounts not read: nothing changes or removes an account, the accounts offer its creation', async ({ page }) => {
  await page.goto('/c/atelier/security?open=p:User:x');
  await expect(page.getByTestId('action-bar')).toBeVisible();
  await expect(page.getByRole('heading', { name: 'x', exact: true })).toBeVisible();
  await expect(page.getByTestId('user-password')).toHaveCount(0);
  await expect(page.getByTestId('user-delete')).toHaveCount(0);
  await panel(page, 'security-tab-users');
  await expect(page.getByTestId('user-new')).toHaveCount(1);
  await page.getByTestId('user-new').click();
  await expect(page.getByTestId('action-panel')).toBeVisible();
  await expect(page.getByTestId('scram-user')).toBeVisible();
});

test('O2 review: an account opened on the Accounts part is no longer aimed at from another part', async ({ page }) => {
  await page.goto('/c/atelier/security?tab=users');
  await view(page, 'security-view-table');
  await openAccount(page);
  await expect(page.getByTestId('user-password')).toHaveCount(1);
  await expect(page.getByTestId('user-delete')).toHaveCount(1);
  await page.getByTestId('security-tab-acls').click();
  await expect(page.getByTestId('acl-new')).toHaveCount(1);
  await expect(page.getByTestId('user-password')).toHaveCount(0);
  await expect(page.getByTestId('user-delete')).toHaveCount(0);
});

test('O2.9 without actions.security, or for a reader, no gesture and no tick on the views, an account or a quota open; the export stays', async ({ page, browser }) => {
  const gestures = ['acl-new', 'acls-delete', 'user-new', 'user-password', 'user-delete', 'quota-new', 'quota-change', 'quota-delete', 'acl-select', 'acl-select-all', 'principal-sheet-create', 'principal-sheet-remove', 'principal-sheet-remove-ticked'];
  async function nothing(p: Page) {
    for (const g of gestures) await expect(p.getByTestId(g)).toHaveCount(0);
    await expect(p.getByTestId('export-button')).toHaveCount(1);
  }
  async function none(p: Page, path: string) {
    await p.goto(path);
    for (const v of VIEWS) {
      await show(p, v);
      await nothing(p);
    }
    // Where there is an account and a quota to open, their details offer nothing either.
    await panel(p, 'security-tab-users');
    await view(p, 'security-view-table');
    if (await p.getByTestId('user-row').count()) {
      await openAccount(p);
      await expect(p.getByTestId('account-detail-team')).toBeVisible();
      await nothing(p);
    }
    await panel(p, 'security-tab-quotas');
    if (await p.getByTestId('quota-row').count()) {
      await p.getByTestId('quota-row').first().click();
      await nothing(p);
    }
  }
  for (const c of ['wide', 'banc']) await none(page, `/c/${c}/security`);
  const ctx = await browser.newContext({ baseURL, locale: 'fr-FR' });
  const reader = await ctx.newPage();
  await login(reader, 'lecteur');
  await none(reader, '/c/atelier/security');
  // On atelier there is one of each: the loop above did open them.
  await panel(reader, 'security-tab-users');
  await expect(reader.getByTestId('user-row').first()).toBeVisible();
  await panel(reader, 'security-tab-quotas');
  await expect(reader.getByTestId('quota-row').first()).toBeVisible();
  await ctx.close();
});

test('O2.9 at 1280 px the one gesture of each part holds on the line of the title', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/c/atelier/security');
  const title = page.getByRole('heading', { level: 1 });
  for (const [tab, g] of [['acls', 'acl-new'], ['users', 'user-new'], ['quotas', 'quota-new']]) {
    await panel(page, `security-tab-${tab}`);
    await expect(page.getByTestId('action-bar').getByRole('button')).toHaveCount(1);
    const h = (await title.boundingBox())!;
    const b = (await page.getByTestId(g).boundingBox())!;
    expect(Math.abs(h.y + h.height / 2 - (b.y + b.height / 2)), g).toBeLessThan(8);
  }
});
