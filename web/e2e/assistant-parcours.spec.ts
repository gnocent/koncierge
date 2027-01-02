import { test, expect, type Page, type Route } from '@playwright/test';
import { login } from './helpers';

// The assistant « Add a cluster » (/clusters/new) played from the first address to the end screen. The server is the ordinary
// e2e one (a super administrator); the answers of the three routes of check and add are given by the page, in the exact shapes of
// the server (internal/clustercheck: AddressLine, SecurityResult, RightTile, AgentLine; internal/api/clusters_add.go: the plan
// {id, weaker, needs_password} and the 202 {id, restart}), so that every state of the drawing can be reached without a Kafka that fails.

type Json = unknown;
interface Answers {
  addresses: Json;
  security: Json;
  rights: Json;
  metrics: Json;
  /** The lines to copy (step `commands`). */
  commands: Json;
  plan: Json;
  /** The answer of the real add: a body with a status (default 202). */
  add: { status?: number; body: Json };
  /** A check that fails with a status (by step). */
  fail?: Record<string, { status: number; body: Json }>;
}

const brokers = (n: number, bad: number[] = [], kinds: Record<number, string> = {}) =>
  Array.from({ length: n }, (_, i) => ({
    id: i + 1,
    address: `kafka-${i + 1}.paris.example:9092`,
    rack: `rack-${i % 3}`,
    state: bad.includes(i + 1) ? 'unreachable' : 'ok',
    ...(bad.includes(i + 1) ? { kind: kinds[i + 1] ?? 'timeout', cause: 'dial tcp: i/o timeout' } : {}),
    duration_ms: 12,
  }));
const securityOk = (n = 6, bad: number[] = [], kinds: Record<number, string> = {}) => ({ files: [], connection: { state: 'ok', cluster_id: 'ZxC1' }, brokers: brokers(n, bad, kinds) });
const tiles = (missing: string[] = []) =>
  ['topics', 'groups', 'broker_configs', 'topic_configs', 'acls', 'log_dirs', 'messages'].map((code) =>
    missing.includes(code)
      ? { code, state: 'missing', cause: 'TOPIC_AUTHORIZATION_FAILED', command: `kafka-acls.sh --bootstrap-server kafka-1:9092 --command-config admin.properties --add --allow-principal User:koncierge --operation DescribeConfigs --${code === 'acls' ? 'cluster' : 'topic'} '*'` }
      : { code, state: 'ok' },
  );
const agents = (n: number, bad: number[] = []) =>
  Array.from({ length: n }, (_, i) => ({
    id: i + 1,
    address: `http://kafka-${i + 1}.paris.example:9404/metrics`,
    state: bad.includes(i + 1) ? 'unreachable' : 'ok',
    ...(bad.includes(i + 1) ? { cause: 'dial tcp: connection refused' } : { metrics: 240 }),
  }));

function defaults(): Answers {
  return {
    addresses: [{ address: 'kafka-1.paris.example:9092', state: 'ok' }],
    security: securityOk(),
    rights: tiles(),
    metrics: agents(6),
    commands: { connection: { prepare: '', file: '', command: 'kafka-broker-api-versions.sh --bootstrap-server kafka-1.paris.example:9092' } },
    plan: { id: 'prod-paris', weaker: [], needs_password: false },
    add: { body: { id: 'prod-paris', restart: true } },
  };
}

/** Routes the checks and the add to `a` (mutable: a test changes an answer between two clicks); returns the bodies sent and a switch that lists the new cluster. */
async function mock(page: Page, a: Answers) {
  const sent: { checks: Record<string, any>[]; plans: Record<string, any>[]; adds: Record<string, any>[] } = { checks: [], plans: [], adds: [] };
  const listed = { id: '' };
  await page.route(/\/api\/v1\/clusters\/check$/, async (route: Route) => {
    const body = route.request().postDataJSON();
    sent.checks.push(body);
    const failed = a.fail?.[body.step];
    if (failed) return route.fulfill({ status: failed.status, json: failed.body });
    await route.fulfill({ json: (a as any)[body.step] });
  });
  await page.route(/\/api\/v1\/clusters$/, async (route: Route) => {
    if (route.request().method() !== 'GET') {
      const body = route.request().postDataJSON();
      if (body.dry_run) {
        sent.plans.push(body);
        return route.fulfill({ json: a.plan });
      }
      sent.adds.push(body);
      return route.fulfill({ status: a.add.status ?? 202, json: a.add.body });
    }
    // The list of the clusters: the real one, with the new cluster once the restart is « done ».
    const real = await route.fetch();
    if (!listed.id) return route.fulfill({ response: real });
    const json = await real.json();
    json.items = [...(json.items ?? []), { ...json.items[0], id: listed.id }];
    await route.fulfill({ response: real, json });
  });
  return { sent, listed };
}

const next = (page: Page) => page.getByTestId('wizard-next');
const here = (page: Page, step: string) => expect(page.getByTestId(`wizard-step-${step}`)).toHaveClass(/here/);

async function addresses(page: Page, list = ['kafka-1.paris.example:9092']) {
  for (const x of list) {
    await page.getByTestId('wizard-address-input').fill(x);
    await page.getByTestId('wizard-address-add').click();
  }
  await page.getByTestId('wizard-addresses-test').click();
}
/** Security without files: connected in one click. */
async function securityNone(page: Page) {
  await page.getByTestId('wizard-security-test').click();
  await expect(page.getByTestId('wizard-security-verdict')).toBeVisible();
}

/** From the first screen to the step Name with the checks that `a` answers (the metrics step left on « Plus tard »). */
async function toName(page: Page) {
  await addresses(page);
  await next(page).click();
  await securityNone(page);
  await next(page).click();
  await next(page).click();
  await next(page).click();
  await here(page, 'name');
}
const recapLine = (page: Page, step: string) => page.getByTestId('wizard-recap-line').and(page.locator(`[data-step="${step}"]`));

test.describe('assistant « Add a cluster »: the path', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1400, height: 950 });
    await login(page);
  });

  test('nominal: addresses, mTLS, rights, JMX, name, add, then « Collecte lancée »', async ({ page }) => {
    const { sent, listed } = await mock(page, defaults());
    await page.goto('/clusters/new');
    await here(page, 'addresses');
    await expect(next(page)).toBeDisabled();
    await addresses(page);
    await expect(page.getByTestId('wizard-addresses-verdict')).toContainText('✓');
    await next(page).click();

    await here(page, 'security');
    await page.getByTestId('wizard-security-mtls').click();
    await page.getByTestId('wizard-security-ca').fill('/var/lib/koncierge/secrets/ca.pem');
    await page.getByTestId('wizard-security-cert').fill('/var/lib/koncierge/secrets/client.pem');
    await page.getByTestId('wizard-security-key').fill('/var/lib/koncierge/secrets/client.key');
    await page.getByTestId('wizard-security-password').fill('admin-password');
    await page.getByTestId('wizard-security-test').click();
    await expect(page.getByTestId('wizard-broker')).toHaveCount(6);
    await expect(page.getByTestId('wizard-security-verdict')).toContainText('✓');
    await next(page).click();

    await here(page, 'rights');
    await expect(page.getByTestId('wizard-rights-verdict')).toBeVisible();
    await expect(page.getByTestId('wizard-right')).toHaveCount(7);
    await next(page).click();

    await here(page, 'metrics');
    await page.getByTestId('wizard-metrics-prometheus').click();
    await page.getByTestId('wizard-metrics-port').fill('9404');
    await page.getByTestId('wizard-metrics-test').click();
    await expect(page.getByTestId('wizard-agent')).toHaveCount(6);
    await expect(page.getByTestId('wizard-metrics-verdict')).toContainText('✓');
    await next(page).click();

    await here(page, 'name');
    await expect(page.getByTestId('wizard-add')).toBeDisabled();
    await page.getByTestId('wizard-name').fill('Prod Paris');
    await expect(page.getByTestId('wizard-recap')).toContainText('1 adresse, joignable');
    await expect(page.getByTestId('wizard-name-id')).toContainText('prod-paris');
    await page.getByTestId('wizard-add').click();
    await expect(page.getByTestId('wizard-added')).toHaveAttribute('data-phase', 'wait');
    // The restart is simulated: the next list of the clusters holds the new one.
    listed.id = 'prod-paris';
    await expect(page.getByTestId('wizard-added')).toHaveAttribute('data-phase', 'done', { timeout: 15_000 });
    await expect(page.getByTestId('wizard-added')).toContainText('Collecte lancée');
    await expect(page.getByTestId('wizard-added-open')).toHaveAttribute('href', /\/c\/prod-paris$/);

    expect(sent.checks.map((c) => c.step)).toEqual(['addresses', 'security', 'rights', 'metrics']);
    expect(sent.checks[1].cluster.tls).toMatchObject({ enabled: true, key_file: '/var/lib/koncierge/secrets/client.key' });
    expect(sent.checks[1].current_password).toBe('admin-password');
    expect(sent.adds).toHaveLength(1);
    expect(sent.adds[0].cluster).toMatchObject({ name: 'Prod Paris', bootstrap: ['kafka-1.paris.example:9092'], metrics: { source: 'prometheus', port: 9404 } });
  });

  test('summary: a right not proved or 0 agents read is a warning, and a result is gone once the addresses change', async ({ page }) => {
    const a = defaults();
    a.rights = tiles().map((x) => (x.code === 'groups' ? { code: 'groups', state: 'unknown', cause: 'timeout' } : x));
    a.metrics = [];
    await mock(page, a);
    await page.goto('/clusters/new');
    await addresses(page);
    await next(page).click();
    await securityNone(page);
    await next(page).click();
    await here(page, 'rights');
    await expect(page.getByTestId('wizard-right').and(page.locator('[data-state="unknown"]'))).toHaveCount(1);
    await next(page).click();
    await page.getByTestId('wizard-metrics-prometheus').click();
    await page.getByTestId('wizard-metrics-port').fill('9404');
    await page.getByTestId('wizard-metrics-test').click();
    await expect(page.getByTestId('wizard-metrics-verdict')).toBeVisible();
    await next(page).click();
    await page.getByTestId('wizard-name').fill('Prod Paris');
    await expect(page.getByTestId('wizard-recap')).toBeVisible();
    await expect(recapLine(page, 'addresses')).toHaveAttribute('data-state', 'ok');
    await expect(recapLine(page, 'addresses')).toContainText('1 adresse, joignable');
    await expect(recapLine(page, 'security')).toHaveAttribute('data-state', 'ok');
    await expect(recapLine(page, 'security')).toContainText('6 brokers sur 6');
    await expect(recapLine(page, 'rights')).toHaveAttribute('data-state', 'warn');
    await expect(recapLine(page, 'rights')).toContainText('1 droit non prouvé');
    await expect(recapLine(page, 'rights')).not.toContainText('peut tout lire');
    await expect(recapLine(page, 'metrics')).toHaveAttribute('data-state', 'warn');

    // 6 agents read: the metrics line is ticked; then another address makes that result stale.
    a.metrics = agents(6);
    for (let i = 0; i < 4; i++) await page.getByTestId('wizard-prev').click();
    await here(page, 'addresses');
    await next(page).click();
    await securityNone(page);
    await next(page).click();
    await next(page).click();
    await page.getByTestId('wizard-metrics-test').click();
    await expect(page.getByTestId('wizard-metrics-verdict')).toContainText('✓');
    await next(page).click();
    await expect(recapLine(page, 'metrics')).toHaveAttribute('data-state', 'ok');
    for (let i = 0; i < 4; i++) await page.getByTestId('wizard-prev').click();
    await page.getByTestId('wizard-address-input').fill('kafka-2.paris.example:9092');
    await page.getByTestId('wizard-address-add').click();
    await page.getByTestId('wizard-addresses-test').click();
    await expect(page.getByTestId('wizard-addresses-verdict')).toBeVisible();
    await next(page).click();
    await securityNone(page);
    await next(page).click();
    await next(page).click();
    await next(page).click(); // the metrics of the new addresses were not tested
    await expect(recapLine(page, 'metrics')).toHaveAttribute('data-state', 'warn');
    await expect(recapLine(page, 'metrics')).not.toContainText('sur 6 lus');
  });

  test('summary: fewer brokers joined than announced is a warning', async ({ page }) => {
    const a = defaults();
    a.security = securityOk(6, [2, 5]);
    await mock(page, a);
    await page.goto('/clusters/new');
    await toName(page);
    await page.getByTestId('wizard-name').fill('Prod Paris');
    await expect(recapLine(page, 'security')).toHaveAttribute('data-state', 'warn');
    await expect(recapLine(page, 'security')).toContainText('4 brokers sur 6');
  });

  test('the weakenings are confirmed by one plain sentence, and the environment goes in the add', async ({ page }) => {
    const a = defaults();
    a.plan = {
      id: 'prod-paris',
      weaker: [
        { kind: 'address_new_with_secret', section: 'clusters', detail: 'clusters[prod-paris].bootstrap', needs_password: true },
        { kind: 'secret_file_new', section: 'clusters', detail: 'clusters[prod-paris].sasl.password_file', needs_password: true },
      ],
      needs_password: true,
    };
    const { sent } = await mock(page, a);
    await page.goto('/clusters/new');
    await addresses(page);
    await next(page).click();
    await page.getByTestId('wizard-security-sasl').click();
    await page.getByTestId('wizard-security-user').fill('koncierge');
    await page.getByTestId('wizard-security-passwordfile').fill('/var/lib/koncierge/secrets/kafka.pwd');
    await page.getByTestId('wizard-security-ca').fill('/var/lib/koncierge/secrets/ca.pem');
    await page.getByTestId('wizard-security-password').fill('admin-password');
    await page.getByTestId('wizard-security-test').click();
    await expect(page.getByTestId('wizard-security-verdict')).toBeVisible();
    await next(page).click();
    await next(page).click();
    await next(page).click();
    await page.getByTestId('wizard-name').fill('Prod Paris');
    await page.getByTestId('wizard-env-production').click();
    await expect(page.getByTestId('wizard-env-production')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('wizard-weaker')).toHaveCount(1);
    await expect(page.getByTestId('wizard-weaker')).not.toContainText('clusters[');
    await expect(page.getByTestId('wizard-weaker')).toContainText('/var/lib/koncierge/secrets/kafka.pwd');
    await expect(page.getByTestId('wizard-weaker')).toContainText('kafka-1.paris.example:9092');
    await expect(page.getByTestId('wizard-add')).toBeDisabled();
    await page.getByTestId('wizard-weaker-confirm').check();
    await expect(page.getByTestId('wizard-add')).toBeEnabled();
    await page.getByTestId('wizard-add').click();
    await expect(page.getByTestId('wizard-added')).toBeVisible();
    expect(sent.adds[0].cluster).toMatchObject({ environment: 'production' });
    expect(sent.adds[0].confirmed).toHaveLength(2);
  });

  test('a link #c= opens the assistant filled and tests the addresses', async ({ page }) => {
    await mock(page, defaults());
    const c = { bootstrap: ['kafka-1.paris.example:9092'], name: 'Prod Paris', environment: 'preproduction' };
    const b64 = Buffer.from(JSON.stringify(c)).toString('base64').replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
    await page.goto(`/clusters/new#c=${b64}`);
    await expect(page.getByTestId('wizard-address')).toContainText('kafka-1.paris.example:9092');
    await expect(page.getByTestId('wizard-addresses-verdict')).toContainText('✓');
    await next(page).click();
    await securityNone(page);
    await next(page).click();
    await next(page).click();
    await next(page).click();
    await expect(page.getByTestId('wizard-name')).toHaveValue('Prod Paris');
    await expect(page.getByTestId('wizard-env-preproduction')).toHaveAttribute('aria-pressed', 'true');
  });

  test('a connection that fails as a whole: the cause is written under the verdict', async ({ page }) => {
    const a = defaults();
    a.security = { files: [], connection: { state: 'failed', cause: 'kafka: client has run out of available brokers: SASL authentication failed: invalid credentials' } };
    await mock(page, a);
    await page.goto('/clusters/new');
    await addresses(page);
    await next(page).click();
    await page.getByTestId('wizard-security-test').click();
    await expect(page.getByTestId('wizard-security-verdict')).toContainText('Connexion impossible');
    await expect(page.getByTestId('wizard-connection-cause')).toContainText('authentification SASL refusée');
    await expect(next(page)).toBeDisabled();
  });

  test('unknown address: the cause under the address, Suivant stays blocked', async ({ page }) => {
    const a = defaults();
    a.addresses = [{ address: 'kafka-x.paris.example:9092', state: 'unknown_host', cause: 'lookup kafka-x.paris.example: no such host' }];
    await mock(page, a);
    await page.goto('/clusters/new');
    await expect(page.getByTestId('wizard-addresses-test')).toBeDisabled(); // empty: nothing to test
    await addresses(page, ['kafka-x.paris.example:9092']);
    const line = page.getByTestId('wizard-address-line');
    await expect(line).toHaveAttribute('data-state', 'unknown_host');
    await expect(line.getByTestId('wizard-address-cause')).toContainText('nom inconnu');
    await expect(page.getByTestId('wizard-addresses-verdict')).toBeVisible();
    await expect(next(page)).toBeDisabled();
  });

  test('security: 2 brokers out of 6 unreachable, then an expired certificate and an unreadable key', async ({ page }) => {
    const a = defaults();
    a.security = securityOk(6, [2, 5]);
    await mock(page, a);
    await page.goto('/clusters/new');
    await addresses(page);
    await next(page).click();
    await securityNone(page);
    await expect(page.getByTestId('wizard-broker')).toHaveCount(6);
    await expect(page.getByTestId('wizard-broker').and(page.locator('[data-state="unreachable"]'))).toHaveCount(2);
    await expect(page.getByTestId('wizard-broker-cause')).toHaveCount(2);
    await expect(page.getByTestId('wizard-broker-cause').first()).toContainText('kafka-2.paris.example:9092');
    await expect(page.getByTestId('wizard-broker-cause').first()).toContainText('pas de réponse dans les 3 s');
    await expect(page.getByTestId('wizard-security-verdict')).toContainText('4');
    await expect(next(page)).toBeEnabled(); // the connection is made: the add can go on

    // Files in error: the brokers are not tested, one cause per file, Suivant blocked.
    a.security = {
      files: [
        { role: 'ca', path: '/var/lib/koncierge/secrets/ca.pem', state: 'ok', subject: 'CN=paris-ca', expires: '2031-03-01T00:00:00Z' },
        { role: 'certificate', path: '/var/lib/koncierge/secrets/client.pem', state: 'expired', expires: '2026-11-02T00:00:00Z', subject: 'CN=koncierge' },
        { role: 'key', path: '/var/lib/koncierge/secrets/client.key', state: 'unreadable', cause: 'open /var/lib/koncierge/secrets/client.key: permission denied' },
      ],
    };
    await page.getByTestId('wizard-security-mtls').click();
    await page.getByTestId('wizard-security-ca').fill('/var/lib/koncierge/secrets/ca.pem');
    await page.getByTestId('wizard-security-cert').fill('/var/lib/koncierge/secrets/client.pem');
    await page.getByTestId('wizard-security-key').fill('/var/lib/koncierge/secrets/client.key');
    await page.getByTestId('wizard-security-password').fill('admin-password');
    await page.getByTestId('wizard-security-test').click();
    const files = page.getByTestId('wizard-file-line');
    await expect(files).toHaveCount(3);
    await expect(files.nth(1)).toHaveAttribute('data-state', 'expired');
    await expect(files.nth(1).getByTestId('wizard-file-cause')).toContainText('expiré le');
    await expect(files.nth(2).getByTestId('wizard-file-cause')).toContainText('ne peut pas lire');
    await expect(page.getByTestId('wizard-security-verdict')).toBeVisible();
    await expect(page.getByTestId('wizard-broker')).toHaveCount(0);
    await expect(next(page)).toBeDisabled();
  });

  test('rights: the missing ones are crossed and the kafka-acls line to copy is shown', async ({ page }) => {
    const a = defaults();
    a.rights = tiles(['broker_configs', 'acls']);
    await mock(page, a);
    await page.goto('/clusters/new');
    await addresses(page);
    await next(page).click();
    await securityNone(page);
    await next(page).click();
    await here(page, 'rights');
    await expect(page.getByTestId('wizard-right')).toHaveCount(7);
    await expect(page.getByTestId('wizard-right').and(page.locator('[data-state="missing"]'))).toHaveCount(2);
    await expect(page.getByTestId('wizard-rights-verdict')).toHaveCount(0);
    // One block for the two rights, not one fold each.
    const howto = page.getByTestId('wizard-right-howto');
    await expect(howto).toHaveCount(1);
    await expect(howto).not.toHaveAttribute('open', '');
    await expect(howto.locator('summary')).toHaveText('Donner les 2 droits qui manquent');
    await howto.locator('summary').click();
    await expect(page.getByTestId('wizard-right-commands')).toContainText('kafka-acls.sh');
    await expect(page.getByTestId('wizard-right-commands')).toContainText('--cluster');
    await expect(page.getByTestId('wizard-right-commands')).toContainText("--topic '*'");
    await expect(page.getByTestId('wizard-right-commands-copy')).toBeVisible();
    await expect(page.getByTestId('wizard-right-messages-command')).toHaveCount(0);
    await expect(next(page)).toBeEnabled();
  });

  test('rights: a new account sees nothing, the tiles not proved come with their command, in one block with the missing ones', async ({ page }) => {
    const a = defaults();
    const cmd = (op: string, target: string) => `kafka-acls.sh --bootstrap-server kafka-1:9092 --command-config admin.properties --add --allow-principal User:koncierge --operation ${op} ${target}`;
    const unproved = (code: string, command: string) => ({ code, state: 'unknown', cause: 'no topic listed: nothing to read, or no Describe on any', command });
    const denied = (code: string, command: string) => ({ code, state: 'missing', cause: 'CLUSTER_AUTHORIZATION_FAILED', command });
    const made = (over: Record<string, object>) => tiles().map((x) => over[x.code] ?? x);
    a.rights = made({
      topics: unproved('topics', cmd('Describe', "--topic '*'")),
      groups: unproved('groups', cmd('Describe', "--group '*'")),
      broker_configs: denied('broker_configs', cmd('DescribeConfigs', '--cluster')),
      topic_configs: unproved('topic_configs', cmd('DescribeConfigs', "--topic '*'")),
      acls: denied('acls', cmd('Describe', '--cluster')),
      log_dirs: denied('log_dirs', cmd('Describe', '--cluster')),
      messages: { code: 'messages', state: 'none', cause: 'no topic listed', command: cmd('Read', "--topic '*'") },
    });
    await mock(page, a);
    await page.goto('/clusters/new');
    await addresses(page);
    await next(page).click();
    await securityNone(page);
    await next(page).click();
    await here(page, 'rights');
    const howto = page.getByTestId('wizard-right-howto');
    await expect(howto).toHaveCount(1);
    await expect(howto.locator('summary')).toHaveText('Donner les 6 droits, dont 3 non prouvés');
    await howto.locator('summary').click();
    const commands = page.getByTestId('wizard-right-commands');
    expect((((await commands.textContent()) ?? '').split('kafka-acls.sh').length - 1)).toBe(5);
    await expect(page.getByTestId('wizard-right-closes-note')).toContainText('allow.everyone.if.no.acl.found=true'); // the commands on every topic, every group
    await expect(page.getByTestId('wizard-right-unproved-note')).toContainText('ce compte ne voit aucun topic, ou aucun consumer group');
    await expect(page.getByTestId('wizard-right-shared-note')).toHaveText('ACL et Tailles sur disque demandent le même droit.');
    await expect(page.getByTestId('wizard-right-messages-command')).toContainText('--operation Read');
    await expect(page.getByTestId('wizard-right').and(page.locator('[data-code="messages"]'))).toContainText('aucun topic visible');
    // Only rights not proved: the title says so, and nothing is shared.
    a.rights = made({
      topics: unproved('topics', cmd('Describe', "--topic '*'")),
      groups: unproved('groups', cmd('Describe', "--group '*'")),
      topic_configs: unproved('topic_configs', cmd('DescribeConfigs', "--topic '*'")),
    });
    await page.getByTestId('wizard-rights-test').click();
    await expect(howto.locator('summary')).toHaveText('Donner les 3 droits non prouvés'); // the fold stays open across the new test
    await expect(page.getByTestId('wizard-right-unproved-note')).toBeVisible();
    await expect(page.getByTestId('wizard-right-shared-note')).toHaveCount(0);
    expect((((await page.getByTestId('wizard-right-commands').textContent()) ?? '').split('kafka-acls.sh').length - 1)).toBe(3);
    // Rights on the cluster alone close nothing to anybody: no warning.
    a.rights = made({ acls: denied('acls', cmd('Describe', '--cluster')) });
    await page.getByTestId('wizard-rights-test').click();
    await expect(howto.locator('summary')).toHaveText('Donner le droit qui manque');
    await expect(page.getByTestId('wizard-right-closes-note')).toHaveCount(0);
    // Without a command for the rights (no authorizer), nothing is offered, and no block for the messages.
    a.rights = made({ topics: { code: 'topics', state: 'unknown', cause: 'x' }, messages: { code: 'messages', state: 'none', cause: 'x' } });
    await page.getByTestId('wizard-rights-test').click();
    await expect(page.getByTestId('wizard-right-howto')).toHaveCount(0);
  });

  test('rights: a line shared by two rights is given once, the messages apart, the name of a certificate said for mTLS', async ({ page }) => {
    const a = defaults();
    const same = 'kafka-acls.sh --bootstrap-server kafka-1:9092 --command-config admin.properties --add --allow-principal User:koncierge --operation DescribeConfigs --cluster';
    a.rights = tiles(['acls', 'log_dirs', 'messages']).map((x) => (x.state === 'missing' && x.code !== 'messages' ? { ...x, command: same } : x));
    await mock(page, a);
    await page.goto('/clusters/new');
    await addresses(page);
    await next(page).click();
    await securityNone(page);
    await next(page).click();
    await here(page, 'rights');
    await expect(page.getByTestId('wizard-right-howto').locator('summary')).toHaveText('Donner les 2 droits qui manquent');
    await page.getByTestId('wizard-right-howto').locator('summary').click();
    expect(((await page.getByTestId('wizard-right-commands').textContent()) ?? '').split('kafka-acls.sh').length - 1).toBe(1);
    await expect(page.getByTestId('wizard-right-messages-command')).toContainText('--topic');
    await expect(page.getByTestId('wizard-right-closes-note')).toBeVisible(); // the messages alone are on every topic
    await expect(page.getByTestId('wizard-right-mapped')).toHaveCount(0); // not a certificate
    // The same rights asked with a certificate: the name is the one that the broker draws from it.
    await page.getByTestId('wizard-prev').click();
    await here(page, 'security');
    await page.getByTestId('wizard-security-mtls').click();
    await page.getByTestId('wizard-security-ca').fill('/var/lib/koncierge/secrets/ca.pem');
    await page.getByTestId('wizard-security-cert').fill('/var/lib/koncierge/secrets/client.pem');
    await page.getByTestId('wizard-security-key').fill('/var/lib/koncierge/secrets/client.key');
    await page.getByTestId('wizard-security-password').fill('admin-password');
    await page.getByTestId('wizard-security-test').click();
    await expect(page.getByTestId('wizard-security-verdict')).toContainText('✓');
    await next(page).click();
    await here(page, 'rights');
    await page.getByTestId('wizard-right-howto').locator('summary').click();
    await expect(page.getByTestId('wizard-right-mapped')).toBeVisible();
  });

  test('rights: the messages missing, then partial, do not hold the step back; the summary says ok', async ({ page }) => {
    const a = defaults();
    a.rights = tiles(['messages']);
    await mock(page, a);
    await page.goto('/clusters/new');
    await addresses(page);
    await next(page).click();
    await securityNone(page);
    await next(page).click();
    await here(page, 'rights');
    await expect(page.getByTestId('wizard-right').and(page.locator('[data-code="messages"][data-state="missing"]'))).toHaveCount(1);
    await expect(next(page)).toBeEnabled();
    await expect(page.getByTestId('wizard-rights-verdict')).toContainText('sauf les messages');
    a.rights = tiles().map((x) => (x.code === 'messages' ? { code: 'messages', state: 'partial', have: 1, of: 214, command: "kafka-acls.sh --add --operation Read --topic '*'" } : x));
    await page.getByTestId('wizard-rights-test').click();
    await expect(page.getByTestId('wizard-right').and(page.locator('[data-code="messages"][data-state="partial"]'))).toHaveCount(1);
    await expect(next(page)).toBeEnabled();
    await expect(page.getByTestId('wizard-rights-verdict')).toContainText('sauf les messages');
    await next(page).click();
    await page.getByTestId('wizard-metrics-prometheus').click();
    await page.getByTestId('wizard-metrics-port').fill('9404');
    await page.getByTestId('wizard-metrics-test').click();
    await expect(page.getByTestId('wizard-metrics-verdict')).toBeVisible();
    await next(page).click();
    await page.getByTestId('wizard-name').fill('Prod Paris');
    await expect(recapLine(page, 'rights')).toHaveAttribute('data-state', 'ok');
    await expect(recapLine(page, 'rights')).toContainText('sauf les messages');
  });

  test('metrics: a mute agent on one broker, the step is optional', async ({ page }) => {
    const a = defaults();
    a.metrics = agents(6, [3]);
    await mock(page, a);
    await page.goto('/clusters/new');
    await addresses(page);
    await next(page).click();
    await securityNone(page);
    await next(page).click();
    await next(page).click();
    await here(page, 'metrics');
    await page.getByTestId('wizard-metrics-prometheus').click();
    await page.getByTestId('wizard-metrics-port').fill('9404');
    await page.getByTestId('wizard-metrics-test').click();
    await expect(page.getByTestId('wizard-agent')).toHaveCount(6);
    const mute = page.getByTestId('wizard-agent').and(page.locator('[data-state="unreachable"]'));
    await expect(mute).toHaveCount(1);
    await expect(mute.getByTestId('wizard-agent-cause')).toContainText('kafka-3.paris.example:9404');
    await expect(mute.getByTestId('wizard-agent-cause')).toContainText('injoignable');
    await expect(page.getByTestId('wizard-metrics-verdict')).toContainText('5');
    // Optional: the step is passed over, with no metrics in the cluster that goes to the add.
    await page.getByTestId('wizard-metrics-skip').click();
    await here(page, 'name');
    await page.getByTestId('wizard-name').fill('Prod Paris');
    await expect(page.getByTestId('wizard-recap')).toBeVisible();
    await expect(page.getByTestId('wizard-recap')).toContainText('Sans métriques');
  });

  test('security: password expected then wrong, a file outside the secrets folder, SASL, causes by kind', async ({ page }) => {
    const a = defaults();
    a.fail = { security: { status: 403, body: { error: 'the current password is not the right one', code: 'current_password_invalid' } } };
    await mock(page, a);
    await page.goto('/clusters/new');
    await addresses(page);
    await next(page).click();
    await page.getByTestId('wizard-security-mtls').click();
    await page.getByTestId('wizard-security-ca').fill('/var/lib/koncierge/secrets/ca.pem');
    await page.getByTestId('wizard-security-cert').fill('/var/lib/koncierge/secrets/client.pem');
    await page.getByTestId('wizard-security-key').fill('/var/lib/koncierge/secrets/client.key');
    await expect(page.getByTestId('wizard-security-test')).toBeDisabled(); // the password is expected
    await page.getByTestId('wizard-security-password').fill('wrong-password');
    await page.getByTestId('wizard-security-test').click();
    await expect(page.getByTestId('wizard-security-badpassword')).toBeVisible();

    // A file outside the folder: crossed, with the folder expected and a button to copy it.
    a.fail = undefined;
    a.security = { files: [{ role: 'ca', path: '/etc/ssl/ca.pem', state: 'outside_secrets_dir', expected_dir: '/var/lib/koncierge/secrets', cause: 'not under the secrets dir' }] };
    await page.getByTestId('wizard-security-password').fill('admin-password');
    await page.getByTestId('wizard-security-test').click();
    await expect(page.getByTestId('wizard-file-line')).toHaveAttribute('data-state', 'outside_secrets_dir');
    await expect(page.getByTestId('wizard-secrets-dir')).toContainText('/var/lib/koncierge/secrets');
    await expect(page.getByTestId('wizard-secrets-dir-copy')).toBeVisible();
    await expect(next(page)).toBeDisabled();

    // SASL: the mechanism, the user, the file of the password; then brokers in error by kind.
    await page.getByTestId('wizard-security-sasl').click();
    await page.getByTestId('wizard-security-mech-SCRAM-SHA-256').click();
    await page.getByTestId('wizard-security-user').fill('koncierge');
    await page.getByTestId('wizard-security-passwordfile').fill('/var/lib/koncierge/secrets/kafka.pwd');
    await page.getByTestId('wizard-security-sasl-tls-no').click();
    a.security = securityOk(6, [1, 2, 3], { 1: 'tls', 2: 'refused', 3: 'sasl' });
    await page.getByTestId('wizard-security-password').fill('admin-password');
    await page.getByTestId('wizard-security-test').click();
    const causes = page.getByTestId('wizard-broker-cause');
    await expect(causes).toHaveCount(3);
    await expect(causes.nth(0)).toContainText('TLS refusé');
    await expect(causes.nth(1)).toContainText('connexion refusée');
    await expect(causes.nth(2)).toContainText('SASL refusée');
    await expect(causes.nth(0)).not.toContainText('i/o timeout'); // the raw detail stays in the bubble
  });

  test('security: the account to create is offered for SCRAM with a user and not for PLAIN, and asked when the fold opens', async ({ page }) => {
    const a = defaults();
    a.commands = {
      account: { file: 'SCRAM-SHA-512=iterations=8192,password=<password>', command: 'kafka-configs.sh --bootstrap-server kafka-1.paris.example:9092 --command-config admin.properties --alter --entity-type users --entity-name koncierge --add-config-file account.properties' },
      connection: { prepare: '', file: 'security.protocol=SASL_SSL\nsasl.mechanism=SCRAM-SHA-512', command: 'kafka-broker-api-versions.sh --bootstrap-server kafka-1.paris.example:9092 --command-config client.properties' },
    };
    const { sent } = await mock(page, a);
    const asked = () => sent.checks.filter((c) => c.step === 'commands').length;
    await page.goto('/clusters/new');
    await addresses(page);
    await next(page).click();
    await page.getByTestId('wizard-security-sasl').click();
    await expect(page.getByTestId('wizard-account')).toHaveCount(0); // no user yet
    await page.getByTestId('wizard-security-user').fill('koncierge');
    await page.getByTestId('wizard-security-passwordfile').fill('/var/lib/koncierge/secrets/kafka.pwd');
    await expect(page.getByTestId('wizard-account')).toBeVisible();
    expect(asked()).toBe(0); // typing asks nothing
    await page.getByTestId('wizard-account').locator('summary').click();
    await expect(page.getByTestId('wizard-account-file')).toHaveText('SCRAM-SHA-512=iterations=8192,password=<le mot de passe>');
    await expect(page.getByTestId('wizard-account-command')).toContainText('--add-config-file compte.properties');
    await expect(page.getByTestId('wizard-account')).toContainText('kafka.pwd');
    await expect(page.getByTestId('wizard-account')).toContainText('s’écrit \\u00e9');
    expect(asked()).toBe(1);
    expect(JSON.stringify(sent.checks.filter((c) => c.step === 'commands'))).not.toContain('current_password');
    // The form changes: the fold closes and the lines are forgotten; asked again only when it opens again.
    await page.getByTestId('wizard-security-user').fill('koncierge2');
    await expect(page.getByTestId('wizard-account')).not.toHaveAttribute('open', '');
    expect(asked()).toBe(1);
    await page.getByTestId('wizard-account').locator('summary').click();
    await expect(page.getByTestId('wizard-account-file')).toBeVisible();
    expect(asked()).toBe(2);
    await page.getByTestId('wizard-security-mech-PLAIN').click();
    await expect(page.getByTestId('wizard-account')).toHaveCount(0);
  });

  test('security: « Refaire cet essai » only after a refusal, with the sentence of its cause', async ({ page }) => {
    const a = defaults();
    a.commands = {
      connection: { prepare: '', file: 'security.protocol=SSL', command: 'kafka-broker-api-versions.sh --bootstrap-server kafka-1.paris.example:9092 --command-config client.properties' },
    };
    await mock(page, a);
    await page.goto('/clusters/new');
    await addresses(page);
    await next(page).click();
    await page.getByTestId('wizard-security-tls').click();
    await page.getByTestId('wizard-security-test').click();
    await expect(page.getByTestId('wizard-security-verdict')).toContainText('✓');
    await expect(page.getByTestId('wizard-retry')).toHaveCount(0); // every broker answers
    const note = page.getByTestId('wizard-retry-note');
    const fail = async (cause: string, kind?: string) => {
      a.security = { files: [], connection: { state: 'failed', ...(kind ? { kind } : {}), cause } };
      await page.getByTestId('wizard-security-test').click();
      await page.getByTestId('wizard-retry').locator('summary').click();
    };
    await fail('SASL authentication failed', 'sasl');
    await expect(note).toContainText('le compte ou son mot de passe est en cause');
    await expect(page.getByTestId('wizard-retry-command')).toContainText('--command-config client.properties');
    await fail('x509: certificate signed by unknown authority', 'tls');
    await expect(note).toContainText('Java lit son propre magasin d’autorités'); // no authority in the form
    await page.getByTestId('wizard-security-ca').fill('/var/lib/koncierge/secrets/ca.pem');
    await fail('x509: certificate signed by unknown authority', 'tls');
    await expect(note).toContainText('le certificat ou l’autorité est en cause');
    await fail('dial tcp: connection refused', 'refused');
    await expect(note).toContainText('l’adresse, le réseau ou le pare-feu est en cause');
    await expect(note).toContainText('S’il passe : c’est la configuration de Koncierge');
    // A broker announced that does not answer is enough, the connection being good.
    a.security = securityOk(6, [2], { 2: 'timeout' });
    await page.getByTestId('wizard-security-test').click();
    await expect(page.getByTestId('wizard-retry')).toBeVisible();
  });

  test('rights and metrics: a file outside the secrets folder is drawn as in Security; what a missing right turns off', async ({ page }) => {
    const a = defaults();
    a.rights = tiles(['topic_configs']);
    const sent = await mock(page, a);
    void sent;
    await page.goto('/clusters/new');
    await addresses(page);
    await next(page).click();
    await securityNone(page);
    await next(page).click();
    await here(page, 'rights');
    await expect(page.getByTestId('wizard-right-off')).toContainText('sans eux');
    const outside = { files: [{ role: 'ca', path: '/etc/ssl/ca.pem', state: 'outside_secrets_dir', expected_dir: '/var/lib/koncierge/secrets' }] };
    a.rights = outside;
    await page.getByTestId('wizard-rights-test').click();
    await expect(page.getByTestId('wizard-file-line')).toHaveAttribute('data-state', 'outside_secrets_dir');
    await expect(page.getByTestId('wizard-secrets-dir-copy')).toBeVisible();
    await expect(page.getByTestId('wizard-right')).toHaveCount(0);

    a.rights = tiles();
    await page.getByTestId('wizard-rights-test').click();
    await next(page).click();
    await here(page, 'metrics');
    a.metrics = outside;
    await page.getByTestId('wizard-metrics-prometheus').click();
    await page.getByTestId('wizard-metrics-port').fill('9404');
    await page.getByTestId('wizard-metrics-test').click();
    await expect(page.getByTestId('wizard-file-line')).toHaveAttribute('data-state', 'outside_secrets_dir');
    await expect(page.getByTestId('wizard-secrets-dir')).toContainText('/var/lib/koncierge/secrets');
    await expect(page.getByTestId('wizard-agent')).toHaveCount(0);
  });

  test('metrics: the agents by rack, the install block, and « Plus tard »', async ({ page }) => {
    const a = defaults();
    a.metrics = agents(6, [3]);
    await mock(page, a);
    await page.goto('/clusters/new');
    await addresses(page);
    await next(page).click();
    await securityNone(page);
    await next(page).click();
    await next(page).click();
    await here(page, 'metrics');
    await page.getByTestId('wizard-metrics-prometheus').click();
    await page.getByTestId('wizard-metrics-port').fill('9404');
    await page.getByTestId('wizard-metrics-test').click();
    await expect(page.getByTestId('wizard-agent-rack')).toHaveCount(3);
    await page.getByTestId('wizard-metrics-install').locator('summary').click();
    await expect(page.getByTestId('wizard-metrics-install-opts')).toContainText('=9404:');
    await expect(page.getByTestId('wizard-metrics-install-opts')).toContainText('KAFKA_OPTS=-javaagent:');
    await expect(page.getByTestId('wizard-metrics-install-opts')).not.toContainText('$KAFKA_OPTS');
    await expect(page.getByTestId('wizard-metrics-install-opts-copy')).toBeVisible();
    await page.getByTestId('wizard-metrics-later').click();
    await expect(page.getByTestId('wizard-metrics-skipped')).toBeVisible();
    await expect(page.getByTestId('wizard-agent')).toHaveCount(0);
    await next(page).click();
    await here(page, 'name');
    await page.getByTestId('wizard-name').fill('Prod Paris');
    await expect(page.getByTestId('wizard-recap')).toContainText('Sans métriques');
  });

  test('metrics: the steps of Jolokia, at the port typed, else 8778, with the file of restriction', async ({ page }) => {
    const a = defaults();
    a.metrics = agents(6);
    await mock(page, a);
    await page.goto('/clusters/new');
    await addresses(page);
    await next(page).click();
    await securityNone(page);
    await next(page).click();
    await next(page).click();
    await page.getByTestId('wizard-metrics-jolokia').click();
    await expect(page.getByTestId('wizard-metrics-install')).toHaveCount(0);
    const fold = page.getByTestId('wizard-metrics-install-jolokia');
    await fold.locator('summary').click();
    await expect(fold.locator('summary')).toHaveText('Installer Jolokia sur un broker');
    await page.getByTestId('wizard-metrics-port').fill('');
    await expect(page.getByTestId('wizard-jolokia-opts')).toContainText('KAFKA_OPTS=-javaagent:/opt/jolokia/jolokia-agent.jar=port=');
    await expect(page.getByTestId('wizard-jolokia-opts')).not.toContainText('$KAFKA_OPTS');
    await expect(page.getByTestId('wizard-jolokia-opts')).toContainText('port=8778,host=0.0.0.0,policyLocation=file:///opt/jolokia/jolokia-access.xml');
    // Without a port that can be read, the step is not over.
    await expect(next(page)).toBeDisabled();
    await expect(page.getByTestId('wizard-metrics-port-bad')).toHaveCount(0);
    await page.getByTestId('wizard-metrics-port').fill('99999');
    await expect(page.getByTestId('wizard-metrics-port-bad')).toHaveText('Un port va de 1 à 65535.');
    await expect(next(page)).toBeDisabled();
    await page.getByTestId('wizard-metrics-port').fill('8779');
    await expect(page.getByTestId('wizard-metrics-port-bad')).toHaveCount(0);
    await expect(next(page)).toBeEnabled();
    await expect(page.getByTestId('wizard-jolokia-opts')).toContainText('port=8779,');
    await expect(page.getByTestId('wizard-jolokia-restrict')).toContainText('<commands><command>read</command></commands>');
    await expect(page.getByTestId('wizard-jolokia-restrict')).toContainText('ADRESSE_DE_KONCIERGE');
    await expect(page.getByTestId('wizard-jolokia-agent-copy')).toBeVisible();
    await expect(page.getByTestId('wizard-jolokia-opts-copy')).toBeVisible();
  });

  for (const lang of ['fr', 'en']) {
    for (const width of [1280, 1920]) {
      test(`screens: the rights block and the Jolokia block, drawn (${lang}, ${width})`, async ({ page }, info) => {
        await page.addInitScript((l) => localStorage.setItem('koncierge.lang', l), lang);
        await page.setViewportSize({ width, height: 1400 });
        const a = defaults();
        a.rights = tiles(['groups', 'broker_configs', 'topic_configs', 'messages']);
        a.metrics = agents(6, [5]);
        await mock(page, a);
        await page.goto('/clusters/new');
        await addresses(page);
        await next(page).click();
        await securityNone(page);
        await next(page).click();
        await here(page, 'rights');
        await page.getByTestId('wizard-right-howto').locator('summary').click();
        await expect(page.getByTestId('wizard-right-commands')).toBeVisible();
        await page.screenshot({ path: info.outputPath(`rights-${lang}-${width}.png`) });
        await next(page).click();
        await page.getByTestId('wizard-metrics-jolokia').click();
        await page.getByTestId('wizard-metrics-port').fill('8778');
        await page.getByTestId('wizard-metrics-test').click();
        await page.getByTestId('wizard-metrics-install-jolokia').locator('summary').click();
        await expect(page.getByTestId('wizard-jolokia-opts')).toBeVisible();
        await page.screenshot({ path: info.outputPath(`jolokia-${lang}-${width}.png`) });
      });
    }
  }

  test('add refused: secret written inline, file outside the folder, an operation running', async ({ page }) => {
    const a = defaults();
    const refuse = (status: number, code: string, fields?: string[]) => (a.add = { status, body: { error: 'raw english message', code, ...(fields ? { fields } : {}) } });
    await mock(page, a);
    await page.goto('/clusters/new');
    await addresses(page);
    await next(page).click();
    await securityNone(page);
    await next(page).click();
    await next(page).click();
    await next(page).click();
    await page.getByTestId('wizard-name').fill('Prod Paris');
    await expect(page.getByTestId('wizard-recap')).toBeVisible();
    for (const [status, code, fields, text] of [
      [422, 'secret_inline', ['clusters[0].sasl.password'], 'écrit en ligne'],
      [422, 'outside_secrets_dir', ['clusters[0].tls.ca_file'], 'hors du dossier des secrets'],
      [409, 'operation_running', undefined, 'déplacement ou un rejeu'],
    ] as const) {
      refuse(status, code, fields as string[] | undefined);
      await page.getByTestId('wizard-add').click();
      await expect(page.getByTestId('wizard-failure')).toContainText(text);
      await expect(page.getByTestId('wizard-failure')).not.toContainText('raw english message');
    }
  });

  test('name: already taken, then the current password asked and wrong', async ({ page }) => {
    const a = defaults();
    a.plan = {
      id: 'prod-paris',
      weaker: [{ kind: 'address_new_with_secret', section: 'clusters', detail: 'kafka-1.paris.example:9092', needs_password: true }],
      needs_password: true,
    };
    a.add = { status: 403, body: { error: 'the current password is not the right one', code: 'current_password_invalid' } };
    const { sent } = await mock(page, a);
    await page.goto('/clusters/new');
    await addresses(page);
    await next(page).click();
    await securityNone(page);
    await next(page).click();
    await next(page).click();
    await next(page).click();
    await here(page, 'name');
    // « demo » exists on the e2e server: its id is taken, nothing to confirm.
    await page.getByTestId('wizard-name').fill('Demo');
    await expect(page.getByTestId('wizard-name-taken')).toBeVisible();
    await expect(page.getByTestId('wizard-add')).toBeDisabled();

    await page.getByTestId('wizard-name').fill('Prod Paris');
    await expect(page.getByTestId('wizard-name-taken')).toHaveCount(0);
    await expect(page.getByTestId('wizard-weaker')).toHaveCount(1);
    await page.getByTestId('wizard-weaker-confirm').check();
    await expect(page.getByTestId('wizard-recap-password')).toBeVisible();
    await expect(page.getByTestId('wizard-add')).toBeDisabled(); // the password is missing
    await page.getByTestId('wizard-recap-password').fill('wrong-password');
    await expect(page.getByTestId('wizard-add')).toBeEnabled();
    await page.getByTestId('wizard-add').click();
    await expect(page.getByTestId('wizard-recap-badpassword')).toBeVisible();
    await expect(page.getByTestId('wizard-added')).toHaveCount(0);
    expect(sent.adds).toHaveLength(1);
    expect(sent.adds[0]).toMatchObject({ confirm_weaker: true, current_password: 'wrong-password' });
  });

  test('end: the restart that does not come back in 60 s, then the cluster added with no automatic restart', async ({ page }) => {
    const a = defaults();
    const { listed } = await mock(page, a);
    // The clock of the page is ours: the 60 s are jumped, not waited for.
    await page.clock.install();
    const toName = async () => {
      await page.goto('/clusters/new');
      await addresses(page);
      await next(page).click();
      await securityNone(page);
      await next(page).click();
      await next(page).click();
      await next(page).click();
      await page.getByTestId('wizard-name').fill('Prod Paris');
      await expect(page.getByTestId('wizard-recap')).toBeVisible();
      await page.getByTestId('wizard-add').click();
    };
    await toName();
    await expect(page.getByTestId('wizard-added')).toHaveAttribute('data-phase', 'wait');
    await page.clock.fastForward(61_000);
    await expect(page.getByTestId('wizard-added')).toHaveAttribute('data-phase', 'failed');
    await page.getByTestId('wizard-added-retry').click();
    await expect(page.getByTestId('wizard-added')).toHaveAttribute('data-phase', 'wait');

    // No restart by itself (restart=false): the person restarts, then asks to check.
    a.add = { body: { id: 'prod-paris', restart: false } };
    await toName();
    await expect(page.getByTestId('wizard-added')).toHaveAttribute('data-phase', 'manual');
    await page.getByTestId('wizard-added-check').click();
    await expect(page.getByTestId('wizard-added')).toHaveAttribute('data-phase', 'manual'); // not listed yet
    listed.id = 'prod-paris';
    await page.getByTestId('wizard-added-check').click();
    await expect(page.getByTestId('wizard-added')).toHaveAttribute('data-phase', 'done');
  });
});
