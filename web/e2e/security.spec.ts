import { test, expect } from '@playwright/test';
import { act, login, putLang } from './helpers';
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

// The table is a line an account; the ACLs of one show once it is opened, one account at a time.
const accounts = (page: import('@playwright/test').Page) => page.getByTestId('acl-account-row');
/** The ACLs the lines of the accounts count: « 6 », or « 1 sur 6 » (« 1 of 6 ») under a filter. */
const counted = async (page: import('@playwright/test').Page) =>
  (await page.getByTestId('acl-account-count').allTextContents()).reduce((n, c) => n + Number(c.split(/sur|of/)[0].replace(/\D/g, '')), 0);

/** Every ACL of the table: each account opened in turn, its rows as many as its line counts. */
async function everyAcl(page: import('@playwright/test').Page) {
  await expect(accounts(page).first()).toBeVisible();
  const out: { principal: string; permission: string; resource: string; name: string; operation: string }[] = [];
  for (const principal of await accounts(page).evaluateAll((l) => l.map((e) => e.getAttribute('data-principal')!))) {
    const line = page.locator(`[data-testid="acl-account-row"][data-principal="${principal}"]`);
    const n = Number((await line.getByTestId('acl-account-count').textContent())!.split('sur')[0].replace(/\D/g, ''));
    const button = line.getByTestId('acl-principal');
    if ((await button.getAttribute('aria-expanded')) !== 'true') await button.click();
    const mine = page.locator(`[data-testid="acl-row"][data-principal="${principal}"]`);
    await expect(mine).toHaveCount(n);
    out.push(...(await mine.evaluateAll((l) => l.map((e) => ({ principal: e.getAttribute('data-principal')!, permission: e.getAttribute('data-permission')!, resource: e.getAttribute('data-resource')!, name: e.getAttribute('data-name')!, operation: e.getAttribute('data-operation')! })))));
  }
  return out;
}

/** What the bubble of the title says: when the screen was read. */
const help = (page: import('@playwright/test').Page, words: string) => page.locator(`[role="note"][aria-label*="${words}"]`);

test('the menu of the cluster opens it: the ACLs first, read now, with what the brokers say of super.users', async ({ page }) => {
  await page.goto('/c/banc');
  await screen(page, 'tab-security');
  await expect(page).toHaveURL(/\/c\/banc\/security$/);
  await expect(page.getByTestId('tab-security')).toHaveAttribute('aria-current', 'page');
  await view(page, 'security-view-table');
  await expect(page.getByTestId('security-tab-acls')).toHaveAttribute('aria-current', 'page');
  await expect(page.getByTestId('security-acls')).toBeVisible();
  await expect.poll(() => counted(page)).toBeGreaterThan(30);
  // An account opens into its ACLs.
  await page.locator('[data-testid="acl-account-row"][data-principal="User:contractor"]').getByTestId('acl-principal').click();
  await expect(rows(page).first()).toBeVisible();
  // Read now, and it says so: the band of dates does not apply.
  await expect(help(page, 'Lu maintenant')).toHaveCount(1);
  await expect(page.getByTestId('time-band-off')).toContainText('La sécurité se lit au présent');
  // The brokers of the small cluster tell their settings.
  await expect(page.getByTestId('security-supers')).toContainText('super.user');
  // Who they are, the default and the class are read in the sheet of the settings, opened by the indicator of the authorizer.
  await page.getByTestId('security-authorizer').click();
  await expect(page.getByTestId('security-sheet-supers')).toContainText('User:koncierge');
  // The drawing accepted for the 0.63 says it in a word, the setting itself in the bubble.
  await expect(page.getByTestId('security-allow')).toContainText('fermé');
  await page.getByTestId('security-allow').hover();
  await expect(page.locator('#tip-bubble')).toContainText('allow.everyone.if.no.acl.found : false');
  await expect(page.getByTestId('security-class')).toContainText('StandardAuthorizer');
  // One word on one line (the path is in the bubble).
  await expect(page.getByTestId('security-class')).toHaveText(/^[A-Za-z]+$/);
  await page.screenshot({ path: 'test-results/security/acls.png' });
});

test('the filters are blocks with “Tous”, the search narrows, and all of it is in the address', async ({ page }) => {
  await page.goto('/c/banc/security');
  await view(page, 'security-view-table');
  await expect(accounts(page).first()).toBeVisible();
  // The line of everyone (`User:*`) is one of them.
  await expect(page.locator('[data-testid="acl-account-row"][data-principal="User:*"]')).toHaveCount(1);
  const all = await counted(page);

  await openFilters(page);
  await page.getByTestId('security-permission-deny').click();
  await expect(page).toHaveURL(/permission=deny/);
  await expect(page.getByTestId('security-permission-deny')).toHaveAttribute('aria-pressed', 'true');
  await closeFilters(page);
  await expect.poll(() => counted(page)).toBeLessThan(all);
  const denied = await everyAcl(page);
  expect(denied.length).toBeGreaterThan(0);
  for (const x of denied) expect(x.permission).toBe('deny');

  await openFilters(page);
  await page.getByTestId('security-permission-all').click();
  await expect(page).not.toHaveURL(/permission=/);
  await expect.poll(() => counted(page)).toBe(all);
});

test('the filters by type and by operation keep only what they say', async ({ page }) => {
  await page.goto('/c/banc/security');
  await view(page, 'security-view-table');
  await expect(accounts(page).first()).toBeVisible();
  const all = await counted(page);

  await openFilters(page);
  await page.getByTestId('security-type-group').click();
  await expect(page).toHaveURL(/type=group/);
  await closeFilters(page);
  await expect.poll(() => counted(page)).toBeLessThan(all);
  const groups = await everyAcl(page);
  expect(groups.length).toBeGreaterThan(0);
  for (const x of groups) expect(x.resource).toBe('group');

  await openFilters(page);
  await page.getByTestId('security-type-all').click();
  await expect.poll(() => counted(page)).toBe(all);
  await page.getByTestId('security-operation-Read').click();
  await expect(page).toHaveURL(/operation=Read/);
  await closeFilters(page);
  await expect.poll(() => counted(page)).toBeLessThan(all);
  const read = await everyAcl(page);
  expect(read.length).toBeGreaterThan(0);
  for (const x of read) expect(x.operation).toBe('Read');
});

test('the search of a principal narrows the list, and the address keeps it', async ({ page }) => {
  await page.goto('/c/banc/security');
  await view(page, 'security-view-table');
  await expect(accounts(page).first()).toBeVisible();
  await openFilters(page);

  // The search is found anywhere in the principal; the address keeps it, a reload too.
  await page.getByTestId('security-principal-filter').fill('contractor');
  await expect(page).toHaveURL(/principal=contractor/);
  await closeFilters(page);
  await expect(accounts(page)).toHaveCount(1);
  const found = await everyAcl(page);
  expect(found.length).toBeGreaterThanOrEqual(3);
  for (const x of found) expect(x.principal).toBe('User:contractor');
  await page.reload();
  await openFilters(page);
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
  await closeFilters(page);
  const covering = await everyAcl(page);
  expect(covering.length).toBeGreaterThanOrEqual(4);
  for (const x of covering) expect(x.name).toMatch(/^(clickstream|\*)/);
  expect(covering.filter((x) => x.principal === 'User:*')).toHaveLength(1);
  // As text, “click” is found in the name of the topic only.
  await openFilters(page);
  await page.getByTestId('security-mode-text').click();
  await page.getByTestId('security-name-filter').fill('click');
  await expect(page).toHaveURL(/name=click(&|$)/);
  await closeFilters(page);
  await expect.poll(() => counted(page)).not.toBe(covering.length);
  const asText = await everyAcl(page);
  expect(asText.length).toBeGreaterThan(0);
  for (const x of asText) expect(x.name).toContain('click');
});

test('the table of a cluster with tens of thousands of ACLs stays bounded and says what it leaves out', async ({ page }) => {
  await page.goto('/c/large/security');
  await view(page, 'security-view-table');
  // 500 ACLs are read at the most, of all there are.
  await expect(page.getByTestId('acl-table-cut')).toContainText(/500/);
  await expect(accounts(page).first()).toBeVisible();
  expect(await rows(page).count()).toBeGreaterThan(0);
  expect(await rows(page).count()).toBeLessThanOrEqual(500);
  // The settings that real brokers hide are not visible: it says so, it does not guess.
  await expect(page.getByTestId('security-supers-unknown')).toContainText('super.users');
  await page.getByTestId('security-authorizer').click();
  await expect(page.getByTestId('security-sheet-supers-unknown')).toContainText('super.users n’est pas visible');
  await expect(page.getByTestId('security-allow')).toContainText('non dit');
  // A search over the 25,000 topics answers at once.
  await openFilters(page);
  await page.getByTestId('security-type-topic').click();
  await page.getByTestId('security-principal-filter').fill('iot-orders-consumer');
  await closeFilters(page);
  const found = page.locator('[data-testid="acl-account-row"][data-principal*="iot-orders-consumer"]').first();
  await expect(found).toBeVisible();
  const opener = found.getByTestId('acl-principal');
  if ((await opener.getAttribute('aria-expanded')) !== 'true') await opener.click();
  await expect(page.locator('[data-testid="acl-row"][data-principal*="iot-orders-consumer"]').first()).toBeVisible();
});

test('a click on a principal opens its rights; a click on a topic opens the topic', async ({ page }) => {
  await page.goto('/c/banc/security?as=table');
  const line = page.locator('[data-testid="acl-account-row"][data-principal="User:contractor"]');
  await line.getByTestId('acl-principal').click();
  await expect(page).toHaveURL(/open=p%3AUser%3Acontractor/);
  await expect(page.getByTestId('account-sheet')).toHaveAttribute('data-principal', 'User:contractor');
  await expect(page.getByTestId('security-principal-name')).toHaveText('contractor');
  await expect(page.getByTestId('security-principal-notsuper')).toBeVisible();

  // Its rights, drawn: a right and its denial, the denial wins and shows.
  await view(page, 'security-view-flow');
  const block = (name: string) => page.locator(`[data-testid="pattern-row"][data-name="${name}"]`);
  await expect(block('audit-log').locator('[data-state="deny"]')).toHaveCount(1);
  await expect(block('audit-log')).toContainText('Lire : refusé');
  // Written from one host only.
  await expect(block('audit-log')).toContainText('10.1.2.3');
  // What everyone has counts for it as well.
  await expect(block('clickstream')).toContainText('Lire');
  await expect(block('clickstream').locator('[data-state="allow"]').first()).toBeAttached();
  await page.screenshot({ path: 'test-results/security/principal.png' });
  // The topic is opened from the table of its ACLs.
  await view(page, 'security-view-table');
  await page.locator('[data-testid="acl-row"][data-principal="User:contractor"][data-name="audit-log"] [data-testid="acl-resource"]').first().click();
  await expect(page).toHaveURL(/\/c\/banc\/t\/audit-log/);
  await expect(page.getByRole('heading', { name: 'audit-log' })).toBeVisible();

  // Chosen by hand, a prefix says how many topics it covers.
  await page.goto('/c/large/security');
  await page.getByTestId('security-who').click();
  await expect(page.getByTestId('security-principal-hint')).toBeVisible();
  await page.getByTestId('security-principal-input').fill('User:iot-orders-consumer');
  await page.getByTestId('security-principal-show').click();
  await expect(page).toHaveURL(/open=p%3AUser%3Aiot-orders-consumer/);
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
  const mechanism = page.getByTestId('user-row').filter({ hasText: 'contractor' }).getByTestId('user-mechanism');
  await expect(mechanism).toContainText('256');
  await expect(mechanism).toHaveAttribute('title', /SCRAM-SHA-256, /);
  expect(await page.getByTestId('user-row').count()).toBeGreaterThan(5);
  await expect(page.locator('main')).not.toContainText(/password|mot de passe/i);
  await page.getByTestId('security-user-filter').fill('ops');
  await expect(page.getByTestId('user-row')).toHaveCount(1);
  await page.getByTestId('user-row').getByTestId('user-mechanism').click();
  await expect(page).toHaveURL(/open=p%3AUser%3Aops/);
  await page.getByTestId('account-detail').getByTestId('principal-sheet-filter').click();
  await expect(page).toHaveURL(/by=account/);
  await view(page, 'security-view-flow');
  await expect(page.getByTestId('pattern-row').first()).toBeVisible();

  await page.goto('/c/banc/security?tab=quotas');
  await expect(page.getByTestId('security-quotas')).toBeVisible();
  await expect(page.getByTestId('quota-row').first()).toBeVisible();
  const quotas = await page.getByTestId('quota-row').count();
  expect(quotas).toBeGreaterThan(5);
  await expect(page.getByTestId('quota-row').filter({ hasText: 'chaque autre' }).first()).toBeVisible();
  await expect(page.getByTestId('quota-row').filter({ hasText: 'bob' })).toHaveCount(0);
  await openFilters(page);
  await page.getByTestId('security-entity-ip').click();
  await expect(page).toHaveURL(/entity=ip/);
  await expect.poll(() => page.getByTestId('quota-row').count()).toBe(2);
  await expect(page.getByTestId('quota-row').filter({ hasText: '10.9.9.9' }).locator('[data-testid="quota-limit"][data-key="connection_creation_rate"]')).toHaveCount(1);
  await page.getByTestId('security-entity-all').click();
  await page.getByTestId('security-quota-filter').fill('contractor');
  await expect.poll(() => page.getByTestId('quota-row').count()).toBe(2);
  await expect(page.getByTestId('quota-row').filter({ hasText: 'client etl' })).toContainText('0,50 Mio/s'); // the unit of the column, set by the largest value of the page, not of the row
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
  await expect(page.getByTestId('critere').filter({ hasText: 'clickstream' })).toBeVisible();
  await view(page, 'security-view-table');
  await openFilters(page);
  await expect(page.getByTestId('security-name-filter')).toHaveValue('clickstream');
  await closeFilters(page);
  expect((await everyAcl(page)).length).toBeGreaterThanOrEqual(4);
  await page.screenshot({ path: 'test-results/security/access-topic.png' });
});

test('a group says who has access to it', async ({ page }) => {
  await page.goto('/c/banc/g/billing');
  await page.getByTestId('group-view-access').click();
  await expect(page).toHaveURL(/view=access/);
  await page.getByTestId('group-settings-axis-access').click();
  // One line per account (0.59): what it may do is in its line.
  const ops = page.locator('[data-testid="access-principal"][data-principal="User:ops"]').locator('xpath=..');
  await expect(ops.locator('[data-op="Describe"][data-state="allow"]')).toBeVisible();
  await expect(page.getByTestId('access-acls')).toHaveAttribute('href', /type=group&name=billing&match=resource/);
  // No filter of topics on this view.
  await expect(page.getByTestId('group-filter')).toHaveCount(0);
});

test('a cluster without an authorizer says so, on the screen and on a topic', async ({ page }) => {
  await page.goto('/c/wide/security');
  await expect(page.getByTestId('security-state-no_authorizer')).toContainText('n’a pas d’autorisateur');
  await expect(page.getByTestId('security-acls')).toHaveCount(0);
  await expect(page.getByTestId('security-allow')).toHaveCount(0);
  // The line of the class says that there is none, in full: only the path of a class is cut to its last word.
  await page.goto('/c/wide/security?open=settings');
  await expect(page.getByTestId('security-class')).toHaveText('aucun (authorizer.class.name vide)');
  await page.goto('/c/wide/security');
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
  await expect(help(page, 'Read now')).toHaveCount(1);
  await expect(page.getByTestId('security-principal-super')).toHaveCount(0);
  await expect(page.getByTestId('security-principal-notsuper')).toHaveText('no');
  await prefs(page).lang('fr');
  await expect(help(page, 'Lu maintenant')).toHaveCount(1);
  await expect(page.getByTestId('security-principal-notsuper')).toHaveText('non');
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
  const prefix = page.locator('[data-testid="pattern-row"][data-pattern="prefixed"]').filter({ has: page.getByTestId('pattern-denied') }).first();
  await expect(prefix).toBeVisible();
  await expect(prefix.locator('[data-state="allow"]').first()).toBeAttached();
  await expect(prefix).toContainText('Lire');
  const denied = prefix.getByTestId('pattern-denied');
  await expect(denied).toHaveAttribute('data-count', '1');
  // Who refuses, what and from where: in the bubble of the dot.
  const bubble = page.getByRole('tooltip');
  await denied.hover();
  await expect(bubble).toContainText(/Refusé par\s: deny Read \S+ · User:contractor · \*/);
  // The topic it names is told as denied in the table of its ACLs.
  const name = (await bubble.textContent())!.match(/deny Read (\S+) ·/)![1];
  await page.screenshot({ path: 'test-results/security/denied-by.png' });
  await prefs(page).lang('en');
  await denied.hover();
  await expect(bubble).toContainText('Denied by: deny Read');
  await prefs(page).lang('fr');
  await view(page, 'security-view-table');
  await expect(page.locator(`[data-testid="acl-row"][data-principal="User:contractor"][data-name="${name}"][data-operation="Read"][data-permission="deny"]`)).toBeVisible();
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

test('a click on a machine keeps the ACLs limited to it, and the block counts what the table shows', async ({ page }) => {
  await page.goto('/c/banc/security');
  await view(page, 'security-view-table');
  await expect(accounts(page).first()).toBeVisible();
  await openFilters(page);
  const block = page.getByTestId('security-host-10.1.2.3');
  const tagged = Number((await block.locator('.tag').textContent())!.replace(/\D/g, ''));
  expect(tagged).toBeGreaterThan(0);
  await expect(page.getByTestId('security-host-none')).toBeVisible();
  // Few machines: every one has its block, and no field.
  await expect(page.getByTestId('security-host-filter')).toHaveCount(0);
  await block.click();
  await expect(page).toHaveURL(/host=10\.1\.2\.3/);
  await closeFilters(page);
  await expect.poll(() => counted(page)).toBe(tagged);
});

test('a machine of the address that no block shows is a chip: taken off, the ACLs come back', async ({ page }) => {
  for (const [host, words] of [['10.255.0.1', 'depuis 10.255.0.1'], ['*', 'sans limite de machine']]) {
    // A cluster where no ACL is limited to a machine has no block at all, not even for those without a limit.
    if (host === '*')
      await page.route(/\/api\/v1\/clusters\/atelier\/security(\?|$)/, async (route) => {
        const r = await route.fetch();
        const body = await r.json();
        body.acls.hosts = body.acls.hosts.filter((h: { host: string }) => h.host === '*');
        body.acls.hosts_total = 0;
        await route.fulfill({ response: r, json: body });
      });
    await page.goto(`/c/atelier/security?as=table&host=${encodeURIComponent(host)}`);
    await expect(page.getByTestId('security-chip-host')).toContainText(words);
    if (host === '*') await expect(accounts(page).first()).toBeVisible();
    else await expect(accounts(page)).toHaveCount(0);
    await page.getByTestId('security-chip-host-remove').click();
    await expect(page).not.toHaveURL(/host=/);
    await expect(accounts(page).first()).toBeVisible();
  }
});

test('with more than eight machines the field finds one beyond the first six, in both languages and at two widths', async ({ page }, testInfo) => {
  test.setTimeout(120_000);
  const stamp = Date.now();
  const long = 'batch-runner-with-a-very-long-name.datacenter-3.internal.example.org';
  const hosts = [...Array.from({ length: 8 }, (_, i) => `10.9.${i}.1`), long];
  const acls = hosts.map((host, i) => ({ resource_type: 'topic', pattern: 'literal', name: `e2e-host-${stamp}-${i}`, principal: `User:e2e-host-${stamp}`, host, operation: 'Read', permission: 'allow' }));
  await act(page, { kind: 'acl.create', acls });
  for (const lang of ['fr', 'en'] as const) {
    for (const width of [1280, 1920]) {
      await page.setViewportSize({ width, height: 1000 });
      // The language of the account wins over the one that the browser keeps.
      await putLang(page, lang);
      await page.goto('/c/atelier/security');
      await view(page, 'security-view-table');
      await openFilters(page);
      const box = page.getByTestId('security-host-box');
      await expect(box).toBeVisible();
      const field = page.getByTestId('security-host-filter');
      await expect(field).toBeVisible();
      await expect(field).toHaveAttribute('placeholder', new RegExp(lang === 'fr' ? 'Une autre des \\d+ machines' : 'Another of the \\d+ machines'));
      // Six machines at most, the block of the ACLs without a limit, and the one for all.
      expect(await box.locator('button.block').count()).toBeLessThanOrEqual(8);
      const frame = await box.boundingBox();
      expect(frame!.x + frame!.width).toBeLessThanOrEqual(width);
      await page.screenshot({ path: testInfo.outputPath(`hosts-${lang}-${width}.png`) });
    }
  }
  await putLang(page, 'fr');
  await page.goto('/c/atelier/security');
  await view(page, 'security-view-table');
  // A piece of the address finds a machine that has no block.
  await openFilters(page);
  await expect(page.getByTestId('security-host-filter')).toBeVisible();
  await expect(page.getByTestId('security-host-10.9.7.1')).toHaveCount(0);
  await page.getByTestId('security-host-filter').fill('10.9.7');
  await expect(page).toHaveURL(/host_text=10\.9\.7/);
  await closeFilters(page);
  await expect.poll(() => counted(page)).toBe(1);
  // The machine chosen has its block even past the first six; a long name is cut on it, and whole in the bubble.
  await page.goto(`/c/atelier/security?as=table&host=${long}`);
  await openFilters(page);
  const chosen = page.getByTestId(`security-host-${long}`);
  await expect(chosen).toHaveAttribute('aria-pressed', 'true');
  await expect(chosen).toHaveAttribute('title', long);
  const cut = await chosen.locator('.text').evaluate((e) => e.scrollWidth > e.clientWidth);
  expect(cut).toBe(true);
  const frame = await page.getByTestId('security-host-box').boundingBox();
  expect(frame!.x + frame!.width).toBeLessThanOrEqual(1920);
  await closeFilters(page);
  await expect.poll(() => counted(page)).toBe(1);
  // The specs that count the machines of `atelier` run on the same server.
  await act(page, { kind: 'acl.delete', acls });
});
