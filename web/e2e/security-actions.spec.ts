import { test, expect, type Page } from '@playwright/test';
import { act, actionCall, login } from './helpers';
import { baseURL } from './ports';
import { eventsList } from './exploitation-helpers';
import { view } from './frame-helpers';
import { closeFilters, openFilters } from './organisation-helpers';

// The changes of the security: ACLs (one, or the recipe of a producer), a SCRAM
// account whose password is shown once, a quota set then removed. Everything is
// written on `atelier`, the one cluster open to them (actions.security, e2e/serve.sh);
// `wide` is open to actions only, `banc` to nothing. The simulated cluster keeps
// what it is given in memory, so the names here are the tests' own.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const aclRows = (page: Page) => page.getByTestId('acl-row');

async function filterACLs(page: Page, principal: string) {
  await openFilters(page);
  await page.getByTestId('security-principal-filter').fill(principal);
  await expect(page).toHaveURL(new RegExp(`principal=${principal}`));
  await closeFilters(page);
}

test('an ACL made with the form shows who gains what in its preview, is listed once written, and goes with the selection', async ({ page }) => {
  const reader = `e2e-reader-${Date.now()}`;
  await page.goto('/c/atelier/security');
  await view(page, 'security-view-table');
  await expect(page.getByTestId('security-acls')).toBeVisible();
  await page.getByTestId('acl-new').click();
  await expect(page.getByTestId('action-panel')).toBeVisible();
  // Nothing to preview until the form says something usable.
  await expect(page.getByTestId('action-preview-button')).toBeDisabled();
  await page.getByTestId('acl-who').fill(`User:${reader}`);
  await page.getByTestId('acl-name').fill('orders');
  await page.getByTestId('acl-operations-Read').click();
  await page.getByTestId('action-preview-button').click();

  await expect(page.getByTestId('plan-acl-binding')).toHaveCount(1);
  const row = page.locator(`[data-testid="plan-rights-row"][data-principal="User:${reader}"]`);
  // Read gives Describe: the preview says so.
  await expect(row).toHaveAttribute('data-gains', 'Read,Describe');
  await expect(row).toHaveAttribute('data-losses', '');
  await expect(page.getByTestId('action-warning-koncierge_unknown')).toBeVisible();
  await page.screenshot({ path: 'test-results/security/acl-preview.png' });
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);

  await filterACLs(page, reader);
  await expect(aclRows(page)).toHaveCount(1);
  await expect(aclRows(page).first()).toHaveAttribute('data-operation', 'Read');
  await expect(aclRows(page).first()).toHaveAttribute('data-name', 'orders');

  // The same again: nothing to do, and it says so.
  await page.getByTestId('acl-new').click();
  await page.getByTestId('acl-who').fill(`User:${reader}`);
  await page.getByTestId('acl-name').fill('orders');
  await page.getByTestId('acl-operations-Read').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-blocker-no_change')).toBeVisible();
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
  await page.getByTestId('action-cancel').click();

  // Deleted from the list: the preview says who loses what.
  await aclRows(page).first().getByTestId('acl-select').check();
  await page.getByTestId('acls-delete').click();
  await expect(page.locator(`[data-testid="plan-rights-row"][data-principal="User:${reader}"]`)).toHaveAttribute('data-losses', 'Read,Describe');
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(aclRows(page)).toHaveCount(0);
});

test('the ACLs of an account that has a team go too, from the table and from its detail: the team of the list is not sent', async ({ page }) => {
  // The accounts that start with orders- are of the team sales (serve.sh): the list says it on each of their ACLs.
  const user = `orders-e2e-${Date.now()}`;
  const acl = { resource_type: 'topic', pattern: 'literal', principal: `User:${user}`, host: '*', permission: 'allow' };
  await act(page, { kind: 'acl.create', acls: [{ ...acl, name: 'orders', operation: 'Read' }, { ...acl, name: 'payments', operation: 'Read' }] });
  const losses = page.locator(`[data-testid="plan-rights-row"][data-principal="User:${user}"]`);
  await page.goto('/c/atelier/security');
  await view(page, 'security-view-table');
  await filterACLs(page, user);
  await expect(aclRows(page)).toHaveCount(2);
  await expect(page.getByTestId('acl-team').first()).toHaveText('Équipe sales');
  await aclRows(page).first().getByTestId('acl-select').check();
  await page.getByTestId('acls-delete').click();
  await expect(losses).toHaveCount(1);
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(aclRows(page)).toHaveCount(1);

  await page.goto(`/c/atelier/security?by=account&open=p:User:${user}`);
  await page.getByTestId('principal-sheet-remove').click();
  await expect(losses).toHaveCount(1);
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  const left = (await (await page.request.get(`/api/v1/clusters/atelier/security/acls?principal=User:${user}`)).json()) as { total: number };
  expect(left.total).toBe(0);
});

test('the recipe of a producer, from the access of a topic, is filled in, previewed ACL by ACL, and gives the rights', async ({ page }) => {
  await page.goto('/c/atelier/t/orders?tab=access');
  await page.getByTestId('access-view-table').click();
  await expect(page.getByTestId('access-table')).toBeVisible();
  await page.getByTestId('access-producer').click();
  await expect(page.getByTestId('acl-topic')).toHaveValue('orders');
  // A bare name is a user.
  await page.getByTestId('acl-who').fill('e2e-producer');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-acl-binding')).toHaveCount(3);
  for (const op of ['Write', 'Describe', 'Create'])
    await expect(page.locator(`[data-testid="plan-acl-binding"][data-principal="User:e2e-producer"][data-operation="${op}"]`)).toHaveCount(1);
  await expect(page.locator('[data-testid="plan-rights-row"][data-principal="User:e2e-producer"]')).toHaveAttribute('data-gains', 'Write,Create,Describe');
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  // The access of the topic is read again at once.
  const mine = page.locator('[data-testid="access-row"][data-principal="User:e2e-producer"]');
  await expect(mine.locator('[data-op="Write"][data-effect="allow"]')).toBeVisible();
  await expect(mine.locator('[data-op="Create"][data-effect="allow"]')).toBeVisible();

  // A consumer, from the same tab, starts from the same topic.
  await page.getByTestId('access-consumer').click();
  await expect(page.getByTestId('acl-topic')).toHaveValue('orders');
  await page.getByTestId('acl-who').fill('e2e-consumer');
  await page.getByTestId('acl-group').fill('e2e-group');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-acl-binding')).toHaveCount(3);
  await expect(page.locator('[data-testid="plan-acl-binding"][data-operation="Read"]')).toHaveCount(2);
  await page.getByTestId('action-cancel').click();
});

test('a SCRAM account is created, its password is shown once and is kept nowhere', async ({ page }) => {
  await page.goto('/c/atelier/security?tab=users');
  await view(page, 'security-view-table');
  await expect(page.getByTestId('security-users')).toBeVisible();
  await page.getByTestId('user-new').click();
  await page.getByTestId('scram-user').fill('e2e-service');
  await page.getByTestId('action-preview-button').click();
  // The preview speaks of the credentials, never of the secret.
  await expect(page.getByTestId('plan-scram-before')).toContainText('le compte n’existe pas');
  await expect(page.getByTestId('plan-scram-after')).toContainText('SCRAM-SHA-512');
  await expect(page.getByTestId('plan-scram-after')).toContainText(/8\s192/);
  await page.getByTestId('action-confirm').click();

  await expect(page.getByTestId('secret')).toBeVisible();
  const password = (await page.getByTestId('secret-value').innerText()).trim();
  expect(password).toHaveLength(24);
  await expect(page.getByTestId('secret')).toContainText('ne sera plus montré');
  await expect(page.locator('[data-testid="user-row"][data-user="e2e-service"]')).toBeVisible();
  await page.screenshot({ path: 'test-results/security/secret.png' });

  // Nowhere else: not in the journal, not in what the API says of the accounts.
  const trail = await (await page.request.get('/api/v1/audit?cluster=atelier&limit=20')).text();
  expect(trail).toContain('action.scram.upsert');
  expect(trail).not.toContain(password);
  expect(await (await page.request.get('/api/v1/clusters/atelier/security/users?q=e2e-service')).text()).not.toContain(password);

  // Closed, or the page read again: it is gone.
  await page.getByTestId('secret-close').click();
  await expect(page.getByTestId('secret')).toHaveCount(0);
  await page.reload();
  await expect(page.locator('[data-testid="user-row"][data-user="e2e-service"]')).toBeVisible();
  await expect(page.getByTestId('secret')).toHaveCount(0);
  await expect(page.locator('body')).not.toContainText(password);

  // A password typed is used and not shown.
  await page.locator('[data-testid="user-row"][data-user="e2e-service"] td').nth(1).click();
  await page.getByTestId('user-password').click();
  await page.getByTestId('scram-password-how-typed').click();
  await page.getByTestId('scram-password').fill('typed-by-the-operator');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-warning-scram_replaces')).toBeVisible();
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(page.getByTestId('secret')).toHaveCount(0);
  expect(await (await page.request.get('/api/v1/audit?cluster=atelier&limit=20')).text()).not.toContain('typed-by-the-operator');

  // Deleted: the name is typed again.
  await page.locator('[data-testid="user-row"][data-user="e2e-service"] td').nth(1).click();
  await page.getByTestId('user-delete').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-retype')).toBeVisible();
  await page.getByTestId('action-typed').fill('e2e-service');
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(page.locator('[data-testid="user-row"][data-user="e2e-service"]')).toHaveCount(0);

  // The journal has the three, with their target, and none of the passwords.
  await page.goto('/c/atelier/journal');
  await view(page, 'audit-view-table');
  const entry = (action: string) => page.locator(`[data-testid="journal-entry"][data-action="${action}"][data-target="e2e-service"]`);
  await expect(entry('action.scram.upsert')).toHaveCount(2);
  await expect(entry('action.scram.delete')).toHaveCount(1);
  await expect(page.locator('body')).not.toContainText(password);
  await expect(page.locator('body')).not.toContainText('typed-by-the-operator');
});

test('a quota is set on notches, read back as it was set, and removed', async ({ page }) => {
  const limited = `e2e-limited-${Date.now()}`;
  await page.goto('/c/atelier/security?tab=quotas');
  await expect(page.getByTestId('security-quotas')).toBeVisible();
  await page.getByTestId('quota-new').click();
  await page.getByTestId('quota-name-user').fill(limited);
  await page.getByTestId('quota-set-producer_byte_rate').check();
  await page.getByTestId('quota-producer_byte_rate-mark-10').click();
  await expect(page.getByTestId('quota-producer_byte_rate-words')).toContainText('10');
  await page.getByTestId('action-preview-button').click();
  const key = page.getByTestId('plan-quota-producer_byte_rate');
  await expect(key).toHaveAttribute('data-before', '');
  await expect(key).toHaveAttribute('data-after', String(10 * 1024 * 1024));
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);

  const row = page.locator(`[data-testid="quota-row"][data-entity="user=${limited}"]`);
  await expect(row).toBeVisible();
  await expect(row.locator('[data-key="producer_byte_rate"]')).toHaveAttribute('data-value', String(10 * 1024 * 1024));

  // Changed to a value between the notches, behind the slider: the preview has both.
  await row.click();
  await page.getByTestId('quota-change').click();
  await page.getByTestId('quota-producer_byte_rate-exact-open').click();
  await page.getByTestId('quota-producer_byte_rate-exact').fill('12');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-quota-producer_byte_rate')).toHaveAttribute('data-before', String(10 * 1024 * 1024));
  await expect(page.getByTestId('plan-quota-producer_byte_rate')).toHaveAttribute('data-after', String(12 * 1024 * 1024));
  await page.getByTestId('action-cancel').click();

  await page.getByTestId('quota-delete').click();
  await expect(page.getByTestId('plan-quota-producer_byte_rate')).toHaveAttribute('data-before', String(10 * 1024 * 1024));
  await expect(page.getByTestId('plan-quota-producer_byte_rate')).toHaveAttribute('data-after', '');
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(row).toHaveCount(0);
});

test('without actions.security, or for a reader, there is nothing to click', async ({ page, browser }) => {
  // wide: open to actions, not to its security; banc: open to nothing.
  for (const c of ['wide', 'banc']) {
    await page.goto(`/c/${c}/security?tab=users`);
    await view(page, 'security-view-table');
    // With no account, the card says so in place of the table.
    await expect(page.getByTestId('account-cards')).toBeVisible();
    await expect(page.getByTestId('security-users').or(page.getByTestId('security-none'))).toBeVisible();
    await expect(page.getByTestId('user-new')).toHaveCount(0);
    await page.goto(`/c/${c}/security?tab=quotas`);
    await expect(page.getByTestId('security-quotas')).toBeVisible();
    await expect(page.getByTestId('quota-new')).toHaveCount(0);
  }
  // Behind the interface, the same: the door is named.
  for (const path of ['plan', 'execute'] as const) {
    const r = await actionCall(page, path, { kind: 'quota.set', entity: [{ type: 'user', name: 'x' }], limits: { producer_byte_rate: 1 } }, 'wide');
    expect(r.status()).toBe(403);
    expect((await r.json()).code).toBe('security_actions_disabled');
  }
  // atelier is open: the buttons are there for the operator.
  await page.goto('/c/atelier/security');
  await view(page, 'security-view-table');
  await expect(page.getByTestId('acl-new')).toBeVisible();

});

// Apart from the test above, which with it did not hold in the time of one test.
test('a reader of a cluster open to the security sees it and cannot change it', async ({ browser }) => {
  const ctx = await browser.newContext({ baseURL, locale: 'fr-FR' });
  const reader = await ctx.newPage();
  await login(reader, 'lecteur');
  await reader.goto('/c/atelier/security');
  await view(reader, 'security-view-table');
  await expect(reader.getByTestId('security-acls')).toBeVisible();
  await expect(reader.getByTestId('acl-new')).toHaveCount(0);
  await expect(reader.getByTestId('acl-select')).toHaveCount(0);
  await reader.goto('/c/atelier/security?tab=users');
  await view(reader, 'security-view-table');
  await expect(reader.getByTestId('security-users')).toBeVisible();
  await expect(reader.getByTestId('user-new')).toHaveCount(0);
  await expect(reader.getByTestId('user-delete')).toHaveCount(0);
  await reader.goto('/c/atelier/t/orders?tab=access');
  await reader.getByTestId('access-view-table').click();
  await expect(reader.getByTestId('access-table')).toBeVisible();
  await expect(reader.getByTestId('access-producer')).toHaveCount(0);
  const refused = await actionCall(reader, 'plan', { kind: 'quota.set', entity: [{ type: 'user', name: 'x' }], limits: { producer_byte_rate: 1 } });
  expect(refused.status()).toBe(403);
  await ctx.close();
});

test('a limit on the client id of Koncierge is warned of, not blocked', async ({ page }) => {
  await page.goto('/c/atelier/security?tab=quotas');
  await page.getByTestId('quota-new').click();
  await page.getByTestId('quota-kind-client-id').click();
  await page.getByTestId('quota-name-client-id').fill('etl');
  await page.getByTestId('quota-set-request_percentage').check();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-quota-request_percentage')).toBeVisible();
  // Another client: nothing to say.
  await expect(page.getByTestId('action-warning-koncierge_quota')).toHaveCount(0);
  // Koncierge reads with the client id `koncierge`: a low limit slows every screen.
  await page.getByTestId('quota-name-client-id').fill('koncierge');
  await page.getByTestId('action-preview-button').click();
  const warning = page.getByTestId('action-warning-koncierge_quota');
  await expect(warning).toContainText('compte de Koncierge');
  await expect(warning).toContainText('client-id=koncierge');
  await expect(page.getByTestId('action-confirm')).toBeEnabled();
  await page.screenshot({ path: 'test-results/security/quota-koncierge.png' });
  await page.getByTestId('action-cancel').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
});

// The ACLs are read for the journal at the pace of the configurations (2 s on `atelier`, e2e/serve.sh): the one the form
// writes is told as an event "by <who> (Koncierge)" with the link to the entry of the audit trail that holds it. The
// first reading after the start is the reference, long past by the time a test runs.
test('an ACL written by the form is in the journal as made by Koncierge, with the link to its entry of the audit trail', async ({ page }) => {
  test.setTimeout(60_000);
  // A topic of its own (an ACL may name one that does not exist), so that the search of the journal finds this event alone.
  const stamp = Date.now();
  const principal = `User:e2e-journal-${stamp}`;
  const resource = `e2e-journal-${stamp}`;
  const acls = [{ resource_type: 'topic', pattern: 'literal', name: resource, principal, host: '*', operation: 'Read', permission: 'allow' }];
  const plan = await (await actionCall(page, 'plan', { kind: 'acl.create', acls })).json();
  const r = await actionCall(page, 'execute', { kind: 'acl.create', acls, fingerprint: plan.fingerprint, confirm: plan.confirm });
  expect(r.ok(), await r.text()).toBe(true);

  await page.goto(`/c/atelier/events?win=1h&kind=acl&q=${resource}`);
  await eventsList(page);
  const line = page.locator('[data-testid="events-line"][data-type="acl_added"]');
  // The next reading of the ACLs, and the next of the journal.
  await expect(async () => {
    await page.reload();
    await expect(line.first()).toBeVisible({ timeout: 2000 });
  }).toPass({ timeout: 45_000 });
  const what = line.first().getByTestId('events-sentence');
  await expect(what).toContainText(`ACL ajoutée : ${principal} Allow Read sur Topic ${resource}`);
  await expect(what.getByTestId('events-origin')).toContainText('par admin (Koncierge)');
  await expect(what.getByTestId('events-origin')).toContainText('audit de admin');
  // The object is the topic, and the audit link opens its entry.
  // The way to it is in the sheet of the line, chosen by its date.
  await line.first().locator('td').first().click();
  await expect(page.getByTestId('event-sheet-object')).toContainText(resource);
  await expect(page.getByTestId('event-sheet-see')).toHaveAttribute('href', new RegExp(`/c/atelier/t/${resource}`));
  await what.getByTestId('events-audit').click();
  await expect(page).toHaveURL(/\/c\/atelier\/journal\?.*entry=\d+/);
  await page.screenshot({ path: 'test-results/security/acl-journal.png' });
});
