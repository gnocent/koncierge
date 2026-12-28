import { test, expect, type Page } from '@playwright/test';
import { login, titleHelp } from './helpers';
import { liveURL, PASSWORDS, startLiveDirectoryServer, type LiveDirectoryServer } from './live-directory-server';
import { prefs, view } from './frame-helpers';

// The section « Accès plateforme » of the settings (27-7 b): the secrets of the shared agent, kept in the database. Created and revoked
// on a server in directory mode over a directory that answers (alice, an operator, is its super administrator; bob, a reader, is not),
// with the MCP server on: the access exists in that mode only. Every answer is the one of the real server; the agent of the specs is
// this machine (127.0.0.1), and an access that allows another address refuses it, which is what the audit trail then holds.

// The default server of the specs is in local mode: the section says it is not available there.
test('outside the directory mode the section is there and says why it is not available', async ({ page }) => {
  await login(page, 'supa');
  await page.goto('/settings?section=platform');
  const off = page.getByTestId('platform-unavailable');
  await expect(off).toHaveAttribute('data-why', 'local');
  await expect(off).toContainText('l’authentification n’est pas en mode annuaire');
  await expect(page.getByTestId('settings-nav-platform')).toContainText('pas en mode local');
  await expect(page.getByTestId('platform-new')).toHaveCount(0);
  await expect(page.getByTestId('platform-create')).toHaveCount(0);
});

async function signIn(page: Page, user: 'alice' | 'bob') {
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Connexion' })).toBeVisible();
  await page.getByLabel('Utilisateur').fill(user);
  await page.getByLabel('Mot de passe').fill(PASSWORDS[user]);
  await page.getByRole('button', { name: 'Se connecter' }).click();
  await expect(page.getByRole('heading', { name: 'Clusters', level: 1 })).toBeVisible();
  await prefs(page).lang('fr', { saved: true });
}

test.describe('in directory mode', () => {
  test.describe.configure({ mode: 'serial' });
  test.use({ baseURL: liveURL });

  let server: LiveDirectoryServer;
  test.beforeAll(async () => {
    test.setTimeout(240_000);
    server = await startLiveDirectoryServer({ yaml: () => 'assistant:\n  mcp: true\n' });
  });
  test.afterAll(() => server?.stop());

  const open = async (page: Page) => {
    await page.goto('/settings?section=platform');
    await expect(page.getByTestId('platform-pane')).toBeVisible();
  };
  const GROUP = 'cn=kafka-readers,ou=groups,dc=example,dc=org';
  const GROUP2 = 'cn=kafka-operators,ou=groups,dc=example,dc=org';
  const name = (page: Page) => page.getByTestId('platform-name');
  const groups = (page: Page) => page.getByTestId('platform-groups');
  const ips = (page: Page) => page.getByTestId('platform-ips');
  const row = (page: Page, n: string) => page.locator(`[data-testid="platform-row"][data-name="${n}"]`);

  /** Opens the form and fills it; the button is left to the test. */
  async function fill(page: Page, n: string, g: string[], a: string[]) {
    await name(page).fill(n);
    await groups(page).fill(g.join('\n'));
    await ips(page).fill(a.join('\n'));
  }
  /** Creates an access and returns its secret, read from the one screen that shows it. */
  async function create(page: Page, n: string, a: string[], g = [GROUP]) {
    await page.locator('[data-testid="platform-new"],[data-testid="platform-first"]').first().click();
    await fill(page, n, g, a);
    await page.getByTestId('platform-create').click();
    const secret = (await page.getByTestId('platform-secret').textContent()) ?? '';
    expect(secret).toMatch(/^kcp_\S{20,}$/);
    return secret;
  }
  /** The agent of the specs presents the secret from this machine, naming a person. */
  const agent = (page: Page, secret: string) =>
    page.request.post('/mcp', {
      headers: { Authorization: `Bearer ${secret}`, 'X-Koncierge-On-Behalf-Of': 'bob', 'Content-Type': 'application/json' },
      data: { jsonrpc: '2.0', id: 1, method: 'tools/list' },
    });

  test('the section does not exist for anyone but a super administrator', async ({ page }) => {
    await signIn(page, 'bob');
    await page.goto('/settings');
    await expect(page.getByTestId('settings-notfound')).toBeVisible();
    await expect(page.getByTestId('settings-nav-platform')).toHaveCount(0);
    await page.goto('/settings?section=platform');
    await expect(page.getByTestId('platform-pane')).toHaveCount(0);
    // The server says it is not there, as for the rest of the settings: for the list, the creation and the revocation.
    const { csrf } = await (await page.request.get('/api/v1/session')).json();
    const headers = { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf };
    expect((await page.request.get('/api/v1/platform-accesses')).status()).toBe(404);
    expect((await page.request.post('/api/v1/platform-accesses', { headers, data: { name: 'x', groups: [GROUP], allowed_ips: ['10.0.0.1'] } })).status()).toBe(404);
    expect((await page.request.delete('/api/v1/platform-accesses/1', { headers })).status()).toBe(404);
  });

  test('the super administrator has the section, a block of its own below those of the configuration', async ({ page }) => {
    await signIn(page, 'alice');
    await page.goto('/settings');
    const nav = page.getByTestId('settings-nav-platform');
    await expect(nav).toBeVisible();
    await expect(nav).toContainText('Accès plateforme');
    await nav.click();
    await expect(page).toHaveURL(/section=platform/);
    // Where the accesses are kept is said on the section itself.
    await expect(page.getByTestId('platform-pane')).toContainText('Hors configuration (en base, pas dans le YAML versionné)');
  });

  test('without an access the section says so and offers the first one', async ({ page }) => {
    await signIn(page, 'alice');
    await open(page);
    await expect(page.getByTestId('platform-empty')).toContainText('Aucun accès plateforme');
    await expect(page.getByTestId('settings-nav-platform')).toContainText('0 accès');
    await expect(page.getByTestId('platform-first')).toBeVisible();
  });

  test('the MCP server off: the section says so, with no form', async ({ page }) => {
    await signIn(page, 'alice');
    await page.route('**/api/v1/session', async (route) => {
      const res = await route.fetch();
      const info = await res.json();
      await route.fulfill({ response: res, json: { ...info, assistant: { panel: false, mcp: false } } });
    });
    await page.goto('/settings?section=platform');
    await expect(page.getByTestId('platform-unavailable')).toHaveAttribute('data-why', 'mcp');
    await expect(page.getByTestId('platform-unavailable')).toContainText('le serveur MCP est éteint');
    await expect(page.getByTestId('platform-first')).toHaveCount(0);
  });

  test('the addresses are required, and what is wrong is said by line before anything is sent', async ({ page }) => {
    await signIn(page, 'alice');
    await open(page);
    await page.getByTestId('platform-first').click();
    const go = page.getByTestId('platform-create');
    await expect(go).toBeDisabled();
    // Nothing is blamed before it is touched; then each empty list says what it needs.
    await expect(page.getByTestId('platform-ips-errors')).toHaveCount(0);
    await name(page).fill('agent-a');
    await groups(page).fill(GROUP);
    await ips(page).focus();
    await name(page).focus();
    await expect(page.getByTestId('platform-ips-errors')).toContainText('au moins une adresse');
    await expect(go).toBeDisabled();
    // Line numbers count the empty lines; a prefix of no bit is refused; a group that is not a DN is too.
    await ips(page).fill('172.16.8.0/24\n10.20.4\n\n0.0.0.0/0');
    const errs = page.getByTestId('platform-ips-errors');
    await expect(errs).toContainText('Ligne 2 10.20.4 n’est ni une adresse ni un préfixe CIDR');
    await expect(errs).toContainText('Ligne 4 0.0.0.0/0 autoriserait toutes les adresses');
    await expect(go).toBeDisabled();
    await groups(page).fill(`${GROUP}\nkafka-readers`);
    await expect(page.getByTestId('platform-groups-errors')).toContainText('Ligne 2 kafka-readers n’est pas un DN de groupe');
    await ips(page).fill('172.16.8.0/24\nfd00:10:20::/48');
    await groups(page).fill(GROUP);
    await expect(go).toBeEnabled();
    // The name: 64 characters pass, 65 do not.
    await name(page).fill('x'.repeat(65));
    await expect(page.getByTestId('platform-name-count')).toHaveText('65/64');
    await expect(go).toBeDisabled();
    await name(page).fill(' '.repeat(3) + 'x'.repeat(64));
    await expect(go).toBeEnabled();
    // Nothing was created by all this.
    await page.getByTestId('platform-cancel').click();
    await expect(page.getByTestId('platform-empty')).toBeVisible();
  });

  test('the server too refuses an access without addresses', async ({ page }) => {
    await signIn(page, 'alice');
    const { csrf } = await (await page.request.get('/api/v1/session')).json();
    const res = await page.request.post('/api/v1/platform-accesses', {
      data: { name: 'no-address', groups: [GROUP], allowed_ips: [] },
      headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf },
    });
    expect(res.status()).toBe(400);
  });

  let secretOfFirst = '';
  test('an access is created, its secret is shown once and is nowhere after', async ({ page }) => {
    await signIn(page, 'alice');
    await open(page);
    const sent = page.waitForRequest((r) => r.method() === 'POST' && r.url().endsWith('/platform-accesses'));
    secretOfFirst = await create(page, 'agent-entreprise', ['10.99.0.0/24', '10.99.1.7', 'fd00:10:20::/48'], [GROUP, GROUP2]);
    expect((await sent).postDataJSON()).toEqual({ name: 'agent-entreprise', groups: [GROUP, GROUP2], allowed_ips: ['10.99.0.0/24', '10.99.1.7', 'fd00:10:20::/48'] });
    const panel = page.getByTestId('platform-secret-panel');
    await expect(panel).toContainText('Ce secret ne sera plus jamais affiché');
    await expect(panel).toContainText('platform.create');
    // What to give the agent is filled with it, and with this server's address.
    await expect(panel).toContainText(`Authorization: Bearer ${secretOfFirst}`);
    await expect(panel).toContainText(`${liveURL}/mcp`);
    await expect(panel).toContainText('10.99.0.0/24, 10.99.1.7, fd00:10:20::/48');
    // Neither in the address nor in the storage of the browser.
    expect(page.url()).not.toContain(secretOfFirst);
    const stored = await page.evaluate(() => JSON.stringify({ ...localStorage }) + JSON.stringify({ ...sessionStorage }) + document.cookie);
    expect(stored).not.toContain(secretOfFirst);
    // Copying says it did (the clipboard may be refused here: the fallback may not, and either way the label tells).
    await page.getByTestId('platform-copy').click();
    await expect(page.getByTestId('platform-copy')).toContainText(/Copié|Copier/);
    // Closing goes back to the list, where the access is, without its secret.
    await page.getByTestId('platform-close').click();
    await expect(page.getByTestId('platform-secret')).toHaveCount(0);
    const r = row(page, 'agent-entreprise');
    await expect(r).toContainText('Créé par alice');
    await expect(r).toContainText('Groupes (2)');
    await expect(r).toContainText('jamais');
    for (const ip of ['10.99.0.0/24', '10.99.1.7', 'fd00:10:20::/48']) await expect(r.locator('.ip', { hasText: ip })).toBeVisible();
    // The other groups are one click away, in full.
    await r.locator('details summary').click();
    await expect(r.locator('.dnfull')).toContainText(GROUP2);
    await expect(page.getByTestId('settings-nav-platform')).toContainText('1 accès');
    // After a reload nothing of it is in the page, and the server does not give it back.
    await page.reload();
    await expect(row(page, 'agent-entreprise')).toBeVisible();
    expect(await page.content()).not.toContain(secretOfFirst);
    const list = await (await page.request.get('/api/v1/platform-accesses')).text();
    expect(list).not.toContain(secretOfFirst);
    expect(list).not.toContain('secret');
  });

  test('a name already taken keeps the form filled', async ({ page }) => {
    await signIn(page, 'alice');
    await open(page);
    await page.getByTestId('platform-new').click();
    await fill(page, 'agent-entreprise', [GROUP], ['10.99.0.9']);
    await page.getByTestId('platform-create').click();
    await expect(page.getByTestId('platform-form')).toContainText('Un accès porte déjà le nom « agent-entreprise »');
    await expect(ips(page)).toHaveValue('10.99.0.9');
    await expect(page.getByTestId('platform-secret')).toHaveCount(0);
    // Another name goes through.
    await name(page).fill('agent-support');
    await page.getByTestId('platform-create').click();
    await expect(page.getByTestId('platform-secret')).toBeVisible();
    await page.getByTestId('platform-close').click();
    await expect(page.getByTestId('platform-row')).toHaveCount(2);
    // The newest first.
    await expect(page.getByTestId('platform-row').first()).toHaveAttribute('data-name', 'agent-support');
  });

  test('the line of an access leads to the audit trail of that access, in the address', async ({ page }) => {
    await signIn(page, 'alice');
    await open(page);
    // The agent comes from this machine, which the first access does not allow: the refusal is in the trail, with the address.
    expect((await agent(page, secretOfFirst)).status()).toBe(401);
    await row(page, 'agent-entreprise').getByTestId('platform-audit-link').click();
    await expect(page).toHaveURL(/\/audit\?platform=agent-entreprise$/);
    await view(page, 'audit-view-table');
    await expect(page.getByTestId('audit-filter-platform')).toContainText('Accès plateforme : agent-entreprise');
    const entries = page.getByTestId('audit-entry');
    // The action is told by its label (the code stays in data-action).
    await expect(page.locator('[data-testid="audit-entry"][data-action="platform.create"]').filter({ hasText: 'Accès plateforme créé' })).toHaveCount(1);
    const refused = page.locator('[data-testid="audit-entry"][data-action="platform.refused_address"]').filter({ hasText: 'Adresse refusée' });
    await expect(refused).toHaveCount(1);
    await expect(refused).toContainText('127.0.0.1');
    // Nothing of the other access, and nothing of what an access holds: not its groups, not its addresses.
    await expect(page.getByTestId('screen')).not.toContainText('agent-support');
    await expect(page.getByTestId('screen')).not.toContainText('cn=');
    await expect(page.getByTestId('screen')).not.toContainText('10.99.0.0/24');
    // The filter is the address: a reload keeps it, and one click lifts it.
    await page.reload();
    await expect(page.getByTestId('audit-filter-platform')).toBeVisible();
    await expect(page.getByTestId('audit-filter-platform')).toContainText('agent-entreprise');
    await expect(entries).toHaveCount(2);
    // An operator everywhere has nothing to be told about a limit.
    await expect(page.getByTestId('audit-scope')).toHaveCount(0);
    // alice operates everywhere: the chip of the access lifts, and the whole of her journal is there.
    await page.goto('/audit?platform=agent-entreprise');
    await page.getByTestId('audit-back').click();
    await expect(page.getByTestId('platform-pane')).toBeVisible();
    await page.goto('/audit?platform=agent-entreprise');
    await expect(page.getByTestId('audit-filter-clear')).toBeVisible();
    await page.getByTestId('audit-filter-clear').click();
    await expect(page).toHaveURL(/\/audit$/);
    await view(page, 'audit-view-table');
    await expect(page.getByTestId('audit-entry').nth(2)).toBeVisible();
  });

  test('without an access, the audit page is the whole journal of the caller', async ({ page }) => {
    await signIn(page, 'alice');
    const asked: string[] = [];
    page.on('request', (r) => {
      if (r.url().includes('/api/v1/audit')) asked.push(r.url());
    });
    await page.goto('/audit');
    await view(page, 'audit-view-table');
    await expect(page.getByTestId('audit-entry').first()).toBeVisible();
    expect(asked.length).toBeGreaterThan(0);
    await expect(page.getByTestId('audit-nofilter')).toHaveCount(0);
    await expect(page.getByTestId('audit-filter-platform')).toHaveCount(0);
    await expect(page.getByTestId('audit-back')).toHaveCount(0);
  });

  test('the name of an access has letters, digits, dot, underscore and dash only: the form and the server say the same', async ({ page }) => {
    await signIn(page, 'alice');
    await open(page);
    await page.getByTestId('platform-new').click();
    await fill(page, 'prod/agent', [GROUP], ['10.99.0.9']);
    const message = 'Le nom fait de 1 à 64 caractères : lettres, chiffres, « . », « _ » et « - » seulement.';
    await expect(page.getByTestId('platform-form')).toContainText(message);
    await expect(page.getByTestId('platform-create')).toBeDisabled();
    for (const bad of ['agent prod', 'agent\u0007', 'é']) {
      await name(page).fill(bad);
      await expect(page.getByTestId('platform-create')).toBeDisabled();
    }
    await name(page).fill('Agent_1.prod-2');
    await expect(page.getByTestId('platform-create')).toBeEnabled();
    await page.getByTestId('platform-cancel').click();
    // The server refuses it on its own.
    const { csrf } = await (await page.request.get('/api/v1/session')).json();
    const res = await page.request.post('/api/v1/platform-accesses', {
      data: { name: 'prod/agent', groups: [GROUP], allowed_ips: ['10.99.0.9'] },
      headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf },
    });
    expect(res.status()).toBe(400);
    expect(await res.text()).toContain('letters, digits');
    await expect(page.getByTestId('platform-empty').or(page.getByTestId('platform-row').first())).toBeVisible();
  });

  test('a reader of the trail is refused as before, with the filter', async ({ page }) => {
    await signIn(page, 'bob');
    await page.goto('/audit?platform=agent-entreprise');
    await expect(page.getByTestId('audit-denied')).toBeVisible();
    expect((await page.request.get('/api/v1/audit?platform=agent-entreprise')).status()).toBe(403);
  });

  test('revoking asks first, names the access, and takes effect at once', async ({ page }) => {
    await signIn(page, 'alice');
    await open(page);
    const first = row(page, 'agent-entreprise');
    await first.getByTestId('platform-revoke').click();
    const confirm = first.getByTestId('platform-confirm');
    await expect(confirm).toContainText('Révoquer l’accès « agent-entreprise » ?');
    await expect(confirm).toContainText('platform.revoke');
    // The others fade; keeping closes the question and nothing is gone.
    await expect(row(page, 'agent-support')).toHaveClass(/dim/);
    await first.getByTestId('platform-confirm-keep').click();
    await expect(confirm).toHaveCount(0);
    await expect(page.getByTestId('platform-row')).toHaveCount(2);

    // An access that allows this machine opens something, and stops opening it when revoked.
    await page.getByTestId('platform-new').click();
    await fill(page, 'agent-local', [GROUP], ['127.0.0.1']);
    await page.getByTestId('platform-create').click();
    const secret = (await page.getByTestId('platform-secret').textContent()) ?? '';
    await page.getByTestId('platform-close').click();
    expect((await agent(page, secret)).status()).toBe(200);
    // What the agent does for a person is in the trail with both: the person as the actor, the access in the details.
    const tool = await page.request.post('/mcp', {
      headers: { Authorization: `Bearer ${secret}`, 'X-Koncierge-On-Behalf-Of': 'bob', 'Content-Type': 'application/json' },
      data: { jsonrpc: '2.0', id: 2, method: 'tools/call', params: { name: 'list_clusters', arguments: {} } },
    });
    expect(tool.status()).toBe(200);
    const local = row(page, 'agent-local');
    await local.getByTestId('platform-revoke').click();
    await local.getByTestId('platform-confirm-go').click();
    await expect(page.getByTestId('platform-revoked')).toContainText('Accès « agent-local » révoqué');
    await expect(row(page, 'agent-local')).toHaveCount(0);
    expect((await agent(page, secret)).status()).toBe(401);
    await expect(page.getByTestId('platform-row')).toHaveCount(2);

    // Revoking the others leads back to the empty state.
    for (const n of ['agent-entreprise', 'agent-support']) {
      await row(page, n).getByTestId('platform-revoke').click();
      await row(page, n).getByTestId('platform-confirm-go').click();
      await expect(row(page, n)).toHaveCount(0);
    }
    await expect(page.getByTestId('platform-empty')).toBeVisible();
    // The revocation is written in the audit trail, by its name.
    await page.goto('/audit?platform=agent-local');
    await view(page, 'audit-view-table');
    await expect(page.locator('[data-testid="audit-entry"][data-action="platform.revoke"]').filter({ hasText: 'Accès plateforme révoqué' })).toHaveCount(1);
    const done = page.locator('[data-testid="audit-entry"][data-action="assistant.tool"]').filter({ hasText: 'Appel d’outil de l’assistant' });
    await expect(done).toHaveCount(1);
    await expect(done.getByTestId('audit-delegation')).toContainText('bob');
    await expect(done.getByTestId('audit-delegation')).toContainText('agent-local');
  });
});

// A super administrator is not always an operator: bob, a reader, is one here. The link of the settings opens the door of an access
// to him, and the rest of the journal stays closed.
test.describe('a super administrator who operates no cluster', () => {
  test.describe.configure({ mode: 'serial' });
  test.use({ baseURL: liveURL });

  let server: LiveDirectoryServer;
  test.beforeAll(async () => {
    test.setTimeout(240_000);
    server = await startLiveDirectoryServer({ yaml: () => 'assistant:\n  mcp: true\n', supers: ['alice', 'bob'] });
  });
  test.afterAll(() => server?.stop());

  test('the link of an access shows him the refusals of its door, and nothing else of the journal', async ({ page }) => {
    await signIn(page, 'alice');
    const { csrf } = await (await page.request.get('/api/v1/session')).json();
    const made = await page.request.post('/api/v1/platform-accesses', {
      data: { name: 'agent-porte', groups: ['cn=kafka-readers,ou=groups,dc=example,dc=org'], allowed_ips: ['10.99.0.0/24'] },
      headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf },
    });
    expect(made.status()).toBe(201);
    const { secret } = await made.json();
    // This machine is not in the addresses of the access: the refusal is written, with the address.
    const refused = await page.request.post('/mcp', {
      headers: { Authorization: `Bearer ${secret}`, 'X-Koncierge-On-Behalf-Of': 'bob', 'Content-Type': 'application/json' },
      data: { jsonrpc: '2.0', id: 1, method: 'tools/list' },
    });
    expect(refused.status()).toBe(401);

    await page.context().clearCookies();
    await signIn(page, 'bob');
    await page.goto('/settings?section=platform');
    await page.locator('[data-testid="platform-row"][data-name="agent-porte"]').getByTestId('platform-audit-link').click();
    await expect(page).toHaveURL(/\/audit\?platform=agent-porte$/);
    await view(page, 'audit-view-table');
    await expect(page.getByTestId('audit-denied')).toHaveCount(0);
    const entries = page.getByTestId('audit-entry');
    await expect(entries).toHaveCount(2);
    await expect(page.locator('[data-testid="audit-entry"][data-action="platform.create"]').filter({ hasText: 'Accès plateforme créé' })).toHaveCount(1);
    const refusedAddress = page.locator('[data-testid="audit-entry"][data-action="platform.refused_address"]').filter({ hasText: 'Adresse refusée' });
    await expect(refusedAddress).toHaveCount(1);
    await expect(refusedAddress).toContainText('127.0.0.1');
    // The chip does not lift for him: he operates nothing, there is no other journal to read.
    await expect(page.getByTestId('audit-filter-clear')).toHaveCount(0);
    // He is told that what was done for a person is limited to the clusters he operates.
    await titleHelp(page).hover();
    await expect(page.locator('.tip-bubble')).toContainText('vous êtes opérateur');
    // The rest of the journal is closed to him, with or without the access.
    expect((await page.request.get('/api/v1/audit')).status()).toBe(403);
    expect((await page.request.get('/api/v1/audit?platform=agent-porte')).status()).toBe(200);
    expect((await page.request.get('/api/v1/audit?platform=agent-porte&cluster=banc')).status()).toBe(403);
    expect((await page.request.get('/api/v1/audit?platform=nobody')).status()).toBe(200);
  });
});
