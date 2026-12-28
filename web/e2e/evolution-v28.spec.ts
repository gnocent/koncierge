import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The view « Temps » of the map: the brokers over the period of the foot, one axis at a time.
test.use({ viewport: { width: 1500, height: 950 } });

test.beforeEach(async ({ page }) => {
  await login(page);
});

/** Waits until the agents of `cluster` have a point of the CPU of broker 1 within the last day. */
async function agentsRead(page: Page, cluster: string) {
  await expect
    .poll(
      async () => {
        const to = Date.now();
        const r = await page.request.get(`/api/v1/clusters/${cluster}/grid?kind=broker_metric&key=1|process_cpu&from=${to - 86_400_000}&to=${to}&cols=96`);
        return r.ok() ? ((await r.json()).rows?.[0]?.cells ?? []).filter((v: number | null) => v !== null).length : 0;
      },
      { timeout: 90_000, intervals: [1000] },
    )
    .toBeGreaterThan(0);
}

const rows = (page: Page) => page.locator('[data-testid^="board-time-row-"]');
const row = (page: Page, id: number) => page.getByTestId(`board-time-row-${id}`);
const pick = (page: Page, id: number) => row(page, id).getByRole('button');
/** The white bubble of a line, the pointer put on it. */
const bubble = async (page: Page, id: number) => {
  await pick(page, id).hover();
  return page.getByTestId('readout');
};
/** The value of now, at the end of a line. */
const value = (page: Page, id: number) => row(page, id).locator('text.end');
const hatch = (page: Page, id: number) => row(page, id).locator('rect[fill="url(#gd-missing)"]');
const detail = (page: Page) => page.getByTestId('object-detail');

/** The columns drawn on the disk of broker 1: the width of its ceiling over the width of one point of its curve. */
const cols = (page: Page) =>
  row(page, 1).evaluate((g) => {
    const ceil = g.querySelector('line.ceil')!;
    const width = Number(ceil.getAttribute('x2')) - Number(ceil.getAttribute('x1'));
    const runs = [...g.querySelectorAll('path.line')].map((p) => [...new Set(p.getAttribute('d')!.slice(1).split('L').map((q) => Number(q.split(' ')[0])))]);
    const long = runs.sort((a, b) => b.length - a.length)[0];
    return Math.round((width * (long.length - 1)) / (long.at(-1)! - long[0]));
  });

test('a rack a block, a line a broker that leads to its page, the axis and the unit in the address', async ({ page }) => {
  await page.goto('/c/banc?as=time');
  await expect(page.getByTestId('board-time')).toBeVisible();
  await expect(page.getByTestId('board-view-time')).toHaveAttribute('aria-pressed', 'true');
  await expect(rows(page)).toHaveCount(12);
  await expect(page.getByTestId('board-time')).toContainText('dc-a');
  await expect(await bubble(page, 1)).toContainText('broker 1 · kafka-a');
  // The view opens on the rate, with agents or without.
  await expect(page.getByTestId('board-axis-flow')).toHaveAttribute('aria-pressed', 'true');
  await expect(pick(page, 1)).toHaveAccessibleName('Voir le broker 1');
  await expect(page.getByTestId('board-card').getByRole('heading')).toHaveCount(0);
  await page.goto('/c/banc?as=time&unit=msgs');
  await expect(value(page, 1)).not.toContainText('o/s');
  await expect(page).toHaveURL(/unit=msgs/);
  await page.getByTestId('board-axis-leaders').click();
  await expect(page).toHaveURL(/by=leaders/);
  await expect(value(page, 1)).toContainText('leader');
  // The counts are on the scale of the fullest broker, the disk under its ceiling.
  await expect(rows(page).locator('line.ceil')).toHaveCount(0);
  await page.getByTestId('board-axis-disk').click();
  await expect(rows(page).locator('line.ceil')).toHaveCount(12);
  await page.goto('/c/banc?as=time&by=leaders');
  await expect(row(page, 1).locator('path.line').first()).toBeAttached({ timeout: 30_000 });
  // A line leads to the broker, through its detail.
  await pick(page, 1).click();
  await expect(page.getByTestId('board-chosen')).toHaveText(/broker 1/i);
  await expect(detail(page)).toContainText('kafka-a');
  await page.getByTestId('board-open').click();
  await expect(page).toHaveURL(/\/c\/banc\/b\/1/);
});

test('the period of the foot sets the number of columns', async ({ page }) => {
  for (const [win, n] of [['1h', 12], ['6h', 72], ['24h', 96], ['7d', 84], ['15d', 90]] as const) {
    const asked = page.waitForRequest((r) => r.url().includes('/grid?') && r.url().includes('kind=broker_disk_ratio'));
    await page.goto(`/c/banc?as=time&by=disk&win=${win}`);
    expect(new URL((await asked).url()).searchParams.get('cols'), win).toBe(String(n));
    await expect(row(page, 1).locator('path.line').first(), win).toBeAttached({ timeout: 30_000 });
  }
});

test('a disk over 7 days: 84 columns of 2 h, with its history', async ({ page }) => {
  await page.goto('/c/saturation?as=time&by=disk&win=7d');
  await expect(row(page, 1).locator('path.line').first()).toBeAttached({ timeout: 30_000 });
  await expect.poll(() => cols(page)).toBe(84);
  await expect(rows(page).locator('line.ceil').first()).toBeAttached();
  // A share, in percent: the value at the end of a line and the legend.
  await expect(value(page, 1)).toContainText('%');
  await expect(page.getByTestId('board-time')).toContainText('disque plein');
  // The pointer says the broker, the hour and the value: on the last column that is drawn.
  const x = await row(page, 5).evaluate((g) => {
    const xs = [...g.querySelectorAll('path.line')].flatMap((p) => p.getAttribute('d')!.slice(1).split('L').map((q) => Number(q.split(' ')[0])));
    return (g as SVGElement).ownerSVGElement!.getBoundingClientRect().left + Math.max(...xs) - 1;
  });
  const box = (await pick(page, 5).boundingBox())!;
  await page.mouse.move(x, box.y + box.height / 2);
  await expect(page.getByTestId('readout')).toHaveText(/\d\d:\d\d.*occupé\s*\d[\d,]*\s*%\s*broker 5 · \S+( · \+ [\d,]+ \S+\/j)? · maximum de son pas$/); // and what it takes a day, once it grows
});

test('with agents the CPU of the process of each broker; the one whose agent is silent shows the curve of its machine', async ({ page }) => {
  test.setTimeout(150_000);
  await agentsRead(page, 'agents');
  await page.goto('/c/agents?as=time&by=load');
  await expect(page.getByTestId('board-axis-load')).toHaveAttribute('aria-pressed', 'true');
  await expect(row(page, 1).locator('path.line.cpu').first()).toBeAttached({ timeout: 30_000 });
  await expect(value(page, 1)).toContainText('%');
  // Its own process is not read: it shows its machine's, as the first column of its detail says.
  await expect(row(page, 3).locator('path.line.cpu').first()).toBeAttached();
  await expect(value(page, 3)).toContainText(/^\s*\d+\s*%/);
  // Its agent exists and says nothing: said in its detail.
  await pick(page, 3).click();
  await expect(detail(page)).toContainText('agent muet');
  // The memory is the one of the machine: the brokers of kafka-c, whose agent is silent, have none.
  await expect(row(page, 1).locator('path.line.mem').first()).toBeAttached();
  await expect(row(page, 9).locator('path.line.mem')).toHaveCount(0);
  // The brokers of kafka-c show their own process, never a sum.
  await expect(row(page, 9).locator('path.line.cpu').first()).toBeAttached();
  await expect(value(page, 9)).toContainText(/^\s*\d+\s*%/);
  await expect(value(page, 9)).not.toContainText('≥');
  await expect(hatch(page, 9).first()).toBeAttached();
});

test('a cluster without agents: the load is greyed, with the reason; the throughput is said estimated', async ({ page }) => {
  await page.goto('/c/banc?as=time');
  const load = page.getByTestId('board-axis-load');
  await expect(load).toBeDisabled();
  await expect(load).toHaveAccessibleName(/Aucun agent ne le mesure/);
  await load.hover({ force: true });
  await expect(page.locator('#tip-bubble')).toContainText('Aucun agent');
  await load.click({ force: true });
  await expect(page).not.toHaveURL(/by=load/);
  // By an address, the lines are hatched and say nothing.
  await page.goto('/c/banc?as=time&by=load');
  await expect(value(page, 1)).toHaveText('–');
  await expect(hatch(page, 1).first()).toBeAttached();
  await expect(rows(page).locator('path.line')).toHaveCount(0);
  // The produced and the read are estimates of the partitions each broker leads: every line has its curves and says so. (`streams` has no
  // agent and a history of estimates.)
  await page.goto('/c/streams?as=time');
  await expect(row(page, 1).locator('path.line.up').first()).toBeAttached({ timeout: 60_000 });
  await expect(row(page, 1).locator('path.line.down').first()).toBeAttached();
  await expect(value(page, 1)).toHaveText(/\d\s([KMG]i)?o\b/);
  await expect.poll(() => rows(page).count()).toBeGreaterThan(3);
  for (let i = 0; i < (await rows(page).count()); i++) {
    await rows(page).nth(i).getByRole('button').hover();
    await expect(page.getByTestId('readout')).toHaveText(/ · estimé$/);
  }
  // Where the consumers read from a replica of their rack (`demo`), no read is given to a leader: the reason is in the detail, the produced
  // is there.
  await page.goto('/c/demo?as=time');
  await expect(row(page, 1).locator('path.line.up').first()).toBeAttached({ timeout: 60_000 });
  await expect(row(page, 1).locator('path.line.down')).toHaveCount(0);
  await expect(await bubble(page, 1)).toContainText('estimé');
  await pick(page, 1).click();
  await detail(page).locator('dt', { hasText: 'Écrit, lu' }).locator('xpath=following-sibling::dd[1]').hover();
  await expect(page.locator('#tip-bubble')).toContainText('RackAwareReplicaSelector');
});

test('with agents the produced is the agent’s, and the broker whose agent is silent has its estimate', async ({ page }) => {
  test.setTimeout(150_000);
  await agentsRead(page, 'agents');
  await page.goto('/c/agents?as=time');
  await expect(row(page, 1).locator('path.line.up').first()).toBeAttached({ timeout: 30_000 });
  await expect(await bubble(page, 1)).not.toContainText('estimé');
  await expect(await bubble(page, 3)).toContainText('estimé', { timeout: 30_000 });
  await expect(row(page, 3).locator('path.line.up').first()).toBeAttached();
});

test('a big cluster has thin rows', async ({ page }) => {
  test.setTimeout(90_000);
  await page.goto('/c/dense?as=time&by=flow');
  await expect(page.getByTestId('board-time')).toBeVisible({ timeout: 60_000 });
  await expect(rows(page)).toHaveCount(96);
  // Under 20 px a line is drawn in squares, not in curves.
  await expect(row(page, 1).locator('rect.stripe').first()).toBeAttached({ timeout: 30_000 });
  await expect(row(page, 1).locator('path')).toHaveCount(0);
  expect(Number(await pick(page, 1).getAttribute('height'))).toBeLessThan(20);
  // Nothing sticks out at 1280 px.
  await page.setViewportSize({ width: 1280, height: 900 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});
