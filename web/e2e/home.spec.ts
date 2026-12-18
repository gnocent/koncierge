import { test, expect, type Page, type Route } from '@playwright/test';
import { after, during, issue, login, scenario, tile } from './helpers';
import { prefs, timeline } from './frame-helpers';
import { brokerTab, openBroker } from './physique-helpers';

const day = 86_400_000;

const bandEnd = async (page: Page) => Number(await page.locator('.track').getAttribute('aria-valuemax'));
const spanOf = async (page: Page) => (await bandEnd(page)) - Number(await page.locator('.track').getAttribute('aria-valuemin'));
const sliceWidth = (page: Page) => page.locator('svg.band').evaluate((svg) => svg.getBoundingClientRect().width / (svg as SVGSVGElement).viewBox.baseVal.width);
const degradedWidth = async (page: Page) => (await page.locator('svg.band rect[fill="var(--warn)"]').count()) * (await sliceWidth(page));

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('a lost machine is one line, and is seen from far away on the map', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${during(s)}`);
  await expect(issue(page, 'machine_lost')).toHaveCount(1);
  await expect(issue(page, 'machine_lost')).toContainText('Machine kafka-b perdue');
  await expect(issue(page, 'machine_lost')).toContainText('125 partitions touchées');
  await expect(page.getByTestId('verdict')).toHaveAttribute('data-tone', 'severe');
  await expect(page.getByTestId('verdict')).toContainText('1 problème à traiter');
  await expect(page.getByTestId('map-machine-kafka-b')).toHaveAttribute('data-lost', 'true');
  await expect(page.getByTestId('map-machine-kafka-b')).toContainText('machine perdue');
  for (const id of [5, 6, 7, 8]) {
    await expect(tile(page, id)).toHaveAttribute('data-lost', 'true');
    await expect(tile(page, id)).toContainText('hors ligne');
  }
  await expect(tile(page, 1)).toHaveAttribute('data-lost', 'false');
});

test('a click lights the machine and dims the rest, a second click or Esc returns', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${during(s)}`);
  await issue(page, 'machine_lost').click();
  await expect(page).toHaveURL(/focus=machine_lost(%3A|:)kafka-b/);
  await expect(tile(page, 5)).toHaveAttribute('data-lit', 'true');
  await expect(page.getByTestId('map-rack-dc-a')).toHaveClass(/dim/);
  // The rack of the problem takes the room.
  await expect
    .poll(async () => {
      const [a, b] = await Promise.all(['map-rack-dc-a', 'map-rack-dc-b'].map((id) => page.getByTestId(id).evaluate((e) => e.getBoundingClientRect().width)));
      return b / a;
    })
    .toBeGreaterThan(1.8);
  // Unfolded on its topics.
  await expect(page.getByTestId('issues-panel')).toContainText('__consumer_offsets');
  await expect(page.getByTestId('issues-panel')).toContainText('50 partitions');

  await issue(page, 'machine_lost').click();
  await expect(page).not.toHaveURL(/focus=/);
  await expect(tile(page, 5)).toHaveAttribute('data-lit', 'false');
  await expect(page.getByTestId('map-rack-dc-a')).not.toHaveClass(/dim/);

  await issue(page, 'machine_lost').click();
  await expect(page).toHaveURL(/focus=/);
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/focus=/);
});

test('in a rack of several machines, the problem of one takes the width', async ({ page }) => {
  const lost = { id: 'machine_lost:kafka-b2', kind: 'machine_lost', severity: 'severe', subject: 'kafka-b2', focus: { machine: 'kafka-b2', brokers: [17, 18, 19, 20] }, counts: { brokers: 4 }, total: 0 };
  await page.route('**/api/v1/clusters/large/issues*', async (route: Route) => {
    const res = await route.fetch();
    await route.fulfill({ response: res, json: { ...(await res.json()), items: [lost] } });
  });
  await page.goto('/c/large?focus=machine_lost:kafka-b2');
  await expect(tile(page, 17)).toHaveAttribute('data-lit', 'true');
  await expect(page.getByTestId('map-machine-kafka-b1')).toHaveClass(/dim/);
  await expect(page.getByTestId('map-rack-dc-a')).toHaveClass(/dim/);
  const [zoomed, other] = await Promise.all(['map-machine-kafka-b2', 'map-machine-kafka-a2'].map((id) => page.getByTestId(id).evaluate((e) => e.getBoundingClientRect().width)));
  expect(zoomed).toBeGreaterThan(1.5 * other);
});

test('an issue about a topic lights the brokers that hold it, from the issue alone', async ({ page }) => {
  const topics: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/topics/')) topics.push(r.url());
  });
  await page.goto('/c/demo');
  await issue(page, 'exposed_machine').click();
  for (const id of [1, 2, 3]) await expect(tile(page, id)).toHaveAttribute('data-lit', 'true');
  await expect(tile(page, 4)).toHaveAttribute('data-dim', 'true');
  await expect(page.getByTestId('map-rack-dc-b')).toHaveClass(/dim/);
  expect(topics).toEqual([]);
});

test('a lost broker is never "nothing severe"', async ({ page }) => {
  const lost = { id: 'broker_lost:5', kind: 'broker_lost', severity: 'severe', subject: '5', focus: { machine: 'kafka-b', brokers: [5] }, counts: { partitions: 12 }, total: 3 };
  await page.route('**/api/v1/clusters/demo/issues*', async (route: Route) => {
    const res = await route.fetch();
    const body = await res.json();
    await route.fulfill({ response: res, json: { ...body, items: [{ ...lost, since: body.at - 600_000 }] } });
  });
  await page.goto('/c/demo');
  await expect(page.getByTestId('verdict')).toHaveAttribute('data-tone', 'severe');
  await expect(page.getByTestId('verdict')).not.toContainText('Rien à traiter');
  await expect(issue(page, 'broker_lost')).toContainText('depuis 10 min');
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
  await expect(page.locator('[data-testid^="map-broker-"]')).toHaveCount(24);
  await expect(page.getByTestId('out-2')).toHaveText('7');
  await expect(page.locator('[data-testid^="out-"]')).toHaveCount(1);
  expect(await tile(page, 2).evaluate((e) => e.getBoundingClientRect().width)).toBeLessThan(165);
  // Stripes as well as a colour.
  const image = await page.locator('[data-testid="map-broker-2"] .seg.out').evaluate((e) => getComputedStyle(e).backgroundImage);
  expect(image).toContain('repeating-linear-gradient');
});

test('a dated permalink reopens the same view', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${during(s)}&focus=machine_lost:kafka-b`);
  await expect(issue(page, 'machine_lost')).toHaveAttribute('aria-expanded', 'true');
  await expect(tile(page, 5)).toHaveAttribute('data-lit', 'true');
  await timeline(page);
  const date = await page.locator('.timeband strong').textContent();
  await page.reload();
  await expect(issue(page, 'machine_lost')).toHaveAttribute('aria-expanded', 'true');
  await expect(tile(page, 5)).toHaveAttribute('data-lit', 'true');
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
  await page.getByTestId('sim-machine-kafka-a').click();
  await expect(page).toHaveURL(/sim=machine(%3A|:)kafka-a/);
  const banner = page.getByTestId('sim-banner');
  await expect(banner).toContainText('rien n’est modifié sur le cluster');
  await expect(banner).toContainText('Si la machine kafka-a tombe');
  for (const id of [1, 2, 3, 4]) await expect(tile(page, id)).toHaveAttribute('data-sim-lost', 'true');
  await expect(tile(page, 5)).toHaveAttribute('data-sim-lost', 'false');
  // The topics hit stand above the list of the problems, which stays visible below them.
  await expect(page.getByTestId('issues-panel')).toBeVisible();
  await expect(page.getByTestId('sim-panel')).toContainText('hot-events');
  const simBox = await page.getByTestId('sim-panel').boundingBox();
  const issuesBox = await page.getByTestId('issues-panel').boundingBox();
  expect(simBox!.y).toBeLessThan(issuesBox!.y);

  const exposure = await (await page.request.get('/api/v1/clusters/demo/exposure?scope=machine&name=kafka-a')).json();
  await expect(page.getByTestId('sim-offline')).toContainText(String(exposure.offline));
  await expect(page.getByTestId('sim-topic')).toHaveCount(exposure.topics.length);

  // A permalink: the same simulation after a reload.
  await page.reload();
  await expect(tile(page, 1)).toHaveAttribute('data-sim-lost', 'true');

  await page.getByTestId('sim-exit').click();
  await expect(banner).toHaveCount(0);
  await expect(page).not.toHaveURL(/sim=/);
  await expect(page.getByTestId('issues-panel')).toBeVisible();
  await expect(tile(page, 1)).toHaveAttribute('data-sim-lost', 'false');
  expect(writes).toEqual([]);
});

test('the zoom goes down to the broker, keeps the date and draws the replicas on a canvas', async ({ page }) => {
  const s = await scenario(page);
  const at = during(s);
  await page.goto(`/c/demo?at=${at}`);
  await page.getByTestId('map-rack-dc-a').getByRole('link', { name: 'dc-a' }).click();
  await expect(page).toHaveURL(new RegExp(`/c/demo/rack/dc-a\\?at=${at}`));
  await expect(page.getByTestId('map-rack-dc-b')).toHaveCount(0);
  await page.getByTestId('map-machine-kafka-a').getByRole('link', { name: 'kafka-a', exact: true }).click();
  await expect(page).toHaveURL(new RegExp(`/c/demo/m/kafka-a\\?at=${at}`));
  await expect(page.getByRole('heading', { level: 1 })).toContainText('Machine kafka-a');
  // A click on a blade opens its card in the column; « Ouvrir » leads to the screen of the broker, on the same date.
  await openBroker(page, 1);
  await expect(page).toHaveURL(new RegExp(`/c/demo/b/1\\?at=${at}`));
  await expect(page.getByRole('heading', { level: 1 })).toContainText('Broker 1');
  await timeline(page);
  await expect(page.locator('.timeband strong')).not.toHaveText('Maintenant');
  // The card opens on the summary; the canvas of the replicas lives in the pane Réplicas, and the date stays.
  await brokerTab(page, 'replicas');
  await expect(page).toHaveURL(new RegExp(`/c/demo/b/1\\?.*at=${at}`));

  const detail = await (await page.request.get(`/api/v1/clusters/demo/brokers/1?at=${at}`)).json();
  const canvas = page.getByTestId('replica-canvas');
  await expect(canvas).toHaveAttribute('data-tiles', String(detail.replicas));
  await expect(canvas).toHaveAttribute('data-mode', 'topic');
  // The canvas is drawn on the next frame, after its size is known.
  const painted = () =>
    canvas.evaluate((c: HTMLCanvasElement) => {
      const d = c.getContext('2d')?.getImageData(0, 0, c.width, c.height).data ?? [];
      let n = 0;
      for (let i = 3; i < d.length; i += 4) if (d[i] > 0) n++;
      return n;
    });
  await expect.poll(painted).toBeGreaterThan(1000);

  // A tile tells what it is under the pointer: the first block is the
  // biggest one, its first tile a little under its label. The pointer moves
  // once the zoom transition is over: it would land on its overlay otherwise.
  await page.waitForFunction(() => !document.documentElement.dataset.nav);
  const box = await canvas.boundingBox();
  await page.mouse.move((box?.x ?? 0) + 6, (box?.y ?? 0) + 24);
  await expect(page.getByTestId('replica-tip')).toContainText(/Partition \d+/);
  await expect(page.getByTestId('replica-tip')).toContainText(/leader|suiveur|hors ISR/);

  // The way back up.
  await page.getByRole('navigation', { name: 'Position dans la hiérarchie' }).getByRole('link', { name: /Zoom arrière/ }).click();
  await expect(page).toHaveURL(new RegExp(`/c/demo/m/kafka-a\\?at=${at}`));
});

test('beyond 2,000 replicas the tiles are grouped by family and stay fluid', async ({ page }) => {
  const response = page.waitForResponse(/brokers\/1$/);
  await page.goto('/c/large/b/1?tab=replicas');
  await response;
  const canvas = page.getByTestId('replica-canvas');
  await expect(canvas).toHaveAttribute('data-mode', 'family', { timeout: 15_000 });
  const tiles = Number(await canvas.getAttribute('data-tiles'));
  expect(tiles).toBeGreaterThan(2000);
  expect(Number(await canvas.getAttribute('data-blocks'))).toBeLessThan(60);
  const box = await canvas.boundingBox();
  const elapsed = await page.evaluate(async () => {
    const t0 = performance.now();
    for (let i = 0; i < 20; i++) await new Promise((r) => requestAnimationFrame(r));
    return performance.now() - t0;
  });
  expect(elapsed).toBeLessThan(1500);
  // The canvas stands under the bars of the topics since P2, near the foot or under it: its top is brought to the middle of the
  // window, clear of the header and of the foot, before it is pointed at.
  await page.evaluate((y) => window.scrollBy(0, y - 300), box?.y ?? 0);
  const at = await canvas.boundingBox();
  await page.mouse.move((at?.x ?? 0) + 8, (at?.y ?? 0) + 24);
  await expect(page.getByTestId('replica-tip')).toContainText(/Partition \d+/);
});

test('flat topic names on a big broker end in one block of the others', async ({ page }) => {
  const items = Array.from({ length: 25_000 }, (_, i) => ({ topic: `flat-${i}`, family: `flat-${i}`, partition: 0, role: 'follower' }));
  await page.route(/brokers\/1$/, async (route) => route.fulfill({ json: { ...(await (await route.fetch()).json()), items } }));
  await page.goto('/c/large/b/1?tab=replicas');
  const canvas = page.getByTestId('replica-canvas');
  await expect(canvas).toHaveAttribute('data-tiles', '25000', { timeout: 15_000 });
  await expect(canvas).toHaveAttribute('data-blocks', '200');
  await expect.poll(() => canvas.evaluate((c: HTMLCanvasElement) => c.height)).toBeGreaterThan(150);
  expect(await canvas.evaluate((c: HTMLCanvasElement) => c.height)).toBeLessThan(10_000);
});

test('play replays the interval without piling up history, with one pulse per change', async ({ page }) => {
  test.setTimeout(90_000);
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${s.back + 60_000}`);
  await timeline(page);
  await expect(tile(page, 5)).toHaveAttribute('data-lost', 'false');
  const history = await page.evaluate(() => history.length);
  const play = page.getByTestId('play');
  const seenAt = new Set<string>();
  await play.click();
  await expect(play).toHaveAttribute('data-state', 'playing');
  // The date moves in the address, and the lost machine comes back on screen.
  await expect(tile(page, 5)).toHaveAttribute('data-lost', 'true', { timeout: 40_000 });
  seenAt.add(new URL(page.url()).searchParams.get('at') ?? '');
  await expect.poll(() => new URL(page.url()).searchParams.get('at')).not.toBe([...seenAt][0]);
  // A change of figures pulses the tile, once.
  await page.waitForFunction(() => document.querySelector('[data-testid^="map-broker-"].pulse-a, [data-testid^="map-broker-"].pulse-b'), null, { timeout: 40_000 });

  await play.click();
  await expect(play).toHaveAttribute('data-state', 'paused');
  const paused = page.url();
  await page.waitForTimeout(1500);
  expect(page.url()).toBe(paused);
  await play.click();
  await expect(play).toHaveAttribute('data-state', 'playing');

  await expect(play).toHaveAttribute('data-state', 'stopped', { timeout: 40_000 });
  await expect(tile(page, 5)).toHaveAttribute('data-lost', 'false');
  expect(await page.evaluate(() => history.length)).toBe(history);
  expect(new URL(page.url()).searchParams.get('at')).toBe(String(s.back + 60_000));
});

test('around a clicked issue, the replay shows the machine fall and return, the band following', async ({ page }) => {
  test.setTimeout(60_000);
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${during(s)}&win=1h&focus=machine_lost:kafka-b`);
  await timeline(page);
  await expect(issue(page, 'machine_lost')).toContainText('depuis 1 min');
  const track = page.locator('.track');
  const bounds = await track.evaluate((e) => [Number(e.getAttribute('aria-valuemin')), Number(e.getAttribute('aria-valuemax'))]);
  await page.getByTestId('play').click();
  await expect(page.getByTestId('play')).toHaveAttribute('data-state', 'playing');
  // Before the incident: the machine is there, the date is before the loss.
  await expect(tile(page, 5)).toHaveAttribute('data-lost', 'false', { timeout: 5000 });
  expect(Number(new URL(page.url()).searchParams.get('at'))).toBeLessThan(s.lost);
  const left = await page.locator('.cursor').evaluate((e) => (e as HTMLElement).style.left);
  // It falls, then it returns.
  await expect(tile(page, 5)).toHaveAttribute('data-lost', 'true', { timeout: 10_000 });
  await expect(tile(page, 5)).toHaveAttribute('data-lost', 'false', { timeout: 20_000 });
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
  await expect(issue(page, 'machine_lost')).toBeVisible();
  const seg = page.locator('[data-testid="map-broker-1"] .seg').first();
  expect(await seg.evaluate((e) => getComputedStyle(e).transitionDuration)).toBe('0s');
  // A reading that changes the map, and a change of filter: nothing runs.
  await page.getByRole('button', { name: '5 min ›' }).click();
  await page.getByRole('button', { name: '5 min ›' }).click();
  await expect(tile(page, 5)).toHaveAttribute('data-lost', 'false', { timeout: 10_000 });
  expect(await page.evaluate(() => document.getAnimations().filter((a) => a.playState === 'running').length)).toBe(0);
});

test('when the machine is back the view is calm', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${after(s)}`);
  await expect(page.getByTestId('verdict')).toHaveAttribute('data-tone', 'calm');
  await expect(page.getByTestId('verdict')).toContainText('Rien à traiter');
  await expect(issue(page, 'machine_lost')).toHaveCount(0);
  await expect(issue(page, 'replicas_out_of_isr')).toHaveCount(0);
  await expect(page.getByTestId('map-machine-kafka-b')).toHaveAttribute('data-lost', 'false');
  for (const id of [5, 6, 7, 8]) await expect(tile(page, id)).toHaveAttribute('data-lost', 'false');
});

test('when nothing is wrong the panel reassures', async ({ page }) => {
  await page.route('**/api/v1/clusters/demo/issues*', async (route: Route) => {
    const res = await route.fetch();
    await route.fulfill({ response: res, json: { ...(await res.json()), items: [] } });
  });
  await page.goto('/c/demo');
  await expect(page.getByTestId('verdict')).toContainText('Tout va bien');
  await expect(page.getByTestId('all-good')).toContainText('130 partitions, toutes en ISR complet');
  await expect(page.getByTestId('all-good')).toContainText('Aucun topic exposé');
});

test('a map of 36 brokers holds in 1280 px without a horizontal scrollbar', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto('/c/large');
  await expect(page.locator('[data-testid^="map-broker-"]')).toHaveCount(36);
  await expect(page.locator('[data-testid^="map-machine-"]')).toHaveCount(9);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  // Readable: the tiles keep a real width.
  const width = await tile(page, 36).evaluate((e) => e.getBoundingClientRect().width);
  expect(width).toBeGreaterThan(90);
  // Everything is above the fold.
  const bottom = await tile(page, 36).evaluate((e) => e.getBoundingClientRect().bottom);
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
  await expect(page.locator('[data-testid^="map-broker-"]')).toHaveCount(12);
  await expect(page.locator('[data-testid^="map-rack-"]')).toHaveCount(1);
  await expect(page.locator('[data-testid^="map-rack-"] > header')).toHaveCount(0);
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
  await expect(page.getByTestId('cluster-map')).toBeVisible();
  await expect.poll(() => calls, { timeout: 14_000, intervals: [500] }).toBeGreaterThanOrEqual(2);

  await page.goto(`/c/demo?at=${during(s)}`);
  await expect(issue(page, 'machine_lost')).toBeVisible();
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
  await expect(page.getByTestId('replica-canvas')).toBeVisible();
  await page.waitForTimeout(2000);
  expect(calls).toBe(1);
  // The impact is read by the pane Redémarrages (it is not drawn on Réplicas): opened, it reads once, and the broker is not read again.
  expect(impact).toBe(0);
  await brokerTab(page, 'restarts');
  await expect(page.getByTestId('broker-impact')).toBeVisible();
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
  await expect(page.getByTestId('cluster-map')).toBeVisible({ timeout: 8000 });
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
  await expect(issue(page, 'machine_lost')).toContainText('Machine kafka-b perdue');
  await prefs(page).lang('en');
  await expect(issue(page, 'machine_lost')).toContainText('Machine kafka-b lost');
  await expect(page.getByTestId('verdict')).toContainText('1 issue to handle');
  await prefs(page).lang('fr');
  await expect(issue(page, 'machine_lost')).toContainText('Machine kafka-b perdue');
});
