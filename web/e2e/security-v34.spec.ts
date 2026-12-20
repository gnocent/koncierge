import { test, expect } from '@playwright/test';
import { login, putLang } from './helpers';
import { baseURL } from './ports';
import { openMenu, panel, securityView, todo, view } from './frame-helpers';
import { redirected } from '../src/lib/redirects';

// Security, v34: the three parts (ACLs, accounts, quotas) as panes of line 2, the views of each (the drawing and the table; none for the quotas) and the address that holds them.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const pressed = async (page: import('@playwright/test').Page, id: string) =>
  expect(page.getByTestId(`security-view-${id}`)).toHaveAttribute('aria-pressed', 'true');

test('each part sets itself in the address, then its view; the table goes with the ACLs and the accounts, the quotas have none', async ({ page }) => {
  await page.goto('/c/banc/security?permission=deny&as=table');
  await pressed(page, 'table');
  await expect(page.getByTestId('security-acls')).toBeVisible();
  await expect(page.getByTestId('security-view-quotas')).toHaveCount(0);

  // The accounts: the table stays between the two parts, the filters of the ACLs stay behind.
  await panel(page, 'security-tab-users');
  await expect(page).toHaveURL(/tab=users/);
  await expect(page).toHaveURL(/as=table/);
  await expect(page).not.toHaveURL(/permission=/);
  await expect(page.getByTestId('security-users')).toBeVisible();
  await view(page, 'security-view-accounts');
  await expect(page).not.toHaveURL(/as=/);
  await pressed(page, 'accounts');

  // Back: the table of the accounts, then the filters left behind.
  await page.goBack();
  await expect(page).toHaveURL(/tab=users&as=table/);
  await page.goBack();
  await expect(page).toHaveURL(/permission=deny/);

  // The quotas: one view, no switch of views, and no `as` in the address.
  await panel(page, 'security-tab-quotas');
  await expect(page).toHaveURL(/tab=quotas/);
  await expect(page).not.toHaveURL(/as=/);
  await expect(page.getByTestId('security-quotas')).toBeVisible();
  await expect(page.getByTestId('security-view-flow')).toHaveCount(0);
  await expect(page.getByTestId('security-view-table')).toHaveCount(0);
  await panel(page, 'security-tab-acls');
  await expect(page).not.toHaveURL(/tab=/);
  await expect(page).not.toHaveURL(/as=/);
  await pressed(page, 'flow');

  // The table of the part: the part and its address stay.
  await securityView(page, 'accounts');
  await view(page, 'security-view-table');
  await expect(page).toHaveURL(/tab=users/);
  await expect(page).toHaveURL(/as=table/);
  await expect(page.getByTestId('security-users')).toBeVisible();

  // Each pane carries the count of its part.
  for (const v of ['acls', 'users', 'quotas']) await expect(page.getByTestId(`security-tab-${v}`)).toContainText(/\d/);
});

test('a link with tab=users alone shows the accounts view; tab=principal opens the search of a principal', async ({ page }) => {
  await page.goto('/c/banc/security?tab=users');
  await pressed(page, 'accounts');
  await page.goto('/c/banc/security?tab=principal');
  await expect(page).toHaveURL(/open=who/);
  await expect(page.getByTestId('security-tab-principal')).toHaveAttribute('aria-pressed', 'true');
});

test.describe('the address of v33 for a principal', () => {
  test('the table redirects it to the sheet of the right', () => {
    expect(redirected('/c/a/security', 'tab=principal&principal=User:x&at=5')).toBe('/c/a/security?at=5&open=p%3AUser%3Ax');
    expect(redirected('/c/a/security', 'tab=principal')).toBe('/c/a/security?open=who');
    expect(redirected('/c/a/security', 'principal=x')).toBeNull();
  });

  test('a v33 link opens the sheet in the column of the right', async ({ page }) => {
    await page.goto('/c/banc/security?tab=principal&principal=User%3Acontractor');
    await expect(page).toHaveURL(/open=p%3AUser%3Acontractor/);
    await expect(page.getByTestId('side-detail').getByTestId('security-principal-name')).toHaveText('User:contractor');
  });
});

test.describe('the flow of the rights', () => {
  test('the flow view draws three columns and the table is the other view', async ({ page }) => {
    await page.goto('/c/banc/security');
    await expect(page.getByTestId('sankey3')).toBeVisible();
    await expect(page.getByTestId('sankey3-node').first()).toBeVisible();
    expect(await page.getByTestId('sankey3-link').count()).toBeGreaterThan(0);
    await expect(page.getByTestId('security-acls')).toHaveCount(0);
    await view(page, 'security-view-table');
    await expect(page.getByTestId('security-acls')).toBeVisible();
    await expect(page.getByTestId('sankey3')).toHaveCount(0);
  });

  test('the filters of the address narrow the flow; none left says so', async ({ page }) => {
    await page.goto('/c/banc/security?permission=deny');
    await expect(page.getByTestId('sankey3')).toBeVisible();
    expect(await page.getByTestId('sankey3-mark').count()).toBeGreaterThan(0);
    await page.goto('/c/banc/security?name=no-such-resource-anywhere');
    await expect(page.getByTestId('security-flow-empty')).toBeVisible();
    await expect(page.getByTestId('sankey3')).toHaveCount(0);
  });

  test('a name of 70 characters is cut in the node and told in full in the bubble', async ({ page }) => {
    const long = `User:${'x'.repeat(65)}`;
    await page.route('**/security/flow*', (route) =>
      route.fulfill({
        json: {
          state: 'ok',
          at: Date.now(),
          total: 1,
          principals: [{ id: `p:${long}`, kind: 'principal', name: long, count: 1, denies: 0, broad: 0 }],
          operations: [{ id: 'o:Read', kind: 'operation', name: 'Read', count: 1, denies: 0, broad: 0 }],
          resources: [{ id: 'r:topic:named', kind: 'named', resource_type: 'topic', names: 1, count: 1, denies: 0, broad: 0 }],
          links: [
            { from: `p:${long}`, to: 'o:Read', count: 1, denies: 0, broad: 0 },
            { from: 'o:Read', to: 'r:topic:named', count: 1, denies: 0, broad: 0 },
          ],
        },
      }),
    );
    await page.goto('/c/banc/security');
    const first = page.getByTestId('sankey3-node').first();
    await expect(first).toBeVisible();
    const shown = (await first.locator('.nom').innerText()).length;
    expect(shown).toBeLessThan(long.length);
    expect(shown).toBeLessThanOrEqual(31);
  });

  test('a click on a principal or a resource opens its sheet in the address, a ribbon its own; a second click lets go', async ({ page }) => {
    await page.goto('/c/banc/security');
    const principal = page.locator('[data-testid="sankey3-node"][data-node^="p:"]:not([data-node="p:others"])').first();
    await expect(principal).toBeVisible();
    await principal.click();
    await expect(page).toHaveURL(/open=p%3A/);
    await expect(principal).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('side-detail').getByTestId('security-principal-name')).toBeVisible();
    await principal.click();
    await expect(page).not.toHaveURL(/open=/);
    await expect(principal).toHaveAttribute('aria-pressed', 'false');

    const resource = page.locator('[data-testid="sankey3-node"][data-node^="r:"]').first();
    await resource.click();
    await expect(page).toHaveURL(/open=r%3A/);
    await expect(resource).toHaveAttribute('aria-pressed', 'true');
  });

  test('an operation is only drawn picked; a ribbon is reached and opened by the keyboard, Escape lets go', async ({ page }) => {
    await page.goto('/c/banc/security');
    const op = page.locator('[data-testid="sankey3-node"][data-node^="o:"]').first();
    await op.click();
    await expect(op).toHaveAttribute('aria-pressed', 'true');
    await expect(page).not.toHaveURL(/open=/);
    expect(await page.locator('[data-testid="sankey3-link"].faded').count()).toBeGreaterThan(0);

    const ribbon = page.getByTestId('sankey3-link').first();
    await ribbon.focus();
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/open=l%3A/);
    await expect(ribbon).toHaveAttribute('aria-pressed', 'true');
    await page.keyboard.press('Escape');
    await expect(page).not.toHaveURL(/open=/);
    await expect(ribbon).toHaveAttribute('aria-pressed', 'false');
  });

  test('the legend tells the three levels in words, and a ribbon tells its figure in the bubble', async ({ page }) => {
    await page.goto('/c/banc/security');
    await expect(page.getByTestId('sankey3-legend').locator('li')).toHaveCount(3);
    const ribbon = page.getByTestId('sankey3-link').first();
    await expect(ribbon).toHaveAttribute('aria-label', /ACL/);
    await ribbon.focus();
    await expect(page.locator('.tip-bubble')).toContainText('ACL');
  });
});

test.describe('the title of the block', () => {
  test('it counts the ACLs and the principals on the flow, the part on the others; the reading date is a pill and the searches sit beside', async ({ page }) => {
    await page.goto('/c/banc/security');
    await expect(page.getByTestId('security-title')).toHaveText(/ACL · \d+ principa/);
    await expect(page.getByTestId('security-now')).toContainText('Lu maintenant');
    await expect(page.getByTestId('security-block-title').getByTestId('security-name-filter')).toBeVisible();
    await securityView(page, 'accounts');
    await expect(page.getByTestId('security-title')).toHaveText(/\d+ comptes?/);
    await expect(page.getByTestId('security-block-title').getByTestId('security-user-filter')).toBeVisible();
    await securityView(page, 'quotas');
    await expect(page.getByTestId('security-title')).toHaveText(/\d+ quotas?/);
    await expect(page.getByTestId('security-block-title').getByTestId('security-quota-filter')).toBeVisible();
  });

  test('a cluster without an authorizer and ACLs that cannot be read say so in the block', async ({ page }) => {
    await page.goto('/c/wide/security');
    await expect(page.getByTestId('security-state-no_authorizer')).toBeVisible();
    await expect(page.getByTestId('security-block-title')).toBeVisible();

    await page.route('**/clusters/banc/security', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.acls = { ...body.acls, state: 'denied', message: 'no right' };
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/banc/security');
    await expect(page.getByTestId('security-state-denied')).toBeVisible();
    await expect(page.getByTestId('sankey3')).toHaveCount(0);
  });
});


test('the filters of the ACLs sit in the drawer of the line Filter, under the head line', async ({ page }) => {
  await page.goto('/c/banc/security?as=table');
  await expect(page.getByTestId('filter-line')).toBeVisible();
  await expect(page.getByTestId('security-filters')).toHaveCount(0);
  await page.getByTestId('filter-drawer-open').click();
  await expect(page.getByTestId('filter-drawer').getByTestId('security-filters')).toBeVisible();
  await expect(page.getByTestId('security-permission-deny')).toBeVisible();
  await expect(page.getByTestId('security-mode')).toBeVisible();
});

test.describe('the band of Security', () => {
  test('five indicators, the authorizer and the super users in the v33 identifiers, each linking to its view', async ({ page }) => {
    await page.goto('/c/banc/security');
    const band = page.getByTestId('security-settings');
    await expect(band.locator('.tile')).toHaveCount(5);
    await expect(page.getByTestId('security-authorizer')).toContainText('StandardAuthorizer');
    await expect(page.getByTestId('security-supers')).toContainText('User:koncierge');
    await expect(page.getByTestId('security-authorizer').locator('a.go')).toHaveAttribute('href', /open=settings/);
    await expect(page.getByTestId('security-ind-acls')).toContainText(/refus/);
    await expect(page.getByTestId('security-ind-acls').locator('a.go')).toHaveAttribute('href', /\/security$/);
    await expect(page.getByTestId('security-ind-accounts').locator('a.go')).toHaveAttribute('href', /tab=users/);
    await expect(page.getByTestId('security-ind-quotas').locator('a.go')).toHaveAttribute('href', /tab=quotas/);
    await expect(page.getByTestId('security-ind-quotas')).toContainText(/défauts?/);
    await page.getByTestId('security-ind-accounts').click();
    await expect(page).toHaveURL(/tab=users/);
    await expect(page.getByTestId('security-view-accounts')).toHaveAttribute('aria-pressed', 'true');
  });

  test('a super.users that the brokers hide, a cluster without authorizer: said, not guessed', async ({ page }) => {
    await page.goto('/c/large/security');
    await expect(page.getByTestId('security-supers-unknown')).toContainText('non visible');
    await expect(page.getByTestId('security-supers')).toHaveCount(0);
    await page.goto('/c/wide/security');
    await expect(page.getByTestId('security-authorizer')).toContainText('Aucun');
    await expect(page.getByTestId('security-authorizer')).toHaveAttribute('data-niveau', 'bad');
    await expect(page.getByTestId('security-ind-acls')).toContainText('illisibles');
  });
});

test.describe('the sheet of the settings of the authorizer', () => {
  test('the authorizer indicator opens it on the right: class, super users, default, following, shortcuts', async ({ page }) => {
    await page.goto('/c/banc/security');
    await expect(page.getByTestId('security-settings-sheet')).toHaveCount(0);
    await page.getByTestId('security-authorizer').click();
    await expect(page).toHaveURL(/open=settings/);
    const sheet = page.getByTestId('security-settings-sheet');
    await expect(sheet.getByTestId('security-class')).toContainText('StandardAuthorizer');
    await expect(sheet.getByTestId('security-sheet-supers')).toContainText('User:koncierge');
    await expect(sheet.getByTestId('security-allow')).toContainText('false');
    await expect(sheet.getByTestId('security-sheet-tracking')).toHaveAttribute('data-state', 'ok');
    await expect(sheet.getByTestId('security-go-journal')).toHaveAttribute('href', /\/c\/banc\/journal$/);
    await expect(sheet.getByTestId('security-go-approvals')).toHaveAttribute('href', /\/c\/banc\/approvals$/);
    await expect(sheet.getByTestId('security-go-brokers')).toHaveAttribute('href', /\/c\/banc$/);
    await expect(page.getByTestId('security-tab-principal')).toHaveAttribute('aria-pressed', 'false');
  });

  test('super users that the brokers hide are said, not listed', async ({ page }) => {
    await page.goto('/c/large/security?open=settings');
    const sheet = page.getByTestId('security-settings-sheet');
    await expect(sheet.getByTestId('security-sheet-supers-unknown')).toContainText('n’est pas visible');
    await expect(sheet.getByTestId('security-sheet-supers')).toHaveCount(0);
  });
});

test.describe('the state and « Que faire ? » of Security', () => {
  test('no authorizer is the state and its advice; the tracking banner is gone from the content', async ({ page }) => {
    await page.goto('/c/wide/security');
    await expect(page.getByTestId('screen')).toContainText('Sans autorisateur');
    await expect(await todo(page)).toContainText('Tout client connecté a tous les droits');
    await expect(page.getByTestId('security-tracking-denied')).toHaveCount(0);
  });

  test('a healthy cluster: nothing to report', async ({ page }) => {
    await page.goto('/c/banc/security');
    await expect(page.getByTestId('screen')).toContainText('Rien à signaler');
  });
});

test.describe('the cards of the accounts', () => {
  test('the accounts view draws a card each, the table is the other view; a click opens the sheet of the principal', async ({ page }) => {
    await page.goto('/c/banc/security?tab=users');
    await expect(page.getByTestId('account-cards')).toBeVisible();
    expect(await page.getByTestId('account-card').count()).toBeGreaterThan(0);
    await expect(page.getByTestId('security-users')).toHaveCount(0);
    await expect(page.getByTestId('account-card-iterations').first()).toContainText('it.');
    // Each card says how many ACLs name its account (nothing when the server did not say).
    await expect(page.getByTestId('account-card-acls').first()).toHaveText(/^\d+ ACL le (nomme|nomment)$/);
    const first = page.getByTestId('account-card').first();
    const name = (await first.getAttribute('data-user')) ?? '';
    await first.click();
    await expect(page).toHaveURL(new RegExp(`open=p%3AUser%3A${name}`));
    await expect(page.getByTestId('security-principal-name')).toHaveText(`User:${name}`);
    await expect(page.getByTestId(`account-card`).first()).toHaveAttribute('aria-pressed', 'true');
    await view(page, 'security-view-table');
    await expect(page.getByTestId('security-users')).toBeVisible();
    await expect(page.getByTestId('account-cards')).toHaveCount(0);
  });

  test('the table of the accounts says the ACLs that name each one and the quotas that apply to it, as the server gives them', async ({ page }) => {
    // The list itself: the count of the accounts with no ACL asks the same route, for one row (no_acl=true&limit=1).
    const answer = page.waitForResponse((r) => /\/clusters\/atelier\/security\/users\?/.test(r.url()) && !r.url().includes('no_acl=true') && r.ok());
    await page.goto('/c/atelier/security?tab=users&as=table');
    const body = (await (await answer).json()) as { items: { name: string; acl_count?: number; quotas?: Record<string, { default: boolean }> }[] };
    await expect(page.getByTestId('security-users')).toBeVisible();
    await expect(page.getByTestId('user-row').first()).toBeVisible();
    expect(body.items.length).toBeGreaterThan(0);
    let counted = 0;
    for (const u of body.items.slice(0, 20)) {
      const row = page.locator(`[data-testid="user-row"][data-user="${u.name}"]`);
      if ((await row.count()) === 0) continue;
      const acls = row.getByTestId('user-acls');
      if (u.acl_count === undefined) await expect(acls).toHaveText('—');
      else {
        expect((await acls.innerText()).replace(/\D/g, '')).toBe(String(u.acl_count));
        if (u.acl_count > 0) counted++;
      }
      const quotas = row.getByTestId('user-quotas');
      if (!u.quotas) await expect(quotas).toHaveText('quotas illisibles');
      else if (Object.keys(u.quotas).length === 0) await expect(quotas).toHaveText('aucun quota');
      else if (Object.values(u.quotas).some((q) => q.default)) await expect(quotas).toContainText('défaut du cluster');
      else await expect(quotas).toContainText(' · ');
    }
    expect(counted).toBeGreaterThan(0);
  });

  test('the sort by iterations puts the weakest first, by team the named teams first', async ({ page }) => {
    await page.goto('/c/banc/security?tab=users&sort=iterations');
    await expect(page.getByTestId('account-card').first()).toBeVisible();
    const its = (await page.getByTestId('account-card-iterations').allInnerTexts()).map((x) => Number(x.replace(/\D/g, '')));
    expect(its).toEqual([...its].sort((a, b) => a - b));
    await page.getByTestId('security-account-sort-team').click();
    await expect(page).not.toHaveURL(/sort=/);
  });

  test('a name of 70 characters is cut in its card, its team told', async ({ page }) => {
    const long = 'y'.repeat(70);
    await page.route('**/security/users*', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.items = [{ name: long, mechanisms: [{ mechanism: 'SCRAM-SHA-256', iterations: 4096 }], team: 'paiement' }, ...body.items];
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/banc/security?tab=users');
    const card = page.getByTestId('account-card').filter({ has: page.locator(`[data-testid=account-card-name]:text-is("${long}")`) });
    await expect(card).toBeVisible();
    const grid = await page.getByTestId('account-cards').boundingBox();
    const box = await card.boundingBox();
    expect(box!.x + box!.width).toBeLessThanOrEqual(grid!.x + grid!.width + 1);
    expect(await card.getByTestId('account-card-name').evaluate((n) => n.scrollWidth > n.clientWidth)).toBe(true);
    await expect(card.getByTestId('account-card-team')).toHaveText('paiement');
  });

  test('no account says so; a source that denies the accounts shows its state and no card', async ({ page }) => {
    await page.route('**/security/users*', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      await route.fulfill({ response: res, json: { ...body, items: [], total: 0 } });
    });
    await page.goto('/c/banc/security?tab=users');
    await expect(page.getByTestId('security-none')).toBeVisible();
    await expect(page.getByTestId('account-card')).toHaveCount(0);
    await page.unroute('**/security/users*');
    await page.route('**/clusters/banc/security', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.users = { ...body.users, state: 'denied', message: 'no right' };
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/banc/security?tab=users');
    await expect(page.getByTestId('security-state-denied')).toBeVisible();
    await expect(page.getByTestId('account-cards')).toHaveCount(0);
  });
});

test.describe('the quotas: one view, the configuration', () => {
  test('a row per entity, a bar per limit, the legend of the precedence and the token of the use; no gauges, no second view', async ({ page }) => {
    await page.goto('/c/banc/security?tab=quotas');
    await expect(page.getByTestId('security-quotas')).toBeVisible();
    await expect(page.getByTestId('quota-row').first()).toBeVisible();
    expect(await page.getByTestId('quota-row').count()).toBeGreaterThan(0);
    await expect(page.getByTestId('quota-limit').first().locator('.bar')).toBeVisible();
    await expect(page.getByTestId('quota-legend')).toContainText(/Précédence de Kafka|Precedence of Kafka/);
    await expect(page.getByTestId('quota-usage')).toBeVisible();
    await expect(page.getByTestId('quota-gauges')).toHaveCount(0);
    // the table is the only view: asking for the table, or for the drawing, lands on it (the address redirects)
    await page.goto('/c/banc/security?tab=quotas&as=table');
    await expect(page.getByTestId('security-quotas')).toBeVisible();
    await page.goto('/c/banc/security?tab=quotas&as=draw');
    await expect(page.getByTestId('security-quotas')).toBeVisible();
  });

  test('a click on a row puts q:<entity> in the address and picks it', async ({ page }) => {
    await page.goto('/c/banc/security?tab=quotas');
    const row = page.getByTestId('quota-row').first();
    const id = (await row.getAttribute('data-entity')) ?? '';
    await row.click();
    await expect(page).toHaveURL(/open=q%3A/);
    await expect(page.getByTestId('quota-row').first()).toHaveClass(/on/);
    await expect(page.getByTestId('quota-row').first()).toHaveAttribute('aria-current', 'true');
    expect(id).not.toBe('');
  });

  test('a quota row opens from the keyboard: focus, Enter, then Space on another row', async ({ page }) => {
    await page.goto('/c/banc/security?tab=quotas');
    const rows = page.getByTestId('quota-row');
    await expect(rows.first()).toBeVisible();
    await rows.first().focus();
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/open=q%3A/);
    await expect(page.getByTestId('quota-sheet')).toBeVisible();
    await expect(rows.first()).toHaveAttribute('aria-current', 'true');
    await rows.nth(1).focus();
    await page.keyboard.press('Space');
    await expect(rows.nth(1)).toHaveAttribute('aria-current', 'true');
    await expect(rows.first()).not.toHaveAttribute('aria-current', 'true');
  });

  test('a default and an override are told apart; a limit that an entity does not set is a dash; the scope is read from the server', async ({ page }) => {
    const e = (type: string, name: string) => ({ type, name });
    await page.route('**/security/quotas*', (route) =>
      route.fulfill({
        json: {
          state: 'ok',
          at: Date.now(),
          total: 5,
          items: [
            { entity: [e('user', '')], values: { producer_byte_rate: 20_000_000, consumer_byte_rate: 40_000_000 }, applies: { level: 'user_default', default: true, except: [], except_more: 0, nobody: false } },
            { entity: [e('user', 'alice')], values: { producer_byte_rate: 5_000_000 }, applies: { level: 'user', default: false, except: [[e('user', 'alice'), e('client-id', 'web')]], except_more: 2, nobody: false } },
            { entity: [e('user', 'u'.repeat(40)), e('client-id', 'c'.repeat(40))], values: { consumer_byte_rate: 30_000_000 }, applies: { level: 'user_client', default: false, except: [], except_more: 0, nobody: false } },
            { entity: [e('user', 'double')], values: { producer_byte_rate: 1_000_000 }, applies: { level: 'user', default: false, except: [], except_more: 0, nobody: true } },
            { entity: [e('user', ''), e('client-id', 'web')], values: { producer_byte_rate: 2_000_000 }, applies: { level: 'user_client_default', default: true, except: [], except_more: 0, nobody: false } },
          ],
        },
      }),
    );
    await page.goto('/c/banc/security?tab=quotas');
    const rows = page.getByTestId('quota-row');
    await expect(rows.first().getByTestId('quota-kind')).toHaveAttribute('data-kind', 'default');
    await expect(rows.nth(1).getByTestId('quota-kind')).toHaveAttribute('data-kind', 'override');
    await expect(rows.nth(1).getByTestId('quota-limit')).toHaveCount(1);
    await expect(rows.nth(1).getByTestId('quota-scope')).toContainText(/sauf user alice \+ client-id web et 2 autres|except user alice \+ client-id web and 2 more/);
    await expect(rows.first().getByTestId('quota-scope')).toContainText('<default>');
    await expect(rows.nth(2).getByTestId('quota-scope')).toContainText(/user et client-id|user and client-id/);
    await expect(rows.nth(3).getByTestId('quota-scope')).toContainText(/personne|nobody/);
    await expect(rows.nth(4).getByTestId('quota-kind')).toHaveAttribute('data-kind', 'default');
    await rows.nth(4).click();
    await expect(page.getByTestId('quota-sheet-kind')).toHaveAttribute('data-kind', 'default');
    const table = await page.getByTestId('security-quotas').boundingBox();
    const box = await rows.nth(2).boundingBox();
    expect(box!.x + box!.width).toBeLessThanOrEqual(table!.x + table!.width + 1);
  });

  test('no quota says so; a source that denies them shows its state and no table', async ({ page }) => {
    await page.route('**/security/quotas*', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      await route.fulfill({ response: res, json: { ...body, items: [], total: 0 } });
    });
    await page.goto('/c/banc/security?tab=quotas');
    await expect(page.getByTestId('security-none')).toBeVisible();
    await expect(page.getByTestId('quota-row')).toHaveCount(0);
    await page.unroute('**/security/quotas*');
    await page.route('**/clusters/banc/security', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.quotas = { ...body.quotas, state: 'denied', message: 'no right' };
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/banc/security?tab=quotas');
    await expect(page.getByTestId('security-state-denied')).toBeVisible();
    await expect(page.getByTestId('security-quotas')).toHaveCount(0);
  });
});

test.describe('the sheet of a quota', () => {
  test('a click on a row opens its limits as gauges, with the default and the way to the rights of the user', async ({ page }) => {
    await page.route('**/security/quotas*', (route) =>
      route.fulfill({
        json: {
          state: 'ok',
          at: Date.now(),
          total: 2,
          items: [
            { entity: [{ type: 'user', name: '' }], values: { producer_byte_rate: 20_000_000 } },
            { entity: [{ type: 'user', name: 'alice' }], values: { producer_byte_rate: 5_000_000 } },
          ],
        },
      }),
    );
    await page.goto('/c/banc/security?tab=quotas');
    await page.getByTestId('quota-row').filter({ hasText: 'alice' }).click();
    await expect(page).toHaveURL(/open=q%3Auser%3Dalice/);
    const sheet = page.getByTestId('side-detail').getByTestId('quota-sheet');
    await expect(sheet.getByTestId('quota-sheet-name')).toContainText('alice');
    await expect(sheet.getByTestId('quota-sheet-limit')).toHaveCount(1);
    await expect(sheet.getByTestId('quota-sheet-default')).toContainText('défaut');
    await expect(sheet.getByTestId('quota-sheet-rights')).toHaveAttribute('href', /open=p%3AUser%3Aalice/);
    await expect(sheet.getByTestId('quota-sheet-journal')).toHaveAttribute('href', /\/c\/banc\/journal$/);
  });

  test('an entity that is not there says so', async ({ page }) => {
    await page.goto('/c/banc/security?tab=quotas&open=q%3Auser%3Dno-such-one');
    await expect(page.getByTestId('quota-sheet-gone')).toBeVisible();
  });
});

test.describe('the sheet of a resource', () => {
  test('a click on a resource of the flow opens who reaches it, through which operations, and the ways out', async ({ page }) => {
    await page.goto('/c/banc/security');
    const node = page.locator('[data-testid="sankey3-node"][data-node^="r:"]:not([data-node$=":named"])').first();
    await expect(node).toBeVisible();
    await node.click();
    await expect(page).toHaveURL(/open=r%3A/);
    const sheet = page.getByTestId('side-detail').getByTestId('resource-sheet');
    await expect(sheet.getByTestId('resource-sheet-name')).toBeVisible();
    await expect(sheet.getByTestId('resource-sheet-operations').locator('li').first()).toBeVisible();
    await expect(sheet.getByTestId('resource-sheet-journal')).toHaveAttribute('href', /\/journal$/);
    await expect(sheet.getByTestId('resource-sheet-table')).toHaveAttribute('href', /as=table/);
    await expect(sheet.getByTestId('resource-sheet-principals').or(sheet.getByTestId('resource-sheet-noacl'))).toBeVisible();
  });

  test('an exact name of a topic leads to the settings of that topic; the folded names say so', async ({ page }) => {
    await page.goto('/c/banc/security?open=r%3Atopic%3Aliteral%3Aorders');
    const sheet = page.getByTestId('resource-sheet');
    await expect(sheet.getByTestId('resource-sheet-name')).toHaveText('topic:orders');
    await expect(sheet.getByTestId('resource-sheet-topic-settings')).toHaveAttribute('href', /\/t\/orders\?tab=config/);
    await expect(sheet.getByTestId('resource-sheet-topics')).toHaveAttribute('href', /tab=topics/);
    await page.goto('/c/banc/security?open=r%3Atopic%3Anamed');
    await expect(page.getByTestId('resource-sheet-named')).toBeVisible();
    await expect(page.getByTestId('resource-sheet-topic-settings')).toHaveCount(0);
  });
});

test.describe('the sheet of a ribbon', () => {
  test('a click on a ribbon opens its ACLs gathered, and the table filtered on its two ends', async ({ page }) => {
    await page.goto('/c/banc/security');
    const ribbon = page.getByTestId('sankey3-link').first();
    await ribbon.focus();
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/open=l%3A/);
    const sheet = page.getByTestId('side-detail').getByTestId('ribbon-sheet');
    await expect(sheet.getByTestId('ribbon-sheet-title')).toContainText('→');
    await expect(sheet.getByTestId('ribbon-sheet-facts')).toContainText('ACL');
    await expect(sheet.getByTestId('ribbon-sheet-groups').locator('> li').first()).toBeVisible();
    await openMenu(sheet);
    await sheet.getByTestId('ribbon-sheet-table').click();
    await expect(page).toHaveURL(/as=table/);
    await expect(page.getByTestId('security-acls')).toBeVisible();
    await expect(page).toHaveURL(/(principal|operation)=/);
  });

  test('the folded principals have their own sheet, which says how many and leads to the table', async ({ page }) => {
    await page.route('**/security/flow*', (route) =>
      route.fulfill({
        json: {
          state: 'ok',
          at: Date.now(),
          total: 3,
          principals: [{ id: 'p:others', kind: 'others', names: 7, count: 3, denies: 0, broad: 0 }],
          operations: [{ id: 'o:Read', kind: 'operation', name: 'Read', count: 3, denies: 0, broad: 0 }],
          resources: [{ id: 'r:topic:prefixed:t-', kind: 'resource', resource_type: 'topic', name: 't-', count: 3, denies: 0, broad: 0 }],
          links: [
            { from: 'p:others', to: 'o:Read', count: 3, denies: 0, broad: 0 },
            { from: 'o:Read', to: 'r:topic:prefixed:t-', count: 3, denies: 0, broad: 0 },
          ],
        },
      }),
    );
    await page.goto('/c/banc/security');
    await page.locator('[data-testid="sankey3-node"][data-node="p:others"]').click();
    await expect(page).toHaveURL(/open=p%3Aothers/);
    const sheet = page.getByTestId('ribbon-sheet');
    await expect(sheet.getByTestId('ribbon-sheet-others')).toContainText('7');
    await expect(sheet.getByTestId('ribbon-sheet-table')).toHaveAttribute('href', /as=table/);
    await expect(page.getByTestId('security-principal-name')).toHaveCount(0);
  });
});

test.describe('the piles of a principal', () => {
  const answer = (patterns: unknown[]) => ({ state: 'ok', at: Date.now(), settings: { super_users_known: true, super_users: [] }, total: patterns.length, principal: { principal: 'User:probe', super_user: false, patterns } });

  test('the piles are the view of office of the sheet, a pile each pattern; the table is the other view and keeps its rows', async ({ page }) => {
    await page.goto('/c/banc/security?open=p%3AUser%3Acontractor');
    await expect(page.getByTestId('security-principal-view-piles')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('principal-piles')).toBeVisible();
    await expect(page.getByTestId('security-principal')).toHaveCount(0);
    await expect(page.getByTestId('security-principal-name')).toHaveText('User:contractor');
    const piles = await page.getByTestId('principal-pile').count();
    expect(piles).toBeGreaterThan(0);
    await expect(page.getByTestId('principal-pile').filter({ hasText: 'audit-log' }).locator('[data-op="Read"][data-effect="deny"]')).toBeVisible();
    await view(page, 'security-principal-view-table');
    await expect(page.getByTestId('principal-piles')).toHaveCount(0);
    await expect(page.getByTestId('pattern-row')).toHaveCount(piles);
  });

  test('a pattern cut by a denial of another pattern says so; a principal that no ACL names has no pile', async ({ page }) => {
    await page.route('**/security/access*', (route) =>
      route.fulfill({
        json: answer([
          { resource_type: 'topic', pattern: 'prefixed', name: 'orders-', rights: [{ operation: 'Read', effect: 'allow', acls: [] }], covers: { count: 4, sample: [] }, denied_by: [], denied_total: 2 },
          { resource_type: 'group', pattern: 'literal', name: 'g', rights: [{ operation: 'Read', effect: 'allow', acls: [] }] },
        ]),
      }),
    );
    await page.goto('/c/banc/security?open=p%3AUser%3Aprobe');
    const first = page.getByTestId('principal-pile').first();
    await expect(first).toHaveAttribute('data-name', 'orders-');
    await expect(first.getByTestId('principal-pile-elsewhere')).toHaveAttribute('data-count', '2');
    await expect(first.getByTestId('principal-pile-covers')).toContainText('4 topics');
    await expect(page.getByTestId('principal-piles-types').locator('li')).toHaveCount(2);
    await page.unroute('**/security/access*');
    await page.route('**/security/access*', (route) => route.fulfill({ json: answer([]) }));
    await page.goto('/c/banc/security?open=p%3AUser%3Aprobe&at=1');
    await expect(page.getByTestId('principal-piles-none')).toBeVisible();
    await expect(page.getByTestId('principal-pile')).toHaveCount(0);
  });
});

test.describe('the sheet of a principal: who, what it may, the ways out', () => {
  test('its facts are counted, one click filters the ACLs on it, and the shortcuts lead to its other screens', async ({ page }) => {
    await page.goto('/c/banc/security?open=p%3AUser%3Acontractor');
    const facts = page.getByTestId('principal-sheet-facts');
    await expect(facts).toContainText('ACL');
    expect(Number(await facts.getAttribute('data-acls'))).toBeGreaterThan(0);
    expect(Number(await facts.getAttribute('data-denies'))).toBeGreaterThan(0);
    await expect(page.getByTestId('principal-sheet-types').locator('i').first()).toBeVisible();
    await expect(page.getByTestId('principal-sheet-topics')).toHaveAttribute('href', /\/org\?tab=topics/);
    await expect(page.getByTestId('principal-sheet-groups')).toHaveAttribute('href', /\/org\?tab=groups/);
    await expect(page.getByTestId('principal-sheet-notes')).toHaveAttribute('href', /tab=notes&q=User%3Acontractor/);
    await expect(page.getByTestId('principal-sheet-journal')).toHaveAttribute('href', /\/journal$/);
    await openMenu(page.getByTestId('side-detail'));
    await page.getByTestId('principal-sheet-filter').click();
    await expect(page).toHaveURL(/as=table/);
    await expect(page).toHaveURL(/principal=User%3Acontractor/);
    await expect(page.getByTestId('security-acls')).toBeVisible();
  });

  test('a principal with a team has the shortcut to the teams; a long certificate name stays in the column and no ACL says zero', async ({ page }) => {
    await page.goto('/c/banc/security?open=p%3AUser%3Apayments-producer');
    await expect(page.getByTestId('principal-sheet-team')).toHaveAttribute('href', /tab=teams/);
    const long = `User:CN=${'service-with-a-very-long-certificate-name-'.repeat(3)}prod,OU=platform,O=Example`;
    await page.route('**/security/access*', (route) =>
      route.fulfill({ json: { state: 'ok', at: Date.now(), settings: { super_users_known: true, super_users: [] }, total: 0, principal: { principal: long, super_user: false, patterns: [] } } }),
    );
    await page.goto(`/c/banc/security?open=${encodeURIComponent(`p:${long}`)}`);
    await expect(page.getByTestId('principal-sheet-facts')).toHaveAttribute('data-acls', '0');
    await expect(page.getByTestId('principal-sheet-team')).toHaveCount(0);
    const sheet = await page.getByTestId('side-detail').boundingBox();
    const name = await page.getByTestId('security-principal-name').boundingBox();
    expect(sheet && name && name.x + name.width <= sheet.x + sheet.width + 1).toBe(true);
  });
});

test.describe('the table opens the sheet of its rows', () => {
  test('a click on a row of the ACLs or the accounts opens the principal, on a quota the quota; the links of the row keep their own click', async ({ page }) => {
    await page.goto('/c/banc/security?principal=contractor&as=table');
    const row = page.getByTestId('acl-row').first();
    await row.locator('td.mono').first().click();
    await expect(page).toHaveURL(/open=p%3AUser%3Acontractor/);
    await expect(page.getByTestId('security-principal-name')).toHaveText('User:contractor');
    await expect(page).toHaveURL(/as=table/);

    await page.goto('/c/banc/security?tab=users&as=table');
    await expect(page.getByTestId('user-iterations').first()).toBeVisible();
    const user = page.getByTestId('user-row').first();
    const name = (await user.getAttribute('data-user')) ?? '';
    await user.getByTestId('user-mechanism').first().click();
    await expect(page).toHaveURL(new RegExp(`open=p%3AUser%3A${name}`));
    await page.getByTestId('user-row').first().getByTestId('user-rights').click();
    await expect(page).toHaveURL(new RegExp(`open=p%3AUser%3A${name}`));

    await page.goto('/c/banc/security?tab=quotas&as=table');
    await expect(page.getByTestId('quota-limit').first().locator('.bar')).toBeVisible();
    const quota = page.getByTestId('quota-row').first();
    const entity = (await quota.getAttribute('data-entity')) ?? '';
    await quota.getByTestId('quota-limit').first().click();
    await expect(page).toHaveURL(/open=q%3A/);
    await expect(page.getByTestId('quota-sheet')).toHaveAttribute('data-entity', entity);
  });
});

// v34 O1.38: the screen against the criteria of the lot: 35 commands at most beside the frame, the first screen in 1440 x 900, the bar on one line
// from 1280 px, a reader, a cluster that says nothing, English. Geometries are read from the boxes, no wait is fixed.
test.describe('critères O1 : Sécurité', () => {
  const commands = (page: import('@playwright/test').Page) =>
    page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('tbody, [data-testid="sankey3"], [data-testid="menu-band"], [data-testid="side-panel"]')).length);

  test('1440 x 900: the flow is wholly in the first screen with 35 commands at most, the nodes and the rows aside', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto('/c/banc/security');
    const box = (await page.getByTestId('sankey3').boundingBox())!;
    expect(box.y, 'top of the drawing').toBeLessThan(900);
    expect(box.y + box.height, 'bottom of the drawing').toBeLessThanOrEqual(900);
    const n = await commands(page);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    expect(n).toBeGreaterThan(0);
  });

  test('1440 x 900: the accounts, the quotas and the table keep to 35 commands at most', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    for (const v of ['accounts', 'quotas', 'table']) {
      await page.goto('/c/banc/security');
      await securityView(page, v);
      expect(await commands(page), `commands on ${v}`).toBeLessThanOrEqual(35);
    }
  });

  test('1280 px: the bar of the open cluster holds on one line', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto('/c/atelier/security');
    await expect(page.getByTestId('acl-new')).toBeVisible();
    const tops = await page.getByTestId('action-bar').locator('a:visible, button:visible').evaluateAll((els) => els.map((e) => Math.round(e.getBoundingClientRect().top)));
    expect(tops.length).toBeGreaterThan(0);
    expect(Math.max(...tops) - Math.min(...tops), 'spread of the tops').toBeLessThan(8);
  });

  test('a reader sees the three parts, their views and no gesture', async ({ browser }) => {
    const ctx = await browser.newContext({ baseURL, locale: 'fr-FR' });
    const reader = await ctx.newPage();
    try {
      await login(reader, 'lecteur');
      await reader.goto('/c/atelier/security');
      for (const v of ['acls', 'users', 'quotas']) await expect(reader.getByTestId(`security-tab-${v}`)).toBeVisible();
      for (const v of ['flow', 'table']) await expect(reader.getByTestId(`security-view-${v}`)).toBeVisible();
      for (const v of ['flow', 'accounts', 'quotas', 'table']) {
        await securityView(reader, v);
        await expect(reader.getByTestId('acl-new')).toHaveCount(0);
        await expect(reader.getByTestId('user-new')).toHaveCount(0);
        await expect(reader.getByTestId('quota-new')).toHaveCount(0);
      }
    } finally {
      await ctx.close();
    }
  });

  test('a cluster without authorizer says so and draws nothing to click on', async ({ page }) => {
    await page.goto('/c/wide/security');
    await expect(page.getByTestId('security-state-no_authorizer')).toBeVisible();
    await expect(page.getByTestId('sankey3')).toHaveCount(0);
    await expect(page.getByTestId('acl-new')).toHaveCount(0);
  });

  test('in English the views, the parts of the table and the title are in English', async ({ page }) => {
    await page.goto('/c/banc/security');
    await putLang(page, 'en');
    try {
      await page.goto('/c/banc/security?as=table');
      await expect(page.getByTestId('security-view-flow')).toHaveAttribute('aria-label', /Flow/i);
      await expect(page.getByTestId('security-tab-acls')).toContainText('ACL');
      await expect(page.getByTestId('security-tab-users')).toContainText(/Accounts|Users/i);
      await expect(page.getByTestId('security-tab-users')).not.toContainText(/Comptes|Utilisateurs/);
      await securityView(page, 'accounts');
      await expect(page.getByTestId('security-title')).toHaveText(/\d+ accounts?/i);
    } finally {
      await putLang(page, 'fr');
    }
  });
});

test.describe('the touches of a principal on its sheet', () => {
  test('the numbers drawn are those of the API, under "May", for 24 h', async ({ page }) => {
    const answer = page.waitForResponse((r) => r.url().includes('/security/access') && r.url().includes('principal='));
    await page.goto('/c/banc/security?open=p%3AUser%3Acontractor');
    const body = await (await answer).json();
    const line = page.getByTestId('principal-touches');
    await expect(line).toContainText('24 h');
    expect(body.touches).toBeTruthy();
    await expect(page.getByTestId('principal-touch-topics')).toHaveAttribute('data-covered', String(body.touches.topics.covered));
    await expect(page.getByTestId('principal-touch-topics')).toHaveAttribute('data-used', String(body.touches.topics.used));
    await expect(page.getByTestId('principal-touch-groups')).toHaveAttribute('data-covered', String(body.touches.groups.covered));
    await expect(page.getByTestId('principal-touch-groups')).toHaveAttribute('data-used', String(body.touches.groups.used));
  });

  test('no object covered says so; unreadable ACLs say why', async ({ page }) => {
    const base = { state: 'ok', at: 1, settings: { super_users_known: true, super_users: [] }, total: 0 };
    await page.route('**/security/access*', (route) =>
      route.fulfill({
        json: { ...base, principal: { principal: 'User:p', super_user: false, patterns: [] }, touches: { topics: { covered: 0, used: 0 }, groups: { covered: 0, used: 0 }, from: 0, to: 1, last: 1 } },
      }),
    );
    await page.goto('/c/banc/security?open=p%3AUser%3Ap');
    await expect(page.getByTestId('principal-touch-topics')).toHaveAttribute('data-covered', '0');
    await expect(page.getByTestId('principal-touch-topics-words')).toContainText('Aucun topic couvert');
    await expect(page.getByTestId('principal-touch-groups-words')).toContainText('Aucun consumer group couvert');
    await page.unroute('**/security/access*');
    await page.route('**/security/access*', (route) => route.fulfill({ json: { ...base, state: 'error', message: 'down', touches_absent: 'acls_unreadable' } }));
    await page.goto('/c/banc/security?open=p%3AUser%3Ap&at=1');
    await expect(page.getByTestId('principal-touches-absent')).toContainText('ACL ne sont pas lisibles');
    await expect(page.getByTestId('principal-touch-topics')).toHaveCount(0);
  });
});
