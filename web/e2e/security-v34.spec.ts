import { test, expect } from '@playwright/test';
import { login, putLang } from './helpers';
import { baseURL } from './ports';
import { panel, securityView, todo, view } from './frame-helpers';
import { redirected } from '../src/lib/redirects';

// Security, v34: the three parts (ACLs, accounts, quotas) as panes of line 2, the views of each (the drawing and the table) and the address that holds them.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const pressed = async (page: import('@playwright/test').Page, id: string) =>
  expect(page.getByTestId(`security-view-${id}`)).toHaveAttribute('aria-pressed', 'true');

test('each part sets itself in the address, then its view; the table goes with every part', async ({ page }) => {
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

  // The quotas: their drawing and their table, which stays from part to part.
  await panel(page, 'security-tab-quotas');
  await expect(page).toHaveURL(/tab=quotas/);
  await view(page, 'security-view-table');
  await expect(page).toHaveURL(/as=table/);
  await expect(page.getByTestId('security-quotas')).toBeVisible();
  await expect(page.getByTestId('security-view-flow')).toHaveCount(0);
  await view(page, 'security-view-quotas');
  await expect(page).not.toHaveURL(/as=/);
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
  await expect(page.getByTestId('security-principal-input')).toBeVisible();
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
    await expect(page.getByTestId('side-detail').getByTestId('account-sheet')).toHaveAttribute('data-principal', 'User:contractor');
    await expect(page.getByTestId('side-detail').getByTestId('security-principal-name')).toHaveText('contractor');
  });
});

test.describe('the drawing of the rights', () => {
  const pills = (page: import('@playwright/test').Page, side: string) => page.locator(`[data-testid="acl-pill"][data-side="${side}"]`);

  test('the drawing puts who writes, the topics and who reads, and the table is the other view', async ({ page }) => {
    await page.goto('/c/banc/security');
    await expect(page.getByTestId('acl-res-row').first()).toBeVisible();
    await expect(pills(page, 'write').first()).toBeVisible();
    await expect(pills(page, 'read').first()).toBeVisible();
    await expect(page.getByTestId('security-acls')).toHaveCount(0);
    await view(page, 'security-view-table');
    await expect(page.getByTestId('security-acls')).toBeVisible();
    await expect(page.getByTestId('acl-res-row')).toHaveCount(0);
  });

  test('the filters of the address narrow the drawing; none left says so', async ({ page }) => {
    await page.goto('/c/banc/security?permission=deny');
    await expect(page.locator('[data-testid="acl-pill"][data-state="deny"]').first()).toBeVisible();
    await page.goto('/c/banc/security?name=no-such-resource-anywhere');
    await expect(page.getByTestId('security-none')).toBeVisible();
    await expect(page.getByTestId('acl-res-row')).toHaveCount(0);
  });

  test('a name of 70 characters is cut in its pill and told in full in the bubble', async ({ page }) => {
    const long = 'x'.repeat(70);
    await page.route('**/security/rights*', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.rows.find((r: { writers: unknown[] }) => r.writers.length).writers[0].principal = `User:${long}`;
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/banc/security');
    const pill = page.locator(`[data-testid="acl-pill"][data-principal="User:${long}"]`).first();
    await expect(pill).toBeVisible();
    const shown = (await pill.locator('text').first().textContent()) ?? '';
    expect(shown).toContain('…');
    expect(shown.length).toBeLessThan(long.length);
    await pill.hover();
    await expect(page.locator('.tip-bubble')).toContainText(long);
  });

  test('a click on an account or a resource opens its sheet in the address; a second click narrows to it, Back lets go', async ({ page }) => {
    await page.goto('/c/banc/security');
    const pill = page.locator('[data-testid="acl-pill"]:not([data-principal="User:*"])').first();
    await pill.click();
    await expect(page).toHaveURL(/open=p%3A/);
    await expect(pill).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('side-detail').getByTestId('security-principal-name')).toBeVisible();
    await pill.click();
    // The account to the letter, never a text that another name holds.
    await expect(page).toHaveURL(/account=User%3A/);
    await expect(page).not.toHaveURL(/principal=/);
    await page.goBack();
    await expect(page).not.toHaveURL(/account=/);

    const resource = page.getByTestId('acl-res-row').last();
    await resource.click();
    await expect(page).toHaveURL(/open=r%3A/);
    await expect(resource).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('side-detail').getByTestId('resource-sheet')).toBeVisible();
  });

  test('a row is reached and opened by the keyboard, Escape lets go', async ({ page }) => {
    await page.goto('/c/banc/security');
    const row = page.getByTestId('acl-res-row').last();
    await row.focus();
    await page.keyboard.press('Enter');
    await expect(page).toHaveURL(/open=r%3A/);
    await expect(row).toHaveAttribute('aria-pressed', 'true');
    await page.keyboard.press('Escape');
    await expect(page).not.toHaveURL(/open=/);
    await expect(row).toHaveAttribute('aria-pressed', 'false');
  });

  test('the legend tells the signs in words, and a pill tells its right in the bubble', async ({ page }) => {
    await page.goto('/c/banc/security');
    const legend = page.getByTestId('security-acl-card').locator('li');
    await expect(legend).toHaveText(['peut écrire', 'peut lire', 'donné à tout compte', 'refusé par une ACL']);
    const pill = page.locator('[data-testid="acl-pill"][data-side="write"][data-state="allow"]').first();
    await expect(pill).toHaveAttribute('aria-label', /écrit sur/);
    await pill.hover();
    await expect(page.locator('.tip-bubble')).toContainText('écrit sur');
  });
});

test.describe('the head of the part', () => {
  test('it counts the accounts and the ACLs, the part on the others; the reading date is in the help and the searches sit with the drawing', async ({ page }) => {
    await page.goto('/c/banc/security');
    await expect(page.getByTestId('security-ind-accounts')).toContainText(/\d+ comptes? nommés?/);
    await expect(page.getByTestId('security-ind-accounts')).toContainText(/\d+ ACL/);
    await expect(page.locator('.info[aria-label*="Lu maintenant"]')).toBeVisible();
    await expect(page.getByTestId('security-find')).toBeVisible();
    await securityView(page, 'accounts');
    await expect(page.getByTestId('security-ind-accounts')).toContainText(/\d+ comptes?/);
    await expect(page.getByTestId('security-user-filter')).toBeVisible();
    await securityView(page, 'quotas');
    await expect(page.getByTestId('security-ind-quotas')).toContainText(/\d+ quotas?/);
    await expect(page.getByTestId('security-quota-filter')).toBeVisible();
  });

  test('a cluster without an authorizer and ACLs that cannot be read say so', async ({ page }) => {
    await page.goto('/c/wide/security');
    await expect(page.getByTestId('security-state-no_authorizer')).toBeVisible();

    await page.route('**/clusters/banc/security', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.acls = { ...body.acls, state: 'denied', message: 'no right' };
      await route.fulfill({ response: res, json: body });
    });
    await page.route('**/security/rights*', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      await route.fulfill({ response: res, json: { state: 'denied', message: 'no right', at: body.at } });
    });
    await page.goto('/c/banc/security');
    await expect(page.getByTestId('security-state-denied')).toBeVisible();
    await expect(page.getByTestId('acl-res-row')).toHaveCount(0);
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
  test('the sentence and four figures, the authorizer and the super users in the v33 identifiers, each linking to its view', async ({ page }) => {
    await page.goto('/c/banc/security');
    const band = page.getByTestId('security-settings');
    await expect(band.locator('.figure')).toHaveCount(4);
    await expect(page.getByTestId('security-authorizer')).toContainText('fermé par défaut');
    await expect(page.getByTestId('security-supers')).toContainText('koncierge');
    await expect(page.getByTestId('security-authorizer')).toHaveAttribute('href', /open=settings/);
    await expect(page.getByTestId('security-ind-acls')).toContainText(/refus/);
    await expect(page.getByTestId('security-ind-acls')).toHaveAttribute('href', /permission=deny/);
    await expect(page.getByTestId('security-ind-accounts')).toHaveAttribute('href', /tab=users/);
    await page.getByTestId('security-ind-accounts').click();
    await expect(page).toHaveURL(/tab=users/);
    await expect(page.getByTestId('security-view-accounts')).toHaveAttribute('aria-pressed', 'true');
    await panel(page, 'security-tab-quotas');
    await expect(page.getByTestId('security-ind-quotas')).toContainText(/\d+ quotas?/);
    await expect(page.getByTestId('security-quota-fig-at_default')).toContainText(/défaut/);
  });

  test('a super.users that the brokers hide, a cluster without authorizer: said, not guessed', async ({ page }) => {
    await page.goto('/c/large/security');
    await expect(page.getByTestId('security-supers-unknown')).toContainText('inconnus');
    await expect(page.getByTestId('security-supers')).toHaveCount(0);
    await page.goto('/c/wide/security');
    await expect(page.getByTestId('security-settings-verdict')).toContainText('Aucun contrôle d’accès');
    await expect(page.getByTestId('security-settings-verdict')).toHaveAttribute('data-niveau', 'bad');
    await expect(page.getByTestId('security-state-no_authorizer')).toContainText('aucune ACL à lister');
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
    await expect(sheet.getByTestId('security-allow')).toContainText('fermé');
    await expect(sheet.getByTestId('security-sheet-tracking')).toHaveAttribute('data-state', 'ok');
    await expect(sheet.getByTestId('security-go-journal')).toHaveAttribute('href', /\/c\/banc\/journal$/);
    await expect(sheet.getByTestId('security-go-approvals')).toHaveAttribute('href', /\/c\/banc\/approvals$/);
    await expect(sheet.getByTestId('security-go-brokers')).toHaveAttribute('href', /\/c\/banc$/);
    await expect(page.getByTestId('security-principal-input')).toHaveCount(0);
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
    await expect(page.getByTestId('screen')).toContainText('Aucun contrôle d’accès');
    await expect(await todo(page)).toContainText('Tout client connecté a tous les droits');
    await expect(page.getByTestId('security-tracking-denied')).toHaveCount(0);
  });

  test('a healthy cluster: nothing to report', async ({ page }) => {
    // No cluster of the bench is without a remark: what calls for one is taken off the rights it reads.
    await page.route('**/security/rights*', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.topology = true;
      body.summary.fallback = 'deny';
      body.summary.everyone = { ...body.summary.everyone, read: 0, written: 0, grants: 0, operations: [], sample: [] };
      body.beyond.uncovered = { count: 0, sample: [] };
      for (const a of body.accounts ?? []) delete a.everywhere;
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/banc/security');
    await expect((await todo(page)).getByTestId('security-advice-calm')).toContainText('Rien. Chaque droit est donné à un compte nommé.');
  });
});

test.describe('the sheet of a resource', () => {
  test('a click on a resource of the drawing opens who reaches it, by which ACL, and the ways out', async ({ page }) => {
    await page.goto('/c/banc/security');
    await page.getByTestId('acl-res-row').last().click();
    await expect(page).toHaveURL(/open=r%3A/);
    const sheet = page.getByTestId('side-detail').getByTestId('resource-sheet');
    await expect(sheet.getByTestId('resource-sheet-name')).toBeVisible();
    await expect(sheet.getByTestId('resource-sheet-principals').locator('li').first()).toContainText('ACL');
    await expect(sheet.getByTestId('resource-sheet-journal')).toHaveAttribute('href', /\/journal$/);
    await expect(sheet.getByTestId('resource-sheet-table')).toHaveAttribute('href', /as=table/);
    await sheet.getByTestId('resource-sheet-table').click();
    await expect(page).toHaveURL(/as=table/);
    await expect(page).toHaveURL(/match=resource|exact=(literal%3A%2A|literal%3A\*|prefixed%3A)/);
    await expect(page.getByTestId('security-acls')).toBeVisible();
  });

  test('an exact name of a topic leads to the settings of that topic; a link to the folded names of before chooses nothing', async ({ page }) => {
    await page.goto('/c/banc/security?open=r%3Atopic%3Aliteral%3Aorders');
    const sheet = page.getByTestId('resource-sheet');
    await expect(sheet.getByTestId('resource-sheet-name')).toHaveText('orders');
    await expect(sheet.getByTestId('resource-sheet-topic-settings')).toHaveAttribute('href', /\/t\/orders\?tab=config/);
    await expect(sheet.getByTestId('resource-sheet-topics')).toHaveAttribute('href', /tab=topics/);
    await page.goto('/c/banc/security?open=r%3Atopic%3Anamed');
    await expect(page.getByTestId('acl-res-row').first()).toBeVisible();
    await expect(page).not.toHaveURL(/open=/);
  });

  test('the accounts that a line has no room for are counted, and its sheet says more and leads to the table', async ({ page }) => {
    await page.route('**/security/rights*', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.rows.find((r: { name: string }) => r.name === 'orders').writers_more = 7;
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/banc/security?open=r%3Atopic%3Aliteral%3Aorders');
    await expect(page.getByTestId('security-acl-card')).toContainText(/\+ ?7|7 autres/);
    const sheet = page.getByTestId('resource-sheet');
    await expect(sheet).toContainText('7');
    await expect(sheet.getByTestId('resource-sheet-table')).toHaveAttribute('href', /as=table/);
  });
});

test.describe('the table opens the sheet of its rows', () => {
  test('a click on an account or a row opens its sheet, on a quota the quota; the links of the row keep their own click', async ({ page }) => {
    await page.goto('/c/banc/security?principal=contractor&as=table');
    await expect(page.locator('[data-testid="acl-row"][data-principal="User:contractor"]').first()).toBeVisible();
    await expect(page.getByTestId('account-sheet')).toHaveAttribute('data-principal', 'User:contractor');

    await page.goto('/c/banc/security?as=table');
    const other = page.locator('[data-testid="acl-account-row"]:not(.on)').first();
    const principal = (await other.getAttribute('data-principal')) ?? '';
    await other.getByTestId('acl-principal').click();
    await expect(page).toHaveURL(/open=p%3A/);
    await expect(page.getByTestId('account-sheet')).toHaveAttribute('data-principal', principal);
    await expect(page).toHaveURL(/as=table/);
    await page.goto('/c/banc/security?as=table&open=p%3AUser%3Aorders-producer');
    await page.getByTestId('acl-resource').first().click();
    await expect(page).toHaveURL(/\/c\/banc\/[tg]\//);

    await page.goto('/c/banc/security?tab=users&as=table');
    await expect(page.getByTestId('user-iterations').first()).toBeVisible();
    const user = page.getByTestId('user-row').first();
    const name = (await user.getAttribute('data-user')) ?? '';
    await user.getByTestId('user-iterations').first().click();
    await expect(page).toHaveURL(new RegExp(`open=p%3AUser%3A${name}`));
    await expect(page.getByTestId('account-detail')).toHaveAttribute('data-user', name);
    await page.getByTestId('account-detail').getByTestId('principal-sheet-filter').click();
    await expect(page).toHaveURL(new RegExp(`open=p%3AUser%3A${name}`));
    await expect(page).toHaveURL(/by=account/);

    await page.goto('/c/banc/security?tab=quotas&as=table');
    const quota = page.getByTestId('quota-row').first();
    const entity = (await quota.getAttribute('data-entity')) ?? '';
    await quota.click();
    await expect(page).toHaveURL(/open=q%3A/);
    // The sheet carries the key of the address, the row joins the parts with a +.
    await expect(page.getByTestId('quota-sheet')).toHaveAttribute('data-entity', entity.replaceAll('+', ','));
  });
});

// v34 O1.38: the screen against the criteria of the lot: 35 commands at most beside the frame, the first screen in 1440 x 900, the bar on one line
// from 1280 px, a reader, a cluster that says nothing, English. Geometries are read from the boxes, no wait is fixed.
test.describe('critères O1 : Sécurité', () => {
  const commands = (page: import('@playwright/test').Page) =>
    page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('tbody, [data-testid="menu-band"], [data-testid="side-panel"]')).length);

  test('1440 x 900: the drawing is wholly in the first screen with 35 commands at most, its marks and the rows aside', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto('/c/banc/security');
    await expect(page.getByTestId('acl-res-row').first()).toBeVisible();
    const box = (await page.getByTestId('security-acl-card').boundingBox())!;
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
    await expect(page.getByTestId('acl-res-row')).toHaveCount(0);
    await expect(page.getByTestId('acl-pill')).toHaveCount(0);
    await expect(page.getByTestId('acl-new')).toHaveCount(0);
  });

  test('in English the views, the parts of the table and the title are in English', async ({ page }) => {
    await page.goto('/c/banc/security');
    await putLang(page, 'en');
    try {
      await page.goto('/c/banc/security?as=table');
      await expect(page.getByTestId('security-view-flow')).toHaveAttribute('aria-label', /Drawing/i);
      await expect(page.getByTestId('security-tab-acls')).toContainText('ACL');
      await expect(page.getByTestId('security-tab-users')).toContainText(/Accounts|Users/i);
      await expect(page.getByTestId('security-tab-users')).not.toContainText(/Comptes|Utilisateurs/);
      await securityView(page, 'accounts');
      await expect(page.getByTestId('security-ind-accounts')).toContainText(/\d+ accounts?/i);
    } finally {
      await putLang(page, 'fr');
    }
  });
});
