import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { prefs, screen, todo, view } from './frame-helpers';
import { topicTab } from './donnees-helpers';
import { openFilters, closeFilters } from './organisation-helpers';

// The security of a cluster, read: the ACLs, the SCRAM accounts, the quotas and the
// rights of a principal; who has access to a topic or a group. `banc` and
// `atelier` run `sim: small` (an authorizer, brokers that tell super.users),
// `large` an authorizer whose settings are hidden, `wide` none. (e2e/serve.sh)

test.beforeEach(async ({ page }) => {
  await login(page);
});

const rows = (page: import('@playwright/test').Page) => page.getByTestId('acl-row');

test('the menu of the cluster opens it: the ACLs first, read now, with what the brokers say of super.users', async ({ page }) => {
  await page.goto('/c/banc');
  await screen(page, 'tab-security');
  await expect(page).toHaveURL(/\/c\/banc\/security$/);
  await expect(page.getByTestId('tab-security')).toHaveAttribute('aria-current', 'page');
  await view(page, 'security-view-table');
  await expect(page.getByTestId('security-tab-acls')).toHaveAttribute('aria-current', 'page');
  await expect(page.getByTestId('security-acls')).toBeVisible();
  expect(await rows(page).count()).toBeGreaterThan(30);
  // Read now, and it says so: the band of dates does not apply.
  await expect(page.getByTestId('security-now')).toContainText('Lu maintenant');
  await expect(page.getByTestId('time-band-off')).toContainText('La sécurité se lit au présent');
  // The brokers of the small cluster tell their settings.
  await expect(page.getByTestId('security-supers')).toContainText('User:koncierge');
  // The default is read in the sheet of the settings, opened by the indicator of the authorizer.
  await page.getByTestId('security-authorizer').click();
  await expect(page.getByTestId('security-allow')).toContainText('allow.everyone.if.no.acl.found : false');
  await expect(page.getByTestId('security-authorizer')).toContainText('StandardAuthorizer');
  await page.screenshot({ path: 'test-results/security/acls.png' });
});

test('the filters are blocks with “Tous”, the search narrows, and all of it is in the address', async ({ page }) => {
  await page.goto('/c/banc/security');
  await view(page, 'security-view-table');
  await expect(rows(page).first()).toBeVisible();
  const all = await rows(page).count();

  await openFilters(page);
  await page.getByTestId('security-permission-deny').click();
  await expect(page).toHaveURL(/permission=deny/);
  await expect(page.getByTestId('security-permission-deny')).toHaveAttribute('aria-pressed', 'true');
  await expect(rows(page).first()).toHaveAttribute('data-permission', 'deny');
  const denied = await rows(page).count();
  expect(denied).toBeGreaterThan(0);
  expect(denied).toBeLessThan(all);
  for (const p of await rows(page).evaluateAll((l) => l.map((e) => e.getAttribute('data-permission')))) expect(p).toBe('deny');

  await page.getByTestId('security-permission-all').click();
  await expect(page).not.toHaveURL(/permission=/);
  await expect.poll(() => rows(page).count()).toBe(all);

  await page.getByTestId('security-type-group').click();
  await expect(page).toHaveURL(/type=group/);
  await expect.poll(async () => (await rows(page).evaluateAll((l) => [...new Set(l.map((e) => e.getAttribute('data-resource')))])).join()).toBe('group');

  await page.getByTestId('security-type-all').click();
  await page.getByTestId('security-operation-Read').click();
  await expect(page).toHaveURL(/operation=Read/);
  await expect.poll(async () => (await rows(page).locator('td:nth-child(5)').allTextContents()).every((o) => o === 'Read')).toBe(true);
  await page.getByTestId('security-operation-all').click();

  // The search is found anywhere in the principal; the address keeps it, a reload too.
  await closeFilters(page);
  await page.getByTestId('security-principal-filter').fill('contractor');
  await expect(page).toHaveURL(/principal=contractor/);
  await expect.poll(async () => (await rows(page).evaluateAll((l) => l.map((e) => e.getAttribute('data-principal')))).every((p) => p === 'User:contractor')).toBe(true);
  expect(await rows(page).count()).toBeGreaterThanOrEqual(3);
  await page.reload();
  await expect(page.getByTestId('security-principal-filter')).toHaveValue('contractor');
  await expect(rows(page).first()).toHaveAttribute('data-principal', 'User:contractor');

  // Nothing matches: it says so.
  await page.getByTestId('security-principal-filter').fill('nobody-at-all');
  await expect(page.getByTestId('security-none')).toContainText('Aucune ACL ne correspond');
});

test('a name “covers” a resource: the ACLs of its name, of the wildcard and of its prefixes', async ({ page }) => {
  await page.goto('/c/banc/security?type=topic&name=clickstream&match=resource');
  await view(page, 'security-view-table');
  await openFilters(page);
  await expect(page.getByTestId('security-mode-resource')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('security-mode-note')).toContainText('joker');
  const names = await rows(page).locator('td:nth-child(2)').allTextContents();
  expect(names.length).toBeGreaterThanOrEqual(4);
  for (const n of names) expect(n).toMatch(/^(clickstream|\*)/);
  await expect(rows(page).filter({ hasText: 'User:*' })).toHaveCount(1);
  // As text, “click” is found in the name of the topic only.
  await page.getByTestId('security-mode-text').click();
  await closeFilters(page);
  await page.getByTestId('security-name-filter').fill('click');
  await expect.poll(async () => (await rows(page).locator('td:nth-child(2)').allTextContents()).every((n) => n.includes('click'))).toBe(true);
});

test('a page of ACLs at a time on a cluster with tens of thousands', async ({ page }) => {
  await page.goto('/c/large/security');
  await view(page, 'security-view-table');
  await expect(page.getByTestId('security-range')).toContainText('1–100 sur');
  const first = await rows(page).first().textContent();
  expect(await rows(page).count()).toBe(100);
  await page.getByTestId('security-next').click();
  await expect(page).toHaveURL(/offset=100/);
  await expect(page.getByTestId('security-range')).toContainText('101–200 sur');
  expect(await rows(page).first().textContent()).not.toBe(first);
  await expect(page.getByTestId('security-prev')).toBeEnabled();
  // The settings that real brokers hide are not visible: it says so, it does not guess.
  await expect(page.getByTestId('security-supers-unknown')).toContainText('super.users n’est pas visible');
  await page.getByTestId('security-authorizer').click();
  await expect(page.getByTestId('security-allow')).toContainText('inconnu');
  // A search over the 25,000 topics answers at once.
  await openFilters(page);
  await page.getByTestId('security-type-topic').click();
  await closeFilters(page);
  await page.getByTestId('security-principal-filter').fill('iot-orders-consumer');
  await expect.poll(() => rows(page).count()).toBeGreaterThan(0);
});

test('a click on a principal opens its rights; a click on a topic opens the topic', async ({ page }) => {
  await page.goto('/c/banc/security?principal=contractor');
  await view(page, 'security-view-table');
  await page.getByTestId('acl-principal').first().click();
  await expect(page).toHaveURL(/open=p%3AUser%3Acontractor/);
  await expect(page.getByTestId('security-tab-principal')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('security-principal-name')).toHaveText('User:contractor');
  await expect(page.getByTestId('security-principal-notsuper')).toBeVisible();
  await view(page, 'security-principal-view-table');
  // A right and its denial: the denial wins, and shows.
  const audit = page.getByTestId('pattern-row').filter({ has: page.getByTestId('pattern-resource'), hasText: 'audit-log' });
  await expect(audit.locator('[data-op="Read"][data-effect="deny"]')).toBeVisible();
  // Written from one host only.
  await expect(audit.locator('[data-op="Write"][data-effect="allow"][data-host="10.1.2.3"]')).toBeVisible();
  // What everyone has counts for it as well.
  await expect(page.getByTestId('pattern-row').filter({ hasText: 'clickstream' }).locator('[data-op="Read"][data-effect="allow"]')).toBeVisible();
  await page.screenshot({ path: 'test-results/security/principal.png' });
  await audit.getByTestId('pattern-resource').click();
  await expect(page).toHaveURL(/\/c\/banc\/t\/audit-log/);
  await expect(page.getByRole('heading', { name: 'audit-log' })).toBeVisible();

  // Chosen by hand, a prefix says how many topics it covers.
  await page.goto('/c/large/security?tab=principal');
  await expect(page.getByTestId('security-principal-hint')).toBeVisible();
  await page.getByTestId('security-principal-input').fill('User:iot-orders-consumer');
  await page.getByTestId('security-principal-show').click();
  await expect(page).toHaveURL(/open=p%3AUser%3Aiot-orders-consumer/);
  await view(page, 'security-principal-view-table');
  const prefix = page.locator('[data-testid="pattern-row"][data-pattern="prefixed"]').first();
  await expect(prefix).toBeVisible();
  await expect(prefix.getByTestId('pattern-covers')).toContainText(/\d+ topics?/);
  await expect(page.getByTestId('security-principal-super-unknown')).toBeVisible();
});

test('the accounts show their mechanisms and never a secret; the quotas their entities and their limits', async ({ page }) => {
  await page.goto('/c/banc/security');
  await view(page, 'security-view-table');
  await page.getByTestId('security-tab-users').click();
  await expect(page).toHaveURL(/tab=users/);
  await expect(page.getByTestId('security-users')).toBeVisible();
  await expect(page.getByTestId('user-row').filter({ hasText: 'contractor' })).toContainText('SCRAM-SHA-256');
  expect(await page.getByTestId('user-row').count()).toBeGreaterThan(5);
  await expect(page.locator('main')).not.toContainText(/password|mot de passe/i);
  await page.getByTestId('security-user-filter').fill('ops');
  await expect(page.getByTestId('user-row')).toHaveCount(1);
  await page.getByTestId('user-rights').click();
  await expect(page).toHaveURL(/open=p%3AUser%3Aops/);
  await view(page, 'security-principal-view-table');
  await expect(page.getByTestId('pattern-row').first()).toBeVisible();

  await page.goto('/c/banc/security?tab=quotas');
  await expect(page.getByTestId('security-quotas')).toBeVisible();
  await expect(page.getByTestId('quota-row').first()).toBeVisible();
  const quotas = await page.getByTestId('quota-row').count();
  expect(quotas).toBeGreaterThan(5);
  await expect(page.getByTestId('quota-row').filter({ hasText: 'défaut' }).first()).toBeVisible();
  await expect(page.getByTestId('quota-row').filter({ hasText: 'bob user' })).toHaveCount(0);
  await openFilters(page);
  await page.getByTestId('security-entity-ip').click();
  await expect(page).toHaveURL(/entity=ip/);
  await expect.poll(() => page.getByTestId('quota-row').count()).toBe(2);
  await expect(page.getByTestId('quota-row').filter({ hasText: '10.9.9.9' }).locator('[data-testid="quota-limit"][data-key="connection_creation_rate"]')).toHaveCount(1);
  await page.getByTestId('security-entity-all').click();
  await page.getByTestId('security-quota-filter').fill('contractor');
  await expect.poll(() => page.getByTestId('quota-row').count()).toBe(2);
  await expect(page.getByTestId('quota-row').filter({ hasText: 'etl client-id' })).toContainText('0,50 MiB/s'); // the unit of the column, set by the largest value of the page, not of the row
  await page.screenshot({ path: 'test-results/security/quotas.png' });
});

test('a topic says who has access to it and for what, and leads to the ACLs that cover it', async ({ page }) => {
  await page.goto('/c/banc/t/clickstream?tab=placement');
  await topicTab(page, 'access');
  await expect(page).toHaveURL(/(?=.*tab=config)(?=.*view=access)/);
  // The dots are the way in; the table of the rights is the last view.
  await expect(page.getByTestId('access-dots')).toBeVisible();
  await page.getByTestId('access-view-table').click();
  await expect(page.getByTestId('access-table')).toBeVisible();
  await expect(page.locator('[data-testid="access-row"][data-principal="User:clickstream-consumer"] [data-op="Read"][data-effect="allow"]')).toBeVisible();
  // Everyone reads it, and the producers too through that.
  await expect(page.locator('[data-testid="access-row"][data-principal="User:*"] [data-op="Read"][data-effect="allow"]')).toBeVisible();
  await expect(page.locator('[data-testid="access-row"][data-principal="User:clickstream-producer"] [data-op="Write"]')).toBeVisible();
  await expect(page.getByTestId('access-supers')).toContainText('User:koncierge');

  // A denial is shown as one.
  await page.goto('/c/banc/t/audit-log?tab=access');
  await page.getByTestId('access-view-table').click();
  await expect(page.locator('[data-testid="access-row"][data-principal="User:contractor"] [data-op="Read"][data-effect="deny"]')).toBeVisible();
  await page.locator('[data-testid="access-row"][data-principal="User:contractor"] [data-testid="access-principal"]').click();
  await expect(page).toHaveURL(/security\?open=p%3AUser%3Acontractor/);

  // The way to the screen of the security, filtered.
  await page.goto('/c/banc/t/clickstream?tab=access');
  await page.getByTestId('access-acls').click();
  await expect(page).toHaveURL(/\/c\/banc\/security\?tab=acls&type=topic&name=clickstream&match=resource/);
  await expect(page.getByTestId('security-name-filter')).toHaveValue('clickstream');
  await view(page, 'security-view-table');
  expect(await rows(page).count()).toBeGreaterThanOrEqual(4);
  await page.screenshot({ path: 'test-results/security/access-topic.png' });
});

test('a group says who has access to it', async ({ page }) => {
  await page.goto('/c/banc/g/billing');
  await page.getByTestId('group-view-access').click();
  await expect(page).toHaveURL(/view=access/);
  await view(page, 'access-view-table');
  await expect(page.getByTestId('access-table')).toBeVisible();
  await expect(page.locator('[data-testid="access-row"][data-principal="User:ops"] [data-op="Describe"][data-effect="allow"]')).toBeVisible();
  await expect(page.getByTestId('access-acls')).toHaveAttribute('href', /type=group&name=billing&match=resource/);
  // No filter of topics on this view.
  await expect(page.getByTestId('group-filter')).toHaveCount(0);
});

test('a cluster without an authorizer says so, on the screen and on a topic', async ({ page }) => {
  await page.goto('/c/wide/security');
  await expect(page.getByTestId('security-state-no_authorizer')).toContainText('n’a pas d’autorisateur');
  await expect(page.getByTestId('security-acls')).toHaveCount(0);
  await expect(page.getByTestId('security-allow')).toHaveCount(0);
  // The accounts do not need an authorizer: none, and it says so too.
  await view(page, 'security-view-table');
  await page.getByTestId('security-tab-users').click();
  await expect(page.getByTestId('security-state-no_authorizer')).toHaveCount(0);
  await expect(page.getByTestId('security-none')).toContainText('Aucun compte SCRAM');

  await page.goto('/c/wide/t/ingest.orders.0000?tab=access');
  await expect(page.getByTestId('access')).toBeVisible();
  await expect(page.getByTestId('security-state-no_authorizer')).toBeVisible();
  await expect(page.getByTestId('access-table')).toHaveCount(0);
  await page.screenshot({ path: 'test-results/security/no-authorizer.png' });
});

test('in English', async ({ page }) => {
  await page.goto('/c/banc/security?tab=principal&principal=User%3Acontractor');
  await prefs(page).lang('en');
  await expect(page.getByTestId('security-now')).toContainText('Read now');
  await expect(page.getByTestId('security-principal-super')).toHaveCount(0);
  await expect(page.getByTestId('security-principal-notsuper')).toContainText('not in super.users');
  await prefs(page).lang('fr');
  await expect(page.getByTestId('security-now')).toContainText('Lu maintenant');
});

test('a reader may look, and the API answers him', async ({ browser }) => {
  const reader = await browser.newContext({ locale: 'fr-FR' });
  const rp = await reader.newPage();
  await login(rp, 'lecteur');
  await rp.goto('/c/banc/security');
  await view(rp, 'security-view-table');
  await expect(rp.getByTestId('security-acls')).toBeVisible();
  const r = await rp.request.get('/api/v1/clusters/banc/security/access?resource=topic:orders');
  expect(r.status()).toBe(200);
  await reader.close();
});

test('a denial of another pattern is told on the prefix it cuts into', async ({ page }) => {
  // The contractor reads a family by its prefix, and a literal ACL denies it one topic of it.
  await page.goto('/c/large/security?tab=principal&principal=User%3Acontractor');
  await view(page, 'security-principal-view-table');
  const prefix = page.locator('[data-testid="pattern-row"][data-pattern="prefixed"]').filter({ has: page.getByTestId('pattern-denied') }).first();
  await expect(prefix).toBeVisible();
  await expect(prefix.locator('[data-op="Read"][data-effect="allow"]')).toBeVisible();
  const denied = prefix.getByTestId('pattern-denied');
  await expect(denied).toHaveAttribute('data-count', '1');
  await expect(denied).toContainText(/Refusé par : deny Read \S+ · User:contractor · \*/);
  // The topic it names is told as denied in its own row.
  const name = (await denied.textContent())!.match(/deny Read (\S+) ·/)![1];
  await expect(page.getByTestId('pattern-row').filter({ hasText: name }).locator('[data-op="Read"][data-effect="deny"]')).toBeVisible();
  await page.screenshot({ path: 'test-results/security/denied-by.png' });
  await prefs(page).lang('en');
  await expect(denied).toContainText('Denied by: deny Read');
  await prefs(page).lang('fr');
});

// Whether the changes of the ACLs are followed (the collection reads them at the pace of the configurations, for the journal): said
// only when they are not. The simulated cluster is followed, so the other state is an answer written by hand; what makes it come,
// a right missing, is proved by the tests of the package collector.
test('the screen says when the ACLs are not followed, and says nothing when they are', async ({ page }) => {
  await page.goto('/c/atelier/security');
  await view(page, 'security-view-table');
  await expect(page.getByTestId('security-acls')).toBeVisible();
  await expect(page.getByTestId('security-tracking-denied')).toHaveCount(0);
  await expect(page.getByTestId('security-tracking-unsupported')).toHaveCount(0);

  for (const [state, words] of [
    ['denied', 'n’a pas le droit Describe sur Cluster'],
    ['unsupported', 'ne connaît pas la lecture des ACL'],
  ]) {
    const p = await page.context().newPage();
    await p.route('**/api/v1/clusters/atelier/security', async (route) => {
      const r = await route.fetch();
      const body = await r.json();
      body.acls.tracking = { state };
      await route.fulfill({ response: r, json: body });
    });
    await p.goto('/c/atelier/security');
    const banner = (await todo(p)).getByTestId(`security-tracking-${state}`);
    await expect(banner).toContainText('ACL non suivies');
    await expect(banner).toContainText(words);
    await expect(banner).toContainText('pas écrites dans le journal');
    if (state === 'denied') {
      await p.screenshot({ path: 'test-results/security/tracking-denied.png' });
      await prefs(p).lang('en');
      await expect(banner).toContainText('ACLs not followed');
      await expect(banner).toContainText('no Describe right on Cluster');
      await prefs(p).lang('fr');
    }
    await p.close();
  }
});
