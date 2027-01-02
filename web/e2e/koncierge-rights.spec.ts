import { test, expect, type Page } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import { login } from './helpers';

// The page "Droits de Koncierge" (v29, lot I1, figure 5): what the account of Koncierge may do on each
// cluster, function by function, as the brokers say it. On `refuse` (an account that may describe the cluster and its topics, and read them, but not
// the groups) one function is closed by a refusal that the collection met, another is degraded, another is unknown (which is not missing).

test.beforeEach(() => {
  test.setTimeout(150_000);
});

/** Waits until the rights of a cluster have been read from its brokers (the first reading comes seconds after the start). */
async function waitRead(page: Page, cluster: string) {
  await expect
    .poll(
      async () => {
        const r = await page.request.get('/api/v1/koncierge/rights');
        if (!r.ok()) return false;
        const rights = await r.json();
        const c = rights.clusters.find((x: { id: string }) => x.id === cluster);
        return !!c && c.read_at > 0;
      },
      { timeout: 120_000, intervals: [1000] },
    )
    .toBe(true);
  // ... and until the collection met the refusal that the page quotes (the topology comes before the first sampling).
  await expect
    .poll(async () => {
      const h = await (await page.request.get('/api/v1/koncierge/health')).json();
      return h.clusters.find((x: { id: string }) => x.id === cluster)?.cells.find((x: { source: string }) => x.source === 'metadata')?.state;
    }, { timeout: 120_000, intervals: [1000] })
    .toBe('denied');
}

const zipEntry = (path: string, name: string) =>
  execFileSync('python3', ['-I', '-c', 'import sys,zipfile\nprint(zipfile.ZipFile(sys.argv[1]).read(sys.argv[2]).decode())', path, name], { maxBuffer: 16 * 1024 * 1024 }).toString();

/** Shows a function in the right side. */
const readFn = (page: Page, id: string) => page.getByTestId(`rights-fn-${id}`).click();
/** Shows the cluster itself in the right side (what lacks, the sample). */
const readCluster = (page: Page) => page.getByTestId('rights-read-cluster').click();

test('on a restricted account one function is closed by a refusal met, one is degraded, one is unknown and not missing; the line to copy is given', async ({ page }) => {
  await login(page, 'supa');
  await waitRead(page, 'refuse');
  await page.goto('/koncierge/rights?cluster=refuse');
  await expect(page.getByRole('heading', { name: 'Droits de Koncierge' })).toBeVisible();
  await expect(page.getByTestId('rights-log-note')).toHaveAttribute('aria-description', /une fois par heure/);
  await expect(page.getByTestId('rights-current-refuse')).toBeVisible();
  // The groups: Describe on Group is missing, proved by the refusal that the collection met.
  const groups = page.getByTestId('rights-fn-groups');
  await expect(groups).toHaveAttribute('data-state', 'closed');
  await readFn(page, 'groups');
  await expect(page.getByTestId('rights-state-groups')).toHaveText('Fermée');
  const need = page.getByTestId('rights-need-groups-Describe-Group');
  await expect(need).toHaveAttribute('data-state', 'missing');
  await expect(need).toContainText('manquant');
  // The offsets of the groups: the topics are described, the groups are not: degraded.
  await expect(page.getByTestId('rights-fn-group-offsets')).toHaveAttribute('data-state', 'degraded');
  await readFn(page, 'group-offsets');
  await expect(page.getByTestId('rights-need-group-offsets-Describe-Topic')).toHaveAttribute('data-state', 'granted');
  // Moving the offsets asks Read on Group, which the brokers do not report here: unknown, never missing.
  await expect(page.getByTestId('rights-fn-offsets-write')).toHaveAttribute('data-state', 'unknown');
  await readFn(page, 'offsets-write');
  const unknown = page.getByTestId('rights-need-offsets-write-Read-Group');
  await expect(unknown).toHaveAttribute('data-state', 'unknown');
  await expect(unknown).toContainText('inconnu');
  await expect(unknown).not.toContainText('manquant');
  // What the brokers list: Describe and DescribeConfigs on the cluster, none of the gestures.
  await expect(page.getByTestId('rights-fn-log-dirs')).toHaveAttribute('data-state', 'complete');
  await expect(page.getByTestId('rights-fn-leaders')).toHaveAttribute('data-state', 'closed');
  // The line to copy names the right, and a placeholder for the account (the principal of Koncierge is not known to it).
  await readFn(page, 'groups');
  const acl = page.getByTestId('rights-acl-groups');
  await expect(acl).toContainText("--operation Describe --group '*'");
  await expect(acl).toContainText('User:<koncierge-account>');
  // A line on every group may close them to the other accounts: said above it, and not above a line on the cluster alone.
  await expect(acl.getByTestId('rights-closes-note')).toContainText('allow.everyone.if.no.acl.found=true');
  await readFn(page, 'leaders');
  await expect(page.getByTestId('rights-acl-leaders')).toContainText('--cluster');
  await expect(page.getByTestId('rights-closes-note')).toHaveCount(0);
  await readCluster(page);
  await expect(page.getByTestId('rights-missing')).toContainText('Describe · Group *');
  // Counts of the functions, and what the brokers were asked about the groups.
  await expect(page.getByTestId('rights-counts-verdict')).toContainText(/[1-9]\d* fonctions? fermées?/);
  await expect(page.getByTestId('rights-sample')).toContainText('consumer groups décrits');
});

test('the sample of 200 groups is said when the cluster has more', async ({ page }) => {
  await login(page, 'supa');
  await waitRead(page, 'refuse');
  // The answer of the server, with the number of groups of a larger cluster (the sample of 200 is bounded in the client of Kafka, and tested there).
  await page.route('**/api/v1/koncierge/rights', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    for (const c of body.clusters) Object.assign(c, { groups_asked: 200, groups_total: 480 });
    await route.fulfill({ response: r, json: body });
  });
  await page.goto('/koncierge/rights?cluster=refuse&lu=cluster');
  await expect(page.getByTestId('rights-sample')).toContainText('un échantillon de 200 sur 480 consumer groups décrits');
});

test('a simulated cluster cannot be asked: everything is unknown, nothing is missing, and the page says why', async ({ page }) => {
  await login(page, 'supa');
  await waitRead(page, 'refuse');
  await page.goto('/koncierge/rights?cluster=banc');
  await expect(page.getByTestId('rights-cannot')).toHaveAttribute('aria-description', /ne peuvent pas être interrogés/);
  await expect(page.getByTestId('rights-current-banc')).toContainText('ne peuvent pas être interrogés');
  await expect(page.getByTestId('rights-fn-groups')).toHaveAttribute('data-state', 'unknown');
  // No function is counted closed or in part.
  await expect(page.getByTestId('rights-counts-verdict')).toHaveAttribute('data-niveau', 'mute');
  await expect(page.getByTestId('rights-counts-verdict')).not.toContainText(/fermée|en partie/);
  await expect(page.getByTestId('rights-count-degraded')).toHaveCount(0);
  await expect(page.getByTestId('rights-missing')).toHaveCount(0);
  await expect(page.locator('[data-state="missing"]')).toHaveCount(0);
});

test('"recheck now" asks at once and waits a minute before the next one; the clusters are blocks to toggle', async ({ page }) => {
  await login(page, 'supa');
  await waitRead(page, 'refuse');
  await page.goto('/koncierge/rights?cluster=refuse');
  const button = page.getByTestId('rights-recheck');
  await expect(button).toBeEnabled();
  await button.click();
  await expect(button).toBeDisabled();
  await expect(button).toContainText('dans');
  // A block per cluster: a click shows that one.
  await page.getByTestId('rights-cluster-banc').click();
  await expect(page.getByTestId('rights-current-banc')).toBeVisible();
  await expect(page).toHaveURL(/cluster=banc/);
});

test('the diagnostic bundle opens from here and its droits.json says the state of each function by cluster, without a principal', async ({ page }) => {
  await login(page, 'supa');
  await waitRead(page, 'refuse');
  await page.goto('/koncierge/rights?cluster=refuse');
  await page.getByTestId('diagnostic-open').click();
  await expect(page.getByTestId('diagnostic-dialog')).toBeVisible();
  const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('diagnostic-download').click()]);
  const rights = JSON.parse(zipEntry((await download.path())!, 'droits.json'));
  const refuse = rights.clusters.find((c: { id: string }) => c.id === 'refuse');
  expect(refuse.functions.find((f: { id: string }) => f.id === 'groups').state).toBe('closed');
  // The principal of Koncierge is a placeholder in the lines to copy, and nowhere else.
  expect(JSON.stringify(rights).replaceAll("--allow-principal 'User:<koncierge-account>'", '')).not.toMatch(/password|secret|principal|User:/i);
  await page.getByTestId('diagnostic-cancel').click();
  // The page of the health leads here, and back.
  await page.goto('/koncierge/health');
  await page.getByTestId('health-to-rights').click();
  await expect(page.getByTestId('rights-page')).toBeVisible();
  await page.getByTestId('rights-to-health').click();
  await expect(page.getByTestId('health-page')).toBeVisible();
});

test('a reader finds neither the page nor the recheck; the route itself is limited to the clusters of the reader', async ({ page }) => {
  await login(page, 'ecoute');
  await page.goto('/koncierge/rights');
  await expect(page.getByText('Page introuvable.')).toBeVisible();
  await expect(page.getByTestId('rights-page')).toHaveCount(0);
  // The same content as the tool MCP gives (open to any account, since the API takes the super administrator flag off a tool), for the clusters of the account.
  const r = await page.request.get('/api/v1/koncierge/rights');
  expect(r.status()).toBe(200);
  const ids = (await r.json()).clusters.map((c: { id: string }) => c.id).sort();
  expect(ids).toEqual(['agents', 'mute']);
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const refresh = await page.request.post('/api/v1/koncierge/rights/refresh', { data: { cluster: 'mute' }, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
  expect(refresh.status()).toBe(404);
});

// ---- Corrections after the independent review (I1): "unknown" is never "missing" without a proof, and the page says it as the figure 5 does.

test('each card has its pictogram and its line of effect, the lack is said in a sentence, and the cluster has no star', async ({ page }) => {
  await login(page, 'supa');
  await waitRead(page, 'refuse');
  await page.goto('/koncierge/rights?cluster=refuse');
  for (const id of ['groups', 'leaders', 'log-dirs']) {
    await readFn(page, id);
    await expect(page.getByTestId(`rights-picto-${id}`)).toBeVisible();
    await expect(page.getByTestId(`rights-effect-${id}`)).not.toBeEmpty();
  }
  // The sentence of the figure 5: the function, its state, the right that lacks.
  await readFn(page, 'leaders');
  await expect(page.getByTestId('rights-lack-leaders')).toContainText('Il manque Alter · Cluster : cette fonction est fermée.');
  // The cluster is one: no star after it, in the list nor in the detail; the topics and the groups keep theirs.
  await expect(page.getByTestId('rights-need-leaders-Alter-Cluster')).not.toContainText('*');
  await readFn(page, 'groups');
  await expect(page.getByTestId('rights-need-groups-Describe-Group')).toContainText('Describe · Group *');
  await readCluster(page);
  await expect(page.getByTestId('rights-missing-groups')).toContainText('Fonction Consumer groups et membres fermée : il manque Describe · Group *.');
  await expect(page.getByTestId('rights-missing-leaders')).toContainText('Alter · Cluster.');
});

test('a gesture that the configuration closes is shut on purpose: counted apart, never missing, no line to copy', async ({ page }) => {
  await login(page, 'supa');
  await waitRead(page, 'refuse');
  // `banc` has its gestures closed in the configuration (and cannot be asked): its gestures are shut, and nothing is missing.
  await page.goto('/koncierge/rights?cluster=banc');
  await expect(page.getByTestId('rights-count-shut')).toContainText(/[1-9]\d* fermées?/);
  const produce = page.getByTestId('rights-fn-messages-produce');
  await expect(produce).toHaveAttribute('data-state', 'shut');
  await readFn(page, 'messages-produce');
  await expect(page.getByTestId('rights-state-messages-produce')).toHaveText('Fermée volontairement');
  await expect(page.getByTestId('rights-shut-messages-produce')).toContainText('volontaire, pas une dégradation');
  await expect(page.getByTestId('rights-acl-messages-produce')).toHaveCount(0);
  // The same gesture where the gestures are open is judged by its right (`refuse` has them open).
  const rights = await (await page.request.get('/api/v1/koncierge/rights')).json();
  const refuse = rights.clusters.find((c: { id: string }) => c.id === 'refuse');
  const banc = rights.clusters.find((c: { id: string }) => c.id === 'banc');
  expect(refuse.counts.shut).toBe(0);
  expect(banc.counts.shut).toBeGreaterThan(0);
  expect(banc.copy).toEqual([]);
  expect(banc.missing).toEqual([]);
});

test('the two reasons of a recheck that waits are worded, not given in English', async ({ page }) => {
  await login(page, 'supa');
  await waitRead(page, 'refuse');
  await page.goto('/koncierge/rights?cluster=refuse');
  const answer = (code: string) => page.route('**/api/v1/koncierge/rights/refresh', (route) => route.fulfill({ status: 429, json: { code, error: 'English words of the server' } }));
  await answer('throttled');
  await page.getByTestId('rights-recheck').click();
  await expect(page.getByTestId('rights-recheck-failure')).toHaveText('Relecture déjà faite il y a moins d’une minute.');
  await page.unroute('**/api/v1/koncierge/rights/refresh');
  await answer('busy');
  await page.getByTestId('rights-recheck').click();
  await expect(page.getByTestId('rights-recheck-failure')).toHaveText('Relecture horaire en cours : le résultat arrive dans un instant.');
  await expect(page.getByTestId('rights-recheck-failure')).not.toContainText('English');
});

test('a reading that timed out or that lacks a part is worded, and its next try is a time that does not move', async ({ page }) => {
  await login(page, 'supa');
  await waitRead(page, 'refuse');
  const kinds = [
    ['timeout', 'Dernière lecture sans réponse des brokers à temps'],
    ['partial', 'Dernière lecture incomplète'],
  ] as const;
  for (const [kind, words] of kinds) {
    await page.route('**/api/v1/koncierge/rights', async (route) => {
      const r = await route.fetch();
      const body = await r.json();
      for (const c of body.clusters) Object.assign(c, { err: 'DescribeCluster: i/o timeout', err_kind: kind, next_at: Date.now() + 240_000 });
      await route.fulfill({ response: r, json: body });
    });
    await page.goto('/koncierge/rights?cluster=refuse');
    await expect(page.getByTestId('rights-error')).toContainText(words);
    await page.unroute('**/api/v1/koncierge/rights');
  }
  // A real reading has no error and a next reading in the future, the same at each refresh.
  await page.goto('/koncierge/rights?cluster=refuse');
  await expect(page.getByTestId('rights-error')).toHaveCount(0);
  const next = async () => (await (await page.request.get('/api/v1/koncierge/rights')).json()).clusters.find((c: { id: string }) => c.id === 'refuse').next_at;
  const first = await next();
  expect(first).toBeGreaterThan(Date.now());
  expect(await next()).toBe(first);
});
