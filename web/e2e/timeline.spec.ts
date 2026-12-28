import { test, expect, type Page, type Route } from '@playwright/test';
import { act, login, scenario } from './helpers';
import { piece } from './messages-say';

// The partitions of a topic on an axis of time: the day of production of the messages of a topic (Data and the tab of the
// topic) and the preview of a reset of offsets (TimeStrip.svelte), which says where a group stands. `demo` has the stream of
// a topic that is produced (clickstream); `timeline` has a topic of 1,200 partitions and a day of readings of its ends
// (serve.sh and e2e/seed); `atelier` is open to actions.

test.beforeEach(async ({ page }) => {
  await login(page);
});

/** The messages of a topic. */
async function open(page: Page, query = '', cluster = 'demo', topic = 'clickstream') {
  await page.goto(`/c/${cluster}/t/${topic}?tab=messages${query ? `&${query}` : ''}`);
}

/** The day of production as the screen asks for it. */
async function dayOfProduction(page: Page, query = '') {
  const asked = page.waitForResponse((r) => /\/topics\/clickstream\/timeline\?/.test(r.url()));
  await open(page, query);
  const response = await asked;
  return { url: new URL(response.url()), body: (await response.json()) as { from: number; to: number; step: number; items: { produced: number[]; commit?: unknown }[] } };
}

/** The abscissa and the middle of the day curve at a fraction of its width. */
async function onDay(page: Page, f: number) {
  const curve = page.getByTestId('messages-before-day');
  await curve.scrollIntoViewIfNeeded();
  const box = (await curve.boundingBox())!;
  return { x: box.x + box.width * f, y: box.y + box.height / 2, box };
}

/** The dates of the messages read, as they are asked. */
function readings(page: Page) {
  const asked: URLSearchParams[] = [];
  page.on('request', (r) => {
    const u = new URL(r.url());
    if (/\/topics\/clickstream\/messages$/.test(u.pathname)) asked.push(u.searchParams);
  });
  return asked;
}

test('the day of production is one question of 24 h, one small curve for each partition', async ({ page }) => {
  const { url, body } = await dayOfProduction(page);
  expect(url.searchParams.get('range')).toBe('24h');
  expect(url.searchParams.get('steps')).toBe('96');
  expect(body.step).toBe(900);
  expect(body.items).toHaveLength(12);
  expect(body.items[0].produced).toHaveLength(96);
  await expect(page.getByTestId('messages-before')).toContainText('messages produits en 24 h');
  await expect(page.locator('[data-testid^="time-range-"]')).toHaveCount(0);
  await piece(page, 'partitions').click();
  await expect(page.getByTestId('messages-parts-boxes').locator('[data-testid^="messages-part-"]')).toHaveCount(12);
  await expect(page.getByTestId('messages-part-0').locator('path.area').first()).toHaveAttribute('d', /^M/);
  // One area per partition of the answer of the server, and its default is 240 steps.
  const answer = await (await page.request.get('/api/v1/clusters/demo/topics/clickstream/timeline?range=24h')).json();
  expect(answer.items).toHaveLength(12);
  expect(answer.items[0].produced).toHaveLength(240);
});

/** A group made for the test, standing where `analytics` stopped on orders, and the preview of its reset to a date. */
async function preview(page: Page, range: string) {
  const group = `tl-${Date.now().toString(36)}-${Math.floor(Math.random() * 1e4)}`;
  await act(page, { kind: 'offsets.align', group, source: 'analytics' });
  await page.goto(`/c/atelier/g/${group}`);
  await page.getByTestId('group-action-reset').click();
  await page.getByTestId('offsets-to-date').click();
  await page.getByTestId(`offsets-range-${range}`).click();
  const typed = new Date(Date.now() - 10 * 60_000);
  const local = new Date(typed.getTime() - typed.getTimezoneOffset() * 60_000).toISOString().slice(0, 19);
  await page.getByTestId('offsets-date').fill(local);
  const block = page.getByTestId(`move-block-${group}-orders`);
  return { group, block, strip: block.getByTestId('time-strip') };
}

test('the position of a group is between two dates, in the colour of the group, and what the data lack is hatched', async ({ page }) => {
  const { group, strip } = await preview(page, '24h');
  const band = strip.getByTestId(`time-band-0-${group}`);
  await expect(band).toBeVisible({ timeout: 30_000 });
  const since = await band.getAttribute('data-since');
  const until = Number(await band.getAttribute('data-until'));
  const from = Number(await strip.getAttribute('data-from'));
  const to = Number(await strip.getAttribute('data-to'));
  expect(until).toBeGreaterThan(from);
  expect(until).toBeLessThan(to);
  if (since) {
    expect(Number(since)).toBeGreaterThan(from);
    expect(Number(since)).toBeLessThan(until);
  }
  // The colour of the group is a series colour, never a colour of state. (The browser writes a space after the colon.)
  expect(((await band.getAttribute('style')) ?? '').replace(/\s/g, '')).toMatch(/--g:var\(--series-\d\)/);
  // The cluster has been read for minutes, not a day: the rest of the axis says so.
  const missing = strip.getByTestId('time-missing');
  await expect(missing).toContainText('pas de données avant');
  const width = (await missing.boundingBox())!.width;
  const lane = (await strip.getByTestId('time-line-0').boundingBox())!.width;
  expect(width).toBeGreaterThan(lane / 2);
  expect(width).toBeLessThan(lane);
});

/** An answer of the axis of time that nothing real could give: the states that are hard to meet. */
function mockTimeline(page: Page, commit: (partition: number, from: number, to: number) => unknown) {
  return page.route('**/api/v1/clusters/atelier/topics/orders/timeline*', async (route: Route) => {
    const group = new URL(route.request().url()).searchParams.get('group') ?? '';
    const to = Math.floor(Date.now() / 1000) * 1000;
    const from = to - 240 * 360_000;
    const items = [0, 1, 2, 3].map((partition) => ({
      partition,
      // Partition 1 was not read by Koncierge (-1 everywhere).
      produced: Array.from({ length: 240 }, (_, i) => (partition === 1 ? -1 : 40 + 30 * Math.sin(i / 9 + partition))),
      ...(group ? { commit: commit(partition, from, to) } : {}),
    }));
    await route.fulfill({ json: { at: to, live: true, from, to, step: 360, data_from: from, ...(group ? { group } : {}), items } });
  });
}

test('a partition not read, a group without position, a group before the range, a bracket open on the left', async ({ page }) => {
  await mockTimeline(page, (partition, from, to) => {
    if (partition === 2) return null;
    return partition === 3 ? { since: null, until: from - 3_600_000 } : { since: null, until: to - 3_600_000 };
  });
  const { group, strip } = await preview(page, '24h');
  await expect(strip.getByTestId('time-unread-1')).toContainText('non lue par Koncierge', { timeout: 30_000 });
  await expect(strip.getByTestId(`time-band-2-${group}`)).toHaveCount(0);
  await expect(strip.getByTestId('time-before-2')).toHaveCount(0);
  await expect(strip.getByTestId('time-before-3')).toBeVisible();
  await expect(strip.getByTestId('time-before')).toContainText(`${group} n’a rien validé depuis plus de 24 h`);
  // Open on the left: nothing remembered is older than the message at its commit.
  await expect(strip.getByTestId(`time-band-0-${group}`)).toHaveClass(/open/);
  await expect(strip.getByTestId(`time-band-0-${group}`)).toHaveAttribute('data-since', '');
});

test('a replayed view has no position of group, and the day of production is read at that date', async ({ page }) => {
  const at = Date.now() - 5 * 60_000;
  const { url, body } = await dayOfProduction(page, `at=${at}`);
  expect(url.searchParams.get('at')).toBe(String(at));
  expect(url.searchParams.has('group')).toBe(false);
  expect(body.items[0].commit).toBeUndefined();
  // The server does not date a group at a past date, even asked.
  const live = await page.request.get(`/api/v1/clusters/demo/topics/clickstream/timeline?range=24h&group=clickstream-agg&at=${at}`);
  expect((await live.json()).items[0].commit).toBeUndefined();
});

test('a click on the day writes the date without reading; « Lire » reads at that date', async ({ page }) => {
  test.setTimeout(90_000); // the end of the replay of `demo`, if the test runs first on a server just started
  // `demo` replays 15 minutes in 30 s from the start of the server: until it is over the last tenth of the hour holds no data.
  await scenario(page);
  const asked = readings(page);
  await open(page);
  const { x, y } = await onDay(page, 0.995);
  await page.mouse.click(x, y);
  await expect(page).toHaveURL(/from=\d+/);
  const said = Number(new URL(page.url()).searchParams.get('from'));
  expect(asked).toHaveLength(0);
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('messages-status')).toBeVisible();
  expect(Number(asked[0].get('from'))).toBe(said);
  // The date is in the form, to the second (the browser leaves out the seconds of a field when they are 00).
  await piece(page, 'what').click();
  const typed = page.getByTestId('messages-from');
  await expect(typed).toHaveValue(/T\d\d:\d\d(:\d\d(\.\d+)?)?$/);
  expect(Math.abs(new Date(await typed.inputValue()).getTime() - said)).toBeLessThan(1000);
});

test('a click on the curve of a partition writes the partition and the date', async ({ page }) => {
  await scenario(page);
  const asked = readings(page);
  await open(page);
  await piece(page, 'partitions').click();
  await page.getByTestId('messages-part-2').hover();
  const big = page.getByTestId('messages-part-pointed').locator('svg.big');
  const box = (await big.boundingBox())!;
  await big.click({ position: { x: box.width * 0.995, y: box.height / 2 } });
  await expect(page).toHaveURL(/from=\d+/);
  await expect(page).toHaveURL(/partition=2(&|$)/);
  expect(asked).toHaveLength(0);
});

test('a click where the data do not reach writes nothing', async ({ page }) => {
  await open(page);
  const { box, y } = await onDay(page, 0);
  await page.mouse.click(box.x + 20, y);
  await expect(page).not.toHaveURL(/from=/);
});

test('1,200 partitions on a day open in under 3 s: one cell each, no curve for each', async ({ page }) => {
  // From the opening of the tab to the partitions on screen.
  const t0 = Date.now();
  await open(page, '', 'timeline', 'wide.events');
  await piece(page, 'partitions').click();
  const grid = page.getByTestId('messages-parts-grid');
  await expect(grid.getByTestId('messages-part-1199')).toBeAttached();
  const opened = Date.now() - t0;
  console.log(`1,200 partitions on 24 h: opened in ${opened} ms`);
  expect(opened).toBeLessThan(3000);
  await expect(grid.locator('[data-testid^="messages-part-"]')).toHaveCount(1200);
  expect(await grid.locator('svg').count()).toBe(0);
});

test('the date written by a click is the scale of the day read where the pointer is', async ({ page }) => {
  test.setTimeout(90_000); // the end of the replay of `demo`, if the test runs first on a server just started
  await scenario(page);
  const { body } = await dayOfProduction(page);
  const { box, y } = await onDay(page, 0.995);
  const x = box.x + box.width * 0.995;
  await page.mouse.click(x, y);
  await expect(page).toHaveURL(/from=\d+/);
  const read = Number(new URL(page.url()).searchParams.get('from'));
  const want = body.from + ((x - box.x) / box.width) * body.items[0].produced.length * body.step * 1000;
  expect(Math.abs(read - want)).toBeLessThanOrEqual(body.step * 1000);
});
