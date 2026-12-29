import { expect, test, type Page } from '@playwright/test';
import { login } from './helpers';
import { writesCase } from './writes-cases';

// The alerts of the writes on the screen Alerts, En cours: the line, the column on the right (the advice of the route of the writes with its command,
// the lines of the alert) and the links to Health, choice Write. The list of the alerts, the live problems and the route of the writes are replaced.
const CLUSTER = 'agents';
const SIZES = [{ width: 1280, height: 800 }, { width: 1440, height: 900 }];

const alertOf = (subject: string, value: number, over: Record<string, unknown> = {}) => {
  const since = Date.now() - 20 * 60_000;
  return {
    cluster: CLUSTER, id: `rule_crossed:${subject}`, kind: 'rule_crossed', severity: 'warn', subject, items: ['5'], total: 1, since, notified: since,
    object: { kind: 'broker', name: '5', n: 1 }, measures: [{ name: '5', what: 'metric', value, unit: 'ms', metric: subject === 'slow_writes' ? 'broker.slow_write_ms' : 'broker.produce_throttle_ms' }],
    episode: { id: 1, ref: 'a-1', cluster: CLUSTER, alert: `rule_crossed:${subject}`, kind: 'rule_crossed', severity: 'warn', subject, total: 1, total_peak: 1, opened: since, notified: since, closed: 0, status: 'not_seen', resolved_alone: false, seen: [], deliveries: [], measures: [] },
    ...over,
  };
};

async function open(page: Page, alert: ReturnType<typeof alertOf>, writes: { step: string; waiting: number[] } | null, route: 'slow' | 'none' = 'slow') {
  await page.route(`**/api/v1/alerts?*`, async (r) => {
    if (!r.request().url().includes(`cluster=${CLUSTER}`) || r.request().url().includes('/history')) return r.fallback();
    const res = await r.fetch();
    const body = await res.json();
    await r.fulfill({ response: res, json: { ...body, items: [alert], summary: { open: 1, severe: 0, untaken: 1, unseen: 1, silenced: 0, waiting: 0, closing: 0, first: alert.id, causes: [] } } });
  });
  await page.route(`**/api/v1/clusters/${CLUSTER}/issues*`, async (r) => {
    const res = await r.fetch();
    const body = await res.json();
    const issue = { id: alert.id, kind: 'rule_crossed', severity: 'warn', subject: alert.subject, focus: {}, counts: {}, total: 1, items: [{ name: '5', reading: alert.measures[0].value }], rule: { metric: 'x', op: '>', value: 20, unit: 'ms', for: 0 }, ...(writes ? { writes: { broker: 5, step: writes.step, waiting: writes.waiting, mean_ms: 48, usual_ms: 1.3 } } : {}) };
    await r.fulfill({ response: res, json: { ...body, items: [issue] } });
  });
  await page.route(`**/api/v1/clusters/${CLUSTER}/writes*`, (r) => (route === 'none' ? r.fulfill({ status: 404, json: { error: 'no such route', code: 'not_found' } }) : r.fulfill({ json: writesCase('slow') })));
  await page.goto(`/c/${CLUSTER}/alerts`);
  await expect(page.getByTestId('alert').first()).toBeVisible();
}

for (const size of SIZES) {
  test.describe(`${size.width}`, () => {
    test.use({ viewport: size });
    test.beforeEach(async ({ page }) => login(page));

    test('slow writes by the copies: the line, the advice with its command, the lines and the links', async ({ page }) => {
      await open(page, alertOf('slow_writes', 48), { step: 'copies', waiting: [1, 2, 3, 4, 6, 7, 8, 9] });
      await expect(page.getByTestId('alert').first()).toContainText(/fait attendre 8 brokers, 48.ms par écriture/);
      await expect(page.getByTestId('alert-title')).toContainText('Écritures lentes');
      await expect(page.getByTestId('alert-write-step')).toContainText('ses copies');
      await expect(page.getByTestId('alert-write-ms')).toContainText('48');
      await expect(page.getByTestId('alert-write-usual')).toBeVisible();
      await expect(page.getByTestId('alert-write-waiting')).toContainText('1, 2, 3, 4, 6, 7, 8, 9');
      await expect(page.getByTestId('write-advice')).toBeVisible();
      const links = page.getByTestId('side-panel');
      await expect(links.locator('a[href*="/b/5?"][href*="tab=health"][href*="by=write"]').first()).toBeVisible();
      await expect(links.locator('a[href*="/b/5?"][href*="tab=replicas"]').first()).toBeVisible();
      await expect(links.getByTestId('alert-write-map')).toHaveAttribute('href', /by=write/);
    });

    test('the queue says its step, and has no link to the replicas', async ({ page }) => {
      await open(page, alertOf('slow_writes', 48), { step: 'queue', waiting: [] }, 'none');
      await expect(page.getByTestId('alert').first()).toContainText(/48.ms par écriture, surtout en file d’attente/);
      await expect(page.getByTestId('alert-write-waiting')).toHaveCount(0);
      await expect(page.getByTestId('side-panel').locator('a[href*="/b/5?"][href*="tab=health"][href*="by=write"]').first()).toBeVisible();
      await expect(page.getByTestId('side-panel').locator('a[href*="tab=replicas"]')).toHaveCount(0);
    });

    test('producers throttled: the line, no advice from the route', async ({ page }) => {
      await open(page, alertOf('writes_throttled', 240), null);
      await expect(page.getByTestId('alert').first()).toContainText(/producteurs bridés, 240.ms par écriture/);
      await expect(page.getByTestId('write-advice')).toHaveCount(0);
    });

    test('a route that does not answer: the lines of the alert, no advice', async ({ page }) => {
      await open(page, alertOf('slow_writes', 48), { step: 'copies', waiting: [1, 2] }, 'none');
      await expect(page.getByTestId('alert').first()).toContainText(/fait attendre 2 brokers/);
      await expect(page.getByTestId('write-advice')).toHaveCount(0);
      await expect(page.getByTestId('alert-write-waiting')).toContainText('1, 2');
    });
  });
}
