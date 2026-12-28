import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { prefs, view } from './frame-helpers';
import { openFilters } from './donnees-helpers';
import { openFilters as openGroupFilters } from './conso-helpers';
import { openFilters as openSecurityFilters, closeFilters } from './organisation-helpers';

// The filters of the lists (topics, groups, families, and the ACLs, the accounts and the quotas
// of the security): each control changes the address and the list, the list is what the API
// answers at the same parameters, and the address alone gives the state back. `banc` runs
// `sim: small` with the two teams of e2e/serve.sh.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const route = (path: string) => `/api/v1/clusters/banc/${path}`;
type Row = { name: string };

/** What the API answers to a list at some parameters. */
const listed = async (page: Page, path: string): Promise<Row[]> => (await (await page.request.get(route(`${path}${path.includes('?') ? '&' : '?'}limit=1000`))).json()).items ?? [];

/** The names that a table of the organization shows: the link of a topic or of a group, the name of a family. */
const shown = (page: Page, table: string) => page.getByTestId(table).locator('tbody tr td:first-child').locator('a.nm, .family b').allTextContents();

/** The table shows what the API says at these parameters (which are polled: lags move). */
const matches = (page: Page, table: string, path: string) =>
  expect
    .poll(async () => JSON.stringify((await shown(page, table)).sort()) === JSON.stringify((await listed(page, path)).map((r) => r.name).sort()), { timeout: 15_000 })
    .toBe(true);

test('the topics: each filter changes the address and the list, as the API does, and the address gives the state back', async ({ page }) => {
  await page.goto('/c/banc/org?tab=topics&as=table');
  const table = 'org-topics';
  await expect(page.getByTestId(table).locator('tbody tr')).toHaveCount(6);
  // Blocks and notches in the drawer: nothing to type, nothing to pick in a menu.
  await openFilters(page);
  await expect(page.getByTestId('org-filters').locator('select, input[type=number]')).toHaveCount(0);

  await page.getByTestId('org-readers-none').click();
  await expect(page).toHaveURL(/readers=none/);
  await matches(page, table, 'topics?readers=none');
  expect((await shown(page, table)).sort()).toEqual(['audit-log', 'hot-events', 'legacy-events']);
  // Nothing is read, so there is no lag: the threshold says so and cannot be taken.
  await expect(page.getByTestId('org-min-lag-off')).toContainText('pas de retard');
  await page.getByTestId('org-readers-any').click();
  await expect(page).toHaveURL(/readers=any/);
  await matches(page, table, 'topics?readers=any');
  expect((await shown(page, table)).sort()).toEqual(['clickstream', 'orders', 'payments']);
  // The block taken is taken off by a click on itself: the drawer has no « all » block.
  await page.getByTestId('org-readers-any').click();
  await expect(page).not.toHaveURL(/readers=/);

  await page.getByTestId('org-health-ok').click();
  await expect(page).toHaveURL(/health=ok/);
  await matches(page, table, 'topics?health=ok');
  await page.getByTestId('org-health-offline').click();
  await expect(page).toHaveURL(/health=offline/);
  await matches(page, table, 'topics?health=offline');
  await expect(page.getByTestId(table).locator('tbody tr')).toHaveCount(0);
  // Nothing cumulates the filters: the list says so, names them, and lifts them.
  await expect(page.getByTestId('org-no-match')).toContainText('Aucun ne correspond');
  await expect(page.getByTestId('org-health-offline-retirer')).toBeVisible();
  await page.getByTestId('topics-map-clear').click();
  await expect(page).not.toHaveURL(/health=/);
  await expect(page.getByTestId('org-no-match')).toHaveCount(0);
  await expect(page.getByTestId(table).locator('tbody tr')).toHaveCount(6);

  // A notch of the partitions, then an exact value between the notches.
  await page.getByTestId('org-min-partitions-mark-6').click();
  await expect(page).toHaveURL(/min_partitions=6/);
  await matches(page, table, 'topics?min_partitions=6');
  expect((await shown(page, table)).sort()).toEqual(['clickstream', 'orders']);
  await page.getByTestId('org-min-partitions-exact-open').click();
  await page.getByTestId('org-min-partitions-exact').fill('7');
  await expect(page).toHaveURL(/min_partitions=7/);
  await matches(page, table, 'topics?min_partitions=7');
  expect(await shown(page, table)).toEqual(['clickstream']);

  // Together, with the team of before; the lag and the size are notches too.
  await page.getByTestId('org-min-partitions-mark-0').click();
  await expect(page).not.toHaveURL(/min_partitions=/);
  await page.getByTestId('org-team-sales').click();
  await page.getByTestId('org-min-lag-mark-100').click();
  await expect(page).toHaveURL(/min_lag=100/);
  await expect(page).toHaveURL(/team=sales/);
  await matches(page, table, 'topics?team=sales&min_lag=100');
  expect((await shown(page, table)).length).toBeGreaterThan(0);
  await page.getByTestId('org-min-bytes-mark-1').click();
  await expect(page).toHaveURL(/min_bytes=1048576/);
  await matches(page, table, 'topics?team=sales&min_lag=100&min_bytes=1048576');

  // Chips: what is on, one by one, and all at once.
  await expect(page.getByTestId('filter-line')).toContainText('Retard ≥ 100');
  await page.getByTestId('org-min-bytes-1048576-retirer').click();
  await expect(page).not.toHaveURL(/min_bytes=/);
  await matches(page, table, 'topics?team=sales&min_lag=100');

  // The address alone gives the state back: the controls and the list.
  await page.reload();
  await openFilters(page);
  await expect(page.getByTestId('org-team-sales')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('org-min-lag-words')).toContainText('≥ 100');
  await matches(page, table, 'topics?team=sales&min_lag=100');
  await page.getByTestId('filter-clear').click();
  await expect(page).not.toHaveURL(/team=|min_lag=/);
  await expect(page.getByTestId(table).locator('tbody tr')).toHaveCount(6);
});

test('the groups: the state, the health, the lag and the topic read', async ({ page }) => {
  await page.goto('/c/banc/org?tab=groups&as=table');
  const table = 'org-groups';
  await expect(page.getByTestId(table).locator('tbody tr')).toHaveCount(4);
  await openGroupFilters(page);
  await expect(page.getByTestId('org-filters').locator('select, input[type=number]')).toHaveCount(0);

  await page.getByTestId('org-state-Empty').click();
  await expect(page).toHaveURL(/state=Empty/);
  await matches(page, table, 'groups?state=Empty');
  expect(await shown(page, table)).toContain('analytics');
  await page.getByTestId('org-state-Empty-retirer').click();
  await expect(page).not.toHaveURL(/state=/);

  await openGroupFilters(page);
  await page.getByTestId('org-health-bad').click();
  await expect(page).toHaveURL(/health=bad/);
  await matches(page, table, 'groups?health=bad');
  await expect(page.getByTestId('org-health-bad')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('org-health-bad-retirer').click();

  await openGroupFilters(page);
  await page.getByTestId('org-min-lag-mark-100').click();
  await expect(page).toHaveURL(/min_lag=100/);
  await matches(page, table, 'groups?min_lag=100');
  expect((await shown(page, table)).sort()).toEqual(expect.arrayContaining(['analytics', 'clickstream-agg']));
  expect(await shown(page, table)).not.toContain('payments-svc');

  // The topic read, from a link or a copied address, is a chip to take off.
  await page.goto('/c/banc/org?tab=groups&as=table&topic=orders&min_lag=100');
  await expect(page.getByTestId('critere')).toContainText('qui lisent orders');
  await matches(page, table, 'groups?topic=orders&min_lag=100');
  expect(await shown(page, table)).toEqual(['analytics']);
  await page.getByTestId('critere-off-topic').click();
  await expect(page).not.toHaveURL(/topic=/);
  await matches(page, table, 'groups?min_lag=100');
});

test('the families: the state and the thresholds of the lag and of the size', async ({ page }) => {
  await page.goto('/c/banc/org?as=table');
  const table = 'org-families';
  await expect(page.getByTestId(table).locator('tbody tr').first()).toBeVisible();
  await expect(page.getByTestId('org-filters').locator('select, input[type=number]')).toHaveCount(0);

  // v34: the choices are in the drawer of the line « Filtrer » (blocks and sliders); a block takes a filter on and off.
  await page.getByTestId('filter-drawer-open').click();
  await page.getByTestId('org-health-ok').click();
  await expect(page).toHaveURL(/health=ok/);
  await matches(page, table, 'families?health=ok');
  await page.getByTestId('org-health-ok').click();
  await expect(page).not.toHaveURL(/health=/);
  await page.getByTestId('org-min-lag-mark-100').click();
  await expect(page).toHaveURL(/min_lag=100/);
  await matches(page, table, 'families?min_lag=100');
  await page.getByTestId('org-min-bytes-mark-1').click();
  await expect(page).toHaveURL(/min_bytes=1048576/);
  await matches(page, table, 'families?min_lag=100&min_bytes=1048576');
  await page.reload();
  await page.getByTestId('filter-drawer-open').click();
  await expect(page.getByTestId('org-min-bytes-words')).toContainText('≥');
  await matches(page, table, 'families?min_lag=100&min_bytes=1048576');
  // A token takes its filter off.
  await page.getByTestId('org-min-bytes-1048576-retirer').click();
  await expect(page).not.toHaveURL(/min_bytes=/);
});

test('the filters take the dark theme and the English words', async ({ page }) => {
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.goto('/c/banc/org?tab=topics&as=table&readers=none&min_partitions=3');
  await expect(page.getByTestId('org-filters')).toBeVisible();
  await expect(page.getByTestId('org-filters')).not.toHaveCSS('background-color', 'rgb(255, 255, 255)');
  await prefs(page).lang('en');
  await expect(page.getByTestId('filter-line')).toContainText('No reader');
  await openFilters(page);
  await expect(page.getByTestId('org-readers-none')).toContainText('No reader');
  await expect(page.getByTestId('org-min-partitions-words')).toContainText('≥ 3');
  await page.getByTestId('filter-drawer-close').click();
  // The language stays in the account: back to French for the next tests.
  await prefs(page).lang('fr');
  await openFilters(page);
  await expect(page.getByTestId('org-readers-none')).toContainText('Sans lecteur');
});

/** The table of the ACLs is a line an account: each account of those shown, with the number of its ACLs that pass the filters. */
const aclsShown = (page: Page) =>
  page.getByTestId('acl-account-row').evaluateAll((l) => Object.fromEntries(l.map((e) => [e.getAttribute('data-principal') ?? '', Number.parseInt(e.querySelector('[data-testid="acl-account-count"]')?.textContent ?? '', 10)])));

/** The same, from the ACLs that the API lists. */
const perAccount = (list: { principal: string }[]) => list.reduce<Record<string, number>>((n, a) => ({ ...n, [a.principal]: (n[a.principal] ?? 0) + 1 }), {});

const aclsAt = async (page: Page, path: string) => perAccount((await listed(page, path)) as unknown as { principal: string }[]);

test('the security: the team of the ACLs and of the quotas, the mechanism, the team and the rights of the accounts', async ({ page }) => {
  const accounts = page.getByTestId('acl-account-row');
  await page.goto('/c/banc/security');
  await view(page, 'security-view-table');
  await expect(accounts.first()).toBeVisible();
  const total = (n: Record<string, number>) => Object.values(n).reduce((x, y) => x + y, 0);
  await expect.poll(() => aclsShown(page)).toEqual(await aclsAt(page, 'security/acls'));
  const all = total(await aclsShown(page));

  await openSecurityFilters(page);
  await page.getByTestId('security-team-sales').click();
  await expect(page).toHaveURL(/team=sales/);
  const sales = await aclsAt(page, 'security/acls?team=sales');
  expect(total(sales)).toBeGreaterThan(0);
  expect(total(sales)).toBeLessThan(all);
  await expect.poll(() => aclsShown(page)).toEqual(sales);
  for (const p of Object.keys(sales)) expect(p).toMatch(/^User:(orders|clickstream)-/);
  await page.getByTestId('security-team-none').click();
  await expect(page).toHaveURL(/team=-/);
  const bare = await aclsAt(page, 'security/acls?team=-');
  await expect.poll(() => aclsShown(page)).toEqual(bare);
  // With another filter, as the API does.
  await page.getByTestId('security-permission-deny').click();
  const bareDeny = await aclsAt(page, 'security/acls?team=-&permission=deny');
  await expect.poll(() => aclsShown(page)).toEqual(bareDeny);
  await page.reload();
  await openSecurityFilters(page);
  await expect(page.getByTestId('security-team-none')).toHaveAttribute('aria-pressed', 'true');
  await expect.poll(() => aclsShown(page)).toEqual(bareDeny);

  // The accounts.
  const users = page.getByTestId('user-row');
  await page.goto('/c/banc/security?tab=users');
  await view(page, 'security-view-table');
  await expect(users.first()).toBeVisible();
  const names = () => users.evaluateAll((l) => l.map((e) => e.getAttribute('data-user') ?? '').sort());
  const named = async (path: string) => (await listed(page, path)).map((u) => u.name).sort();
  await openSecurityFilters(page);
  await expect(page.getByTestId('security-filters').locator('select, input[type=number]')).toHaveCount(0);

  await page.getByTestId('security-mechanism-SCRAM-SHA-256').click();
  await expect(page).toHaveURL(/mechanism=SCRAM-SHA-256/);
  await expect.poll(names).toEqual(await named('security/users?mechanism=SCRAM-SHA-256'));
  await page.getByTestId('security-mechanism-all').click();
  await page.getByTestId('security-team-payments').click();
  await expect.poll(names).toEqual(await named('security/users?team=payments'));
  expect((await names()).length).toBeGreaterThan(0);
  await page.getByTestId('security-team-all').click();
  await page.getByTestId('security-rights-1').click();
  await expect(page).toHaveURL(/no_acl=1/);
  const noAcl = await named('security/users?no_acl=1');
  expect(noAcl.length).toBeGreaterThan(0);
  await expect.poll(names).toEqual(noAcl);
  await page.reload();
  await openSecurityFilters(page);
  await expect(page.getByTestId('security-rights-1')).toHaveAttribute('aria-pressed', 'true');
  await expect.poll(names).toEqual(noAcl);

  // The quotas: those of the users of a team, and those that no team owns.
  const quotas = page.getByTestId('quota-row');
  await page.goto('/c/banc/security?tab=quotas&team=-');
  await page.getByTestId('filter-drawer-open').waitFor();
  await openSecurityFilters(page);
  await expect(page.getByTestId('security-team-none')).toHaveAttribute('aria-pressed', 'true');
  const bareQuotas = (await listed(page, 'security/quotas?team=-')).length;
  expect(bareQuotas).toBeGreaterThan(0);
  await expect.poll(() => quotas.count()).toBe(bareQuotas);
  await page.getByTestId('security-team-sales').click();
  await expect(page).toHaveURL(/team=sales/);
  const salesQuotas = (await listed(page, 'security/quotas?team=sales')).length;
  expect(salesQuotas).toBeGreaterThan(0);
  await expect.poll(() => quotas.count()).toBe(salesQuotas);
});

test('the account without ACL is greyed where the ACLs cannot be read, and says why', async ({ page }) => {
  // Without an authorizer there is no ACL to tell the accounts apart by. `wide`, which has none, has no account either, and so no
  // filter at all: the accounts of `banc` are read with the answer of a cluster whose ACLs are not readable.
  await page.route(
    (u) => u.pathname === '/api/v1/clusters/banc/security',
    async (r) => {
      const res = await r.fetch();
      const body = await res.json();
      body.acls.state = 'no_authorizer';
      await r.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
    },
  );
  await page.goto('/c/banc/security?tab=users');
  await expect(page.getByTestId('security-user-filter')).toBeVisible();
  await openSecurityFilters(page);
  await expect(page.getByTestId('security-rights-1')).toBeDisabled();
  await expect(page.getByTestId('security-rights-note')).toHaveCount(0);
  await page.getByTestId('security-rights-1').locator('..').hover();
  await expect(page.getByRole('tooltip')).toContainText('ACL ne sont pas lisibles');
});

// A filter that is in the address is on the screen and can be taken off, even where no block shows it: the list would
// be empty and say nothing of why. A team is said in the title, with its cross.

/** The cluster list as a deployment without teams gives it: the blocks of the teams are not drawn. */
async function withoutTeams(page: Page) {
  await page.route(
    (u) => u.pathname === '/api/v1/clusters',
    async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      for (const c of body.items ?? []) delete c.teams;
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
    },
  );
}

for (const [tab, name] of [
  ['acls', 'acl-account-row'],
  ['users', 'user-row'],
  ['quotas', 'quota-row'],
] as const) {
  test(`security ${tab}: a team in the address, with no team block, is said in the title, and its cross takes it off`, async ({ page }) => {
    await withoutTeams(page);
    await page.goto(`/c/banc/security?tab=${tab}&team=sales`);
    if (tab !== 'quotas') await view(page, 'security-view-table');
    else await page.getByTestId('filter-drawer-open').waitFor();
    await openSecurityFilters(page);
    await expect(page.getByTestId('security-filters')).toBeVisible();
    // No block of teams: the list is that of a team, and the title says so.
    await expect(page.getByTestId('security-team')).toHaveCount(0);
    await expect(page.getByTestId('critere')).toContainText('de l’équipe sales');
    await closeFilters(page);
    await page.getByTestId('critere-off-team').click();
    await expect(page).not.toHaveURL(/team=/);
    await expect(page.getByTestId('critere')).toHaveCount(0);
    await expect(page.getByTestId(name).first()).toBeVisible();
  });
}

test('security: a team that is not one, and "no team" with no block, are said in the title too, as a team picked in its block', async ({ page }) => {
  await page.goto('/c/banc/security?team=ghost');
  await view(page, 'security-view-table');
  await openSecurityFilters(page);
  await expect(page.getByTestId('security-team')).toBeVisible();
  await expect(page.getByTestId('critere')).toContainText('de l’équipe ghost');
  await closeFilters(page);
  await page.getByTestId('critere-off-team').click();
  await expect(page).not.toHaveURL(/team=/);
  await openSecurityFilters(page);
  await page.getByTestId('security-team-sales').click();
  await expect(page).toHaveURL(/team=sales/);
  await expect(page.getByTestId('critere')).toContainText('de l’équipe sales');
  await page.getByTestId('security-team-none').click();
  await expect(page.getByTestId('critere')).toContainText('sans équipe');

  await withoutTeams(page);
  await page.goto('/c/banc/security?tab=quotas&team=-');
  await expect(page.getByTestId('critere')).toContainText('sans équipe');
});

test('the organization: a team with no block, and a state of Kafka 4 that has no block, are chips too', async ({ page }) => {
  await withoutTeams(page);
  await page.goto('/c/banc/org?tab=topics&as=table&team=sales');
  await expect(page.getByTestId('org-filters')).toBeVisible();
  await expect(page.getByTestId('org-team-filter')).toHaveCount(0);
  await expect(page.getByTestId('critere')).toContainText('sales');
  await page.getByTestId('critere-off-team').click();
  await expect(page).not.toHaveURL(/team=/);

  // Assigning and Reconciling are the states of the consumer protocol: no block, a chip.
  for (const state of ['Assigning', 'Reconciling']) {
    await page.goto(`/c/banc/org?tab=groups&as=table&state=${state}`);
    await expect(page.getByTestId('org-no-match')).toBeVisible();
    await expect(page.getByTestId(`org-state-${state}-retirer`)).toContainText(state);
    await page.getByTestId(`org-state-${state}-retirer`).click();
    await expect(page).not.toHaveURL(/state=/);
    await expect(page.getByTestId('org-groups').locator('tbody tr').first()).toBeVisible();
  }
});
