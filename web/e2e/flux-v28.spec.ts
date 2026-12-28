import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { chosen, line } from './flow-panel';

// The flow v28 (lot 3), on the screen of 0.59. Gone with the old drawing, and what stands in its place:
// - the family, the partitions and the members as columns, the fan of a share group: « Ses partitions » of a topic, the members and
//   the « share group » row of the detail of a consumer group (unit tests flowPageDetail);
// - the switch « Détail des consommateurs »: the members of the chosen consumer group;
// - the summary of the stages and the titles of the columns: the counts on the axes, the heads of the drawing;
// - the panel of a node and its ways out: the column on the right (flux-v30);
// - the curves on the nodes and in their cards: the age of each consumer group on its line, the curves of the detail;
// - the lag in time of a node: « Plus ancien non lu » of the detail (unit tests flowPageDetail, flowPageModel).
const json = async (page: Page, path: string) => (await page.request.get(`/api/v1/clusters/${path}`)).json();

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('beyond 30 partitions the server folds the others and keeps the sums', async ({ page }) => {
  const [big] = (await json(page, 'large/topics?sort=partitions&desc=true&limit=1')).items as { name: string; partitions: number }[];
  expect(big.partitions).toBeGreaterThan(30);
  const f = await json(page, `large/flow?topic=${encodeURIComponent(big.name)}`);
  const given = (f.brokers as { rate: number }[]).reduce((n, p) => n + p.rate, 0);
  expect(Math.abs(given - f.topics[0].rate)).toBeLessThan(1e-6 * Math.max(1, given));
  expect(f.brokers).toHaveLength(31);
});

test('a share group says it is one in its detail, with its members', async ({ page }) => {
  await page.goto('/c/kafka4/flow?topic=notifications.mail.a-envoyer&lu=group%3Anotifications-mail-dispatch');
  await expect(chosen(page)).toContainText('share group', { timeout: 10_000 });
  await expect.poll(() => chosen(page).getByTestId('flow-member').count()).toBeGreaterThan(1);
});

test('a click chooses and leaves the flow where it is; a second one shows it alone, Escape takes the choice off and then the narrowing', async ({ page }) => {
  await page.goto('/c/banc/flow');
  const billing = line(page, 'group', 'billing');
  await billing.click();
  await expect(page).toHaveURL(/lu=group%3Abilling/);
  await expect(billing).toHaveAttribute('aria-pressed', 'true');
  await expect(page).not.toHaveURL(/[?&]group=/);
  await billing.click();
  await expect(page).toHaveURL(/[?&]group=billing/);
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/lu=/);
  await expect(page).toHaveURL(/[?&]group=billing/);
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/[?&]group=/);
});

test('nothing overflows at 1280 px', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  for (const url of ['/c/banc/flow?topic=orders', '/c/kafka4/flow?topic=notifications.mail.a-envoyer', '/c/demo/flow?view=physical']) {
    await page.goto(url);
    await expect(page.getByTestId('flow')).toBeVisible({ timeout: 15_000 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), url).toBe(true);
  }
});

test('the curves of the detail stay on the period, two for a consumer group, one for a topic', async ({ page }) => {
  test.setTimeout(240_000);
  await page.goto('/c/kafka4-replay/flow?topic=clickstream&win=1h&lu=group%3Aclickstream-agg');
  for (const k of ['lag', 'read']) {
    const c = page.getByTestId(`flow-panel-spark-${k}`);
    await expect(c).toBeVisible({ timeout: 200_000 });
    expect((await c.boundingBox())!.width).toBeGreaterThanOrEqual(199);
    expect((await c.boundingBox())!.height).toBeGreaterThanOrEqual(39);
  }
  await page.goto('/c/kafka4-replay/flow?topic=clickstream&win=1h&lu=topic%3Aclickstream');
  await expect(page.getByTestId('flow-panel-spark-produced')).toBeVisible();
  await expect(page.getByTestId('flow-panel-spark-lag')).toHaveCount(0);
});
