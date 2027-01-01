import { test, expect, type Page, type Route } from '@playwright/test';
import { login } from './helpers';

// The home of the fleet on made answers (0.62): four, fourteen and forty clusters built from one of the server, one that is no longer read,
// one partly read, blocks that never come. What is counted here is what these answers say, not what the demo of the tests holds.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const isFleet = (u: URL) => u.pathname === '/api/v1/fleet';
const isBlocks = (u: URL) => u.pathname === '/api/v1/fleet/blocks';
const ENVIRONMENTS = ['production', 'preproduction', 'development'];
const id = (i: number) => `kafka-essai-${String(i + 1).padStart(2, '0')}`;
const blocks = (page: Page) => page.locator('[data-testid^="fleet-block-"]');
const racks = (letters: string) => ({ racks: [...letters].map((l, r) => ({ name: `dc-${l}`, hosts: [0, 1].map((h) => ({ name: `h${r}${h}`, brokers: [{ id: r * 2 + h + 1, online: true, disk: 20 + r * 5 }] })) })) });

/** The points of the cluster `i`: a severe one for the first three, then one to come for one in five, then the medium ones. */
function points(i: number): { id: string; kind: string; severity: string; class: string; total: number; items: object[] }[] {
  const line = (k: number, kind: string, severity: string, cls = 'problem') => ({ id: `${id(i)}-${k}`, kind, severity, class: cls, total: 2, items: [] });
  return [...(i < 3 ? [line(0, 'disk_saturation', 'severe', 'risk')] : []), ...(i % 5 === 0 ? [line(1, 'disk_saturation', 'warn', 'risk')] : []), ...(i % 4 ? [line(2, 'growing_lag', 'warn'), line(3, 'stopped_with_lag', 'warn')] : [])];
}

/** A fleet of `n` clusters read; `change` retouches one of them. */
async function fleetOf(page: Page, n: number, change: (c: Record<string, unknown>, i: number) => void = () => undefined) {
  await page.route(isFleet, async (route: Route) => {
    const res = await route.fetch();
    const body = await res.json();
    const model = body.items.find((c: { id: string }) => c.id === 'banc');
    body.items = Array.from({ length: n }, (_, i) => {
      const own = points(i);
      const c = { ...model, id: id(i), name: id(i), environment: ENVIRONMENTS[i % 3], state: 'ok', attention: own.length, level: { state: i < 3 ? 'bad' : own.length ? 'warn' : 'ok' }, summary: { produce: 1200 + i, read: 1100 + i } };
      change(c, i);
      return c;
    });
    body.environments = ENVIRONMENTS.map((environment, k) => ({ environment, clusters: body.items.filter((_: object, i: number) => i % 3 === k).length, severe: 0, unreadable: 0 }));
    const lines = body.items.flatMap((c: { id: string; name: string }, i: number) => points(i).map((p) => ({ ...p, cluster: c.id, cluster_name: c.name, level: p.class === 'risk' ? 'upcoming' : p.severity })));
    body.actions = { items: lines, total: lines.length };
    await route.fulfill({ response: res, json: body });
  });
  await page.route(isBlocks, async (route: Route) => {
    const ids = (new URL(route.request().url()).searchParams.get('ids') ?? '').split(',');
    const day = Array.from({ length: 48 }, (_, k) => 900 + 200 * Math.sin(k / 6));
    await route.fulfill({
      json: { blocks: ids.map((b) => ({ id: b, lines: points(Number(b.slice(-2)) - 1), operations: [], summary: {}, band: [], rates: { to: Date.now(), produced: day, read: day.map((v) => v * 0.9), produced_bytes: day.map((v) => Math.round(v * 1500)), read_bytes: day.map((v) => Math.round(v * 1350)) }, topology: racks('abc') })) },
    });
  });
}

const card = (page: Page, i: number) => page.getByTestId(`fleet-block-${id(i)}`);

/** What the drawing holds, once the blocks have come: the racks are drawn and the subject is written. */
async function held(page: Page, n: number) {
  await expect(blocks(page)).toHaveCount(n, { timeout: 60_000 });
  await expect(card(page, 1).locator('svg.tp rect.rack')).toHaveCount(3);
  await expect(card(page, 1).locator('.sj .su').first()).toContainText('disque');
  return page.getByTestId('fleet-card').evaluate((root) => {
    const box = root.querySelector('.park')!;
    const all = [...root.querySelectorAll<HTMLElement>('[data-testid^="fleet-block-"]')];
    return {
      cards: all.filter((e) => !e.classList.contains('t')).length,
      tiles: all.filter((e) => e.classList.contains('t')).length,
      scrolls: box.scrollHeight - box.clientHeight,
      page: document.documentElement.scrollHeight - innerHeight,
      // the ring: the first drawing of the middle row of a card, or of a tile
      rings: all.map((e) => e.querySelector('.mid > svg:first-child text, :scope > svg:first-of-type text')?.textContent ?? ''),
      // the numbers by gravity, beside the ring of a card, and the level of the cluster
      levels: all.filter((e) => e.querySelector('.lv')).map((e) => ({ id: e.dataset.testid!, bad: e.dataset.level === 'bad', act: !!e.querySelector('.lv .pt.bad'), sum: [...e.querySelectorAll('.lv b')].reduce((a, b) => a + Number(b.textContent), 0), ring: Number(e.querySelector('.mid > svg:first-child text')?.textContent ?? 0) })),
      // the letters of the racks of each card
      racks: all.filter((e) => e.querySelector('svg.tp')).map((e) => [...e.querySelectorAll('svg.tp rect.rack')].map((r) => r.parentElement!.querySelector('text')?.textContent ?? '').join('')),
      // a sentence, a name or a word cut, in a card or in a tile
      cut: all.flatMap((e) => [...e.querySelectorAll<HTMLElement>('.su span, .nm')]).filter((x) => x.scrollWidth > x.clientWidth + 1 || x.textContent!.includes('…')).map((x) => x.textContent),
    };
  });
}

for (const [width, height] of [[1440, 900], [1536, 864]]) {
  test(`fourteen clusters are fourteen whole cards at ${width} x ${height}: nothing scrolls, nothing is cut, each ring counts its points`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    await fleetOf(page, 14);
    await page.goto('/');
    const m = await held(page, 14);
    expect([m.cards, m.tiles]).toEqual([14, 0]);
    expect(m.scrolls, 'scroll of the cards').toBeLessThanOrEqual(1);
    expect(m.page, 'scroll of the page').toBeLessThanOrEqual(1);
    expect([...m.rings].sort()).toEqual(Array.from({ length: 14 }, (_, i) => (points(i).length ? String(points(i).length) : '')).sort());
    expect(m.cut, 'words cut').toEqual([]);
    // « à traiter » for the red ones and for them only, and the numbers beside the ring add up to it
    expect(m.levels).toHaveLength(14);
    for (const l of m.levels) expect([l.id, l.act, l.sum]).toEqual([l.id, l.bad, l.ring]);
    // no rack without its letter
    expect(m.racks).toEqual(Array(14).fill('abc'));
  });

  test(`forty clusters at ${width} x ${height}: the sickest are cards, the others tiles by environment, and nothing scrolls`, async ({ page }) => {
    await page.setViewportSize({ width, height });
    await fleetOf(page, 40);
    await page.goto('/');
    const m = await held(page, 40);
    expect(m.cards).toBeGreaterThanOrEqual(3);
    expect(m.cards + m.tiles).toBe(40);
    expect(m.scrolls, 'scroll of the drawing').toBeLessThanOrEqual(1);
    expect(m.page, 'scroll of the page').toBeLessThanOrEqual(1);
    expect(m.cut, 'words cut').toEqual([]);
    // the three red ones are cards, and each environment has its tiles
    for (const i of [0, 1, 2]) await expect(card(page, i)).not.toHaveClass(/(^|\s)t(\s|$)/);
    await expect(page.locator('[data-anchor="reste"]')).toHaveCount(3);
  });
}

test('curves that the server is still computing are asked for again after a second, not at the next reading', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await fleetOf(page, 4);
  // The first answer over 7 days has no curve yet, as when nobody has asked for them for hours.
  let asked = 0;
  await page.route(isBlocks, async (route: Route) => {
    const q = new URL(route.request().url()).searchParams;
    if (q.get('span') !== '7d' || asked++) return route.fallback();
    await route.fulfill({ json: { blocks: (q.get('ids') ?? '').split(',').map((b) => ({ id: b, lines: [], operations: [], summary: {}, band: [], rates_state: 'computing', topology: racks('abc') })) } });
  });
  // The time of the page is held: only what the test lets through passes.
  await page.clock.install();
  await page.goto('/');
  await held(page, 4);
  await page.clock.pauseAt(new Date(Date.now() + 60_000));
  await page.getByTestId('fleet-span-7d').click();
  const curve = card(page, 1).getByTestId('fleet-curve');
  await expect(card(page, 1).getByText('courbes en calcul')).toBeVisible();
  await expect(curve.locator('path.made')).toHaveCount(0);
  await page.clock.runFor(1_100);
  await expect(curve.locator('path.made').first()).toBeAttached();
  await expect(card(page, 1).getByText('courbes en calcul')).toHaveCount(0);
});

test('the pointer on a curve says the date, the two rates, the health and that the scale is of this cluster only; the curve is over its band', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await fleetOf(page, 4);
  await page.goto('/');
  await held(page, 4);
  const curve = card(page, 1).getByTestId('fleet-curve');
  await expect(curve.locator('path.made').first()).toBeAttached();
  const box = (await curve.boundingBox())!, band = (await card(page, 1).getByTestId('fleet-band').boundingBox())!;
  expect(box.x).toBeGreaterThanOrEqual(band.x - 1);
  expect(box.x + box.width).toBeLessThanOrEqual(band.x + band.width + 1);
  expect(band.y).toBeGreaterThanOrEqual(box.y + box.height - 1);
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  const said = page.getByTestId('readout');
  await expect(said).toBeVisible();
  await expect(said).toContainText(/\d{2}:\d{2}/);
  await expect(said).toContainText(/produits.*msg\/s/s);
  await expect(said).toContainText(/lus.*msg\/s/s);
  // The bytes are read on the line of the produced alone: none of the line of the read is borrowed.
  await expect(said).toContainText(/produits(?:(?!lus).)*?(≈|≥)\s[\d,\s\u00a0\u202f]+([KMG]i)?o\/s/s);
  await expect(said).toContainText(/lus.*(≈|≥)\s[\d,\s\u00a0\u202f]+([KMG]i)?o\/s/s);
  await expect(said).toContainText('échelle propre à ce cluster');
});

test('a slot without any message says no bound on its bytes, though the figures of the period are floors', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await fleetOf(page, 4);
  await page.route(isBlocks, async (route: Route) => {
    const ids = (new URL(route.request().url()).searchParams.get('ids') ?? '').split(',');
    const day = Array.from({ length: 48 }, () => 0);
    const bytes = Array.from({ length: 48 }, () => 0);
    await route.fulfill({
      json: { blocks: ids.map((b) => ({ id: b, lines: points(Number(b.slice(-2)) - 1), operations: [], summary: {}, band: [], rates: { to: Date.now(), produced: day, read: day, produced_bytes: bytes, read_bytes: bytes, produced_bytes_partial: true, read_bytes_partial: true }, topology: racks('abc') })) },
    });
  });
  await page.goto('/');
  await held(page, 4);
  const box = (await card(page, 1).getByTestId('fleet-curve').boundingBox())!;
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  const said = page.getByTestId('readout');
  await expect(said).toContainText(/produits\s*0\s*msg\/s/);
  await expect(said).toContainText(/produits\s*0\s*msg\/s\s*0\s*o\/s/);
  await expect(said).not.toContainText('≥');
});

test('over the curve of the cluster chosen, Escape closes the bubble first, then takes the choice back', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await fleetOf(page, 4);
  await page.goto('/');
  await held(page, 4);
  const box = (await card(page, 1).getByTestId('fleet-curve').boundingBox())!;
  const detail = page.getByTestId(`fleet-detail-${id(1)}`), said = page.getByTestId('readout');
  await page.mouse.click(box.x + box.width / 3, box.y + box.height / 2);
  await expect(detail).toBeVisible();
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await expect(said).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(said).toBeHidden();
  await expect(detail).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(detail).toHaveCount(0);
});

test('a broker says its disk under the pointer, and a click on it chooses the cluster', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await fleetOf(page, 14);
  await page.goto('/');
  await held(page, 14);
  const broker = card(page, 1).locator('svg.tp g').filter({ has: page.locator('title', { hasText: /^broker 1\s/ }) });
  const box = (await broker.boundingBox())!;
  const at: [number, number] = [box.x + box.width / 2, box.y + box.height / 2];
  expect(await page.evaluate(([x, y]) => document.elementFromPoint(x, y)?.closest('g')?.querySelector('title')?.textContent, at)).toMatch(/^broker 1\s:\sdisque à 20\s%$/);
  await page.mouse.click(...at);
  await expect(page.getByTestId(`fleet-detail-${id(1)}`)).toBeVisible();
});

test('an arrow that comes to the cluster already chosen moves the focus and does not enter it', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await fleetOf(page, 14);
  await page.goto(`/?cluster=${id(1)}`);
  await held(page, 14);
  await card(page, 0).getByRole('button').focus();
  await page.keyboard.press('ArrowRight');
  await expect(card(page, 1).getByRole('button')).toBeFocused();
  await expect(page.getByTestId(`fleet-detail-${id(1)}`)).toBeVisible();
  expect(new URL(page.url()).pathname).toBe('/');
});

test('a subject of several clusters unfolds on them, and each leads to where to act', async ({ page }) => {
  await fleetOf(page, 14);
  await page.goto('/');
  await held(page, 14);
  const watch = page.getByTestId('fleet-park-watch');
  const line = watch.getByRole('button', { name: /Retard croissant/ });
  const on = Array.from({ length: 14 }, (_, i) => i).filter((i) => points(i).some((p) => p.kind === 'growing_lag'));
  await expect(line).toContainText(`${on.length} clusters`);
  await expect(line).toHaveAttribute('aria-expanded', 'false');
  await line.click();
  await expect(line).toHaveAttribute('aria-expanded', 'true');
  await expect(watch.locator('.sous a')).toHaveCount(on.length);
  expect(await watch.locator('.sous a').evaluateAll((els) => els.map((e) => e.getAttribute('href')!.split(/[/?]/)[2]))).toEqual(on.map(id));
});

test('until the blocks come, a red cluster is not said to watch only: the card and the column count the same', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await fleetOf(page, 4);
  await page.route(isBlocks, (route) => route.abort());
  await page.goto(`/?cluster=${id(0)}`);
  await expect(blocks(page)).toHaveCount(4, { timeout: 60_000 });
  // the first cluster: a severe point, one to come, none to watch
  const numbers = (root: string) => page.locator(root).evaluate((e) => [...e.querySelectorAll('.pt')].map((p) => `${p.classList[1]} ${p.parentElement!.querySelector('b')?.textContent}`));
  expect(points(0).map((p) => p.severity)).toEqual(['severe', 'warn']);
  await expect(page.getByTestId(`fleet-detail-${id(0)}`)).toBeVisible();
  expect(await numbers(`[data-testid="fleet-block-${id(0)}"] .lv`)).toEqual(['bad 1', 'soon 1']);
  expect(await numbers(`[data-testid="fleet-detail-${id(0)}"] .state`)).toEqual(['bad 1', 'soon 1']);
  await expect(card(page, 0)).not.toContainText('Points pas lus');
});

test('a cluster no longer read keeps its last rates, pale and dated, and its ring has no number; one partly read says so', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await fleetOf(page, 4, (c, i) => {
    if (i === 0) Object.assign(c, { state: 'unreachable', attention: 0, level: { state: 'bad' }, summary: { produce: 60.7, read: 30 }, summary_at: Date.now() - 3_600_000, last_contact: Date.now() - 3_600_000 });
    if (i === 3) Object.assign(c, { partial: true });
  });
  await page.goto('/');
  await expect(blocks(page)).toHaveCount(4, { timeout: 60_000 });
  const lost = card(page, 0);
  await expect(lost).toHaveClass(/lost/);
  await expect(lost.locator('.vieux')).toContainText(/60,7\s+à \d{2}:\d{2}/);
  await expect(lost.locator('.vieux')).toContainText(/30\s+à \d{2}:\d{2}/);
  await expect(lost.locator('.mid > svg:first-child text')).toHaveCount(0);
  await expect(lost).toContainText(/Injoignable depuis/);
  await expect(card(page, 3)).toContainText('lu en partie');
});
