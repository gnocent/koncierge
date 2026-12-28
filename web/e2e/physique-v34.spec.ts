import { test, expect } from '@playwright/test';
import { after, during, issue, login, scenario } from './helpers';
import { showColumns, todo } from './frame-helpers';
import { bandSource, sumSeries } from '../src/lib/physique/bandSeries';
import { brokerState, homeState, versionsState, type Say } from '../src/lib/physique/state';

// The tile of a broker on the map.
const node = (page: import('@playwright/test').Page, id: number) => page.getByTestId(`board-broker-${id}`);

// v34 P z2: the state of the screens of the physical domain, and its advice, outside the browser (pure functions).
const say: Say = (key, params, n) => `${key}${n === undefined ? '' : `#${n}`}${params ? `|${Object.values(params).join(',')}` : ''}`;
const ids = (s: { conseils?: { texteTestid?: string }[] }) => s.conseils?.map((c) => c.texteTestid);

test.describe('the state of the home', () => {
  const calm = { past: false, empty: false, first: false, bad: 0, warn: 0, mute: [], brokers: 6 };
  test('nothing to say: ok, one line of advice; nothing collected: mute', () => {
    const s = homeState(calm, say);
    expect([s.niveau, ids(s)]).toEqual(['ok', ['phys-home-none']]);
    const e = homeState({ ...calm, empty: true }, say);
    expect([e.niveau, ids(e)]).toEqual(['mute', ['phys-home-empty']]);
  });
  test('the worst comes first: an old reading, silent brokers, then the problems; the verdict follows the problems', () => {
    const s = homeState({ ...calm, bad: 2, warn: 1, stale: { age: '4 min' }, mute: [3, 4, 5, 6] }, say);
    expect(s.niveau).toBe('bad');
    expect(ids(s)).toEqual(['phys-home-stale', 'phys-home-mute', 'phys-home-bad', 'phys-home-warn']);
    expect(s.conseils?.[1].texte).toContain('3, 4, 5 +1');
    expect(homeState({ ...calm, warn: 2 }, say).niveau).toBe('warn');
    expect(homeState({ ...calm, mute: [2] }, say).niveau).toBe('warn');
  });
  test('the agents that do not answer are said by a piece of advice of their own, and lift the verdict to « to watch »', () => {
    const s = homeState({ ...calm, agents: true }, say);
    expect([s.niveau, ids(s)]).toEqual(['warn', ['phys-home-agents']]);
    expect(ids(homeState({ ...calm, past: true, agents: true }, say))).toEqual(['phys-home-none']);
  });
  test('every broker silent: the source is mute; the first reading is only to watch', () => {
    expect(homeState({ ...calm, mute: [1, 2, 3, 4, 5, 6] }, say).niveau).toBe('mute');
    const first = homeState({ ...calm, first: true }, say);
    expect([first.niveau, ids(first)]).toEqual(['warn', ['phys-home-first']]);
  });
  test('on a past date the reading and the brokers say nothing; the problems of that date still do', () => {
    const s = homeState({ ...calm, past: true, bad: 1, stale: { age: '4 min' }, mute: [1, 2, 3, 4, 5, 6] }, say);
    expect([s.niveau, ids(s)]).toEqual(['bad', ['phys-home-bad']]);
  });
});

test.describe('the state of a broker', () => {
  const calm = { past: false, fenced: false, lost: false, level: { state: 'ok' as const } };
  // What is written when there is nothing to do is the server's (lib/objectAdvice.ts): the reading adds no line.
  test('nothing to say: ok', () => {
    const s = brokerState(calm, say);
    expect([s.niveau, ids(s)]).toEqual(['ok', []]);
  });
  test('each fact has the testid of its v33 banner', () => {
    const s = brokerState({ ...calm, level: { state: 'bad' }, fenced: true, stale: { at: '09:00' }, mute: { since: '09:00', age: '12 min' } }, say);
    expect([s.niveau, s.texte, ids(s)]).toEqual(['bad', 'phys.broker.state.fenced', ['broker-fenced', 'broker-stale', 'broker-mute-banner']]);
    expect(brokerState({ ...calm, level: { state: 'mute' }, mute: { since: '09:00' } }, say).niveau).toBe('mute');
    expect(brokerState({ ...calm, level: { state: 'warn' }, stale: { at: '09:00' } }, say).niveau).toBe('warn');
    // The level served decides, not the facts: a disk at 96 % (bad, no banner) is bad.
    expect(brokerState({ ...calm, level: { state: 'bad', cause: 'disk_full' } }, say).niveau).toBe('bad');
  });
  test('a lost broker is not said to be silent; on a past date neither is a silent one', () => {
    const lost = brokerState({ ...calm, level: { state: 'bad' }, lost: true, mute: { since: '09:00' }, stale: { at: '09:00' } }, say);
    expect([lost.niveau, lost.texte, ids(lost)]).toEqual(['bad', 'phys.broker.state.lost', ['broker-lost']]);
    expect(ids(brokerState({ ...calm, past: true, mute: { since: '09:00' } }, say))).toEqual([]);
  });
});

test.describe('the state of the versions', () => {
  const calm = { versions: 1, unread: 0, unreadable: false };
  test('one version: ok; nothing readable: mute with the v33 testid', () => {
    const s = versionsState(calm, say);
    expect([s.niveau, ids(s)]).toEqual(['ok', ['phys-versions-none']]);
    const u = versionsState({ ...calm, unreadable: true }, say);
    expect([u.niveau, ids(u)]).toEqual(['mute', ['versions-unreadable']]);
  });
  test('a mix and a partial reading are to watch; an old reading comes first and is mute', () => {
    const s = versionsState({ ...calm, versions: 2, mixedSince: '2 j', unread: 1 }, say);
    expect([s.niveau, ids(s)]).toEqual(['warn', ['versions-partial', 'phys-versions-mixed']]);
    const old = versionsState({ ...calm, versions: 2, stale: { at: '09:00', age: '3 h' } }, say);
    expect([old.niveau, ids(old)]).toEqual(['mute', ['versions-stale', 'phys-versions-mixed']]);
  });
});

// v34 P1 a4: the home is the map; the gestures keep the guards of v33 (closed(): a reader, a cluster closed to actions, a past date).
test.describe('the gestures of the home, in the browser', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('a cluster closed to actions: rebalance and elect are not offered, and the header says why', async ({ page }) => {
    await page.goto('/c/banc');
    await expect(page.getByTestId('board-plan')).toBeVisible();
    await expect(page.getByTestId('cluster-readonly')).toBeVisible();
    await expect(page.getByTestId('cluster-rebalance-action')).toHaveCount(0);
    await expect(page.getByTestId('cluster-leaders-action')).toHaveCount(0);
  });

  test('a past date: rebalance and elect are not offered, and the bar says that they wait for the present', async ({ page }) => {
    await page.goto('/c/atelier');
    await expect(page.getByTestId('cluster-rebalance-action')).toBeVisible();
    await expect(page.getByTestId('cluster-leaders-action')).toBeVisible();
    await expect(page.getByTestId('actions-past')).toHaveCount(0);
    await page.goto(`/c/atelier?at=${Date.now() - 60_000}`);
    await expect(page.getByTestId('actions-past')).toBeVisible();
    await expect(page.getByTestId('cluster-rebalance-action')).toHaveCount(0);
    await expect(page.getByTestId('cluster-leaders-action')).toHaveCount(0);
  });

  test('a plan of the assistant opens the form of the rebalance, filled, and leaves the address', async ({ page }) => {
    const body = { kind: 'placement.rebalance', within: { topics: ['orders'] } };
    await page.route('**/assistant/plans/*', (r) => r.fulfill({ json: { cluster: 'atelier', kind: 'placement.rebalance', body } }));
    await page.goto('/c/atelier?plan=r1');
    await expect(page.getByTestId('cluster-rebalance-action')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('action-panel')).toContainText('Rééquilibrer le cluster');
    await expect(page.getByTestId('scope-topics-count')).toBeVisible();
    await expect(page).not.toHaveURL(/plan=/);
  });
});

// v34 P1 a5b: the remedies stand under the problem chosen in the column; a long label and a procedure of the team break inside it (a measure of overflow, no delay).
test.describe('the remedies in the column of the problems', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(150_000);
    await login(page);
  });

  test('a long procedure of the team does not widen the column', async ({ page }) => {
    const long = 'Procedure-of-the-team-with-a-very-long-label-that-has-no-space-to-break-at-all-'.repeat(2);
    await page.route(/\/clusters\/retard\/remedies\?issue=[^&]*$/, async (r) => {
      const res = await r.fetch();
      const body = await res.json();
      await r.fulfill({ response: res, json: { ...body, procedures: [{ label: long, url: 'https://wiki.example.local/' + long }] } });
    });
    // The problem asked by the address opens the list of the column on it.
    await page.goto('/c/retard?focus=growing_lag');
    await expect(page.getByTestId('issue-growing_lag')).toBeVisible({ timeout: 90_000 });
    const panel = page.getByTestId('side-panel');
    const before = (await panel.boundingBox())?.width ?? 0;
    await page.getByTestId('issue-ask').click();
    await expect(page.getByTestId('remedy-procedure').first()).toBeVisible();
    const fits = await panel.evaluate((el) => ({ scroll: el.scrollWidth, client: el.clientWidth }));
    expect(fits.scroll).toBeLessThanOrEqual(fits.client);
    const box = await page.getByTestId('remedy-box').boundingBox();
    const column = await panel.boundingBox();
    expect(box && column && box.x + box.width <= column.x + column.width).toBe(true);
    expect(column?.width).toBeLessThanOrEqual(before);
  });

  test('the box of a problem with its entries and its gestures stays inside the column', async ({ page }) => {
    await page.goto('/c/retard?focus=growing_lag');
    await expect(page.getByTestId('issue-growing_lag')).toBeVisible({ timeout: 90_000 });
    await page.getByTestId('issue-ask').click();
    await expect(page.getByTestId('remedy-entry').first()).toBeVisible();
    const list = await page.getByTestId('remedy-box').evaluate((el) => {
      const column = el.closest('[data-testid="side-panel"]') as HTMLElement;
      return { scroll: column.scrollWidth, client: column.clientWidth, box: el.scrollWidth, boxClient: el.clientWidth };
    });
    expect(list.scroll).toBeLessThanOrEqual(list.client);
    expect(list.box).toBeLessThanOrEqual(list.boxClient);
  });
});

test('the axis of the map: a block sets `by` in the address, the tiles draw it, an axis that is off keeps its reason', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await login(page);
  await page.goto('/c/demo');
  await expect(page.getByTestId('board-axis-flow')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('board-axis-disk').click();
  await expect(page).toHaveURL(/by=disk/);
  await expect(node(page, 1).locator('text.value')).toHaveText(/\d\s*%/);
  await expect(page.getByTestId('board-plan')).toContainText('occupé');
  // An axis that cannot be drawn stays proposed, switched off, its reason in the name of the block.
  const requests = page.getByTestId('board-axis-requests');
  await expect(requests).toBeVisible();
  if (await requests.isDisabled()) await expect(requests).toHaveAttribute('aria-label', /agent/i);
});

test.describe('the exchanges of the home', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  test('it draws the topics, the racks and the readers; a click on a broker opens its card; the date and the window stay', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo?map=flow&at=${after(s)}&win=6h`);
    await expect(page.getByTestId('board-axis-exchanges')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('board-exchanges')).toBeVisible();
    await expect(page.getByTestId('board-exchange-family').first()).toBeVisible();
    await expect(page.locator('[data-testid^="board-exchange-rack-"]').first()).toBeVisible();
    await expect(page.getByTestId('board-exchange-group').first()).toBeVisible();
    await page.locator('[data-testid^="board-exchange-rack-"]').first().getByRole('button', { name: /broker \d+/i }).first().click();
    await expect(page.getByTestId('board-chosen')).toContainText(/broker \d+/i);
    await expect(page).toHaveURL(/lu=broker(:|%3A)\d+/);
    await expect(page).toHaveURL(new RegExp(`at=${after(s)}`));
    await expect(page).toHaveURL(/win=6h/);
    await expect(page).toHaveURL(/by=exchanges/);
  });
  test('every box is chosen by a click, shown alone by a second one, and the narrowing, said in the title, is taken back by its cross', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo?by=exchanges&at=${after(s)}`);
    const family = page.getByTestId('board-exchange-family').first();
    await family.click();
    await expect(page).toHaveURL(/lu=family(:|%3A)/);
    await expect(page.getByTestId('board-chosen')).toBeVisible();
    await family.click();
    await expect(page).toHaveURL(/family=/);
    await expect(page.getByTestId('critere')).toContainText('échanges de la famille');
    await page.getByTestId('critere-off-family').click();
    await expect(page).not.toHaveURL(/family=/);
    const group = page.getByTestId('board-exchange-group').first();
    await group.click();
    await expect(page).toHaveURL(/lu=group(:|%3A)/);
    await group.click();
    await expect(page).toHaveURL(/group=/);
    await page.keyboard.press('Escape');
    await page.keyboard.press('Escape');
    await expect(page).not.toHaveURL(/group=/);
    await page.getByTestId('board-exchange-copy').first().click();
    await expect(page).toHaveURL(/lu=rack(:|%3A)/);
  });
});

// v34 P1 a21: the view « Tableau » of the home (rule 12): one row per broker, a bar or a curve beside each figure, a sort that the address keeps.
test.describe('the view Tableau of the home', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await login(page);
  });
  const brokerIds = async (page: import('@playwright/test').Page, cluster: string): Promise<number[]> => {
    const r = await page.request.get(`/api/v1/clusters/${cluster}/brokers`);
    expect(r.ok()).toBe(true);
    return (((await r.json()) as { brokers?: { id: number }[] | null }).brokers ?? []).map((b) => b.id).sort((a, b) => a - b);
  };
  const rowIds = (page: import('@playwright/test').Page) => page.locator('[data-testid^="board-row-"]').evaluateAll((els) => els.map((el) => Number(el.getAttribute('data-testid')!.slice('board-row-'.length))));

  test('it is the last view, draws one row per broker of the cluster, and a rate or a disk always has its bar beside it', async ({ page }) => {
    // Wide enough for no column to fold.
    await page.setViewportSize({ width: 1920, height: 900 });
    await page.goto('/c/demo?map=table');
    await expect(page.getByTestId('board-table')).toBeVisible();
    await expect(page.getByTestId('board-view-table')).toHaveAttribute('aria-pressed', 'true');
    const views = await page.locator('button[data-testid^="board-view-"]').evaluateAll((els) => els.map((el) => el.getAttribute('data-testid')));
    expect(views[views.length - 1]).toBe('board-view-table');
    const ids = await brokerIds(page, 'demo');
    expect(ids.length).toBeGreaterThan(0);
    expect([...(await rowIds(page))].sort((a, b) => a - b)).toEqual(ids);
    // Produced, read and disk hold a bar track beside their figure, and the day its curve.
    const bare = await page.locator('[data-testid^="board-row-"]').evaluateAll((rows) => rows.filter((r) => r.querySelectorAll('.meter .track').length !== 3 || r.querySelectorAll('svg.day').length !== 1).length);
    expect(bare).toBe(0);
  });

  test('a click on a heading sorts on it and the address keeps it; a second click reverses it', async ({ page }) => {
    await page.goto('/c/demo?map=table');
    await expect(page.getByTestId('board-table')).toBeVisible();
    await showColumns(page, 'board-table', 'rack');
    await page.getByTestId('sort-id').click();
    await expect(page).toHaveURL(/sort=id/);
    await expect(page).toHaveURL(/dir=asc/);
    const asc = await rowIds(page);
    expect(asc).toEqual([...asc].sort((a, b) => a - b));
    await page.getByTestId('sort-id').click();
    await expect(page).not.toHaveURL(/dir=asc/);
    expect(await rowIds(page)).toEqual([...asc].reverse());
    await page.getByTestId('sort-rack').click();
    await expect(page).toHaveURL(/sort=rack/);
    await expect(page).toHaveURL(/dir=asc/);
    await page.reload();
    await expect(page.getByTestId('sort-rack')).toContainText('↑');
  });

  test('a click on a row chooses the broker, `lu` in the address, the table stays', async ({ page }) => {
    await page.goto('/c/demo?map=table');
    await expect(page.getByTestId('board-table')).toBeVisible();
    // Not the broker the column shows on arrival: its click would close it.
    const last = (await rowIds(page)).at(-1)!;
    await page.getByTestId(`board-row-${last}`).click();
    await expect(page.getByTestId('board-chosen')).toContainText(String(last));
    await expect(page).toHaveURL(new RegExp(`lu=broker(:|%3A)${last}(&|$)`));
    await expect(page).toHaveURL(/as=table/);
    await expect(page.getByTestId('board-table')).toBeVisible();
  });

  for (const cluster of ['demo', 'banc', 'suite']) {
    test(`${cluster}: the table does not overflow the page at 1280 px, whatever the racks and the names`, async ({ page }) => {
      await page.goto(`/c/${cluster}?map=table`);
      await expect(page.getByTestId('board-table')).toBeVisible();
      const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      expect(over).toBeLessThanOrEqual(0);
    });
  }
});

// v34 P1 a23: the awkward states of the home render cleanly. Where no cluster of the suite has the case, the real answer of `/map` is
// rewritten on its way (only the field that matters changes: the name of a machine, the number of brokers).
type MapBroker = { id: number; [k: string]: unknown };
type MapAnswer = { racks: { name: string; machines: { name: string; brokers: MapBroker[] }[] }[] };

test.describe('the awkward states of the home', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  const overflow = (page: import('@playwright/test').Page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);

  test('a silent source: the tile says in words from when its figures are, the column and the advice name it', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto('/c/mute');
    await expect(node(page, 7)).toContainText('lu à', { timeout: 90_000 });
    await node(page, 7).click();
    await expect(page.getByTestId('object-detail')).toContainText('lu à');
    await expect((await todo(page)).getByTestId('phys-home-mute')).toContainText('7');
  });

  test('a lost broker says so on its tile and the map does not move sideways', async ({ page }) => {
    const s = await scenario(page);
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(`/c/demo?at=${during(s)}`);
    await expect(node(page, 5)).toContainText('absent');
    await expect(node(page, 5).locator('rect.frame')).toHaveClass(/\blost\b/);
    // The lost tile keeps the width of its neighbour.
    const [lost, live] = await Promise.all([node(page, 5), node(page, 1)].map((l) => l.locator('rect.frame').evaluate((e) => e.getBoundingClientRect().width)));
    expect(Math.abs(lost - live)).toBeLessThanOrEqual(2);
    expect(await overflow(page)).toBeLessThanOrEqual(0);
  });

  // v34 L1a rest: the tabs of a host do not wait for the map; the answer of `/map` is held, the tabs are read, then it is released.
  test('the tabs of a host are there before the map has its data', async ({ page }) => {
    let release!: () => void;
    const held = new Promise<void>((r) => (release = r));
    await page.route('**/api/v1/clusters/agents/map*', async (route) => {
      await held;
      await route.continue();
    });
    await page.goto('/c/agents/m/kafka-b');
    await expect(page.getByTestId('object-tabs')).toBeVisible();
    release();
    await expect(page.getByTestId('object-tabs')).toBeVisible();
  });

  test('a machine named with 60 characters stays in its frame, whole in its tip, and the page does not overflow', async ({ page }) => {
    const long = `machine-${'a'.repeat(52)}`;
    expect(long).toHaveLength(60);
    await page.route('**/api/v1/clusters/atelier/map*', async (route) => {
      const r = await route.fetch();
      const body = (await r.json()) as MapAnswer;
      body.racks[0].machines[0].name = long;
      await route.fulfill({ response: r, json: body });
    });
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto('/c/atelier');
    const head = page.getByTestId(`board-machine-${long}`);
    await expect(head).toBeVisible();
    await expect(head.locator('title')).toHaveText(long);
    // The written name is the whole one, or cut with « … »; either way it ends inside the head of its machine.
    const name = page.getByTestId('board-plan').locator('text', { hasText: 'machine-a' }).first();
    expect(await name.textContent()).toMatch(new RegExp(`^${long}$|…`));
    const [text, frame] = await Promise.all([name, head].map((l) => l.evaluate((e) => e.getBoundingClientRect().right)));
    expect(text).toBeLessThanOrEqual(frame);
    expect(await overflow(page)).toBeLessThanOrEqual(0);
  });

  test('48 brokers (between the detailed map and the dense one): no horizontal bar at 1280 px', async ({ page }) => {
    // The real map of `large` (36 brokers) is completed with copies of its machines, new ids and names, up to 48.
    await page.route('**/api/v1/clusters/large/map*', async (route) => {
      const r = await route.fetch();
      const body = (await r.json()) as MapAnswer;
      const rack = body.racks[0];
      let n = body.racks.reduce((k, d) => k + d.machines.reduce((j, m) => j + m.brokers.length, 0), 0);
      for (let i = 0; n < 48; i++) {
        const src = rack.machines[i % rack.machines.length];
        const room = 48 - n;
        const brokers = src.brokers.slice(0, room).map((b, j) => ({ ...b, id: 1000 + i * 10 + j }));
        rack.machines.push({ ...src, name: `${src.name}-x${i}`, brokers });
        n += brokers.length;
      }
      await route.fulfill({ response: r, json: body });
    });
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto('/c/large');
    await expect(page.getByTestId('board-plan')).toBeVisible();
    await expect(page.locator('[data-testid^="board-broker-"]')).toHaveCount(48);
    expect(await overflow(page)).toBeLessThanOrEqual(0);
  });

  test('a past date: the gestures of writing are closed, and the bar says it', async ({ page }) => {
    await page.goto(`/c/atelier?at=${Date.now() - 60_000}`);
    await expect(page.getByTestId('actions-past')).toContainText('Les actions se font au présent');
    for (const id of ['cluster-rebalance-action', 'cluster-leaders-action']) await expect(page.getByTestId(id)).toHaveCount(0);
  });
});

// v34 P1 a28: the criteria of the plan of lot P in the browser (rules 20 and 21: the list of the problems is never pushed under the fold; first screen, commands, bar, trends).
test.describe('the criteria of the home in the browser', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(120_000);
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
  });
  type P = import('@playwright/test').Page;
  // The verdict, and what the column says of the problems (the list, or the way back to it when an object is chosen), end above the
  // bottom of the window, read by their box.
  async function expectInView(page: P, why: string, ...ids: string[]) {
    const height = page.viewportSize()?.height ?? 900;
    for (const id of ['summary-band-verdict', ...ids]) {
      await expect(page.getByTestId(id).first()).toBeVisible();
      const box = await page.getByTestId(id).first().boundingBox();
      expect(box && box.y + box.height, `${why}: bottom of ${id}`).toBeLessThanOrEqual(height);
    }
  }

  // `demo` at the moment its machine kafka-b is lost: a problem (`machine_lost`) that the history keeps, with no replay to wait for.
  test('the problems are within the first screen: on arrival, after a click on a tile, and on the page of a rack', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo?at=${during(s)}`);
    await expectInView(page, 'arrival', 'board-elsewhere');
    await page.getByTestId('board-elsewhere').click();
    await expect(issue(page, 'machine_lost')).toBeVisible();
    await expectInView(page, 'the list of the problems', 'issue-machine_lost');
    await node(page, 1).click();
    await expect(page).toHaveURL(/lu=broker(:|%3A)1(&|$)/);
    await expectInView(page, 'a broker chosen in the column', 'board-elsewhere');
    await page.goto(`/c/demo/rack/dc-a?at=${during(s)}`);
    await expect(page.getByTestId('board-plan')).toBeVisible();
    await expectInView(page, 'page of a rack', 'board-points');
  });

  test('a simulation says its verdict and its effect within the first screen', async ({ page }) => {
    await page.goto('/c/demo');
    await page.getByTestId('board-machine-kafka-a').click();
    await page.getByTestId('board-simulate').click();
    await expect(page.getByTestId('sim-panel')).toContainText('hot-events');
    const height = page.viewportSize()?.height ?? 900;
    for (const id of ['sim-verdict', 'sim-panel']) {
      const box = await page.getByTestId(id).boundingBox();
      expect(box && box.y, `top of ${id}`).toBeLessThan(height);
    }
    const verdict = await page.getByTestId('sim-verdict').boundingBox();
    expect(verdict && verdict.y + verdict.height).toBeLessThanOrEqual(height);
  });

  test('the first screen of 1440 x 900 holds the whole map, with no horizontal scrollbar', async ({ page }) => {
    await page.goto('/c/demo');
    await expect(page.getByTestId('board-plan')).toBeVisible();
    const bottom = await page.locator('[data-testid^="board-rack-"]:not([data-testid^="board-rack-pick-"])').evaluateAll((els) => Math.max(...els.map((e) => e.getBoundingClientRect().bottom)));
    expect(bottom, 'bottom of the last rack').toBeLessThanOrEqual(900);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
  });

  // The commands of the work zone outside the frame (criterion of the frame: « 35 commandes au plus hors charpente »), as in topic-v34.spec.ts:
  // the rows of the tables, the menu band and the side panel are left out, and so are the blades, which the map repeats for each broker
  // (`board-broker-*`, with the buttons and links they carry). The first screen only.
  for (const [name, url] of [['the map', '/c/demo'], ['the table', '/c/demo?as=table']]) {
    test(`${name}: 35 commands at most in the first screen, the blades and the rows aside`, async ({ page }) => {
      await page.goto(url);
      await expect(page.getByTestId('action-bar')).toBeVisible();
      await expect(page.getByTestId(url.includes('table') ? 'board-table' : 'board-plan')).toBeVisible();
      const n = await page
        .getByTestId('screen')
        .locator('button:visible, a:visible, input:visible, select:visible')
        .evaluateAll((els) => els.filter((e) => !e.closest('tbody, [data-testid^="board-broker-"], [data-testid^="topic-broker-"], [data-testid="menu-band"], [data-testid="side-panel"]') && e.getBoundingClientRect().top < 900).length);
      expect(n, 'visible commands').toBeGreaterThan(0);
      expect(n, 'visible commands').toBeLessThanOrEqual(35);
    });
  }

  test('1280 px: the bar of actions is on one line', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto('/c/atelier');
    await expect(page.getByTestId('cluster-rebalance-action')).toBeVisible();
    const spread = await page.getByTestId('action-bar').evaluate((b) => {
      const c = [...b.children].filter((x) => x.getClientRects().length).map((x) => { const r = x.getBoundingClientRect(); return r.top + r.height / 2; });
      return c.length ? Math.max(...c) - Math.min(...c) : 0;
    });
    expect(spread, 'vertical spread of the children of the bar').toBeLessThanOrEqual(4);
    // One line: the bar is lower than two lines of actions, gap between them included (since v34 the actions are 24 px high and the bar
    // fills the row of the header, 48 px: two lines would measure two actions and the gap).
    const bar = await page.getByTestId('action-bar').boundingBox();
    const action = await page.getByTestId('cluster-rebalance-action').boundingBox();
    const gap = await page.getByTestId('action-bar').evaluate((b) => parseFloat(getComputedStyle(b).rowGap) || 0);
    expect(bar && action && bar.height, 'the bar is lower than two lines of actions').toBeLessThan((action?.height ?? 0) * 2 + gap);
  });

  // The band carries no micro-curve any more: the trend of what is written is the day drawn on each tile. What is read has its curve
  // only where the estimate is written (none on `demo`): it is not asked here.
  test('the flow of each broker carries its trend: the day written, drawn on its tile', async ({ page }) => {
    await page.goto('/c/demo');
    await expect(page.getByTestId('summary-band')).toBeVisible();
    await expect(node(page, 1).locator('path.line.in')).not.toHaveCount(0);
  });
});

test.describe('the micro-curves of the band (pure)', () => {
  test('the series of the cluster is the sum of its brokers by column; a column without measure stays null', () => {
    const s = sumSeries([[1, null, 3, null], [2, null, null, 4], null], 100, 900);
    expect(s).toEqual({ cells: [3, null, 3, 4], partial: [], from: 100, step: 900 });
  });
  test('fewer than two points: no series', () => {
    expect(sumSeries([[null, 5, null]], 0, 60)).toBeUndefined();
    expect(sumSeries([], 0, 60)).toBeUndefined();
    expect(sumSeries([null, [null, null]], 0, 60)).toBeUndefined();
  });
  test('the keys of the series of a broker', () => {
    expect(bandSource('produced', 3)).toEqual({ kind: 'broker_rate', key: '3|messages_in' });
    expect(bandSource('read', 3)).toEqual({ kind: 'broker_rate', key: '3|bytes_out' });
    expect(bandSource('storage', 3)).toEqual({ kind: 'broker_disk', key: '3' });
  });
});
