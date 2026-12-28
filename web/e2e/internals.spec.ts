import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { prefs } from './frame-helpers';
import { problems } from './physique-helpers';

// The cluster `agents` reads the simulated agents of the metrics of its brokers and of its
// machines (see serve.sh): the agent of broker 3 and the node_exporter of kafka-c are
// silent, broker 2 exports no CPU, the threads of broker 4 are saturated and a file system
// of kafka-b is nearly full. It replays 15 minutes in 30 s, so that the curves have a past.

test.beforeEach(async ({ page }) => {
  await login(page);
});

/** Waits until the replay of the cluster has given its agents a few minutes of readings. */
async function ready(page: Page) {
  await expect
    .poll(
      async () => {
        const r = await page.request.get('/api/v1/clusters/agents/brokers/1/metrics');
        if (!r.ok()) return 0;
        const rows = ((await r.json()).items ?? []) as { metric: string; value: number | null; trend?: string }[];
        return rows.filter((m) => m.value !== null && m.trend).length;
      },
      { timeout: 90_000, intervals: [1000] },
    )
    .toBeGreaterThan(10);
}

const drawn = async (page: Page, name: string, kind = 'broker_metric') => {
  const curve = page.getByTestId(`curve-${kind}-${name}`);
  await curve.scrollIntoViewIfNeeded();
  await expect(curve).toBeVisible();
  await expect.poll(async () => Number(await curve.getAttribute('data-points')), { timeout: 20_000 }).toBeGreaterThan(3);
  return curve;
};

test('a broker shows its internal metrics, the produced on the left and the read on the right', async ({ page }) => {
  await ready(page);
  await page.goto('/c/agents/b/1?tab=health&view=sat&win=1h');
  const section = page.getByTestId('agent-metrics');
  await expect(section).toBeVisible();
  await expect(section.getByRole('heading', { name: 'Métriques internes' })).toBeVisible();
  await expect(page.getByTestId('agent-source')).toHaveText('Jolokia');
  await expect(page.getByTestId('agent-state')).toHaveAttribute('data-state', 'ok');
  await expect(page.getByTestId('agent-state')).toContainText('L’agent répond');
  // Broker 1 is a voter of the quorum.
  await expect(section.getByText('nœud contrôleur')).toBeVisible();

  const produced = await drawn(page, 'bytes_in');
  const read = await drawn(page, 'bytes_out');
  // The gesture names the rate: an arrow that comes in on the left of what is produced, one that goes out on the right of what is read.
  await expect(produced.locator('[data-gesture="produced"]')).toBeVisible();
  await expect(read.locator('[data-gesture="read"]')).toBeVisible();
  const [p, r] = [await produced.boundingBox(), await read.boundingBox()];
  expect(p && r && p.x < r.x).toBe(true);
  for (const name of ['produce_p99_ms', 'fetch_consumer_p99_ms', 'request_handler_idle', 'request_queue_size', 'process_cpu', 'heap_used_bytes']) {
    await drawn(page, name);
  }
  // A figure in its unit, and a value under the pointer.
  await expect(produced.getByTestId('curve-value')).toContainText('/s');
  await expect(page.getByTestId('curve-broker_metric-request_handler_idle').getByTestId('curve-value')).toContainText('%');
  await produced.locator('svg[role="img"]').hover();
  await expect(produced.getByTestId('curve-value')).toContainText('/s');
});

test('the curves of the metrics follow the date of the view', async ({ page }) => {
  await ready(page);
  const at = Date.now() - 5 * 60_000;
  const asked = page.waitForRequest((r) => r.url().includes('/curve?') && r.url().includes('kind=broker_metric') && r.url().includes(`to=${at}`));
  await page.goto(`/c/agents/b/1?tab=health&view=sat&at=${at}&win=1h`);
  await asked;
  // At a date, only the series are known: the state of the agent is a live matter.
  await expect(page.getByTestId('agent-past')).toBeVisible();
  await expect(page.getByTestId('agent-state')).toHaveCount(0);
  await drawn(page, 'bytes_in');
});

test('an agent that does not answer is said plainly, with its reason, and is a problem', async ({ page }) => {
  await ready(page);
  await page.goto('/c/agents/b/3?tab=health&view=sat&win=1h');
  const state = page.getByTestId('agent-state');
  await expect(state).toHaveAttribute('data-state', 'silent');
  await expect(state).toContainText('ne répond pas depuis');
  await expect(page.getByTestId('agent-error')).toContainText('connection refused');

  await page.goto('/c/agents');
  await problems(page, 'agent_silent');
  const issue = page.getByTestId('issue-agent_silent');
  await expect(issue).toBeVisible();
  await expect(issue).toContainText('L’agent de métriques de 1 broker est muet');
  await issue.click();
  const panel = page.getByTestId('issues-panel');
  await expect(panel).toContainText('Broker 3');
  await expect(panel.getByRole('link', { name: 'Broker 3' })).toHaveAttribute('href', /\/c\/agents\/b\/3/);
});

test('a metric that the agent does not export is named', async ({ page }) => {
  await ready(page);
  await page.goto('/c/agents/b/2?tab=health&view=sat&win=1h');
  await expect(page.getByTestId('agent-state')).toHaveAttribute('data-state', 'ok');
  await expect(page.getByTestId('agent-missing')).toContainText('process_cpu');
  await expect(page.getByTestId('agent-missing')).toContainText('Absentes de la réponse de l’agent');
  // The others are there.
  await drawn(page, 'bytes_in');
  const cpu = page.getByTestId('curve-broker_metric-process_cpu');
  await expect(cpu).toContainText('Pas encore de mesure sur cette période.');
});

test('the saturated threads of a broker are a severe problem', async ({ page }) => {
  await ready(page);
  await expect
    .poll(async () => ((await (await page.request.get('/api/v1/clusters/agents/issues')).json()).items as { kind: string }[]).some((i) => i.kind === 'request_threads_saturated'), { timeout: 30_000 })
    .toBe(true);
  await page.goto('/c/agents');
  await problems(page, 'request_threads_saturated');
  const issue = page.getByTestId('issue-request_threads_saturated');
  await expect(issue).toBeVisible();
  await expect(issue).toHaveClass(/severe/);
  await expect(issue).toContainText('Les threads de requêtes de 1 broker sont saturés');
  await issue.click();
  await expect(page.getByTestId('issues-panel')).toContainText('Broker 4');
  await page.goto('/c/agents/b/4?tab=health&win=1h&view=sat');
  const idle = await drawn(page, 'request_handler_idle');
  await expect(idle.getByTestId('curve-value')).toContainText(/^[0-9] ?%|< 1 %/);
});

test('a machine shows its CPU, memory, file systems, disks and network, and its brokers', async ({ page }) => {
  await ready(page);
  // The map of the machine is its first pane; its health (the metrics) is the second, `pane=health`.
  await page.goto('/c/agents/m/kafka-b?win=1h');
  await expect(page.getByTestId('board-machine-kafka-b')).toBeVisible();
  await expect(page.getByTestId('agent-metrics')).toHaveCount(0);
  await page.getByTestId('machine-pane-health').click();
  await page.getByTestId('machine-health-curves').click();
  const section = page.getByTestId('agent-metrics');
  await expect(section.getByRole('heading', { name: 'Métriques de la machine' })).toBeVisible();
  await expect(page.getByTestId('agent-source')).toHaveText('node_exporter');
  await expect(page.getByTestId('agent-brokers')).toContainText('5, 6, 7, 8');
  await expect(page.getByTestId('agent-state')).toHaveAttribute('data-state', 'ok');
  await drawn(page, 'cpu_busy', 'host_metric');
  await drawn(page, 'memory_used_ratio', 'host_metric');
  const data = await drawn(page, 'fs_used_ratio@/data/broker-5', 'host_metric');
  await expect(data.getByTestId('curve-value')).toContainText('92 %');
  await drawn(page, 'fs_used_ratio@/', 'host_metric');
  await drawn(page, 'disk_written_bytes@nvme0n1', 'host_metric');
  await drawn(page, 'net_receive_bytes@eth0', 'host_metric');

  // The file system that is nearly full is the disk of broker 5, which says its size: the problem of the broker tells it,
  // not the machine a second time.
  await page.goto('/c/agents');
  await problems(page, 'disk_full');
  await expect(page.getByTestId('issue-disk_full')).toBeVisible();
  await expect(page.getByTestId('issue-host_disk_full')).toHaveCount(0);
});

test('a machine whose node_exporter is silent says so', async ({ page }) => {
  await ready(page);
  await page.goto('/c/agents/m/kafka-c?win=1h&pane=health&view=curves');
  await expect(page.getByTestId('agent-state')).toHaveAttribute('data-state', 'silent');
  await expect(page.getByTestId('agent-error')).toContainText('connection refused');
  await page.goto('/c/agents');
  await problems(page, 'host_agent_silent');
  const issue = page.getByTestId('issue-host_agent_silent');
  await expect(issue).toBeVisible();
  await expect(issue).toContainText('Le node_exporter de 1 machine est muet');
});

test('the problems are in English too', async ({ page }) => {
  await ready(page);
  await page.goto('/c/agents');
  // The account keeps the language: the next page reads it from there.
  await prefs(page).lang('en', { saved: true });
  await problems(page, 'agent_silent');
  await expect(page.getByTestId('issue-agent_silent')).toContainText('The metrics agent of 1 broker is silent');
  await page.goto('/c/agents/b/1?tab=health&view=sat&win=1h');
  await expect(page.getByTestId('agent-metrics').getByRole('heading', { name: 'Internal metrics' })).toBeVisible();
  await drawn(page, 'bytes_in');
  await expect(page.getByTestId('curve-broker_metric-bytes_in')).toContainText('Bytes produced');
  // Back to French, which the account keeps.
  const saved = page.waitForResponse((r) => r.url().endsWith('/me/prefs') && r.request().method() === 'PUT');
  await prefs(page).lang('fr');
  await saved;
});

test('a cluster without agents shows no section of metrics', async ({ page }) => {
  await page.goto('/c/banc/b/1?tab=health&view=curves');
  await expect(page.getByTestId('broker-curves')).toBeVisible();
  await expect(page.getByTestId('agent-metrics')).toHaveCount(0);
  await page.goto('/c/banc/m/kafka-a');
  await expect(page.getByTestId('board-machine-kafka-a')).toBeVisible();
  await expect(page.getByTestId('agent-metrics')).toHaveCount(0);
  await page.goto('/c/banc/m/kafka-a?pane=health&view=curves');
  await expect(page.getByTestId('machine-health-none')).toBeVisible();
  await expect(page.getByTestId('agent-metrics')).toHaveCount(0);
  const r = await page.request.get('/api/v1/clusters/banc/brokers/1/metrics');
  expect(r.status()).toBe(404);
  expect((await r.json()).code).toBe('no_metrics');
  const agents = await (await page.request.get('/api/v1/clusters/banc/agents')).json();
  expect(agents.brokers.on).toBe(false);
  expect(agents.hosts.on).toBe(false);
});

test('the API counts the agents that answer', async ({ page }) => {
  await ready(page);
  const agents = await (await page.request.get('/api/v1/clusters/agents/agents')).json();
  expect(agents.brokers.source).toBe('jolokia');
  const silent = (agents.brokers.items as { name: string; ok: boolean }[]).filter((b) => !b.ok).map((b) => b.name);
  expect(silent).toEqual(['3']);
  expect(agents.brokers.items.filter((b: { ok: boolean }) => b.ok)).toHaveLength(11);
  const hosts = agents.hosts.items as { name: string; ok: boolean; brokers: number[] }[];
  expect(hosts.map((h) => [h.name, h.ok])).toEqual([['kafka-a', true], ['kafka-b', true], ['kafka-c', false]]);
  expect(hosts[2].brokers).toEqual([9, 10, 11, 12]);
  // No secret and no address with a credential in what the API says of an agent.
  expect(JSON.stringify(agents)).not.toMatch(/password|@/);
});
