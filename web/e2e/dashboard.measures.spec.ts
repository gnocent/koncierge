import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, headers, put, empty, cells, sizesOf, checkFits } from './dashboard-fit';

// The measures of the dashboard, one of each family: a block posed by the real route shows a figure (not empty) and does not overflow.
// The families of the agents are played on the cluster `agents` of the e2e server (simulated agents of the brokers and of the machines);
// the cluster `demo` has none: there a measure of an agent is refused with the code `agent`, and the sheet « Add a block » leaves it out and says so.
type Pick = { measure: string; family: string; object: string; cluster: string };
const own = (measure: string, family: string, object: string): Pick => ({ measure, family, object, cluster: 'demo' });
const agent = (measure: string, family: string, object: string): Pick => ({ measure, family, object, cluster: 'agents' });
const picks: Pick[] = [
  own('group_lag', 'lag', 'group'),
  own('group_read', 'reading', 'group'),
  own('topic_size', 'size', 'topic'),
  own('topic_rate', 'rate', 'topic'),
  own('broker_disk', 'storage', 'broker'),
  own('broker_in', 'traffic', 'broker'),
  own('cluster_partitions', 'state', 'cluster'),
  agent('broker_produce_p99_ms', 'requests', 'broker'),
  agent('broker_process_cpu', 'process', 'broker'),
  agent('broker_under_replicated_partitions', 'replication', 'broker'),
  agent('host_cpu_busy', 'system', 'host'),
  agent('host_fs_used_ratio', 'disk', 'host'),
  agent('host_net_receive_bytes', 'network', 'host'),
];

type Measure = { name: string; object: string; family: string; agent: string; available: boolean; series: boolean };
const catalogue = async (page: Page, cluster: string): Promise<Measure[]> => (await (await page.request.get(`${base(cluster)}/catalogue`)).json()).measures;

// An object of the measure: the cluster itself, or the top one of the objects by this measure (one tile).
const blockOf = (p: Pick) =>
  p.object === 'cluster'
    ? { form: 'indicator', object: 'cluster', selection: { mode: 'names', names: [p.cluster] }, measure: p.measure, reduce: 'each' }
    : { form: 'indicator', object: p.object, selection: { mode: 'top', n: 1, by: p.measure }, measure: p.measure, reduce: 'each' };

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, 'demo');
  await empty(page, 'agents');
});
test.afterEach(async ({ page }) => {
  await empty(page, 'demo');
  await empty(page, 'agents');
});

for (const p of picks) {
  test(`family ${p.family}: ${p.measure} shows a figure and does not overflow`, async ({ page }) => {
    test.setTimeout(120_000);
    const m = (await catalogue(page, p.cluster)).find((x) => x.name === p.measure);
    expect(m, `${p.measure} is in the catalogue`).toBeTruthy();
    expect(m!.family).toBe(p.family);
    expect(m!.available, `${p.measure} is available on ${p.cluster}`).toBe(true);
    const [, def] = await sizesOf(page, 'indicator');
    const r = await put(page, p.cluster, `me-${p.measure}`, { ...blockOf(p), clusters: [p.cluster], window: 'now', ...def });
    expect(r.ok(), await r.text()).toBe(true);
    await page.goto(`/c/${p.cluster}/dashboard`);
    const cell = cells(page).first();
    await expect(cell).toHaveCount(1);
    // The collection (and the replay of the simulated agents) may be young: the figure comes once the block has a value.
    const fig = cell.getByTestId('dashboard-indicators').locator('.fig').first();
    await expect(fig).toHaveText(/\d/, { timeout: 90_000 });
    expect((await fig.innerText()).trim()).not.toBe('');
    await checkFits(cell, 'indicator', true, `${p.measure}`);
  });
}

test('a line of a series measure is drawn without overflow', async ({ page }) => {
  const m = (await catalogue(page, 'demo')).find((x) => x.name === 'broker_disk')!;
  expect(m.series).toBe(true);
  const [, def] = await sizesOf(page, 'line');
  const r = await put(page, 'demo', 'me-line', { form: 'line', object: 'broker', selection: { mode: 'top', n: 3, by: 'broker_disk' }, measure: 'broker_disk', reduce: 'each', clusters: ['demo'], window: '24h', ...def });
  expect(r.ok(), await r.text()).toBe(true);
  await page.goto('/c/demo/dashboard');
  const cell = cells(page).first();
  await expect(cell.getByTestId('chart-plot')).toBeVisible({ timeout: 90_000 });
  await checkFits(cell, 'line', true, 'broker_disk');
});

test('on a cluster without agent, a measure of an agent is refused with the code agent and the sheet leaves it out, saying why', async ({ page }) => {
  const cat = await catalogue(page, 'demo');
  const needing = cat.filter((x) => x.agent !== '');
  expect(needing.length, 'the catalogue has measures that come from an agent').toBeGreaterThan(0);
  const mine = needing.find((x) => x.name === 'broker_process_cpu')!;
  expect(mine.available, 'no agent on demo').toBe(false);

  const block = { id: 'me-agent', form: 'indicator', object: 'broker', selection: { mode: 'top', n: 1, by: mine.name }, measure: mine.name, reduce: 'each', clusters: ['demo'], window: 'now' };
  const put1 = await put(page, 'demo', 'me-agent', block);
  expect(put1.status()).toBe(400);
  expect(await put1.text()).toContain(mine.name);
  const draft = await (await page.request.post(`${base('demo')}/draft`, { data: block, headers: await headers(page) })).json();
  expect(draft.error?.code).toBe('agent');

  await page.goto('/c/demo/dashboard');
  await page.getByTestId('dashboard-add-block').click();
  const sheet = page.getByTestId('block-editor');
  await expect(sheet).toBeVisible();
  await sheet.getByTestId('editor-object-pick-broker').click();
  await expect(sheet.getByTestId('editor-measure-pick-broker_disk')).toBeVisible();
  await expect(sheet.getByTestId(`editor-measure-pick-${mine.name}`)).toHaveCount(0);
  await expect(sheet.getByTestId('editor-measure-hidden')).toBeVisible();
  await expect(sheet.getByTestId('editor-measure-hidden')).not.toHaveText('');
});
