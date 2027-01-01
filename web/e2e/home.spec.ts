import { test, expect, type Page, type Route } from '@playwright/test';
import { after, during, issue, login, scenario, tile } from './helpers';
import { prefs, timeline } from './frame-helpers';
import { brokerTab, problems } from './physique-helpers';

const day = 86_400_000;

const bandEnd = async (page: Page) => Number(await page.locator('.track').getAttribute('aria-valuemax'));
const spanOf = async (page: Page) => (await bandEnd(page)) - Number(await page.locator('.track').getAttribute('aria-valuemin'));
const sliceWidth = (page: Page) => page.locator('svg.band').evaluate((svg) => svg.getBoundingClientRect().width / (svg as SVGSVGElement).viewBox.baseVal.width);
const degradedWidth = async (page: Page) => (await page.locator('svg.band rect[fill="var(--warn)"]').count()) * (await sliceWidth(page));

test.beforeEach(async ({ page }) => {
  await login(page);
});

// The board of the map: one tile per broker; the class that dims or greys it is on the group around the tile.
const firstBroker = (page: Page, id: number) => page.getByTestId(`board-broker-${id}`);
const firstRound = (page: Page, id: number) => firstBroker(page, id).locator('..');
const firstOn = (page: Page, machine: string) => page.locator(`[data-testid^="board-broker-"][data-machine="${machine}"]`).locator('..');

test('a lost machine is one line, and is seen from far away on the map', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${during(s)}`);
  const verdict = page.getByTestId('summary-band-verdict');
  await expect(verdict).toHaveAttribute('data-niveau', 'bad');
  await expect(verdict).toContainText('Brokers 5, 6, 7 et 8 absents');
  await expect(verdict).toContainText('125 partitions');
  await expect(page.getByTestId('board-elsewhere')).toContainText('1 à traiter');
  await problems(page, 'machine_lost');
  await expect(issue(page, 'machine_lost')).toHaveCount(1);
  await expect(issue(page, 'machine_lost')).toContainText('Machine kafka-b perdue');
  // Its figures, said once the line is taken.
  await issue(page, 'machine_lost').click();
  await expect(page.getByTestId('issues-panel')).toContainText('125 partitions touchées');
  for (const id of [5, 6, 7, 8]) {
    await expect(firstBroker(page, id)).toHaveAttribute('data-lost', 'true');
    await expect(firstBroker(page, id)).toHaveAttribute('data-machine', 'kafka-b');
    await expect(firstBroker(page, id)).toContainText('absent');
  }
  await expect(firstBroker(page, 1)).toHaveAttribute('data-lost', 'false');
});

test('a click lights the machine and dims the rest, a second click or Esc returns', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${during(s)}`);
  await problems(page, 'machine_lost');
  await issue(page, 'machine_lost').click();
  await expect(page).toHaveURL(/focus=machine_lost(%3A|:)kafka-b/);
  await expect(firstRound(page, 5)).not.toHaveClass(/unlit/);
  await expect(firstRound(page, 1)).toHaveClass(/unlit/);
  // Unfolded on its topics.
  await expect(page.getByTestId('issues-panel')).toContainText('__consumer_offsets');
  await expect(page.getByTestId('issues-panel')).toContainText('50 partitions');

  await issue(page, 'machine_lost').click();
  await expect(page).not.toHaveURL(/focus=/);
  await expect(firstRound(page, 1)).not.toHaveClass(/unlit/);

  await issue(page, 'machine_lost').click();
  await expect(page).toHaveURL(/focus=/);
  await expect(firstRound(page, 1)).toHaveClass(/unlit/);
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/focus=/);
  await expect(firstRound(page, 1)).not.toHaveClass(/unlit/);
});

test('in a rack of several machines, the problem of one leaves only its brokers lit', async ({ page }) => {
  const lost = { id: 'machine_lost:kafka-b2', kind: 'machine_lost', severity: 'severe', subject: 'kafka-b2', focus: { machine: 'kafka-b2', brokers: [17, 18, 19, 20] }, counts: { brokers: 4 }, total: 0 };
  await page.route('**/api/v1/clusters/large/issues*', async (route: Route) => {
    const res = await route.fetch();
    await route.fulfill({ response: res, json: { ...(await res.json()), items: [lost] } });
  });
  await page.goto('/c/large?focus=machine_lost:kafka-b2');
  for (const id of [17, 18, 19, 20]) await expect(firstRound(page, id)).not.toHaveClass(/unlit/);
  // The other machine of its rack and those of the other racks are dimmed alike.
  for (const machine of ['kafka-b1', 'kafka-a2']) {
    await expect(firstOn(page, machine).first()).toHaveClass(/unlit/);
    expect(await firstOn(page, machine).evaluateAll((all) => all.every((e) => e.classList.contains('unlit')))).toBe(true);
  }
});

test('an issue about a topic lights the brokers that hold it, from the issue alone', async ({ page }) => {
  const topics: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/topics/')) topics.push(r.url());
  });
  await page.goto('/c/demo');
  await problems(page, 'exposed_machine');
  await issue(page, 'exposed_machine').click();
  await expect(firstRound(page, 4)).toHaveClass(/unlit/);
  for (const id of [1, 2, 3]) await expect(firstRound(page, id)).not.toHaveClass(/unlit/);
  for (const id of [5, 6, 7, 8]) await expect(firstRound(page, id)).toHaveClass(/unlit/);
  expect(topics).toEqual([]);
});

test('a lost broker is never "nothing severe"', async ({ page }) => {
  const lost = { id: 'broker_lost:5', kind: 'broker_lost', severity: 'severe', subject: '5', focus: { machine: 'kafka-b', brokers: [5] }, counts: { partitions: 12 }, total: 3 };
  await page.route('**/api/v1/clusters/demo/issues*', async (route: Route) => {
    const res = await route.fetch();
    const body = await res.json();
    await route.fulfill({ response: res, json: { ...body, items: [{ ...lost, since: body.at - 600_000 }] } });
  });
  // The verdict of the map reads the brokers: the map says the same broker lost as the issue.
  await page.route('**/api/v1/clusters/demo/map*', async (route: Route) => {
    const res = await route.fetch();
    const map = await res.json();
    for (const d of map.racks) for (const m of d.machines) for (const b of m.brokers) if (b.id === 5) b.lost = true;
    await route.fulfill({ response: res, json: map });
  });
  await page.goto('/c/demo');
  const verdict = page.getByTestId('summary-band-verdict');
  await expect(verdict).toHaveAttribute('data-niveau', 'bad');
  await expect(verdict).toContainText('Broker 5 absent');
  await expect(verdict).not.toContainText('Réparti');
  await problems(page, 'broker_lost');
  await issue(page, 'broker_lost').click();
  await expect(page.getByTestId('issues-panel')).toContainText(/depuis \d{2}:\d{2}/);
});

test('out of ISR shows on small tiles, a healthy tile stays silent', async ({ page }) => {
  await page.route('**/api/v1/clusters/demo/map*', async (route: Route) => {
    const res = await route.fetch();
    const map = await res.json();
    // Twenty-four brokers: the compact tiles of a big cluster.
    let next = 100;
    for (const d of map.racks) for (const m of d.machines) m.brokers = [...m.brokers, ...m.brokers.map((b: object) => ({ ...b, id: next++ }))];
    map.racks[0].machines[0].brokers[1].out_of_isr = 7;
    await route.fulfill({ response: res, json: map });
  });
  await page.goto('/c/demo');
  await expect(page.locator('[data-testid^="board-broker-"]')).toHaveCount(24);
  await expect(page.locator('[data-testid^="board-broker-"] .frame.red')).toHaveCount(1);
  await expect(firstBroker(page, 2).locator('.frame')).toHaveClass(/red/);
  expect(await firstBroker(page, 2).evaluate((e) => e.getBoundingClientRect().width)).toBeLessThan(165);
  // Words as well as a colour.
  await firstBroker(page, 2).hover();
  await expect(page.getByTestId('readout')).toContainText('7 réplicas en retard');
});

test('a dated permalink reopens the same view', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${during(s)}&focus=machine_lost:kafka-b`);
  await expect(issue(page, 'machine_lost')).toHaveAttribute('aria-expanded', 'true');
  await expect(firstRound(page, 1)).toHaveClass(/unlit/);
  await expect(firstRound(page, 5)).not.toHaveClass(/unlit/);
  await timeline(page);
  const date = await page.locator('.timeband strong').textContent();
  await page.reload();
  await expect(issue(page, 'machine_lost')).toHaveAttribute('aria-expanded', 'true');
  await expect(firstRound(page, 1)).toHaveClass(/unlit/);
  await expect(firstRound(page, 5)).not.toHaveClass(/unlit/);
  await timeline(page);
  await expect(page.locator('.timeband strong')).toHaveText(date ?? '');
  await expect(page.locator('.timeband strong')).not.toHaveText('Maintenant');
});

test('a simulation greys what it loses, writes nothing and leaves cleanly', async ({ page }) => {
  const writes: string[] = [];
  page.on('request', (r) => {
    if (r.method() !== 'GET') writes.push(`${r.method()} ${r.url()}`);
  });
  await page.goto('/c/demo');
  await page.getByTestId('board-machine-kafka-a').click();
  await page.getByTestId('board-simulate').click();
  await expect(page).toHaveURL(/sim=machine(%3A|:)kafka-a/);
  const verdict = page.getByTestId('sim-verdict');
  await expect(verdict).toContainText('simulation : le cluster n’a pas bougé');
  await expect(verdict).toContainText('Sans kafka-a');
  for (const id of [1, 2, 3, 4]) await expect(firstRound(page, id)).toHaveClass(/stopped/);
  await expect(firstRound(page, 5)).not.toHaveClass(/stopped/);
  await expect(page.getByTestId('sim-panel')).toContainText('hot-events');

  const exposure = await (await page.request.get('/api/v1/clusters/demo/exposure?scope=machine&name=kafka-a')).json();
  await expect(page.getByTestId('sim-offline')).toContainText(`${exposure.offline_added} partition`);
  await expect(page.getByTestId('sim-topic')).toHaveCount(Math.min(5, exposure.topics.length));

  // A permalink: the same simulation after a reload.
  await page.reload();
  await expect(firstRound(page, 1)).toHaveClass(/stopped/);

  await page.getByTestId('sim-exit').click();
  await expect(page.getByTestId('sim-verdict')).toHaveCount(0);
  await expect(page.getByTestId('sim-panel')).toHaveCount(0);
  await expect(page).not.toHaveURL(/sim=/);
  await expect(firstRound(page, 1)).not.toHaveClass(/stopped/);
  await problems(page);
  expect(writes).toEqual([]);
});

test('the zoom goes down to the broker, keeps the date and draws its replicas', async ({ page }) => {
  const s = await scenario(page);
  const at = during(s);
  await page.goto(`/c/demo?at=${at}`);
  await page.getByTestId('board-rack-pick-dc-a').click();
  await page.getByTestId('board-open').click();
  await expect(page).toHaveURL(new RegExp(`/c/demo/rack/dc-a\\?at=${at}`));
  await expect(page.getByTestId('board-rack-dc-b')).toHaveCount(0);
  await page.getByTestId('board-machine-kafka-a').click();
  await page.getByTestId('board-open').click();
  await expect(page).toHaveURL(new RegExp(`/c/demo/m/kafka-a\\?at=${at}`));
  await expect(page.getByRole('heading', { level: 1 })).toContainText('kafka-a');
  await firstBroker(page, 1).click();
  await page.getByTestId('board-open').click();
  await expect(page).toHaveURL(new RegExp(`/c/demo/b/1\\?at=${at}`));
  await expect(page.getByRole('heading', { level: 1 })).toContainText('Broker 1');
  await timeline(page);
  await expect(page.locator('.timeband strong')).not.toHaveText('Maintenant');
  // The replicas live in their own tab, and the date stays.
  await brokerTab(page, 'replicas');
  await expect(page).toHaveURL(new RegExp(`/c/demo/b/1\\?.*at=${at}`));

  const detail = await (await page.request.get(`/api/v1/clusters/demo/brokers/1?at=${at}`)).json();
  const card = page.getByTestId('broker-replicas-card');
  await expect(card).toContainText(String(detail.replicas));
  // A tile tells what it is under the pointer.
  await card.getByRole('button', { name: /p\d+/ }).first().hover();
  await expect(page.getByRole('tooltip')).toContainText(/p\d+/);
  await expect(page.getByRole('tooltip')).toContainText(/leader|copie|hors ISR/);

  // The way back up.
  await page.getByRole('navigation', { name: 'Position dans la hiérarchie' }).getByRole('link', { name: /Zoom arrière/ }).click();
  await expect(page).toHaveURL(new RegExp(`/c/demo/m/kafka-a\\?at=${at}`));
});

test('beyond 2,000 replicas the tiles are grouped by family and stay fluid', async ({ page }) => {
  await page.goto('/c/large/b/1?tab=replicas');
  const card = page.getByTestId('broker-replicas-card');
  const detail = await (await page.request.get('/api/v1/clusters/large/brokers/1?items=false')).json();
  expect(detail.replicas).toBeGreaterThan(2000);
  // One row per family, a square standing for one replica or several: said on the drawing.
  await expect(card).toContainText(/un carré\s: \d+ réplicas|un carré par réplica/, { timeout: 15_000 });
  await expect(card).toContainText('Famille');
  const families = card.getByRole('button', { name: /,/ });
  expect(await families.count()).toBeGreaterThan(1);
  expect(await families.count()).toBeLessThan(60);
  const elapsed = await page.evaluate(async () => {
    const t0 = performance.now();
    for (let i = 0; i < 20; i++) await new Promise((r) => requestAnimationFrame(r));
    return performance.now() - t0;
  });
  expect(elapsed).toBeLessThan(1500);
});

// The second half of the file: the map is now drawn by `board`, and the replicas of a broker are a drawing, not a canvas.
const secondTile = (page: Page, id: number) => page.getByTestId(`board-broker-${id}`);
const secondVerdict = (page: Page) => page.getByTestId('summary-band-verdict');

test('flat topic names on a big broker end in one block of the others', async ({ page }) => {
  const topics = Array.from({ length: 25_000 }, (_, i) => ({ topic: `flat-${i}`, family: `flat-${i}`, min_isr: 1, replicas: [{ id: 0, role: 'follower', leader: 2, others: [2, 3], left: 2, size: 1024 }] }));
  await page.route(/brokers\/1\/replicas(\?|$)/, async (route) => {
    const { advice: _a, whole: _w, ...real } = await (await route.fetch()).json();
    const summary = { ...real.summary, replicas: 25_000, topics: 25_000, leaders: 0, copies: 25_000, late: 0, moving: 0, bytes: 25_000 * 1024, bytes_unknown: 0, stays: 25_000, closed: 0, offline: 0, closed_now: 0, offline_now: 0 };
    await route.fulfill({ json: { ...real, state: 'up', summary, topics } });
  });
  await page.goto('/c/large/b/1?tab=replicas');
  const card = page.getByTestId('broker-replicas-card');
  const families = card.getByRole('button', { name: /^flat-\d+, / });
  await expect(families.first()).toBeVisible({ timeout: 15_000 });
  const named = await families.count();
  expect(named).toBeLessThanOrEqual(10);
  // The others are one row, and they are all counted.
  await expect(card).toContainText(new RegExp(`${String(25_000 - named).replace(/(\d{3})$/, '\\s$1')} autres familles`));
  const height = (await card.boundingBox())!.height;
  expect(height).toBeGreaterThan(150);
  expect(height).toBeLessThan(10_000);
});

test('play replays the interval without piling up history, with one pulse per change', async ({ page }) => {
  test.setTimeout(90_000);
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${s.back + 60_000}`);
  await timeline(page);
  await expect(secondTile(page, 5)).toHaveAttribute('data-lost', 'false');
  const history = await page.evaluate(() => history.length);
  const play = page.getByTestId('play');
  const seenAt = new Set<string>();
  await play.click();
  await expect(play).toHaveAttribute('data-state', 'playing');
  // The date moves in the address, and the lost machine comes back on screen.
  await expect(secondTile(page, 5)).toHaveAttribute('data-lost', 'true', { timeout: 40_000 });
  seenAt.add(new URL(page.url()).searchParams.get('at') ?? '');
  await expect.poll(() => new URL(page.url()).searchParams.get('at')).not.toBe([...seenAt][0]);
  // A change of figures pulses the tile, once.
  await page.waitForFunction(() => document.querySelector('[data-testid^="board-broker-"].pulse-a, [data-testid^="board-broker-"].pulse-b'), null, { timeout: 40_000 });

  await play.click();
  await expect(play).toHaveAttribute('data-state', 'paused');
  const paused = page.url();
  await page.waitForTimeout(1500);
  expect(page.url()).toBe(paused);
  await play.click();
  await expect(play).toHaveAttribute('data-state', 'playing');

  await expect(play).toHaveAttribute('data-state', 'stopped', { timeout: 40_000 });
  await expect(secondTile(page, 5)).toHaveAttribute('data-lost', 'false');
  expect(await page.evaluate(() => history.length)).toBe(history);
  expect(new URL(page.url()).searchParams.get('at')).toBe(String(s.back + 60_000));
});

test('around a clicked issue, the replay shows the machine fall and return, the band following', async ({ page }) => {
  test.setTimeout(60_000);
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${during(s)}&win=1h&focus=machine_lost:kafka-b`);
  await timeline(page);
  await expect(page.getByTestId('issue-since')).toContainText(/depuis \d{2}:\d{2}/);
  const track = page.locator('.track');
  const bounds = await track.evaluate((e) => [Number(e.getAttribute('aria-valuemin')), Number(e.getAttribute('aria-valuemax'))]);
  await page.getByTestId('play').click();
  await expect(page.getByTestId('play')).toHaveAttribute('data-state', 'playing');
  // Before the incident: the machine is there, the date is before the loss.
  await expect(secondTile(page, 5)).toHaveAttribute('data-lost', 'false', { timeout: 5000 });
  expect(Number(new URL(page.url()).searchParams.get('at'))).toBeLessThan(s.lost);
  const left = await page.locator('.cursor').evaluate((e) => (e as HTMLElement).style.left);
  // It falls, then it returns.
  await expect(secondTile(page, 5)).toHaveAttribute('data-lost', 'true', { timeout: 10_000 });
  await expect(secondTile(page, 5)).toHaveAttribute('data-lost', 'false', { timeout: 20_000 });
  // The cursor has moved on a band that stayed in place.
  expect(await page.locator('.cursor').evaluate((e) => (e as HTMLElement).style.left)).not.toBe(left);
  expect(await track.evaluate((e) => [Number(e.getAttribute('aria-valuemin')), Number(e.getAttribute('aria-valuemax'))])).toEqual(bounds);
  await expect(page.getByTestId('play')).toHaveAttribute('data-state', 'stopped', { timeout: 20_000 });
  expect(Number(new URL(page.url()).searchParams.get('at'))).toBeGreaterThan(s.healed);
});

test('the band zooms: the window is in the address, 24 h by default', async ({ page }) => {
  await page.goto('/c/demo');
  await timeline(page);
  await expect(page.getByTestId('win-24h')).toHaveAttribute('aria-pressed', 'true');
  expect(await spanOf(page)).toBe(day);
  await page.getByTestId('win-1h').click();
  await expect(page).toHaveURL(/win=1h/);
  await expect.poll(() => spanOf(page)).toBe(3_600_000);
  // Live, it ends at now; hours and minutes on the labels.
  expect(Date.now() - (await bandEnd(page))).toBeLessThan(60_000);
  await expect(page.locator('.ticks span').first()).toHaveText(/^\d\d:\d\d$/);
  await page.reload();
  await timeline(page);
  await expect(page.getByTestId('win-1h')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('win-7d').click();
  await expect.poll(() => spanOf(page)).toBe(7 * day);
  await expect(page.locator('.ticks span').first()).toHaveText(/^\d\d\/\d\d$/);
});

test('from a date the window is centred on it, and comes along when the date leaves it', async ({ page }) => {
  const at = Date.now() - 3 * 3_600_000;
  await page.goto(`/c/demo?at=${at}&win=1h`);
  await timeline(page);
  await expect.poll(() => bandEnd(page)).toBe(at + 1_800_000);
  // Inside the window, the band does not move.
  await page.getByRole('button', { name: '‹ 5 min' }).click();
  await expect(page).toHaveURL(new RegExp(`at=${at - 300_000}`));
  expect(await bandEnd(page)).toBe(at + 1_800_000);
  // Out of it, it follows.
  await page.getByRole('button', { name: '« 1 h' }).click();
  await expect.poll(() => bandEnd(page)).toBe(at - 300_000 - 3_600_000 + 1_800_000);
  expect(await spanOf(page)).toBe(3_600_000);
});

test('a 5-minute incident is clear at 1 h and 6 h, the cursor aims at the minute', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${during(s)}&win=1h`);
  await timeline(page);
  await expect.poll(() => degradedWidth(page)).toBeGreaterThan(80);
  const slice = await sliceWidth(page);
  expect(slice).toBeGreaterThanOrEqual(6);
  expect(slice).toBeLessThanOrEqual(8);

  // Two clicks a sixtieth of the band apart give exactly one minute. The band
  // ends on a multiple of 10 s: 5 s further, no click falls on a half-minute,
  // where the rounding can go either way.
  const box = await page.locator('.track').boundingBox();
  const x = (box?.x ?? 0) + (box?.width ?? 0) * (0.3 + 5 / 3600);
  const y = (box?.y ?? 0) + 6;
  const dateAfterClick = async (px: number) => {
    await page.mouse.click(px, y);
    await expect.poll(() => new URL(page.url()).searchParams.get('at')).not.toBe(before);
    before = new URL(page.url()).searchParams.get('at');
    return Number(before);
  };
  let before = new URL(page.url()).searchParams.get('at');
  const first = await dateAfterClick(x);
  const second = await dateAfterClick(x + (box?.width ?? 0) / 60);
  expect(first % 60_000).toBe(0);
  expect(second - first).toBe(60_000);

  await page.goto(`/c/demo?at=${during(s)}&win=6h`);
  await timeline(page);
  await expect.poll(() => degradedWidth(page)).toBeGreaterThan(14);
});

test('prefers-reduced-motion cuts the animations', async ({ page }) => {
  const s = await scenario(page);
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto(`/c/demo?at=${during(s)}`);
  await timeline(page);
  await problems(page, 'machine_lost');
  await expect(issue(page, 'machine_lost')).toBeVisible();
  expect(await secondTile(page, 1).evaluate((e) => [e, ...e.querySelectorAll('*')].map((x) => getComputedStyle(x).transitionDuration).filter((d) => d !== '0s'))).toEqual([]);
  // A reading that changes the map, and a change of filter: nothing runs.
  await page.getByRole('button', { name: '5 min ›' }).click();
  await page.getByRole('button', { name: '5 min ›' }).click();
  await expect(secondTile(page, 5)).toHaveAttribute('data-lost', 'false', { timeout: 10_000 });
  expect(await page.evaluate(() => document.getAnimations().filter((a) => a.playState === 'running').length)).toBe(0);
});

test('when the machine is back the view is calm', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${after(s)}`);
  // Nothing severe is left; a broker may still stand out by its leaders, which is watched, not treated.
  await expect(secondVerdict(page)).toHaveAttribute('data-niveau', /^(ok|warn)$/);
  for (const id of [5, 6, 7, 8]) await expect(secondTile(page, id)).toHaveAttribute('data-lost', 'false');
  await expect(page.getByTestId('board-rack-dc-b').locator('rect.machine')).toHaveCount(1);
  await expect(page.getByTestId('board-rack-dc-b').locator('rect.machine.lost')).toHaveCount(0);
  await problems(page);
  await expect(page.getByTestId('issues-panel').locator('h4')).toContainText('0 à traiter');
  await expect(issue(page, 'machine_lost')).toHaveCount(0);
  await expect(issue(page, 'replicas_out_of_isr')).toHaveCount(0);
});

test('when nothing is wrong the panel reassures', async ({ page }) => {
  await page.route('**/api/v1/clusters/demo/issues*', async (route: Route) => {
    const res = await route.fetch();
    await route.fulfill({ response: res, json: { ...(await res.json()), items: [], operations: [] } });
  });
  // No broker stands out from its neighbours either.
  await page.route('**/api/v1/clusters/demo/brokers/lot*', async (route: Route) => {
    const res = await route.fetch();
    const lot = await res.json();
    for (const b of lot.brokers ?? []) for (const cell of Object.values(b.cells ?? {}) as Record<string, unknown>[]) Object.assign(cell, { uneven: false, out: undefined });
    await route.fulfill({ response: res, json: lot });
  });
  await page.goto('/c/demo');
  await expect(secondVerdict(page)).toHaveAttribute('data-niveau', 'ok');
  await expect(secondVerdict(page)).toContainText('La charge est répartie');
  await expect(secondVerdict(page)).toContainText('12 brokers en ligne, rien ne manque');
  await expect(page.getByTestId('summary-topics')).toContainText('130 partitions, toutes à jour');
  await expect(page.getByTestId('side-todo')).toContainText('Rien. Aucun broker ne se détache, aucune copie ne manque.');
  // Nothing waits elsewhere.
  await expect(page.getByTestId('board-elsewhere')).toHaveCount(0);
});

test('a map of 36 brokers holds in 1280 px without a horizontal scrollbar', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/c/large');
  await expect(page.locator('[data-testid^="board-broker-"]')).toHaveCount(36);
  await expect(page.locator('[data-testid^="board-machine-"]')).toHaveCount(9);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  // Readable: the tiles stay wide enough to write their values (56 px, the drawing's own threshold).
  const width = await secondTile(page, 36).evaluate((e) => e.getBoundingClientRect().width);
  expect(width).toBeGreaterThanOrEqual(56);
  // Everything is above the fold.
  const bottom = await secondTile(page, 36).evaluate((e) => e.getBoundingClientRect().bottom);
  expect(bottom).toBeLessThanOrEqual(800);
});

test('a cluster without racks is one column, without an empty name', async ({ page }) => {
  await page.route('**/api/v1/clusters/demo/map*', async (route: Route) => {
    const res = await route.fetch();
    const map = await res.json();
    const machines = map.racks.flatMap((d: { machines: unknown[] }) => d.machines);
    await route.fulfill({ response: res, json: { ...map, racks: [{ name: '', lost: false, machines }] } });
  });
  await page.goto('/c/demo');
  await expect(page.locator('[data-testid^="board-broker-"]')).toHaveCount(12);
  const racks = page.locator('g[data-testid^="board-rack-"]');
  await expect(racks).toHaveCount(1);
  // No head of a rack: no name, and nothing to pick.
  await expect(page.locator('[data-testid^="board-rack-pick-"]')).toHaveCount(0);
  await expect(racks).not.toContainText(/rack/i);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});

test('live refreshes every 10 s, a past date is read once', async ({ page }) => {
  test.setTimeout(60_000);
  const s = await scenario(page);
  let calls = 0;
  page.on('request', (r) => {
    if (r.url().includes('/clusters/demo/map')) calls++;
  });
  await page.goto('/c/demo');
  await expect(page.getByTestId('board-plan')).toBeVisible();
  await expect.poll(() => calls, { timeout: 14_000, intervals: [500] }).toBeGreaterThanOrEqual(2);

  await page.goto(`/c/demo?at=${during(s)}`);
  await expect(secondTile(page, 5)).toHaveAttribute('data-lost', 'true');
  calls = 0;
  await page.waitForTimeout(11_000);
  expect(calls).toBe(0);
});

test('the broker page reads once at a past date', async ({ page }) => {
  const s = await scenario(page);
  // The page of the broker itself, and the impact that has its own route since v31: each is read once.
  let calls = 0;
  let impact = 0;
  page.on('request', (r) => {
    if (/\/clusters\/demo\/brokers\/1(\?|$)/.test(r.url())) calls++;
    if (/\/clusters\/demo\/brokers\/1\/impact/.test(r.url())) impact++;
  });
  await page.goto(`/c/demo/b/1?tab=replicas&at=${during(s)}`);
  await expect(page.getByTestId('broker-replicas-card').getByRole('button', { name: /^__consumer_offsets/ }).first()).toBeVisible();
  await page.waitForTimeout(2000);
  expect(calls).toBe(1);
  // The impact is read by the pane Redémarrages (it is not drawn on Réplicas): opened, it reads once, and the broker is not read again.
  expect(impact).toBe(0);
  await brokerTab(page, 'restarts');
  await expect(page.getByTestId('broker-restarts-card')).toBeVisible();
  await page.waitForTimeout(2000);
  expect(calls).toBe(1);
  expect(impact).toBe(1);
});

test('without a first reading the screen says so and tries again', async ({ page }) => {
  let blocked = true;
  await page.route(/\/api\/v1\/clusters\/demo\/(issues|map)/, async (route: Route) => {
    if (blocked) await route.fulfill({ status: 503, json: { error: 'no reading of this cluster yet', code: 'no_reading' } });
    else await route.continue();
  });
  await page.goto('/c/demo');
  await expect(page.getByTestId('first-reading')).toContainText('Première lecture en cours');
  blocked = false;
  await expect(page.getByTestId('board-plan')).toBeVisible({ timeout: 8000 });
});

test('a date before the first reading says so, in place of an empty map', async ({ page }) => {
  await page.goto(`/c/demo?at=${Date.now() - 3 * day}`);
  await expect(page.getByTestId('no-data')).toContainText('Aucune lecture à cette date');
});

test('over 15 days nothing is hatched before the first capture', async ({ page }) => {
  await page.goto('/c/demo?win=15d');
  await timeline(page);
  await expect.poll(() => spanOf(page)).toBe(15 * day);
  // Only the slices of the replay carry a health.
  await expect.poll(() => page.locator('svg.band rect[fill="transparent"]').count()).toBeGreaterThan(100);
  await expect(page.locator('svg.band rect[fill="url(#hatch)"]')).toHaveCount(0);
  expect(await page.locator('.ticks span').count()).toBeGreaterThanOrEqual(14);
});

test('a slice that could not be read is hatched, a slice without history is not', async ({ page }) => {
  const slice = (from: number, more: object) => ({ from, to: from + 3_600_000, unknown: false, events: 0, severe: 0, ...more });
  await page.route('**/api/v1/clusters/demo/timeline*', async (route: Route) => {
    await route.fulfill({
      json: {
        items: [
          slice(1, { unknown: true, no_history: true, status: '' }),
          slice(2, { unknown: true, status: '' }),
          slice(3, { status: 'green' }),
          slice(4, { status: 'yellow', events: 3 }),
          slice(5, { status: 'red', events: 1, severe: 1 }),
        ],
      },
    });
  });
  await page.goto('/c/demo');
  await timeline(page);
  await expect(page.locator('svg.band rect[fill="url(#hatch)"]')).toHaveCount(1);
  await expect(page.locator('svg.band rect[fill="var(--ok)"]')).toHaveCount(1);
  await expect(page.locator('svg.band rect[fill="var(--warn)"]')).toHaveCount(1);
  await expect(page.locator('svg.band rect[fill="var(--bad)"]')).toHaveCount(2); // the slice and its severe event
});

test('the words come in both languages', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${during(s)}`);
  await problems(page, 'machine_lost');
  const summary = page.getByTestId('issues-panel').locator('h4');
  await expect(issue(page, 'machine_lost')).toContainText('Machine kafka-b perdue');
  await expect(summary).toContainText('1 à traiter');
  await prefs(page).lang('en');
  await expect(issue(page, 'machine_lost')).toContainText('Machine kafka-b lost');
  await expect(summary).toContainText('1 to handle');
  await prefs(page).lang('fr');
  await expect(issue(page, 'machine_lost')).toContainText('Machine kafka-b perdue');
});
