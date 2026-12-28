import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { groupUrl, readsTwoTopics } from './conso-helpers';

// The Description tab of the page of a consumer group (0.59): who reads what, from which machine, in one drawing. No clock, no fixed wait.
test.beforeEach(async ({ page }) => {
  await login(page);
});

const url = (cluster: string, group: string, extra: Record<string, string> = {}) => groupUrl(cluster, group, 'description', extra);
const lu = (page: Page) => new URL(page.url()).searchParams.get('lu');

/** The drawing is there: the card, the verdict and the box of the consumer group. */
async function drawn(page: Page) {
  await expect(page.getByTestId('group-description-top-verdict')).toBeVisible({ timeout: 20_000 });
  await expect(page.getByTestId('group-sankey-group')).toBeVisible({ timeout: 20_000 });
}

test('demo/billing: the verdict and its figures, the drawing, and a member chosen by click and by keyboard stays in the address', async ({ page }) => {
  await page.goto(url('demo', 'billing'));
  await drawn(page);
  await expect(page.getByTestId('group-description-top-verdict')).toHaveText(/\S/);
  await expect(page.getByTestId('group-description-top').getByTestId('group-desc-team')).toBeVisible();
  const sankey = page.getByTestId('group-sankey');
  await expect(sankey.getByTestId('group-sankey-topic').first()).toBeVisible();
  await expect(sankey.getByTestId('group-sankey-group')).toHaveCount(1);
  await expect(sankey.getByTestId('group-sankey-machine').first()).toBeVisible();

  // Without a choice the tab already marks one member: take another, so that its mark says the choice.
  await expect(sankey.locator('[data-testid="group-desc-member"][aria-pressed="true"]')).toHaveCount(1);
  const id = await sankey.locator('[data-testid="group-desc-member"][aria-pressed="false"]').first().getAttribute('data-member');
  const member = sankey.locator(`[data-testid="group-desc-member"][data-member="${id}"]`);
  await expect(member).toHaveAttribute('aria-pressed', 'false');
  await member.click();
  await expect.poll(() => lu(page)).toBe(`member:${id}`);
  await expect(member).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('object-detail')).toContainText(id!);
  // A second click shows the member alone, and « Back » undoes it.
  await member.click();
  await expect.poll(() => new URL(page.url()).searchParams.get('q')).not.toBeNull();
  expect(lu(page)).toBe(`member:${id}`);
  await page.goBack();
  await expect.poll(() => new URL(page.url()).searchParams.get('q')).toBeNull();
  await page.keyboard.press('Escape');
  await expect.poll(() => lu(page)).toBeNull();
  await member.focus();
  await page.keyboard.press('Enter');
  await expect.poll(() => lu(page)).toBe(`member:${id}`);
  await page.keyboard.press('Escape');
  await expect.poll(() => lu(page)).toBeNull();
  await page.keyboard.press('Enter');
  await expect.poll(() => lu(page)).toBe(`member:${id}`);
  await page.reload();
  await drawn(page);
  await expect(page.locator(`[data-testid="group-desc-member"][data-member="${id}"]`)).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('object-detail')).toContainText(id!);
});

test('a partition no member holds yet is said by the verdict and drawn dashed', async ({ page }) => {
  await page.goto(url('convergence', 'orders-enrichment'));
  await drawn(page);
  await expect(page.getByTestId('group-description-top-verdict')).toContainText(/p\d+ attend son lecteur/, { timeout: 30_000 });
  await expect(page.locator('[data-testid="group-desc-ribbon"][data-kind="waits"]').first()).toBeAttached();
});

test('a consumer group without member: the coordinator on the right, the partitions nobody reads', async ({ page }) => {
  // No cluster of the e2e server replays such a group that the tab draws: the real answer on demo/billing, without its members.
  await page.route(/\/api\/v1\/clusters\/demo\/groups\/billing(\?.*)?$/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    body.group.members = [];
    for (const p of body.positions) delete p.member;
    await route.fulfill({ response: res, json: body });
  });
  await page.goto(url('demo', 'billing'));
  await drawn(page);
  await expect(page.getByTestId('group-desc-nobody')).toBeVisible();
  await expect(page.getByTestId('group-desc-member')).toHaveCount(0);
  await expect(page.getByTestId('object-detail')).toContainText(/broker \d+/);
  await expect(page.locator('[data-testid="group-desc-ribbon"][data-kind="unread"]').first()).toBeAttached();
});

test('a Streams group of four topics is drawn: its coordinator in the drawing, its mention under the detail', async ({ page }) => {
  await page.goto(url('streams', 'orders-enricher'));
  await drawn(page);
  await expect(page.getByTestId('group-sankey').getByTestId('group-roles')).toBeVisible();
  await expect(page.getByTestId('group-summary-lines').getByTestId('stream-mention-link')).toBeVisible();
});

test('two topics: the filter keeps the figures of the whole, draws the partitions of one topic and writes q=', async ({ page }) => {
  await readsTwoTopics(page, 'demo', 'billing');
  await page.goto(url('demo', 'billing'));
  await drawn(page);
  const chips = page.getByTestId('group-desc-partition');
  const all = await chips.count();
  const figures = () => page.getByTestId('group-description-top').locator('[data-testid^="group-"]').allTextContents();
  await expect(page.getByTestId('group-sankey-topic')).toHaveCount(2);
  const before = await figures();
  await page.getByTestId('group-desc-filter').fill('orders-second');
  await expect.poll(() => new URL(page.url()).searchParams.get('q')).toBe('orders-second');
  await expect(page.getByTestId('group-sankey-topic')).toHaveCount(1);
  await expect.poll(() => chips.count()).toBeLessThan(all);
  const kept = await chips.evaluateAll((els) => els.map((e) => e.getAttribute('data-partition') ?? ''));
  expect(kept.length).toBeGreaterThan(0);
  expect(kept.filter((k) => !k.startsWith('orders-second'))).toEqual([]);
  expect(await figures()).toEqual(before);
});

test('a date of ten minutes ago: nothing to do is projected, the clients are said live only, no error', async ({ page }) => {
  const problems: string[] = [];
  page.on('pageerror', (e) => problems.push(String(e)));
  const d = (await (await page.request.get('/api/v1/clusters/demo/groups/billing')).json()) as { at: number };
  await page.goto(url('demo', 'billing', { at: String(d.at - 600_000) }));
  await expect(page.getByTestId('group-clients-liveonly')).toBeVisible({ timeout: 20_000 });
  await expect(page.getByTestId('group-description')).toBeVisible();
  await expect(page.locator('[data-testid^="group-advice-do-"]:not([data-testid="group-advice-do-none"])')).toHaveCount(0);
  await expect(page.getByRole('alert')).toHaveCount(0);
  expect(problems).toEqual([]);
});

test('the screen holds at 1440 x 900 above the foot, and nothing spills sideways at 390 px', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(url('demo', 'billing'));
  await drawn(page);
  const [desc, foot] = await Promise.all([page.getByTestId('group-description').boundingBox(), page.getByTestId('time-band').boundingBox()]);
  expect(desc!.y + desc!.height, 'bottom of the card, above the foot').toBeLessThanOrEqual(foot!.y);
  await page.setViewportSize({ width: 390, height: 844 });
  await drawn(page);
  expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0);
});
