import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { todo, view } from './frame-helpers';
import { openFilters } from './conso-helpers';

// v34 C4b.1 and C4b.2: the state of the list of Connect, « Que faire ? », the help and the strip of indicators.
// `atelier` declares the simulated Connect (see connect.spec.ts): four connectors, one failing, one paused. A Connect cluster that does
// not answer is not in the suite: it is made by changing the real answer of the list (route.fetch), never by an answer written by hand.
const LIST = '/c/atelier/connect';

test.beforeEach(async ({ page }) => {
  await login(page);
});

type Counts = Record<string, number>;
const readList = async (page: Page) => (await page.request.get('/api/v1/clusters/atelier/connect?limit=50&offset=0')).json() as Promise<{ counts: Counts; clusters: { name: string; failed: number }[] }>;

async function silentConnect(page: Page) {
  await page.route(/\/api\/v1\/clusters\/atelier\/connect(\?.*)?$/, async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    body.clusters = body.clusters.map((c: Record<string, unknown>) => ({ ...c, reachable: false, reason: 'unreachable', at: 1_700_000_000_000 }));
    await route.fulfill({ response: res, json: body });
  });
}

test.describe('critères C4b : liste Connect', () => {
  test('the state says the failing connectors, the advice shows them with the other filters kept', async ({ page }) => {
    const list = await readList(page);
    const failed = list.counts.FAILED;
    expect(failed).toBeGreaterThan(0);
    await page.goto(`${LIST}?q=sink&sort=name`);
    await view(page, 'connect-view-table');
    await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'bad');
    await expect(page.getByTestId('state-pill')).toContainText(failed === 1 ? '1 connecteur en échec' : `${failed} connecteurs en échec`);
    const box = await todo(page);
    await expect(box.getByTestId('connect-advice-failed')).toBeVisible();
    await box.getByTestId('connect-advice-failed-show').click();
    await expect(page).toHaveURL(/state=FAILED/);
    await expect(page).toHaveURL(/q=sink/);
    await expect(page).toHaveURL(/sort=name/);
    await expect(page.getByTestId('connector-row').first()).toBeVisible();
    await expect(page.locator('[data-testid="connector-row"]:not([data-health="FAILED"])')).toHaveCount(0);
  });

  test('a Connect cluster that does not answer: the state is bad, the advice opens its health, its banner stays in the content', async ({ page }) => {
    await silentConnect(page);
    await page.goto(LIST);
    await expect(page.getByTestId('connect-cluster-error')).toBeVisible();
    await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'bad');
    const box = await todo(page);
    await expect(box.getByTestId('connect-advice-down')).toContainText('main');
    await box.getByTestId('connect-advice-down-open').click();
    await expect(page).toHaveURL(/health=main/);
    await expect(page.getByTestId('connect-cluster-error')).toBeVisible();
  });

  test('the help is a bubble of the title', async ({ page }) => {
    await page.goto(LIST);
    await expect(page.getByRole('note').first()).toHaveAttribute('aria-label', /Kafka Connect/);
  });
});

test.describe('critères C4b : bandeau', () => {
  test('six tiles, the counts of the list, each with a label, its part of the total and a level', async ({ page }) => {
    const list = await readList(page);
    await page.goto(LIST);
    const band = page.getByTestId('connect-band');
    await expect(band).toBeVisible();
    for (const id of ['clusters', 'total', 'failed', 'paused', 'running', 'other']) {
      const tile = page.getByTestId(`connect-ind-${id}`);
      await expect(tile).toBeVisible();
      await expect(tile).toHaveAttribute('data-niveau', /ok|warn|bad|mute/);
      await expect(page.getByTestId(`connect-ind-${id}-detail`)).not.toHaveText('');
    }
    await expect(page.getByTestId('connect-ind-total').locator('.fig')).toHaveText(String(list.counts.ALL));
    await expect(page.getByTestId('connect-ind-failed').locator('.fig')).toHaveText(String(list.counts.FAILED));
    await expect(page.getByTestId('connect-ind-failed')).toHaveAttribute('data-niveau', 'bad');
    await expect(page.getByTestId('connect-ind-clusters').locator('.fig')).toHaveText('1');
  });

  test('a click sets the state and keeps the other filters', async ({ page }) => {
    await page.goto(`${LIST}?q=sink&sort=name`);
    await page.getByTestId('connect-ind-failed').click();
    await expect(page).toHaveURL(/state=FAILED/);
    await expect(page).toHaveURL(/q=sink/);
    await expect(page).toHaveURL(/sort=name/);
    await page.getByTestId('connect-ind-total').click();
    await expect(page).not.toHaveURL(/state=/);
    await expect(page).toHaveURL(/q=sink/);
  });

  test('a click on an indicator keeps the view: the table stays the table, the view by worker leads to the filtered table', async ({ page }) => {
    await page.goto(`${LIST}?as=table`);
    await expect(page.getByTestId('connect-table')).toBeVisible();
    await page.getByTestId('connect-ind-failed').click();
    await expect(page).toHaveURL(/state=FAILED/);
    await expect(page).toHaveURL(/as=table/);
    await expect(page.getByTestId('connect-table')).toBeVisible();
    await page.goto(`${LIST}?as=workers`);
    await expect(page.getByTestId('connect-workers')).toBeVisible();
    await page.getByTestId('connect-ind-failed').click();
    await expect(page).toHaveURL(/state=FAILED/);
    await expect(page).toHaveURL(/as=table/);
    await expect(page.getByTestId('connect-table')).toBeVisible();
  });

  test('at 1280 px no figure leaves its tile and two neighbours do not overlap', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(LIST);
    await expect(page.getByTestId('connect-band')).toBeVisible();
    const ids = ['clusters', 'total', 'failed', 'paused', 'running', 'other'];
    const boxes: { x: number; right: number; y: number }[] = [];
    for (const id of ids) {
      const tile = (await page.getByTestId(`connect-ind-${id}`).boundingBox())!;
      const v = (await page.getByTestId(`connect-ind-${id}`).locator('.fig').boundingBox())!;
      expect(v.x + v.width, `${id}: the figure stays in its tile`).toBeLessThanOrEqual(tile.x + tile.width + 0.5);
      expect(v.x, id).toBeGreaterThanOrEqual(tile.x);
      boxes.push({ x: tile.x, right: tile.x + tile.width, y: tile.y });
    }
    // The template Band (criterion 6 of the plan 0.42) may make two even rows at 1280 px: only the tiles of a same row follow one another.
    for (let i = 1; i < boxes.length; i++) if (Math.abs(boxes[i].y - boxes[i - 1].y) < 1) expect(boxes[i].x, `tile ${i} starts after tile ${i - 1}`).toBeGreaterThanOrEqual(boxes[i - 1].right - 0.5);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
  });
});

// v34 C4b.3 (CO-1): the Connect clusters as cards.
test.describe('cards of the Connect clusters', () => {
  test('one cluster: a card with its name, version, a bar of its connectors and the button of its health', async ({ page }) => {
    await page.goto(LIST);
    const card = page.getByTestId('connect-cluster');
    await expect(card).toHaveCount(1);
    await expect(card).toContainText('main');
    await expect(card.locator('.cl-bar')).toBeVisible();
    await expect(card.getByTestId('connect-health-open')).toHaveCount(1);
    await expect(page.getByTestId('connect-cluster-error')).toHaveCount(0);
    // The card opens the health; it does not filter the list.
    await card.getByTestId('connect-health-open').click();
    await expect(page).toHaveURL(/health=main/);
    await expect(page).not.toHaveURL(/in=/);
    await expect(card.getByTestId('connect-health-open')).toHaveAttribute('aria-pressed', 'true');
  });

  test('several clusters: one card and one button each, and the page does not scroll sideways', async ({ page }) => {
    await page.route(/\/api\/v1\/clusters\/atelier\/connect(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      const first = body.clusters[0];
      body.clusters = [first, { ...first, name: 'connect-with-a-very-long-name-'.repeat(4) }, { ...first, name: 'third' }];
      await route.fulfill({ response: res, json: body });
    });
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(LIST);
    const cards = page.getByTestId('connect-cluster');
    await expect(cards).toHaveCount(3);
    await expect(page.getByTestId('connect-health-open')).toHaveCount(3);
    const boxes = [];
    for (let i = 0; i < 3; i++) boxes.push((await cards.nth(i).boundingBox())!);
    for (let i = 0; i < 3; i++)
      for (let j = i + 1; j < 3; j++) {
        const a = boxes[i], b = boxes[j];
        const apart = a.x + a.width <= b.x + 0.5 || b.x + b.width <= a.x + 0.5 || a.y + a.height <= b.y + 0.5 || b.y + b.height <= a.y + 0.5;
        expect(apart, `cards ${i} and ${j} do not overlap`).toBe(true);
      }
    // The long name is cut and keeps its full text as the bubble.
    const name = cards.nth(1).locator('.cl-name');
    await expect(name).toHaveAttribute('title', /connect-with-a-very-long-name-/);
    const nb = (await name.boundingBox())!;
    expect(nb.x + nb.width).toBeLessThanOrEqual(boxes[1].x + boxes[1].width + 0.5);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
  });

  test('a cluster that does not answer: its card says why, in the card, and keeps its health button', async ({ page }) => {
    await silentConnect(page);
    await page.goto(LIST);
    const card = page.getByTestId('connect-cluster');
    await expect(card).toHaveAttribute('data-reachable', 'false');
    await expect(card.getByTestId('connect-cluster-error')).toBeVisible();
    await expect(card.getByTestId('connect-cluster-error')).toHaveAttribute('data-reason', 'unreachable');
    await expect(card.getByTestId('connect-health-open')).toHaveCount(1);
  });
});

test.describe('line « Filtrer » of the list (C4b.5, C4b.6)', () => {
  const rows = (page: Page) => page.getByTestId('connector-row');

  test('a state: one choice, its count in the title, its token and its removal, the address as in the v33', async ({ page }) => {
    const list = await readList(page);
    await page.goto(LIST);
    await view(page, 'connect-view-table');
    await expect(rows(page)).toHaveCount(4);
    await openFilters(page);
    await expect(page.getByTestId('connect-state-FAILED')).toContainText(String(list.counts.FAILED));
    await expect(page.getByTestId('connect-state-RUNNING')).toContainText(String(list.counts.RUNNING));
    // No « Tout » and no block container of the v33: one carrier per identifier.
    for (const gone of ['connect-state-all', 'connect-in-all', 'connect-type-all', 'connect-state', 'connect-in', 'connect-type']) await expect(page.getByTestId(gone)).toHaveCount(0);
    await page.getByTestId('connect-state-FAILED').click();
    await expect(page).toHaveURL(/state=FAILED/);
    await expect(page.getByTestId('connect-state-FAILED-retirer')).toBeVisible();
    // One choice: another state replaces the first.
    await page.getByTestId('connect-state-PAUSED').click();
    await expect(page).toHaveURL(/state=PAUSED/);
    await expect(page.getByTestId('connect-state-FAILED-retirer')).toHaveCount(0);
    await page.getByTestId('connect-state-PAUSED-retirer').click();
    await expect(page).not.toHaveURL(/state=/);
    await expect(rows(page)).toHaveCount(4);
    // One Connect cluster: no group of clusters.
    await expect(page.locator('[data-testid^="connect-in-"]')).toHaveCount(0);
  });

  test('a type: one choice with its count, its token, the address keeps `type`', async ({ page }) => {
    await page.goto(LIST);
    await view(page, 'connect-view-table');
    await openFilters(page);
    await expect(page.getByTestId('connect-type-sink')).toContainText('3');
    await page.getByTestId('connect-type-sink').click();
    await expect(page).toHaveURL(/type=sink/);
    await expect(rows(page)).toHaveCount(3);
    await expect(page.getByTestId('connect-type-sink-retirer')).toBeVisible();
    await page.getByTestId('connect-type-sink-retirer').click();
    await expect(page).not.toHaveURL(/type=/);
    await expect(rows(page)).toHaveCount(4);
  });

  test('a class: the bars are in the drawer, the class chosen has its token, the address keeps `class`', async ({ page }) => {
    await page.goto(LIST);
    await view(page, 'connect-view-table');
    await expect(page.getByTestId('connect-class-bar')).toHaveCount(0);
    await openFilters(page);
    await expect(page.getByTestId('connect-class-bar')).toHaveCount(4);
    await expect(page.getByTestId('connect-class-chosen')).toHaveCount(0);
    await page.locator('[data-testid="connect-class-bar"][data-class$="JdbcSourceConnector"]').click();
    await expect(page).toHaveURL(/class=/);
    await expect(rows(page)).toHaveCount(1);
    await expect(page.getByTestId('connect-class-chosen')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('connect-class-chosen-retirer').click();
    await expect(page).not.toHaveURL(/class=/);
    await expect(rows(page)).toHaveCount(4);
  });

  test('the sort is in the tools line of the page, the drawer closed', async ({ page }) => {
    await page.goto(LIST);
    await expect(page.getByTestId('filter-drawer')).toHaveCount(0);
    await page.getByTestId('connect-sort-name').click();
    await expect(page).toHaveURL(/sort=name/);
    await expect(page.getByTestId('connect-sort-name')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('filter-drawer')).toHaveCount(0);
  });

  // C4b.7, C4b.8: the health of a cluster is in the column on the right; its blocks stack, whatever the width of the column.
  for (const width of [260, 320]) {
    test(`the health stacks in a column of ${width} px without a horizontal scroll`, async ({ page }) => {
      await page.goto(LIST);
      await page.getByTestId('connect-health-open').first().click();
      const side = page.getByTestId('side-panel');
      await expect(side.getByTestId('connect-health')).toBeVisible();
      await expect(page.getByTestId('connect-health')).toHaveCount(1);
      await expect(page.getByTestId('side-detail').getByTestId('connect-health')).toHaveCount(1);
      await side.evaluate((el, w) => ((el as HTMLElement).style.width = `${w}px`), width);
      const m = await side.evaluate((el) => ({ scroll: el.scrollWidth, client: el.clientWidth }));
      expect(m.scroll).toBeLessThanOrEqual(m.client);
      await page.getByTestId('connect-health-close').click();
      await expect(page.getByTestId('connect-health')).toHaveCount(0);
    });
  }
});

// v34 C4b.11: the views of the list. The tiles are the one of the screen, the table is `as=table`.
test.describe('critères C4b : vues de la liste', () => {
  test('the tiles are the view of the screen, one per connector listed and no box; the address does not say `as`', async ({ page }) => {
    await page.goto(LIST);
    await expect(page.getByTestId('connect-view-tiles')).toHaveAttribute('aria-pressed', 'true');
    const tiles = await page.getByTestId('connector-tile').count();
    expect(tiles).toBeGreaterThan(0);
    await expect(page.getByTestId('connector-box')).toHaveCount(0);
    await expect(page.getByTestId('connector-row')).toHaveCount(0);
    await view(page, 'connect-view-table');
    await expect(page).toHaveURL(/as=table/);
    await expect(page.getByTestId('connector-row')).toHaveCount(tiles);
    await expect(page.getByTestId('connector-tile')).toHaveCount(0);
    await view(page, 'connect-view-tiles');
    await expect(page).not.toHaveURL(/as=/);
    await expect(page.getByTestId('connector-tile')).toHaveCount(tiles);
  });

  test('an unknown `as` gives the tiles, `as=table` the table, and the table is the last of the switch', async ({ page }) => {
    await page.goto(`${LIST}?as=unknown`);
    await expect(page.getByTestId('connect-view-tiles')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('connector-tile').first()).toBeVisible();
    await page.goto(`${LIST}?as=table`);
    await expect(page.getByTestId('connect-view-table')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('connector-row').first()).toBeVisible();
    const tilesFirst = await page.getByTestId('connect-view-tiles').evaluate((a) => {
      const b = document.querySelector('[data-testid="connect-view-table"]')!;
      return !!(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
    });
    expect(tilesFirst).toBe(true);
  });

  test('a reader sees no box and no bar of the batch, in the tiles nor in the table', async ({ page }) => {
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await page.goto('/c/pilote/connect?connect=main');
    await expect(page.getByTestId('connector-tile').first()).toBeVisible();
    await expect(page.getByTestId('bulk-bar')).toHaveCount(0);
    await expect(page.getByTestId('connector-box')).toHaveCount(0);
    await view(page, 'connect-view-table');
    await expect(page.getByTestId('connector-row')).toHaveCount(4);
    await expect(page.getByTestId('bulk-bar')).toHaveCount(0);
    await expect(page.getByTestId('connector-box')).toHaveCount(0);
  });

  test('a tile opens its connector and the address keeps the view', async ({ page }) => {
    await page.goto(LIST);
    const tile = page.getByTestId('connector-tile').first();
    const name = await tile.getAttribute('data-connector');
    await tile.click();
    await expect(page).not.toHaveURL(/as=/);
    await expect(page).toHaveURL(new RegExp(`peek=${name}`));
    await expect(page.getByTestId('connect-view-tiles')).toHaveAttribute('aria-pressed', 'true');
  });

  test('a name of 120 characters is cut with its whole name in the bubble, and the tile stays in its column', async ({ page }) => {
    const long = 'x'.repeat(50) + '-long-connector-name-' + 'y'.repeat(49);
    await page.route(/\/api\/v1\/clusters\/atelier\/connect(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.items[0].name = long;
      await route.fulfill({ response: res, json: body });
    });
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(LIST);
    const tile = page.locator(`[data-testid="connector-tile"][data-connector="${long}"]`);
    await expect(tile).toBeVisible();
    expect(long.length).toBe(120);
    await expect(tile.getByTestId('connector-tile-name')).toHaveAttribute('title', long);
    expect(await tile.getByTestId('connector-tile-name').innerText()).toContain('…');
    const grid = page.getByTestId('connect-tiles');
    expect(await grid.evaluate((e) => e.scrollWidth <= e.clientWidth)).toBe(true);
    expect(await tile.evaluate((e) => e.scrollWidth <= e.clientWidth)).toBe(true);
  });

  test('the tile of the open connector is marked, and every state of its tasks has its count in words', async ({ page }) => {
    await page.goto(LIST);
    const first = page.getByTestId('connector-tile').first();
    const name = await first.getAttribute('data-connector');
    await expect(page.locator('[data-testid="connector-tile"][aria-current="true"]')).toHaveCount(0);
    await first.click();
    await expect(page.locator('[data-testid="connector-tile"][aria-current="true"]')).toHaveCount(1);
    await expect(page.locator('[data-testid="connector-tile"][aria-current="true"]')).toHaveAttribute('data-connector', name!);
    await expect(first.getByTestId('connector-tile-counts')).toContainText(/\d+ \S+/);
  });

  test('a filter that matches nothing: one empty message in the tiles, one in the table', async ({ page }) => {
    await page.goto(`${LIST}?q=zzz-no-such-connector`);
    await expect(page.getByTestId('connector-tile')).toHaveCount(0);
    await expect(page.getByTestId('connect-empty')).toHaveCount(1);
    await page.goto(`${LIST}?as=table&q=zzz-no-such-connector`);
    await expect(page.getByTestId('connect-empty')).toHaveCount(1);
  });

  test('a search that keeps no connector: the state and the advice still say the failures of the cluster', async ({ page }) => {
    const list = await readList(page);
    const failed = list.clusters.reduce((n, c) => n + c.failed, 0);
    expect(failed).toBeGreaterThan(0);
    await page.goto(`${LIST}?q=zzz-no-such-connector`);
    await expect(page.getByTestId('connect-empty')).toHaveCount(1);
    await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'bad');
    await expect(page.getByTestId('state-pill')).toContainText(failed === 1 ? '1 connecteur en échec' : `${failed} connecteurs en échec`);
    await expect(page.getByTestId('connect-advice-failed')).toBeVisible();
    await expect(page.getByTestId('connect-advice-calm')).toHaveCount(0);
  });

  test('the empty message clears the filters and keeps the view, the sort and the dates', async ({ page }) => {
    await page.goto(`${LIST}?q=zzz-no-such-connector&sort=name`);
    await expect(page.getByTestId('connector-tile').first()).toHaveCount(0);
    await page.getByTestId('connect-empty-clear').click();
    await expect(page).not.toHaveURL(/q=/);
    await expect(page).toHaveURL(/sort=name/);
    await expect(page.getByTestId('connect-empty')).toHaveCount(0);
    await expect(page.getByTestId('connector-tile').first()).toBeVisible();
    await page.goto(`${LIST}?as=table&q=zzz-no-such-connector&state=FAILED&win=7d`);
    await page.getByTestId('connect-empty-clear').click();
    await expect(page).not.toHaveURL(/q=|state=/);
    await expect(page).toHaveURL(/as=table/);
    await expect(page).toHaveURL(/win=7d/);
    await expect(page.getByTestId('connect-empty')).toHaveCount(0);
    await expect(page.getByTestId('connector-row').first()).toBeVisible();
  });

  test('leaving the table closes the form of the batch without writing and keeps the boxes the user took off', async ({ page }) => {
    const writes: string[] = [];
    page.on('request', (r) => {
      if (r.method() !== 'GET' && r.url().includes('/api/')) writes.push(`${r.method()} ${r.url()}`);
    });
    await page.goto('/c/pilote/connect?connect=main');
    await view(page, 'connect-view-table');
    const box = page.locator('[data-testid="connector-row"][data-connector="orders-source"] [data-testid="connector-box"]');
    // The box is ticked once the names of the batch are read: unchecking before that would do nothing.
    await expect(box).toBeChecked();
    await box.uncheck();
    await expect(page.getByTestId('bulk-bar')).toHaveAttribute('data-n', '3');
    await page.getByTestId('bulk-op-pause').click();
    await expect(page.getByTestId('bulk-op-pause')).toHaveAttribute('aria-pressed', 'true');
    await view(page, 'connect-view-tiles');
    await expect(page.getByTestId('bulk-bar')).toHaveCount(0);
    await expect(page.getByTestId('connector-tile')).toHaveCount(4);
    await view(page, 'connect-view-table');
    await expect(box).not.toBeChecked();
    await expect(page.getByTestId('bulk-bar')).toHaveAttribute('data-n', '3');
    await expect(page.getByTestId('bulk-op-pause')).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByTestId('bulk-preview')).toBeDisabled();
    expect(writes).toEqual([]);
  });

  test('boxes taken off are forgotten when the filter changed meanwhile, and the operation chosen does not survive a new selection', async ({ page }) => {
    const writes: string[] = [];
    page.on('request', (r) => {
      if (['POST', 'PUT', 'DELETE'].includes(r.method()) && r.url().includes('/api/')) writes.push(`${r.method()} ${r.url()}`);
    });
    await page.goto('/c/pilote/connect?connect=main&as=table');
    const box = page.locator('[data-testid="connector-row"][data-connector="orders-source"] [data-testid="connector-box"]');
    await expect(box).toBeChecked();
    await box.uncheck();
    await expect(page.getByTestId('bulk-restore')).toBeVisible();
    await view(page, 'connect-view-tiles');
    await expect(page.getByTestId('connector-tile')).toHaveCount(4);
    await page.getByTestId('connect-ind-failed').click();
    await expect(page).toHaveURL(/state=FAILED/);
    await view(page, 'connect-view-table');
    await expect(page.getByTestId('bulk-count')).toBeVisible();
    await expect(page.getByTestId('bulk-restore')).toHaveCount(0);
    await view(page, 'connect-view-tiles');
    await page.getByTestId('connect-ind-total').click();
    await expect(page).not.toHaveURL(/state=/);
    await view(page, 'connect-view-table');
    await expect(box).toBeChecked();
    await expect(page.getByTestId('bulk-restore')).toHaveCount(0);
    expect(writes).toEqual([]);
  });

  test('« Redémarrer N échecs… » from the table arrives with no operation chosen, the preview closed and nothing written', async ({ page }) => {
    const writes: string[] = [];
    page.on('request', (r) => {
      if (['POST', 'PUT', 'DELETE'].includes(r.method()) && r.url().includes('/api/')) writes.push(`${r.method()} ${r.url()}`);
    });
    await page.goto('/c/pilote/connect?connect=main&as=table');
    await expect(page.getByTestId('bulk-count')).toBeVisible();
    await page.getByTestId('bulk-op-stop').click();
    await expect(page.getByTestId('bulk-op-stop')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('connect-restart-failed').click();
    await expect(page).toHaveURL(/state=FAILED/);
    await expect(page.getByTestId('bulk-count')).toBeVisible();
    for (const op of ['restart_failed', 'pause', 'resume', 'stop']) await expect(page.getByTestId(`bulk-op-${op}`)).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByTestId('bulk-preview')).toBeDisabled();
    await expect(page.getByTestId('action-preview')).toHaveCount(0);
    expect(writes).toEqual([]);
  });
});

// v34 C4b.18: the view « Par worker », read from the collection (connect-health), never from Connect.
const HEALTH = /\/api\/v1\/clusters\/atelier\/connect-health(\?.*)?$/;
type Health = { clusters: { name: string; reachable: boolean; state?: string; workers: { id: string; tasks: Record<string, number>; connectors: number; held?: { name: string }[]; held_more?: number }[] }[] };
const readHealth = async (page: Page) => (await page.request.get('/api/v1/clusters/atelier/connect-health')).json() as Promise<Health>;
async function rewriteHealth(page: Page, change: (body: Health) => void) {
  await page.route(HEALTH, async (route) => {
    const res = await route.fetch();
    const body = (await res.json()) as Health;
    change(body);
    await route.fulfill({ response: res, json: body });
  });
}

test.describe('the view « Par worker »', () => {
  test('the entry sits between Tuiles and Tableau, and the view says it does not follow the filters', async ({ page }) => {
    await page.goto(`${LIST}?as=workers&q=sink`);
    const ids = await page.locator('[data-testid^="connect-view-"][aria-pressed]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')));
    expect(ids).toEqual(['connect-view-tiles', 'connect-view-workers', 'connect-view-table']);
    await expect(page.getByTestId('connect-view-workers')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('connect-workers-scope')).toContainText('tous les connecteurs que chaque worker tient');
    // The view does not follow the search, the sort nor the filters: it does not show them (C4b.21), and has no export of the list (its filters would be invisible).
    await expect(page.getByTestId('connect-filter')).toHaveCount(0);
    await expect(page.getByTestId('connect-sort')).toHaveCount(0);
    await expect(page.getByTestId('filter-line')).toHaveCount(0);
    await expect(page.getByTestId('connect-workers')).toBeVisible();
    await expect(page.getByTestId('export-button')).toHaveCount(0);
    await expect(page.getByTestId('connect-empty')).toHaveCount(0);
    await expect(page.getByTestId('connect-next')).toHaveCount(0);
    await expect(page.getByTestId('bulk-bar')).toHaveCount(0);
  });

  test('one column per worker of the cluster, and a held connector opens its page', async ({ page }) => {
    const health = await readHealth(page);
    const workers = health.clusters.find((c) => c.name === 'main')!.workers;
    expect(workers.length).toBeGreaterThan(0);
    await page.goto(`${LIST}?as=workers`);
    await expect(page.getByTestId('connect-worker')).toHaveCount(workers.length);
    for (const w of workers) await expect(page.locator(`[data-testid="connect-worker"][data-worker="${w.id}"]`)).toBeVisible();
    await expect(page.getByTestId('connect-worker-share').first()).toContainText('de la charge');
    const held = workers.flatMap((w) => w.held ?? []);
    expect(held.length).toBeGreaterThan(0);
    await page.getByTestId('connect-worker-connector').first().click();
    await expect(page).toHaveURL(/peek=/);
    await expect(page).toHaveURL(/as=workers/);
    await expect(page.getByTestId('connector-side-state')).toBeVisible();
  });

  test('no connect-health call outside the view', async ({ page }) => {
    let calls = 0;
    page.on('request', (r) => {
      if (HEALTH.test(r.url())) calls++;
    });
    await page.goto(LIST);
    await expect(page.getByTestId('connector-tile').first()).toBeVisible();
    await view(page, 'connect-view-table');
    await expect(page.getByTestId('connector-row').first()).toBeVisible();
    expect(calls).toBe(0);
    await view(page, 'connect-view-workers');
    await expect(page.getByTestId('connect-worker').first()).toBeVisible();
    expect(calls).toBeGreaterThan(0);
    const inView = calls;
    await view(page, 'connect-view-tiles');
    await expect(page.getByTestId('connector-tile').first()).toBeVisible();
    await page.waitForLoadState('networkidle');
    expect(calls).toBe(inView);
  });

  test('a worker without task keeps its column and says so', async ({ page }) => {
    await rewriteHealth(page, (b) => {
      const w = b.clusters[0].workers[0];
      w.tasks = {};
      w.connectors = 0;
      w.held = [];
      w.held_more = 0;
    });
    await page.goto(`${LIST}?as=workers`);
    const col = page.getByTestId('connect-worker').first();
    await expect(col).toBeVisible();
    await expect(col.getByTestId('connect-worker-idle')).toContainText('aucune tâche');
    await expect(col.getByTestId('connect-worker-connector')).toHaveCount(0);
  });

  test('a Connect cluster that is silent gets a sentence, not empty columns', async ({ page }) => {
    await rewriteHealth(page, (b) => {
      for (const c of b.clusters) Object.assign(c, { reachable: false, state: 'never_read', workers: [] });
    });
    await page.goto(`${LIST}?as=workers`);
    await expect(page.getByTestId('connect-workers-silent')).toBeVisible();
    await expect(page.getByTestId('connect-worker')).toHaveCount(0);
  });
});

test.describe('critères C4b : chemins vers le lot', () => {
  // The two entries of the bar are links to the Table: no panel, no panel open, nothing written.
  const writes = (page: Page) => {
    const sent: string[] = [];
    page.on('request', (r) => {
      if (['POST', 'PUT', 'DELETE'].includes(r.method()) && r.url().includes('/api/')) sent.push(`${r.method()} ${r.url()}`);
    });
    return sent;
  };

  test('« Redémarrer N échecs… » arrives on the filtered Table, no panel open, nothing written', async ({ page }) => {
    const failed = (await readList(page)).counts.FAILED;
    const sent = writes(page);
    await page.goto(`${LIST}?connect=main`);
    await expect(page.getByTestId('connect-restart-failed')).toContainText(`Redémarrer ${failed} échec`);
    await page.getByTestId('connect-restart-failed').click();
    await expect(page).toHaveURL(/state=FAILED/);
    await expect(page).toHaveURL(/as=table/);
    await expect(page.getByTestId('connect-table')).toBeVisible();
    await expect(page.locator('[data-testid="connector-row"]:not([data-health="FAILED"])')).toHaveCount(0);
    await expect(page.getByTestId('bulk-bar')).toBeVisible();
    await expect(page.getByTestId('action-preview')).toHaveCount(0);
    expect(sent.length).toBe(0);
  });

  test('« Gestes par lot… » leaves the view by worker for the Table, nothing written', async ({ page }) => {
    const sent = writes(page);
    await page.goto(`${LIST}?connect=main&as=workers`);
    await expect(page.getByTestId('connect-workers')).toBeVisible();
    await page.getByTestId('connect-bulk-open').click();
    await expect(page).toHaveURL(/as=table/);
    await expect(page).not.toHaveURL(/as=workers/);
    await expect(page.getByTestId('connect-table')).toBeVisible();
    await expect(page.getByTestId('bulk-bar')).toBeVisible();
    await expect(page.getByTestId('action-preview')).toHaveCount(0);
    expect(sent.length).toBe(0);
  });

  test('a reader and a past date have neither', async ({ page }) => {
    await page.goto(`${LIST}?connect=main&at=${Date.now() - 120_000}`);
    await expect(page.getByTestId('connect-clusters')).toBeVisible();
    await expect(page.getByTestId('connect-restart-failed')).toHaveCount(0);
    await expect(page.getByTestId('connect-bulk-open')).toHaveCount(0);
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await page.goto(`${LIST}?connect=main`);
    await expect(page.getByTestId('connect-clusters')).toBeVisible();
    await expect(page.getByTestId('connect-restart-failed')).toHaveCount(0);
    await expect(page.getByTestId('connect-bulk-open')).toHaveCount(0);
  });
});

// v34 C4b.21: the awkward cases and the criteria of the list.
const VIEWS = [
  { as: '', view: 'connect-view-tiles' },
  { as: 'workers', view: 'connect-view-workers' },
  { as: 'table', view: 'connect-view-table' },
];
const at = (as: string, more = '') => `${LIST}?${as ? `as=${as}` : ''}${more}`;

test.describe('critères C4b : cas gênants', () => {
  for (const v of VIEWS) {
    test(`a cluster without Kafka Connect: one sentence and no list (${v.view})`, async ({ page }) => {
      await page.goto(`/c/banc/connect${v.as ? `?as=${v.as}` : ''}`);
      await expect(page.getByTestId('connect-none')).toContainText('ne déclare pas de Kafka Connect');
      await expect(page.getByTestId('connect-clusters')).toHaveCount(0);
      await expect(page.getByTestId('connector-tile')).toHaveCount(0);
      await expect(page.getByTestId('connector-row')).toHaveCount(0);
      await expect(page.getByTestId('connect-worker')).toHaveCount(0);
    });

    test(`a Connect without connector says so (${v.view})`, async ({ page }) => {
      await page.route(/\/api\/v1\/clusters\/atelier\/connect(\?.*)?$/, async (route) => {
        const res = await route.fetch();
        const body = await res.json();
        body.items = [];
        body.total = 0;
        await route.fulfill({ response: res, json: body });
      });
      await page.goto(at(v.as));
      await expect(page.getByTestId('connect-clusters')).toBeVisible();
      await expect(page.getByTestId('connector-tile')).toHaveCount(0);
      await expect(page.getByTestId('connector-row')).toHaveCount(0);
      if (v.as === 'workers') {
        await expect(page.getByTestId('connect-workers')).toBeVisible();
        await expect(page.getByTestId('connect-empty')).toHaveCount(0);
      } else {
        await expect(page.getByTestId('connect-empty')).toContainText('ne contient aucun connecteur');
      }
    });

    test(`a filter without result (${v.view})`, async ({ page }) => {
      await page.goto(at(v.as, `${v.as ? '&' : ''}q=zzz-no-such-connector`));
      if (v.as === 'workers') {
        await expect(page.getByTestId('connect-workers-scope')).toContainText('tous les connecteurs que chaque worker tient');
        await expect(page.getByTestId('connect-worker').first()).toBeVisible();
        await expect(page.getByTestId('connect-empty')).toHaveCount(0);
      } else {
        await expect(page.getByTestId('connect-empty')).toContainText('Aucun connecteur ne correspond');
        await expect(page.getByTestId('connect-empty')).toHaveCount(1);
      }
    });

    test(`a Connect cluster that does not answer keeps its card and the view (${v.view})`, async ({ page }) => {
      await silentConnect(page);
      await page.goto(at(v.as));
      await expect(page.getByTestId('connect-cluster-error')).toBeVisible();
      await expect(page.getByTestId(v.view)).toHaveAttribute('aria-pressed', 'true');
      await expect(page.getByTestId('connect-health-open')).toBeVisible();
    });

    test(`a past date: no gesture of the batch, the export stays except by worker (${v.view})`, async ({ page }) => {
      await page.goto(`${LIST}?connect=main&at=${Date.now() - 120_000}${v.as ? `&as=${v.as}` : ''}`);
      await expect(page.getByTestId('connect-clusters')).toBeVisible();
      await expect(page.getByTestId('connect-restart-failed')).toHaveCount(0);
      await expect(page.getByTestId('connect-bulk-open')).toHaveCount(0);
      await expect(page.getByTestId('export-button')).toHaveCount(v.as === 'workers' ? 0 : 1);
    });
  }
});

test.describe('critères C4b : première vue', () => {
  test('1440 x 900, the tiles: 35 commands at most in the first screen, the rows aside', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(LIST);
    await expect(page.getByTestId('connector-tile').first()).toBeVisible();
    await expect(page.getByTestId('action-bar')).toBeVisible();
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('tbody, [data-testid="menu-band"], [data-testid="side-panel"]') && e.getBoundingClientRect().top < 900).length);
    expect(n, 'visible commands').toBeGreaterThan(0);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
  });

  for (const v of VIEWS) {
    test(`1280 px, nothing overflows in width (${v.view})`, async ({ page }) => {
      await page.setViewportSize({ width: 1280, height: 800 });
      await page.goto(at(v.as));
      await expect(page.getByTestId('action-bar')).toBeVisible();
      await expect(page.getByTestId('connect-clusters')).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
      const bar = (await page.getByTestId('action-bar').boundingBox())!;
      expect(bar.x + bar.width).toBeLessThanOrEqual(1280.5);
    });
  }
});
