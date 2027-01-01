import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { prefs } from './frame-helpers';
import { problems } from './physique-helpers';

// The cluster `saturation` is `agents` without the replay, whose broker 5 and file system
// /data/broker-5 of kafka-b (92 %) have three days of readings that rise 2 points a day (see
// serve.sh and e2e/seed): full in about four days. Its other disks have the minutes since the
// start, which is too little for a trend.

test.beforeEach(async ({ page }) => {
  await login(page);
});

/** The two disks that fill, as `filling` names them. */
const FILLING = ['broker:5:/var/lib/kafka/data', 'host:kafka-b:/data/broker-5'];

/** The disks that the server says are filling, or what went wrong when it did not say: a failed poll names its cause. */
async function filling(page: Page): Promise<string[]> {
  try {
    const r = await page.request.get('/api/v1/clusters/saturation/saturation', { timeout: 5_000 });
    if (!r.ok()) return [`HTTP ${r.status()}`];
    const items = ((await r.json()).items ?? []) as { scope: string; name: string; item?: string; status: string }[];
    return items
      .filter((i) => i.status === 'full_in')
      .map((i) => [i.scope, i.name, i.item].filter(Boolean).join(':'))
      .sort();
  } catch (e) {
    return [`${e}`];
  }
}

/**
 * Waits until the server has projected the disks of the broker and of the machine: its first reading
 * of the agents, a second after the start. The wait is within the 30 s of a test, so that a server that
 * does not answer fails here, with what it said, and not as a mute timeout of the test.
 */
async function ready(page: Page) {
  await expect.poll(() => filling(page), { timeout: 15_000, intervals: [1000] }).toEqual(FILLING);
}

test('the API says when the disks that fill will be full, and that the others lack history', async ({ page }) => {
  await ready(page);
  const answer = await (await page.request.get('/api/v1/clusters/saturation/saturation')).json();
  expect(answer.days).toBe(7);
  const broker = answer.items.find((i: { scope: string; name: string }) => i.scope === 'broker' && i.name === '5');
  expect(broker.status).toBe('full_in');
  expect(broker.days_left).toBeGreaterThan(3);
  expect(broker.days_left).toBeLessThan(5);
  expect(broker.full_on).toBeGreaterThan(answer.at);
  const mount = answer.items.find((i: { scope: string; item?: string }) => i.scope === 'host' && i.item === '/data/broker-5');
  expect(mount).toMatchObject({ name: 'kafka-b', status: 'full_in' });
  const young = answer.items.find((i: { scope: string; name: string }) => i.scope === 'broker' && i.name === '1');
  expect(young).toMatchObject({ status: 'insufficient_history' });
  expect(young.days_left).toBeUndefined();
  // A cluster that has no history shows nothing of the sort.
  const other = await (await page.request.get('/api/v1/clusters/banc/saturation')).json();
  expect(other.items.every((i: { status: string }) => i.status !== 'full_in')).toBe(true);
});

test('the page of a broker says in how many days its disk will be full', async ({ page }) => {
  await ready(page);
  await page.goto('/c/saturation/b/5?tab=health&view=curves&win=1h');
  const line = page.getByTestId('broker-curves').getByTestId('saturation-line');
  await expect(line).toBeVisible();
  await expect(line).toContainText(/plein dans [345]\sjours/i);
  // Within the delay of the alerts: a warning, in the colour of one.
  await expect(line).toHaveAttribute('data-tone', 'warn');
  await expect(line.locator('strong')).toHaveCSS('color', /^rgb\(/);
  // A broker with less than a day of readings says that it is too soon.
  await page.goto('/c/saturation/b/1?tab=health&view=curves&win=1h');
  await expect(page.getByTestId('saturation-short')).toContainText('Pas assez de recul');
  await expect(page.getByTestId('saturation-line')).toHaveCount(0);
  // A cluster without the history gives no date.
  await page.goto('/c/banc/b/1?tab=health&view=curves');
  await expect(page.getByTestId('broker-curves')).toBeVisible();
  await expect(page.getByTestId('saturation-line')).toHaveCount(0);
});

test('the page of a machine says it for each file system that fills', async ({ page }) => {
  await ready(page);
  await page.goto('/c/saturation/m/kafka-b?win=1h&pane=health&view=curves');
  const line = page.getByTestId('agent-curves').getByTestId('saturation-line');
  await expect(line).toHaveCount(1);
  await expect(line).toContainText(/\/data\/broker-5\s: plein dans [345]\sjours/);
  await expect(line).toHaveAttribute('data-tone', 'warn');
  await page.goto('/c/saturation/m/kafka-a?win=1h&pane=health&view=curves');
  await expect(page.getByTestId('agent-curves')).toBeVisible();
  await expect(page.getByTestId('saturation-line')).toHaveCount(0);
});

test('a disk that fills within the delay is a problem of the cluster, in both languages', async ({ page }) => {
  test.setTimeout(150_000);
  await ready(page);
  await page.goto('/c/saturation');
  await problems(page, 'disk_saturation');
  const broker = page.getByTestId('issue-disk_saturation');
  await expect(broker).toBeVisible();
  await expect(broker).toContainText('1 broker dont le disque sera bientôt plein');
  // The file system of broker 5 is its disk: the problem of the broker tells it, the machine does not.
  await expect(page.getByTestId('issue-host_disk_saturation')).toHaveCount(0);
  // A line says its figures once it is taken.
  const panel = page.getByTestId('issues-panel');
  await broker.click();
  // The object and its delay are two cells of a line: « Broker 5 ↗ », « 4 jours ».
  await expect(panel).toContainText(/Broker 5\s↗\s*[345]\sjours/);
  await expect(panel.getByRole('link', { name: 'Broker 5' })).toHaveAttribute('href', /\/c\/saturation\/b\/5/);
  // It is an alert like the others (the alerts follow the problems every 30 s).
  await expect
    .poll(
      async () => {
        const alerts = await (await page.request.get('/api/v1/alerts?cluster=saturation')).json();
        return (alerts.items ?? []).map((a: { kind: string }) => a.kind).sort();
      },
      { timeout: 90_000, intervals: [1000] },
    )
    .toEqual(expect.arrayContaining(['disk_saturation']));

  await prefs(page).lang('en');
  await expect(page.getByTestId('issue-disk_saturation')).toContainText('1 broker whose disk will be full soon');
  await page.goto('/c/saturation/b/5?tab=health&view=curves&win=1h');
  await expect(page.getByTestId('saturation-line')).toContainText(/full in [345]\sdays/i);
  await page.goto('/c/saturation/b/1?tab=health&view=curves&win=1h');
  await expect(page.getByTestId('saturation-short')).toContainText('Not enough history');
  // Back to French, which the account keeps.
  await prefs(page).lang('fr');
  await expect(page.locator('header.ln1 details.user > summary')).toHaveAttribute('aria-label', 'Compte');
});
