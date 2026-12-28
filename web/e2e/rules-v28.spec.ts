import { test, expect, type Page, type Route } from '@playwright/test';
import { readFileSync } from 'node:fs';
import { login } from './helpers';

// The rules of the screen Alerts (v28, lot 6 bis, T13.15, T18.26, C22.7), on `thresholds`: the clusters a rule covers, how far its
// episodes went, and the exports of the alerts followed and of the rules. The rules of serve.sh all name `thresholds`; the other
// scopes are forced into the answer of the route (the server's side is proved in internal/clusters/rules_test.go).
const CLUSTER = 'thresholds';

test.beforeEach(async ({ page }) => {
  await login(page);
});

interface RuleAnswer {
  name: string;
  clusters?: string[];
  replay: { state: string; count?: number; episodes?: { top: string; worst?: number }[] };
}
const rules = async (page: Page): Promise<RuleAnswer[]> => (await (await page.request.get(`/api/v1/clusters/${CLUSTER}/rules`)).json()).items;
// A rule is read in the column on the right, chosen by the address.
async function openRule(page: Page, name: string) {
  await page.goto(`/c/${CLUSTER}/alerts?view=rules&lu=rule:${name}`);
  const detail = page.getByTestId('rules-detail');
  await expect(detail).toContainText(name);
  return detail;
}

test('a rule says whether it covers this cluster alone, all of them, or others too', async ({ page }) => {
  // The server gives the clusters a rule names, this one first.
  const served = await rules(page);
  expect(served.find((r) => r.name === 'cpu-hot')?.clusters).toEqual([CLUSTER]);

  await page.route(`**/api/v1/clusters/${CLUSTER}/rules*`, async (route: Route) => {
    const res = await route.fetch();
    const body = await res.json();
    const items = (body.items as RuleAnswer[]).map((r) => {
      if (r.name === 'fs-90') return { ...r, clusters: undefined };
      if (r.name === 'queue-b1') return { ...r, clusters: [CLUSTER, 'kafka4-replay', 'offsets'] };
      return r;
    });
    await route.fulfill({ response: res, json: { ...body, items } });
  });
  await expect(await openRule(page, 'cpu-hot')).toContainText('ce cluster seul');
  await expect(await openRule(page, 'fs-90')).toContainText('tous les clusters');
  await expect(await openRule(page, 'queue-b1')).toContainText('aussi sur kafka4-replay, offsets');
});

test('the episodes of a rule say their worst gap, in the unit of the rule or as a variation', async ({ page }) => {
  // The replay of a rule over 15 days cannot be had on `thresholds` (the agents are simulated for minutes): episodes are forced into
  // the answer of the route, the gaps that the server computes are proved in internal/rules/replay_test.go and rules_replay_test.go.
  const now = Date.now();
  const episode = (worst: number) => ({ start: now - 7_200_000, end: now - 3_600_000, duration_ms: 3_600_000, objects: 1, top: '1', worst });
  const replay = (worst: number) => ({ state: 'ok', count: 1, total_ms: 3_600_000, from: now - 86_400_000, to: now, episodes: [episode(worst)] });
  await page.route(`**/api/v1/clusters/${CLUSTER}/rules*`, async (route: Route) => {
    const res = await route.fetch();
    const body = await res.json();
    const items = (body.items as RuleAnswer[]).map((r) => {
      if (r.name === 'cpu-hot') return { ...r, replay: replay(0.62) };
      if (r.name === 'rate-orders') return { ...r, vs: '1d', value: -50, replay: replay(-83.4) };
      return r;
    });
    await route.fulfill({ response: res, json: { ...body, items } });
  });
  const worst = async (name: string) => {
    const gap = (await openRule(page, name)).getByTestId('rules-episodes').locator('li b');
    // What the figure is, in its bubble.
    await expect(gap).toHaveAttribute('title', /^Le pire/);
    return gap;
  };
  await expect(await worst('cpu-hot')).toHaveText(/· au pire 62([.,]\d)? ?%$/);
  await expect(await worst('rate-orders')).toHaveText(/· au pire −83 ?%$/);
});

test('the alerts followed and the rules are exported as tables', async ({ page }) => {
  await expect.poll(async () => ((await (await page.request.get(`/api/v1/alerts?cluster=${CLUSTER}`)).json()).items ?? []).length, { timeout: 60_000 }).toBeGreaterThan(0);
  await page.goto(`/c/${CLUSTER}/alerts`);
  const save = async () => {
    // « Exporter » is one, at the foot of the column.
    await page.getByTestId('export-button').click();
    const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
    return { name: download.suggestedFilename(), text: readFileSync(await download.path(), 'utf8') };
  };
  const alerts = await save();
  expect(alerts.name).toMatch(/^koncierge-thresholds-alerts-.*\.csv$/);
  expect(alerts.text).toContain('cluster,id,kind,severity,subject,objects,total,since,notified,gone,state');
  expect(alerts.text).toMatch(/thresholds,rule_crossed:/);
  await page.goto(`/c/${CLUSTER}/alerts?view=rules`); // the rules have their own view since v29
  await expect(page.getByTestId('rules-board')).toBeVisible();
  const ruleList = await save();
  expect(ruleList.name).toMatch(/^koncierge-thresholds-rules-.*\.csv$/);
  expect(ruleList.text).toContain('name,kind,metric,op,value,unit');
  expect(ruleList.text).toContain('cpu-hot,threshold,broker.process_cpu,>,0.4');
});
