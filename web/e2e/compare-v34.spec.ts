import { test, expect } from '@playwright/test';
import { compareState, type CompareFacts } from '../src/lib/physique/compare-state';
import { compareRacks, figuresOf, type BrokerFigure } from '../src/lib/physique/compare';
import type { TopologyDiff } from '../src/lib/api';
import { login, scenario } from './helpers';
import { openMenu, todo } from './frame-helpers';

// v34 P6: the before / after. The pure parts first (w3, w5); the page follows.
const say = (key: string, params: Record<string, string | number> = {}, n?: number) => `${key}${n === undefined ? '' : `#${n}`}${Object.keys(params).length ? JSON.stringify(params) : ''}`;
const facts = (over: Partial<CompareFacts> = {}): CompareFacts => ({ order: false, noCapture: false, empty: false, left: [], offline: 0, underMin: 0, ...over });

test.describe('the state of the comparison, outside the browser', () => {
  test('dates the wrong way round, then no capture: mute, one piece of advice each', () => {
    const o = compareState(facts({ order: true, empty: true }), say);
    expect([o.niveau, o.texte, o.conseils?.map((c) => c.texteTestid)]).toEqual(['mute', 'compare.state.order', ['compare-advice-order']]);
    const n = compareState(facts({ noCapture: true }), say);
    expect([n.niveau, n.texte]).toEqual(['mute', 'compare.state.noCapture']);
  });
  test('nothing changed is ok and says how to widen', () => {
    const s = compareState(facts({ empty: true }), say);
    expect(s.niveau).toBe('ok');
    expect(s.conseils?.map((c) => c.texteTestid)).toEqual(['compare-advice-same', undefined]);
  });
  test('a broker gone is bad: named with its rack, its partitions offline and under min in the sentence and the advice', () => {
    const s = compareState(facts({ left: [{ id: 9, rack: 'dc-c', replicas: 622, leaders: 212 }], offline: 3, underMin: 17 }), say);
    expect(s.niveau).toBe('bad');
    expect(s.texte).toContain('compare.state.leftOffline#1');
    expect(s.conseils?.map((c) => c.texteTestid)).toEqual(['compare-advice-left-9', 'compare-advice-undermin']);
  });
  test('more than three brokers gone: three named, the others counted', () => {
    const left = [1, 2, 3, 4, 5].map((id) => ({ id, replicas: 1, leaders: 0 }));
    const s = compareState(facts({ left }), say);
    expect(s.conseils?.length).toBe(4);
    expect(s.conseils?.[3].texte).toContain('compare.advice.leftMore#2');
  });
  test('a mute source wins over the rest: mute, the brokers named, no "nothing changed"', () => {
    const s = compareState(facts({ empty: true, mute: { ids: [7, 8], at: '21:05' } }), say);
    expect(s.niveau).toBe('mute');
    expect(s.conseils?.map((c) => c.texteTestid)).toEqual(['compare-advice-mute', 'compare-advice-mute-brokers', 'compare-advice-same', undefined]);
  });
  test('changes without a broker gone: ok, and says so', () => {
    const s = compareState(facts(), say);
    expect([s.niveau, s.texte]).toEqual(['ok', 'compare.state.changed']);
    expect(s.conseils?.[0].texteTestid).toBe('compare-advice-none-left');
  });
});

test.describe('the state of the comparison, on the page', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  test('two dates the wrong way round, nothing changed, a machine lost', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo/compare?from=${s.healed}&to=${s.lost}`);
    await expect((await todo(page)).getByTestId('compare-advice-order')).toBeVisible();
    await page.goto(`/c/demo/compare?from=${s.healed + 500}&to=${s.healed + 1_000}`);
    await expect((await todo(page)).getByTestId('compare-advice-same')).toBeVisible();
    await page.goto(`/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 20_000}`);
    await expect((await todo(page)).locator('[data-testid^="compare-advice-left-"]').first()).toBeVisible();
  });
  test('the blocks of the dates set the first date back from the second, the free date follows, the way back is there', async ({ page }) => {
    const s = await scenario(page);
    const to = s.healed + 5_000;
    await page.goto(`/c/demo/compare?from=${to - 3_600_000}&to=${to}`);
    await expect(page.getByTestId('compare-before-1h')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('compare-before-6h').click();
    await expect(page).toHaveURL(new RegExp(`from=${to - 6 * 3_600_000}`));
    await expect(page.getByTestId('compare-before-6h')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('compare-from')).not.toHaveValue('');
    await expect(page.getByTestId('compare-back-racks')).toBeVisible();
    await expect(page.getByTestId('compare-back-events')).toHaveAttribute('href', /\/c\/demo\/events/);
    await page.getByTestId('compare-after-now').click();
    await expect(page).not.toHaveURL(/to=/);
  });
});

test.describe('the drawing of the comparison, on the page', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  test('by rack by default: every broker of the racks, the one gone said in words; the moves are the other view', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 20_000}`);
    const racks = page.getByTestId('compare-by-rack');
    await expect(racks).toBeVisible();
    await expect(racks.locator('[data-testid^="compare-broker-"]').first()).toBeVisible();
    await expect(racks.getByText('parti', { exact: true }).first()).toBeVisible();
    await expect(page.getByTestId('compare-view-racks')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('compare-view-flux').click();
    await expect(page).toHaveURL(/view=flux/);
    await expect(page.getByTestId('compare-by-rack')).toHaveCount(0);
    await expect(page.getByTestId('compare-moves')).toBeVisible();
    await expect(page.getByTestId('compare-flow').or(page.getByTestId('compare-moves-none'))).toBeVisible();
    // The table of the partitions is the last view.
    await page.getByTestId('compare-view-table').click();
    await expect(page.getByTestId('compare-partitions').or(page.getByTestId('compare-partitions-none'))).toBeVisible();
    await expect(page.getByTestId('compare-moves')).toHaveCount(0);
  });
});

test.describe('the sheet and the bar of the comparison, on the page', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  test('a click on a broker opens its sheet at both dates, a second click closes it; the play action is the primary one of the bar', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 20_000}`);
    const first = page.getByTestId('compare-by-rack').locator('[data-testid^="compare-broker-"]').first();
    await first.click();
    await expect(page.getByTestId('compare-sheet')).toBeVisible();
    await expect(page.getByTestId('compare-sheet-replicas')).toContainText('→');
    await expect(page).toHaveURL(/open=b\d+/);
    await page.getByTestId('compare-sheet-close').click();
    await expect(page.getByTestId('compare-sheet')).toHaveCount(0);
    await expect(page.getByTestId('compare-play')).toHaveAttribute('href', /play_from=\d+&play_to=\d+|play_to=\d+&play_from=\d+/);
  });
});

test.describe('the comparison by rack, outside the browser', () => {
  const fig = (id: number, rack: string, replicas: number, leaders: number): BrokerFigure => ({ id, rack, host: `h${id}`, replicas, leaders });
  const list = { total: 0 };
  const diff = {
    brokers_joined: list, brokers_left: { total: 1 }, topics_created: list, topics_deleted: list, topic_configs: list, topic_partitions: list, partitions: list, groups_created: list, groups_deleted: list, group_states: list,
    leaders: 0, isrs: 0, replicas: 0,
    moves: [{ from: 1, to: 3, count: 5 }, { from: 2, to: 3, count: 2 }, { from: -1, to: 4, count: 1 }, { from: 2, to: -1, count: 3 }],
    losses: [{ id: 2, host: 'h2', rack: 'b', replicas: 10, leaders: 4, offline: 1, under_min: 2, lost: { total: 0 } }],
  } as unknown as TopologyDiff;
  const before = [fig(1, 'a', 10, 3), fig(2, 'b', 10, 4), fig(3, 'b', 8, 2)];
  const after = [fig(1, 'a', 5, 3), fig(3, 'b', 15, 2), fig(4, 'a', 1, 0)];

  test('racks and brokers in order; the figures at both dates, nothing at the date where a broker is absent', () => {
    const r = compareRacks(diff, before, after);
    expect(r.map((x) => [x.rack, x.brokers.map((b) => b.id)])).toEqual([['a', [1, 4]], ['b', [2, 3]]]);
    expect(r[0].before).toEqual({ replicas: 10, leaders: 3 });
    expect(r[0].after).toEqual({ replicas: 6, leaders: 3 });
    expect(r[1].before).toEqual({ replicas: 18, leaders: 6 });
    expect(r[1].after).toEqual({ replicas: 15, leaders: 2 });
    const [b1, b4] = r[0].brokers;
    expect([b1.status, b4.status, b4.before]).toEqual(['both', 'joined', null]);
    expect(r[1].brokers[0].status).toBe('left');
    expect(r[1].brokers[0].after).toBeNull();
  });
  test('received and ceded come from the moves, a replica with no counterpart counted on its side; the loss from the losses', () => {
    const all = compareRacks(diff, before, after).flatMap((x) => x.brokers);
    const by = (id: number) => all.find((b) => b.id === id)!;
    expect([by(1).received, by(1).ceded]).toEqual([0, 5]);
    expect([by(2).received, by(2).ceded]).toEqual([0, 5]);
    expect([by(3).received, by(3).ceded]).toEqual([7, 0]);
    expect([by(4).received, by(4).ceded]).toEqual([1, 0]);
    expect(by(2).lost).toEqual({ replicas: 10, leaders: 4, offline: 1, underMin: 2 });
    expect(by(1).lost).toBeNull();
  });
  test('a broker lost in the map is not a figure: it is gone', () => {
    const map = { racks: [{ name: 'a', machines: [{ name: 'm', brokers: [{ id: 1, host: 'h', lost: false, replicas: 3, leaders: 1 }, { id: 2, host: 'h', lost: true, replicas: 9, leaders: 0 }] }] }] } as never;
    expect(figuresOf(map).map((b) => b.id)).toEqual([1]);
  });
});

test.describe('the awkward states of the comparison (w13)', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  test('a topic of 80 characters is cut in its list, not past the page', async ({ page }) => {
    const s = await scenario(page);
    const name = `t${'x'.repeat(78)}z`;
    await page.route('**/api/v1/clusters/demo/diff?*', async (route) => {
      const r = await route.fetch();
      const body = await r.json();
      body.topics_created = { total: 1, items: [name] };
      await route.fulfill({ response: r, json: body });
    });
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(`/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 20_000}`);
    const list = page.getByTestId('compare-topics');
    await expect(list).toContainText(name);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
    expect(await list.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  });
  test('a cluster whose broker falls silent: the source is said mute, the brokers named', async ({ page }) => {
    test.setTimeout(150_000);
    await expect
      .poll(
        async () => {
          const r = await page.request.get('/api/v1/clusters/mute/brokers');
          if (!r.ok()) return false;
          return !!((await r.json()).brokers as { id: number; stale_since?: number }[] | undefined)?.find((b) => b.id === 7)?.stale_since;
        },
        { timeout: 90_000, intervals: [1000] },
      )
      .toBe(true);
    // The default « before » (one hour back) precedes the first capture of `mute`, which starts with the server: « no capture » would win.
    // The date is the first capture, read from the summary of the clusters.
    const items = (await (await page.request.get('/api/v1/clusters')).json()).items as { id: string; history_from?: number }[];
    const first = items.find((c) => c.id === 'mute')?.history_from ?? 0;
    expect(first, 'first capture of mute').toBeGreaterThan(0);
    await page.goto(`/c/mute/compare?from=${first}`);
    await expect((await todo(page)).getByTestId('compare-advice-mute')).toBeVisible({ timeout: 30_000 });
    await expect((await todo(page)).getByTestId('compare-advice-mute-brokers')).toContainText('7');
  });
});

test.describe('criteria of the comparison (w15)', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  test('1440 x 900: the band and the drawing are in the first screen, the page holds in 1 350 px, 35 commands at most (the objects of the drawing do not count, rule 3 and 13)', async ({ page }) => {
    const s = await scenario(page);
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(`/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 20_000}`);
    await expect(page.getByTestId('compare-by-rack')).toBeVisible();
    const bottoms = await page.evaluate(() => ['compare-figures', 'compare-drawing'].map((id) => document.querySelector(`[data-testid="${id}"]`)!.getBoundingClientRect().bottom));
    expect(bottoms[0], 'bottom of the band').toBeLessThanOrEqual(900);
    expect(bottoms[1], 'bottom of the drawing').toBeLessThanOrEqual(900);
    expect(await page.evaluate(() => document.documentElement.scrollHeight), 'height of the page').toBeLessThanOrEqual(1350);
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('[data-testid="menu-band"], [data-testid="side-panel"], [data-testid="compare-by-rack"], [data-testid="compare-moves"]') && e.getBoundingClientRect().top < 900).length);
    expect(n, 'visible commands').toBeGreaterThan(0);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
  });
  test('no bare value: each figure of the band says what it counts', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 20_000}`);
    await expect(page.getByTestId('compare-figures')).toBeVisible();
    const bare = await page.getByTestId('compare-figures').locator('a.ind').evaluateAll((els) =>
      els.filter((e) => !/\p{L}/u.test((e.querySelector('.libelle')?.textContent ?? '').trim())).map((e) => e.getAttribute('data-testid')),
    );
    expect(bare).toEqual([]);
    expect(await page.getByTestId('compare-figures').locator('a.ind').count()).toBe(6);
  });
});

test('the menu of the sheet of the comparison is closed by default and holds its entries once opened', async ({ page }) => {
  await login(page);
  const s = await scenario(page);
  await page.goto(`/c/demo/compare?from=${s.lost - 40_000}&to=${s.lost + 5_000}&open=b1`);
  const sheet = page.getByTestId('compare-sheet');
  await expect(sheet).toBeVisible();
  await expect(sheet.locator('[role="menu"]')).toBeHidden();
  await expect(sheet.getByTestId('compare-sheet-moves')).toBeHidden();
  await openMenu(sheet);
  await expect(sheet.locator('[role="menu"]').getByTestId('compare-sheet-moves')).toBeVisible();
});
