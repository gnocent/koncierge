import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { showColumns, view } from './frame-helpers';

// Security, v34: the three parts (ACLs, accounts, quotas) as panes of line 2, the views of each (the drawing and the table; none for the quotas) and the address that holds them.

test.beforeEach(async ({ page }) => {
  await login(page);
});

test.describe('the cards of the accounts', () => {
  test('the accounts view draws a card each, the table is the other view; a click opens the sheet of the principal', async ({ page }) => {
    await page.goto('/c/banc/security?tab=users');
    await expect(page.getByTestId('account-cards')).toBeVisible();
    expect(await page.getByTestId('account-card').count()).toBeGreaterThan(0);
    await expect(page.getByTestId('security-users')).toHaveCount(0);
    // The unit of the iterations heads the column; each account shows its number.
    await expect(page.getByTestId('account-cards')).toContainText('itérations');
    await expect(page.getByTestId('account-card-iterations').first()).toHaveText(/^\d[\d\s]*$/);
    const first = page.getByTestId('account-card').first();
    // Each account says how many ACLs name it, in its bubble (nothing when the server did not say).
    await first.hover();
    await expect(page.locator('#tip-bubble')).toContainText(/\d+ ACL le (nomme|nomment)/);
    const name = (await first.getAttribute('data-user')) ?? '';
    await first.click();
    await expect(page).toHaveURL(new RegExp(`open=p%3AUser%3A${name}`));
    await expect(page.getByTestId('security-principal-name')).toHaveText(name);
    await expect(page.getByTestId(`account-card`).first()).toHaveAttribute('aria-pressed', 'true');
    await view(page, 'security-view-table');
    await expect(page.getByTestId('security-users')).toBeVisible();
    await expect(page.getByTestId('account-card')).toHaveCount(0);
  });

  test('the table of the accounts says the ACLs that name each one and the quotas that apply to it, as the server gives them', async ({ page }) => {
    // The list itself: the count of the accounts with no ACL asks the same route, for one row (no_acl=true&limit=1).
    const answer = page.waitForResponse((r) => /\/clusters\/atelier\/security\/users\?/.test(r.url()) && !r.url().includes('no_acl=true') && !r.url().includes('account=') && r.ok());
    await page.goto('/c/atelier/security?tab=users&as=table');
    const list = await answer;
    type User = { name: string; super_user?: boolean; acl_count?: number; quotas?: Record<string, { default: boolean }> };
    const body = (await list.json()) as { items: User[] };
    await expect(page.getByTestId('security-users')).toBeVisible();
    await expect(page.getByTestId('user-row').first()).toBeVisible();
    expect(body.items.length).toBeGreaterThan(0);
    let counted = 0;
    for (const u of body.items.slice(0, 20)) {
      const row = page.locator(`[data-testid="user-row"][data-user="${u.name}"]`);
      if ((await row.count()) === 0) continue;
      const acls = row.getByTestId('user-acls');
      if (u.super_user) await expect(acls).toHaveText('super.user');
      else if (u.acl_count === undefined) await expect(acls).toHaveText('non lus');
      else if (u.acl_count === 0) await expect(acls).toHaveText('aucune');
      else {
        expect((await acls.innerText()).replace(/\D/g, '')).toBe(String(u.acl_count));
        counted++;
      }
      // The quotas are told in the detail of the account, asked for it alone.
      const one = new URL(list.url());
      one.search = new URLSearchParams({ account: u.name, limit: '1', offset: '0' }).toString();
      const { quotas } = ((await (await page.request.get(one.toString())).json()) as { items: User[] }).items[0];
      await row.click();
      await expect(page.getByTestId('account-detail')).toHaveAttribute('data-user', u.name);
      const lines = page.getByTestId('account-detail-quota');
      const keys = Object.keys(quotas ?? {}).sort();
      if (!quotas) await expect(lines).toHaveText(['quotas illisibles']);
      else if (keys.length === 0) await expect(lines).toHaveText(['aucun quota']);
      else {
        await expect(lines).toHaveCount(keys.length);
        for (const [i, k] of keys.entries()) {
          await lines.nth(i).hover();
          await expect(page.locator('#tip-bubble')).toContainText(quotas[k].default ? 'défaut du cluster' : ' · ');
        }
      }
    }
    expect(counted).toBeGreaterThan(0);
  });

  test('the sort by iterations puts the weakest first, by team the named teams first', async ({ page }) => {
    await page.goto('/c/banc/security?tab=users&sort=iterations');
    await expect(page).toHaveURL(/as=table/);
    await expect(page.getByTestId('user-row').first()).toBeVisible();
    const its = (await page.getByTestId('user-iterations').allInnerTexts()).map((x) => Number(x.replace(/\D/g, '')));
    expect(its).toEqual([...its].sort((a, b) => a - b));
    await showColumns(page, 'security-users', 'team');
    await page.getByTestId('sort-team').click();
    await expect(page).not.toHaveURL(/sort=/);
    const named = await page.getByTestId('user-row').evaluateAll((rows) => rows.map((r) => !!r.querySelector('[data-testid=user-team]')));
    expect(named).toContain(true);
    expect(named).toEqual([...named].sort((a, b) => Number(b) - Number(a)));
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
    const card = page.locator(`[data-testid=account-card][data-user="${long}"]`);
    await expect(card).toBeVisible();
    const grid = await page.getByTestId('account-cards').boundingBox();
    const box = await card.boundingBox();
    expect(box!.x + box!.width).toBeLessThanOrEqual(grid!.x + grid!.width + 1);
    await expect(card.getByTestId('account-card-name')).toContainText('…');
    // The whole name and the team are in the bubble.
    await card.hover();
    await expect(page.locator('#tip-bubble')).toContainText(long);
    await expect(page.locator('#tip-bubble')).toContainText('paiement');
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
    await expect(page.getByTestId('quota-limit').first().locator('rect')).toBeVisible();
    // The precedence: the rules are numbered in the order Kafka reads them, and the legend tells the three kinds of limit.
    const card = page.getByTestId('security-quotas');
    await expect(card.getByText(/^1 · /)).toBeVisible();
    for (const sign of ['sa limite', 'celle du défaut, faute de la sienne', 'sans effet']) await expect(card).toContainText(sign);
    await page.getByTestId('security-ind-quotas').hover();
    await expect(page.locator('#tip-bubble')).toContainText('consommation');
    await expect(page.getByTestId('quota-gauges')).toHaveCount(0);
    // two views: the table takes the place of the drawing, and asking for the drawing lands on it
    await page.goto('/c/banc/security?tab=quotas&as=table');
    await expect(page.getByTestId('security-quota-table')).toBeVisible();
    await expect(page.getByTestId('quota-limit')).toHaveCount(0);
    await page.goto('/c/banc/security?tab=quotas&as=draw');
    await expect(page.getByTestId('quota-limit').first()).toBeVisible();
    await expect(page.getByTestId('security-quota-table')).toHaveCount(0);
  });

  test('a click on a row puts q:<entity> in the address and picks it', async ({ page }) => {
    await page.goto('/c/banc/security?tab=quotas');
    const row = page.getByTestId('quota-row').first();
    const id = (await row.getAttribute('data-entity')) ?? '';
    await row.click();
    await expect(page).toHaveURL(/open=q%3A/);
    await expect(page.getByTestId('quota-row').first().locator('rect.row')).toHaveClass(/\bon\b/);
    await expect(page.getByTestId('quota-row').first()).toHaveAttribute('aria-pressed', 'true');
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
    await expect(rows.first()).toHaveAttribute('aria-pressed', 'true');
    await rows.nth(1).focus();
    await page.keyboard.press('Space');
    await expect(rows.nth(1)).toHaveAttribute('aria-pressed', 'true');
    await expect(rows.first()).toHaveAttribute('aria-pressed', 'false');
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
    const row = (entity: string) => page.locator(`[data-testid=quota-row][data-entity="${entity}"]`);
    const long = row(`user=${'u'.repeat(40)}+client-id=${'c'.repeat(40)}`);
    await expect(row('user=alice').getByTestId('quota-limit')).toHaveCount(1);
    const drawn = await page.getByTestId('security-quotas').boundingBox();
    const box = await long.boundingBox();
    expect(box!.x + box!.width).toBeLessThanOrEqual(drawn!.x + drawn!.width + 1);
    // The default of a type says so in its detail, an override does not.
    await row('user=+client-id=web').click();
    await expect(page.getByTestId('quota-sheet-kind')).toHaveAttribute('data-kind', 'default');
    await row('user=alice').click();
    await expect(page.getByTestId('quota-sheet-except')).toContainText(/sauf alice · (client )?web \+2|except alice · (client )?web \+2/);
    await expect(page.getByTestId('quota-sheet-kind')).toHaveCount(0);
    // The rule and whom it applies to are columns of the table.
    await view(page, 'security-view-table');
    const col = (entity: string, id: string) => row(entity).locator(`td[data-col=${id}]`);
    await expect(col('user=', 'rule')).toHaveText('Défaut des comptes');
    await expect(col('user=alice', 'rule')).toHaveText('Compte');
    await expect(col('user=+client-id=web', 'rule')).toHaveText('Défaut des comptes et client');
    await expect(col('user=alice', 'scope')).toContainText(/sauf alice · (client )?web \+2/);
    await expect(row('user=')).toContainText('chaque autre compte');
    await expect(col(`user=${'u'.repeat(40)}+client-id=${'c'.repeat(40)}`, 'rule')).toHaveText('Compte et client');
    await expect(col('user=double', 'scope')).toHaveText('personne');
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
            {
              entity: [{ type: 'user', name: 'alice' }],
              values: { producer_byte_rate: 5_000_000 },
              limits: { consumer_byte_rate: { fallback: { value: 40_000_000, level: 'user_default', entity: [{ type: 'user', name: '' }] } } },
            },
          ],
        },
      }),
    );
    await page.goto('/c/banc/security?tab=quotas');
    await page.getByTestId('quota-row').filter({ hasText: 'alice' }).click();
    await expect(page).toHaveURL(/open=q%3Auser%3Dalice/);
    const sheet = page.getByTestId('side-detail').getByTestId('quota-sheet');
    await expect(sheet.getByTestId('quota-sheet-name')).toContainText('alice');
    // Its own limit, and the one it takes from the default for want of its own.
    await expect(sheet.getByTestId('quota-sheet-limit')).toHaveCount(2);
    await expect(sheet.getByTestId('quota-sheet-limit').first()).toContainText('sa propre limite');
    await expect(sheet.getByTestId('quota-sheet-limit').last()).toContainText('faute de la sienne : Défaut des comptes');
    await expect(sheet.getByTestId('quota-sheet-rights')).toHaveAttribute('href', /open=p%3AUser%3Aalice/);
    await expect(sheet.getByTestId('quota-sheet-journal')).toHaveAttribute('href', /\/c\/banc\/journal$/);
  });

  test('an entity that is not there says so', async ({ page }) => {
    await page.goto('/c/banc/security?tab=quotas&open=q%3Auser%3Dno-such-one');
    await expect(page.getByTestId('quota-sheet-gone')).toBeVisible();
  });
});

test.describe('the piles of a principal', () => {
  const answer = (patterns: unknown[]) => ({ state: 'ok', at: Date.now(), settings: { super_users_known: true, super_users: [] }, total: patterns.length, principal: { principal: 'User:probe', super_user: false, patterns } });

  test('the piles are the view of office of the sheet, a pile each pattern; the table is the other view and keeps its rows', async ({ page }) => {
    await page.goto('/c/banc/security?open=p%3AUser%3Acontractor');
    await expect(page.getByTestId('security-view-flow')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('security-acls')).toHaveCount(0);
    await expect(page.getByTestId('security-principal-name')).toHaveText('contractor');
    const blocks = page.getByTestId('pattern-row');
    await expect(blocks.filter({ hasText: 'audit-log' }).locator('text.bad')).toContainText('Lire : refusé');
    const drawn = await blocks.evaluateAll((all) => all.map((b) => b.getAttribute('data-name')));
    await view(page, 'security-view-table');
    await expect(blocks).toHaveCount(0);
    const rows = page.locator('[data-testid="acl-row"][data-principal="User:contractor"]');
    await expect(rows.and(page.locator('[data-name="audit-log"][data-permission="deny"]')).first()).toBeVisible();
    for (const name of await rows.evaluateAll((all) => all.map((r) => r.getAttribute('data-name')))) expect(drawn).toContain(name);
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
    const first = page.getByTestId('pattern-row').first();
    await expect(first).toHaveAttribute('data-name', 'orders-');
    await expect(first.getByTestId('pattern-denied')).toHaveAttribute('data-count', '2');
    await expect(first.getByTestId('pattern-covers')).toContainText('4 topics');
    await expect(page.getByTestId('pattern-row')).toHaveCount(2);
    await expect(page.locator('[data-testid="pattern-row"][data-resource="group"]')).toHaveCount(1);
    await page.unroute('**/security/access*');
    await page.route('**/security/access*', (route) => route.fulfill({ json: answer([]) }));
    await page.goto('/c/banc/security?open=p%3AUser%3Aprobe&at=1');
    await expect(page.getByTestId('security-none')).toContainText('Aucune ACL à son nom');
    await expect(page.getByTestId('pattern-row')).toHaveCount(0);
  });
});

test.describe('the sheet of a principal: who, what it may, the ways out', () => {
  test('its facts are counted, one click filters the ACLs on it, and the shortcuts lead to its other screens', async ({ page }) => {
    await page.goto('/c/banc/security?open=p%3AUser%3Acontractor');
    const facts = page.getByTestId('principal-sheet-facts');
    await expect(facts).toContainText('ACL');
    expect(Number(await facts.getAttribute('data-acls'))).toBeGreaterThan(0);
    expect(Number(await facts.getAttribute('data-denies'))).toBeGreaterThan(0);
    await expect(page.locator('[data-testid="pattern-row"][data-resource="topic"]').first()).toBeVisible();
    await expect(page.getByTestId('principal-sheet-topics')).toHaveAttribute('href', /\/org\?tab=topics/);
    await expect(page.getByTestId('principal-sheet-groups')).toHaveAttribute('href', /\/org\?tab=groups/);
    await expect(page.getByTestId('principal-sheet-notes')).toHaveAttribute('href', /tab=notes&q=User%3Acontractor/);
    await expect(page.getByTestId('principal-sheet-journal')).toHaveAttribute('href', /\/journal$/);
    await page.getByTestId('principal-sheet-filter').click();
    await expect(page).toHaveURL(/as=table/);
    await expect(page).toHaveURL(/account=User%3Acontractor/);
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
    await expect(page.getByTestId('account-sheet').locator('dt:text-is("ACL") + dd')).toHaveText('aucune');
    await expect(page.getByTestId('principal-sheet-team')).toHaveCount(0);
    const sheet = await page.getByTestId('side-detail').boundingBox();
    const name = await page.getByTestId('security-principal-name').boundingBox();
    expect(sheet && name && name.x + name.width <= sheet.x + sheet.width + 1).toBe(true);
  });
});

test.describe('the touches of a principal on its sheet', () => {
  test('the numbers drawn are those of the API, under "May", for 24 h', async ({ page }) => {
    // The use of 24 h is slow: it comes with a second answer, after the rights.
    const answer = page.waitForResponse((r) => r.url().includes('/security/access') && r.url().includes('principal=') && !r.url().includes('touches=0'));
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
