import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The Members tab of the page of a consumer group (0.59): one bar per member against the fair share. Clusters of the e2e server only;
// the cases it does not replay (no member, one late member, many partitions) are the real answer of the server, retouched.
const url = (cluster: string, group: string, query = '') => `/c/${cluster}/g/${group}?view=members${query}`;
const BILLING = /\/api\/v1\/clusters\/demo\/groups\/billing(\?.*)?$/;

/** The drawing is there: the card, its fair share, and a segment to choose. */
async function drawn(page: Page) {
  await expect(page.getByTestId('group-members-verdict')).toBeVisible({ timeout: 20_000 });
  await expect(page.getByTestId('group-members-fair')).toBeAttached({ timeout: 20_000 });
  await expect(picks(page).first()).toBeAttached();
}

/** What can be chosen in the drawing: machines, members, partitions. */
const picks = (page: Page) => page.getByTestId('group-chain').locator('g[role="button"]');
const segments = (page: Page) => page.getByTestId('group-chain').getByRole('button', { name: /^Choisir la partition \d+ de / });

async function detailOf(page: Page, cluster: string, group: string) {
  const r = await page.request.get(`/api/v1/clusters/${cluster}/groups/${group}`);
  expect(r.ok()).toBe(true);
  return r.json();
}

/** The answer of the server on demo/billing, changed by `change` before the page reads it. */
async function retouch(page: Page, change: (body: any) => void) {
  await page.route(BILLING, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    change(body);
    return route.fulfill({ response: res, json: body });
  });
}

function problemsOf(page: Page): string[] {
  const problems: string[] = [];
  page.on('console', (m) => m.type() === 'error' && problems.push(m.text()));
  page.on('pageerror', (e) => problems.push(String(e)));
  return problems;
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('an ordinary group: the answer, a bar per member against the fair share, a segment per partition held', async ({ page }) => {
  const problems = problemsOf(page);
  const d = await detailOf(page, 'demo', 'billing');
  await page.goto(url('demo', 'billing'));
  await drawn(page);
  await expect(page.getByTestId('group-members-fair')).toHaveCount(1);
  await expect(segments(page)).toHaveCount(d.positions.filter((p: any) => p.member).length);
  await expect(page.getByTestId('group-chain').locator('a[href*="/b/"]').first()).toBeAttached();
  await expect(page.getByTestId('object-detail')).toBeVisible();
  expect(problems).toEqual([]);
});

test('a group that keeps rebalancing: the tab is drawn, the table has a row per member', async ({ page }) => {
  const problems = problemsOf(page);
  await page.goto(url('storm', 'stock-reservations'));
  await expect(page.getByTestId('group-members-verdict')).toBeVisible({ timeout: 20_000 });
  await expect(page.getByTestId('group-chain')).toBeVisible();
  await expect.poll(async () => (await detailOf(page, 'storm', 'stock-reservations')).group.members?.length ?? 0, { timeout: 30_000 }).toBeGreaterThan(0);
  await expect(picks(page).first()).toBeAttached({ timeout: 20_000 });
  await page.getByTestId('group-sub-balance').click();
  await expect(page.getByTestId('balance-member').first()).toBeVisible();
  expect(problems).toEqual([]);
});

test('no member: the partitions wait before an empty seat, and lead to the lag', async ({ page }) => {
  await retouch(page, (b) => {
    b.group.members = [];
    for (const p of b.positions) delete p.member;
    if (b.balance) b.balance.members = [];
  });
  await page.goto(url('demo', 'billing'));
  await expect(page.getByTestId('group-members-verdict')).toHaveText(/Aucun membre/, { timeout: 20_000 });
  await expect(page.getByTestId('group-members-nobody')).toBeVisible();
  await expect(page.getByTestId('group-members-line')).toHaveCount(0);
  await page.getByTestId('group-members-nobody-go').click();
  await expect(page).toHaveURL(/view=topics/);
});

test('one late member among the others: the answer says how many do not keep up', async ({ page }) => {
  await retouch(page, (b) => {
    const late = b.group.members[0].id;
    expect(b.group.members.length).toBeGreaterThan(1);
    for (const p of b.positions) Object.assign(p, p.member === late ? { behind: 3_600_000, lag: 5000, beyond_end: 0 } : { behind: 0, lag: 0 });
    if (b.balance) b.balance.members = [];
  });
  await page.goto(url('demo', 'billing'));
  await drawn(page);
  await expect(page.getByTestId('group-members-verdict')).toHaveText(/1 membre sur \d+ ne suit pas/);
  await expect(page.getByTestId('group-members-verdict')).toHaveAttribute('data-niveau', 'bad');
  await page.getByTestId('group-members-reads').click();
  await expect(page).toHaveURL(/view=topics/);
});

test('chosen by the keyboard: Tab reaches the drawing, Enter writes lu= in the address, Escape takes it off', async ({ page }) => {
  await page.goto(url('demo', 'billing'));
  await drawn(page);
  await page.getByTestId('group-sub-balance').focus();
  const onPick = () => page.evaluate(() => !!document.activeElement?.matches('[data-testid="group-chain"] g[role="button"]'));
  for (let i = 0; i < 60 && !(await onPick()); i++) await page.keyboard.press('Tab');
  expect(await onPick()).toBe(true);
  await page.keyboard.press('Enter');
  await expect(page).toHaveURL(/[?&]lu=/);
  await expect(page.getByTestId('group-chain').locator('g[role="button"][aria-pressed="true"]').first()).toBeAttached();
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/[?&]lu=/);
});

test('from 20 partitions, the card filters: q= in the address, the count of what is kept', async ({ page }) => {
  await retouch(page, (b) => {
    const first = b.positions.find((p: any) => p.member);
    for (let i = 0; i < 24; i++) b.positions.push({ ...first, partition: 100 + i });
    b.positions_total = b.positions.length;
  });
  await page.goto(url('demo', 'billing'));
  await drawn(page);
  await page.getByTestId('group-members-filter').fill('p123');
  await expect(page).toHaveURL(/[?&]q=p123/);
  await expect(page.getByTestId('group-members-filtered')).toHaveText(/^1 /);
});

test('the work counted in partitions or in messages: the axis is in the address', async ({ page }) => {
  // demo/billing has too short a history: its « messages » axis is off.
  await page.goto(url('topologie', 'orders-enricher'));
  await drawn(page);
  await page.getByTestId('group-members-axis-partitions').click();
  await expect(page).toHaveURL(/[?&]axe=partitions/);
  await page.getByTestId('group-members-axis-messages').click();
  await expect(page).not.toHaveURL(/[?&]axe=/);
});

test('the table: machines then their members, and a row chooses its member', async ({ page }) => {
  const d = await detailOf(page, 'demo', 'billing');
  await page.goto(url('demo', 'billing', '&sub=balance'));
  await expect(page.getByTestId('group-balance')).toBeVisible({ timeout: 20_000 });
  await expect(page.getByTestId('balance-host').first()).toBeVisible();
  await expect(page.getByTestId('balance-member')).toHaveCount(d.group.members.length);
  await page.getByTestId('balance-member').first().click();
  await expect(page).toHaveURL(/[?&]lu=member(%3A|:)/);
});

test('at a past date: the drawing and the table are filled, and no empty section stands beside', async ({ page }) => {
  const at = Date.now() - 300_000;
  const filled = async () => {
    const todo = page.getByTestId('side-todo');
    if (await todo.count()) await expect(todo).not.toHaveText(/^\s*Que faire\s\?\s*$/);
  };
  await page.goto(url('demo', 'billing', `&at=${at}`));
  await drawn(page);
  await filled();
  await page.getByTestId('group-sub-balance').click();
  await expect(page.getByTestId('balance-member').first()).toBeVisible();
  await filled();
});

test('at 390 px only the drawing scrolls sideways', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 800 });
  await page.goto(url('demo', 'billing'));
  await drawn(page);
  expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(1);
  const sideways = await page.getByTestId('group-chain').evaluate((card) => [card, ...card.querySelectorAll('*')].some((e) => e.scrollWidth > e.clientWidth + 1 && /auto|scroll/.test(getComputedStyle(e).overflowX)));
  expect(sideways).toBe(true);
});

/** demo/billing made large: two machines of several members each, more than 48 partitions. */
const large = (page: Page) =>
  retouch(page, (b) => {
    const [first] = b.group.members;
    b.group.members = [...b.group.members, ...b.group.members.map((m: any) => ({ ...m, id: `${m.id}-bis`, assigned: {} }))];
    b.group.members.forEach((m: any, i: number) => (m.client_host = `/host-${i % 2}`));
    const held = b.positions.find((p: any) => p.member === first.id);
    for (let i = 0; i < 60; i++) b.positions.push({ ...held, partition: 100 + i });
    b.positions_total = b.positions.length;
    if (b.balance) b.balance.members = [];
  });

test('large group, the table: the arrow closes a machine and filters nothing, a second click on its line shows it alone', async ({ page }) => {
  await large(page);
  await page.goto(url('demo', 'billing', '&sub=balance'));
  const members = page.getByTestId('balance-member');
  await expect(members.first()).toBeVisible({ timeout: 20_000 });
  const shown = await members.count();
  const line = page.getByTestId('balance-host').first();
  const arrow = line.getByTestId('balance-fold');
  await arrow.click();
  await arrow.click();
  await expect(members).toHaveCount(shown);
  await expect(page).not.toHaveURL(/[?&](q|lu)=/);
  await line.locator('b').first().click();
  await expect(line.getByTestId('zoom-loupe')).toBeVisible();
  await arrow.click();
  await expect(page).not.toHaveURL(/[?&]q=/);
  await line.locator('b').first().click();
  await expect(page).toHaveURL(/[?&]q=(%2F)?host-/);
});

test('large group, the drawing: a click in its empty takes the choice back', async ({ page }) => {
  await large(page);
  await page.goto(url('demo', 'billing', '&lu=host:host-0'));
  const zone = page.getByTestId('group-members-crowd').locator('rect.zone');
  await expect(zone).toBeVisible({ timeout: 20_000 });
  await zone.click({ position: { x: 2, y: 2 } });
  await expect(page).not.toHaveURL(/[?&]lu=/);
});
