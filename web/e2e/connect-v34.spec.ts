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
    await expect(box.getByTestId('connect-advice-failed')).toBeVisible();
    await openFilters(page);
    await page.getByTestId('connect-state-FAILED').click();
    await expect(page).toHaveURL(/state=FAILED/);
    await expect(page).toHaveURL(/q=sink/);
    await expect(page).toHaveURL(/sort=name/);
    await expect(page.getByTestId('connect-row').first()).toBeVisible();
    await expect(page.locator('[data-testid="connect-row"]:not([data-state="FAILED"])')).toHaveCount(0);
  });

  test('a Connect cluster that does not answer: the state is bad, the advice opens its health, its banner stays in the content', async ({ page }) => {
    await silentConnect(page);
    await page.goto(LIST);
    await expect(page.getByTestId('connect-top-workers')).toHaveAttribute('data-niveau', 'bad');
    await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'bad');
    const box = await todo(page);
    await expect(box.getByTestId('connect-advice-down')).toContainText('main');
    await box.getByTestId('connect-advice-down-open').click();
    await expect(page).toHaveURL(/health=main/);
    await expect(page.getByTestId('connect-health')).toBeVisible();
  });

  test('the help is a bubble of the title', async ({ page }) => {
    await page.goto(LIST);
    // 0.60: the « ? » of the title is the Explain button, which keeps the words of the bubble.
    await expect(page.getByTestId('aide-bouton')).toHaveAttribute('aria-description', /Kafka Connect/);
  });
});

test.describe('critères C4b : bandeau', () => {
  const FIGURES = ['tasks', 'lag', 'workers'];

  test('a verdict and three figures, those of the totals of the list, each with a label', async ({ page }) => {
    const list = await readList(page);
    await page.goto(LIST);
    await expect(page.getByTestId('connect-band-verdict')).toHaveAttribute('data-niveau', 'bad');
    await expect(page.getByTestId('connect-band-verdict')).toContainText(`${list.counts.FAILED} connecteur sur ${list.counts.ALL} en échec`);
    for (const id of FIGURES) await expect(page.getByTestId(`connect-top-${id}`)).not.toHaveText('');
    await expect(page.getByTestId('connect-top-tasks')).toContainText(/\d+ tâches? sur \d+/);
    await expect(page.getByTestId('connect-top-workers')).toContainText(/\d+ workers?/);
  });

  test('a click on a line of the drawing chooses it and keeps the other filters', async ({ page }) => {
    await page.goto(`${LIST}?q=sink&sort=name`);
    const line = page.getByTestId('connect-row').nth(1);
    const name = await line.getAttribute('data-connector');
    await line.click();
    await expect(line).toHaveAttribute('aria-pressed', 'true');
    await expect(page).toHaveURL(new RegExp(`peek=${name}`));
    await expect(page).toHaveURL(/q=sink/);
    await expect(page).toHaveURL(/sort=name/);
  });

  test('a figure leads to what explains it: the sorted table, or the workers in the view one is in', async ({ page }) => {
    await page.goto(`${LIST}?as=table`);
    await page.getByTestId('connect-top-workers').click();
    await expect(page).toHaveURL(/health=main/);
    await expect(page).toHaveURL(/as=table/);
    await expect(page.getByTestId('connect-table')).toBeVisible();
    await page.goto(`${LIST}?as=workers`);
    await page.getByTestId('connect-top-tasks').click();
    await expect(page).toHaveURL(/sort=failed_tasks/);
    await expect(page).toHaveURL(/as=table/);
    await expect(page.getByTestId('connect-table')).toBeVisible();
  });

  test('at 1280 px no figure overlaps its neighbour and the page does not scroll sideways', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(LIST);
    await expect(page.getByTestId('connect-band')).toBeVisible();
    const boxes = [];
    for (const id of FIGURES) {
      const tile = (await page.getByTestId(`connect-top-${id}`).boundingBox())!;
      const v = (await page.getByTestId(`connect-top-${id}`).locator('b').first().boundingBox())!;
      expect(v.x + v.width, `${id}: the figure stays in its place`).toBeLessThanOrEqual(tile.x + tile.width + 0.5);
      expect(v.x, id).toBeGreaterThanOrEqual(tile.x - 0.5);
      boxes.push(tile);
    }
    for (let i = 1; i < boxes.length; i++) if (Math.abs(boxes[i].y - boxes[i - 1].y) < 1) expect(boxes[i].x, `figure ${i} starts after figure ${i - 1}`).toBeGreaterThanOrEqual(boxes[i - 1].x + boxes[i - 1].width - 0.5);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
  });
});

test.describe('the Connect clusters at the head and in the ways', () => {
  test('one cluster: its version in the figure of the workers and the button of its health', async ({ page }) => {
    await page.goto(LIST);
    await expect(page.getByTestId('connect-top-workers')).toContainText('Connect 3.9.0, répond');
    const open = page.getByTestId('connect-health-open');
    await expect(open).toHaveCount(1);
    await expect(open).toContainText('main');
    // It opens the health; it does not filter the list.
    await open.click();
    await expect(page).toHaveURL(/health=main/);
    await expect(page).not.toHaveURL(/in=/);
    await expect(open).toHaveAttribute('aria-pressed', 'true');
  });

  test('several clusters: one button each, counted in the figure, and the page does not scroll sideways', async ({ page }) => {
    await page.route(/\/api\/v1\/clusters\/atelier\/connect(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      const first = body.clusters[0];
      body.clusters = [first, { ...first, name: 'connect-with-a-very-long-name-'.repeat(4) }, { ...first, name: 'third' }];
      await route.fulfill({ response: res, json: body });
    });
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(LIST);
    await expect(page.getByTestId('connect-health-open')).toHaveCount(3);
    await expect(page.getByTestId('connect-top-workers')).toContainText('3 Connect, tous répondent');
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
  });

  test('a cluster that does not answer: the figure and the verdict say it, and its health button stays', async ({ page }) => {
    await silentConnect(page);
    await page.goto(LIST);
    await expect(page.getByTestId('connect-top-workers')).toHaveAttribute('data-niveau', 'bad');
    await expect(page.getByTestId('connect-top-workers')).toContainText('ne répond pas');
    await expect(page.getByTestId('connect-band-verdict')).toContainText('main ne répond pas depuis');
    await page.getByTestId('connect-view-workers').click();
    await expect(page.getByTestId('connect-cluster-error')).toHaveAttribute('data-reason', 'unreachable');
    await expect(page.getByTestId('connect-cluster-error')).toContainText('muet');
    await expect(page.getByTestId('connect-health-open')).toHaveCount(1);
  });
});

test.describe('line « Filtrer » of the list (C4b.5, C4b.6)', () => {
  const rows = (page: Page) => page.getByTestId('connect-row');
  // Under 13 connectors the line is there only with a filter: `q=-` keeps the four of them.
  const FILTERED = `${LIST}?q=-`;

  test('a state: one choice, its count in the title, its token and its removal, the address as in the v33', async ({ page }) => {
    const list = await readList(page);
    await page.goto(FILTERED);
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
    await page.goto(FILTERED);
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

  test('a class: chosen in the drawer with its count, it has its token, the address keeps `class`', async ({ page }) => {
    await page.goto(FILTERED);
    await view(page, 'connect-view-table');
    await openFilters(page);
    await expect(page.getByTestId('connect-class-chosen')).toHaveCount(0);
    await page.getByTestId('filter-drawer').getByText('JdbcSourceConnector · 1').click();
    await expect(page).toHaveURL(/class=/);
    await expect(rows(page)).toHaveCount(1);
    await expect(page.getByTestId('connect-class-chosen')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('connect-class-chosen-retirer').click();
    await expect(page).not.toHaveURL(/class=/);
    await expect(rows(page)).toHaveCount(4);
  });

  test('the sort is in the heads of the table, the drawer closed', async ({ page }) => {
    await page.goto(`${LIST}?as=table`);
    await expect(page.getByTestId('filter-drawer')).toHaveCount(0);
    await page.getByTestId('sort-name').click();
    await expect(page).toHaveURL(/sort=name/);
    await expect(page.locator('th[data-head="name"]')).toHaveAttribute('aria-sort', /ascending|descending/);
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
  test('the drawing is the view of the screen, one line per connector listed and no box; the address does not say `as`', async ({ page }) => {
    await page.goto(LIST);
    await expect(page.getByTestId('connect-view-draw')).toHaveAttribute('aria-pressed', 'true');
    const lines = page.getByTestId('connect-row');
    await expect(lines.first()).toBeVisible();
    const n = await lines.count();
    await expect(page.locator('[data-testid^="connect-pick"]')).toHaveCount(0);
    await expect(page.getByTestId('connect-table')).toHaveCount(0);
    await view(page, 'connect-view-table');
    await expect(page).toHaveURL(/as=table/);
    await expect(page.getByTestId('connect-table')).toBeVisible();
    await expect(lines).toHaveCount(n);
    await view(page, 'connect-view-draw');
    await expect(page).not.toHaveURL(/as=/);
    await expect(page.getByTestId('connect-table')).toHaveCount(0);
    await expect(lines).toHaveCount(n);
  });

  test('an unknown `as` gives the drawing, `as=table` the table, and the table is the last of the switch', async ({ page }) => {
    await page.goto(`${LIST}?as=unknown`);
    await expect(page.getByTestId('connect-view-draw')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('connect-row').first()).toBeVisible();
    await expect(page.getByTestId('connect-table')).toHaveCount(0);
    await page.goto(`${LIST}?as=table`);
    await expect(page.getByTestId('connect-view-table')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('connect-table')).toBeVisible();
    const drawFirst = await page.getByTestId('connect-view-draw').evaluate((a) => {
      const b = document.querySelector('[data-testid="connect-view-table"]')!;
      return !!(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING);
    });
    expect(drawFirst).toBe(true);
  });

  test('a reader sees no box and no bar of the batch, in the drawing nor in the table', async ({ page }) => {
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await page.goto('/c/pilote/connect?connect=main');
    await expect(page.getByTestId('connect-row').first()).toBeVisible();
    await expect(page.getByTestId('bulk-bar')).toHaveCount(0);
    await view(page, 'connect-view-table');
    await expect(page.getByTestId('connect-row')).toHaveCount(4);
    await expect(page.getByTestId('bulk-bar')).toHaveCount(0);
    await expect(page.locator('[data-testid^="connect-pick"]')).toHaveCount(0);
  });

  test('a line opens its connector and the address keeps the view', async ({ page }) => {
    await page.goto(LIST);
    const line = page.getByTestId('connect-row').nth(1);
    const name = await line.getAttribute('data-connector');
    await line.click();
    await expect(page).not.toHaveURL(/as=/);
    await expect(page).toHaveURL(new RegExp(`peek=${name}`));
    await expect(page.getByTestId('connect-view-draw')).toHaveAttribute('aria-pressed', 'true');
  });

  test('a name of 120 characters is cut with its whole name said, and the drawing stays in the page', async ({ page }) => {
    const long = 'x'.repeat(50) + '-long-connector-name-' + 'y'.repeat(49);
    await page.route(/\/api\/v1\/clusters\/atelier\/connect(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.items[0].name = long;
      await route.fulfill({ response: res, json: body });
    });
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto(LIST);
    const line = page.locator(`[data-testid="connect-row"][data-connector="${long}"]`);
    await expect(line).toBeVisible();
    expect(long.length).toBe(120);
    await expect(line).toHaveAttribute('aria-label', long);
    expect(await line.textContent()).toContain('…');
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
  });

  test('the line of the chosen connector is marked, and the column counts its tasks', async ({ page }) => {
    await page.goto(LIST);
    const marked = page.locator('[data-testid="connect-row"][aria-pressed="true"]');
    // With nothing chosen, the first failed one is shown in the column.
    await expect(marked).toHaveCount(1);
    await expect(marked).toHaveAttribute('data-state', 'FAILED');
    const second = page.getByTestId('connect-row').nth(1);
    const name = await second.getAttribute('data-connector');
    await second.click();
    await expect(marked).toHaveCount(1);
    await expect(marked).toHaveAttribute('data-connector', name!);
    await expect(page.getByTestId('connector-side-tasks')).toContainText(/\d+\s\/\s\d+/);
  });

  test('a filter that matches nothing: one empty message in the tiles, one in the table', async ({ page }) => {
    await page.goto(`${LIST}?q=zzz-no-such-connector`);
    await expect(page.getByTestId('connect-row')).toHaveCount(0);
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
    await expect(page.getByTestId('connect-row').first()).toHaveCount(0);
    await page.getByTestId('connect-empty-clear').click();
    await expect(page).not.toHaveURL(/q=/);
    await expect(page).toHaveURL(/sort=name/);
    await expect(page.getByTestId('connect-empty')).toHaveCount(0);
    await expect(page.getByTestId('connect-row').first()).toBeVisible();
    await page.goto(`${LIST}?as=table&q=zzz-no-such-connector&state=FAILED&win=7d`);
    await page.getByTestId('connect-empty-clear').click();
    await expect(page).not.toHaveURL(/q=|state=/);
    await expect(page).toHaveURL(/as=table/);
    await expect(page).toHaveURL(/win=7d/);
    await expect(page.getByTestId('connect-empty')).toHaveCount(0);
    await expect(page.getByTestId('connect-row').first()).toBeVisible();
  });

  test('leaving the table closes the form of the batch without writing and keeps the boxes the user took off', async ({ page }) => {
    const writes: string[] = [];
    page.on('request', (r) => {
      if (r.method() !== 'GET' && r.url().includes('/api/')) writes.push(`${r.method()} ${r.url()}`);
    });
    await page.goto('/c/pilote/connect?connect=main');
    await view(page, 'connect-view-table');
    const box = page.getByTestId('connect-pick-main/orders-source');
    // Nothing is ticked by itself.
    await expect(page.getByTestId('bulk-bar')).toHaveAttribute('data-n', '0');
    await page.getByTestId('connect-pick-all').check();
    await expect(page.getByTestId('bulk-bar')).toHaveAttribute('data-n', '4');
    await box.uncheck();
    await expect(page.getByTestId('bulk-bar')).toHaveAttribute('data-n', '3');
    await page.getByTestId('bulk-op-pause').click();
    await expect(page.getByTestId('bulk-op-pause')).toHaveAttribute('aria-pressed', 'true');
    await view(page, 'connect-view-draw');
    await expect(page.getByTestId('bulk-bar')).toHaveCount(0);
    await expect(page.getByTestId('connect-row')).toHaveCount(4);
    await view(page, 'connect-view-table');
    await expect(box).not.toBeChecked();
    await expect(page.getByTestId('bulk-bar')).toHaveAttribute('data-n', '3');
    await expect(page.getByTestId('bulk-op-pause')).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByTestId('bulk-preview')).toBeDisabled();
    expect(writes).toEqual([]);
  });

  test('boxes ticked are forgotten when the filter changed meanwhile, and the operation chosen does not survive a new selection', async ({ page }) => {
    const writes: string[] = [];
    page.on('request', (r) => {
      if (['POST', 'PUT', 'DELETE'].includes(r.method()) && r.url().includes('/api/')) writes.push(`${r.method()} ${r.url()}`);
    });
    await page.goto('/c/pilote/connect?connect=main&as=table&q=-');
    const box = page.getByTestId('connect-pick-main/orders-source');
    await box.check();
    await expect(page.getByTestId('bulk-bar')).toHaveAttribute('data-n', '1');
    await page.getByTestId('bulk-op-pause').click();
    await view(page, 'connect-view-draw');
    await openFilters(page);
    await page.getByTestId('connect-state-FAILED').click();
    await expect(page).toHaveURL(/state=FAILED/);
    await view(page, 'connect-view-table');
    // Nothing ticked: the bar of the gestures says nothing.
    await expect(page.getByTestId('connect-table')).toBeVisible();
    await expect(page.getByTestId('bulk-bar')).toHaveAttribute('data-n', '0');
    await expect(page.getByTestId('bulk-bar')).toBeHidden();
    await view(page, 'connect-view-draw');
    await page.getByTestId('connect-state-FAILED-retirer').click();
    await expect(page).not.toHaveURL(/state=/);
    await view(page, 'connect-view-table');
    await expect(box).not.toBeChecked();
    await expect(page.getByTestId('bulk-bar')).toHaveAttribute('data-n', '0');
    await expect(page.getByTestId('bulk-op-pause')).toHaveAttribute('aria-pressed', 'false');
    expect(writes).toEqual([]);
  });

  test('« Redémarrer N échecs… » from the table arrives with the failed ones ticked and the restart chosen, the preview closed and nothing written', async ({ page }) => {
    const writes: string[] = [];
    page.on('request', (r) => {
      if (['POST', 'PUT', 'DELETE'].includes(r.method()) && r.url().includes('/api/')) writes.push(`${r.method()} ${r.url()}`);
    });
    await page.goto('/c/pilote/connect?connect=main&as=table');
    // Nothing is ticked by itself.
    await expect(page.getByTestId('connect-row').first()).toBeVisible();
    await expect(page.getByTestId('bulk-bar')).toHaveAttribute('data-n', '0');
    await page.getByTestId('connect-pick-all').check();
    await expect(page.getByTestId('bulk-count')).toBeVisible();
    await page.getByTestId('bulk-op-stop').click();
    await expect(page.getByTestId('bulk-op-stop')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('connect-restart-failed').click();
    await expect(page).toHaveURL(/state=FAILED/);
    await expect(page.getByTestId('bulk-op-restart_failed')).toHaveAttribute('aria-pressed', 'true');
    for (const op of ['pause', 'resume', 'stop']) await expect(page.getByTestId(`bulk-op-${op}`)).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByTestId('bulk-preview')).toBeEnabled();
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
  test('the view by worker is the second axis, and follows the filters and the export of the list', async ({ page }) => {
    await page.goto(`${LIST}?as=workers&q=sink`);
    await expect(page.getByTestId('connect-view-workers')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('connect-worker').first()).toBeVisible();
    const ids = await page.locator('[data-testid^="connect-view-"][aria-pressed]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')));
    expect(ids).toEqual(['connect-view-tiles', 'connect-view-workers', 'connect-view-draw', 'connect-view-table']);
    await expect(page.getByTestId('connect-filter')).toHaveValue('sink');
    await expect(page.getByTestId('export-button')).toHaveCount(1);
    await expect(page.getByTestId('connect-empty')).toHaveCount(0);
    await expect(page.getByTestId('connect-next')).toHaveCount(0);
    await expect(page.getByTestId('bulk-bar')).toHaveCount(0);
  });

  test('one line per worker of the cluster, and a held task chooses its connector', async ({ page }) => {
    const health = await readHealth(page);
    const workers = health.clusters.find((c) => c.name === 'main')!.workers;
    expect(workers.length).toBeGreaterThan(0);
    await page.goto(`${LIST}?as=workers`);
    await expect(page.getByTestId('connect-worker')).toHaveCount(workers.length);
    for (const w of workers) await expect(page.locator(`[data-testid="connect-worker"][data-worker="${w.id}"]`)).toBeVisible();
    await expect(page.getByTestId('connect-worker').first()).toContainText(/\d+ tâches?/);
    const held = workers.flatMap((w) => w.held ?? []);
    expect(held.length).toBeGreaterThan(0);
    await page.getByTestId('connect-worker-held').first().click();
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
    await expect(page.getByTestId('connect-row').first()).toBeVisible();
    await view(page, 'connect-view-table');
    await expect(page.getByTestId('connect-table')).toBeVisible();
    expect(calls).toBe(0);
    await view(page, 'connect-view-workers');
    await expect(page.getByTestId('connect-worker').first()).toBeVisible();
    expect(calls).toBeGreaterThan(0);
    const inView = calls;
    await view(page, 'connect-view-tiles');
    await expect(page.getByTestId('connect-row').first()).toBeVisible();
    await page.waitForLoadState('networkidle');
    expect(calls).toBe(inView);
  });

  test('a worker without task keeps its line and says so', async ({ page }) => {
    await rewriteHealth(page, (b) => {
      const w = b.clusters[0].workers[0];
      w.tasks = {};
      w.connectors = 0;
      w.held = [];
      w.held_more = 0;
    });
    await page.goto(`${LIST}?as=workers`);
    const line = page.getByTestId('connect-worker').first();
    await expect(line).toContainText(/0 tâches?/);
    await expect(line.getByTestId('connect-worker-held')).toHaveCount(0);
  });

  test('a Connect cluster never read gets no line of worker', async ({ page }) => {
    await rewriteHealth(page, (b) => {
      for (const c of b.clusters) Object.assign(c, { reachable: false, state: 'never_read', workers: [] });
    });
    await page.goto(`${LIST}?as=workers`);
    await expect(page.getByTestId('connect-view-workers')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('connect-cards')).toBeVisible();
    await page.waitForLoadState('networkidle');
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
    await expect(page.locator('[data-testid="connect-row"]:not([data-state="FAILED"])')).toHaveCount(0);
    await expect(page.getByTestId('bulk-bar')).toBeVisible();
    await expect(page.getByTestId('action-preview')).toHaveCount(0);
    expect(sent.length).toBe(0);
  });

  test('« Gestes par lot… » leaves the view by worker for the Table, nothing written', async ({ page }) => {
    const sent = writes(page);
    await page.goto(`${LIST}?connect=main&as=workers`);
    await expect(page.getByTestId('connect-worker').first()).toBeVisible();
    await page.getByTestId('connect-bulk-open').click();
    await expect(page).toHaveURL(/as=table/);
    await expect(page).not.toHaveURL(/as=workers/);
    await expect(page.getByTestId('connect-table')).toBeVisible();
    // Arrived by the entry of the bar: nothing ticked, and a box brings the gestures.
    await expect(page.getByTestId('bulk-bar')).toHaveAttribute('data-n', '0');
    await page.getByTestId('connect-pick-all').check();
    await expect(page.getByTestId('bulk-bar')).toBeVisible();
    await expect(page.getByTestId('action-preview')).toHaveCount(0);
    expect(sent.length).toBe(0);
  });

  test('a reader and a past date have neither', async ({ page }) => {
    await page.goto(`${LIST}?connect=main&at=${Date.now() - 120_000}`);
    await expect(page.getByTestId('connect-band')).toBeVisible();
    await expect(page.getByTestId('connect-restart-failed')).toHaveCount(0);
    await expect(page.getByTestId('connect-bulk-open')).toHaveCount(0);
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await page.goto(`${LIST}?connect=main`);
    await expect(page.getByTestId('connect-band')).toBeVisible();
    await expect(page.getByTestId('connect-restart-failed')).toHaveCount(0);
    await expect(page.getByTestId('connect-bulk-open')).toHaveCount(0);
  });
});

// v34 C4b.21: the awkward cases and the criteria of the list.
const VIEWS = [
  { as: '', view: 'connect-view-draw' },
  { as: 'workers', view: 'connect-view-workers' },
  { as: 'table', view: 'connect-view-table' },
];
const at = (as: string, more = '') => `${LIST}?${as ? `as=${as}` : ''}${more}`;

test.describe('critères C4b : cas gênants', () => {
  for (const v of VIEWS) {
    test(`a cluster without Kafka Connect: one sentence and no list (${v.view})`, async ({ page }) => {
      await page.goto(`/c/banc/connect${v.as ? `?as=${v.as}` : ''}`);
      await expect(page.getByTestId('connect-none')).toContainText('ne déclare pas de Kafka Connect');
      await expect(page.getByTestId('connect-band')).toHaveCount(0);
      await expect(page.getByTestId('connect-row')).toHaveCount(0);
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
      await expect(page.getByTestId('connect-band')).toBeVisible();
      await expect(page.getByTestId('connect-row')).toHaveCount(0);
      await expect(page.getByTestId('connect-empty')).toContainText('ne contient aucun connecteur');
    });

    test(`a filter without result (${v.view})`, async ({ page }) => {
      await page.goto(at(v.as, `${v.as ? '&' : ''}q=zzz-no-such-connector`));
      await expect(page.getByTestId('connect-empty')).toContainText('Aucun connecteur ne correspond');
      await expect(page.getByTestId('connect-empty')).toHaveCount(1);
      await expect(page.getByTestId('connect-worker')).toHaveCount(0);
    });

    test(`a Connect cluster that does not answer is said and keeps the view (${v.view})`, async ({ page }) => {
      await silentConnect(page);
      await page.goto(at(v.as));
      await expect(page.getByTestId('connect-top-workers')).toHaveAttribute('data-niveau', 'bad');
      await expect(page.getByTestId(v.view)).toHaveAttribute('aria-pressed', 'true');
      await expect(page.getByTestId('connect-health-open')).toBeVisible();
    });

    test(`a past date: no gesture of the batch, the export stays (${v.view})`, async ({ page }) => {
      await page.goto(`${LIST}?connect=main&at=${Date.now() - 120_000}${v.as ? `&as=${v.as}` : ''}`);
      await expect(page.getByTestId('connect-band')).toBeVisible();
      await expect(page.getByTestId('connect-restart-failed')).toHaveCount(0);
      await expect(page.getByTestId('connect-bulk-open')).toHaveCount(0);
      await expect(page.getByTestId('export-button')).toHaveCount(1);
    });
  }
});

test.describe('critères C4b : première vue', () => {
  test('1440 x 900, the drawing: 35 commands at most in the first screen, the rows aside', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(LIST);
    await expect(page.getByTestId('connect-row').first()).toBeVisible();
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
      await expect(page.getByTestId('connect-band')).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
      const bar = (await page.getByTestId('action-bar').boundingBox())!;
      expect(bar.x + bar.width).toBeLessThanOrEqual(1280.5);
    });
  }
});
