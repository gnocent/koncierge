import { test, expect, type Locator, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { llmPort } from './ports';
import { base, put, empty, cells, fits, drawing, rect, inside, sweep } from './dashboard-fit';

// The personal dashboard (lot 3): the empty board and its proposals, the gestures and the undo, the global board, the forms not yet drawn,
// an object that left the collection and a cluster that cannot be reached. Everything runs on the simulated clusters of the e2e server;
// the blocks are written by the real routes of the dashboard. Each test empties the boards it uses before and after itself.
const shots = '../captures/dashboard-lot3'; // the repository's captures/, not versioned
const partitions = (cluster: string) => ({ form: 'indicator', object: 'cluster', selection: { mode: 'names', names: [cluster] }, measure: 'cluster_partitions', clusters: [cluster] });
const issues = (cluster: string) => ({ ...partitions(cluster), measure: 'cluster_issues' });

const boards: (string | undefined)[] = ['demo', 'atelier', 'perdu', 'banc', 'wide', undefined];
const emptyAll = async (page: Page) => {
  for (const c of boards) await empty(page, c);
};

test.beforeEach(async ({ page }) => {
  await login(page);
  await emptyAll(page);
});
test.afterEach(async ({ page }) => {
  await emptyAll(page);
});

const order = async (page: Page) => cells(page).evaluateAll((els) => els.map((e) => e.getAttribute('data-block')));
const gesture = async (cell: Locator, name: string) => {
  await cell.hover();
  await cell.getByTestId(`dashboard-${name}`).click();
};

test('an empty board of a cluster proposes three blocks and says what to ask; the star is there before and after the first block', async ({ page }) => {
  await page.goto('/c/demo/dashboard');
  await expect(page.getByTestId('dashboard-title')).toContainText('Mon tableau · demo');
  await expect(page.getByTestId('dashboard-proposal')).toHaveCount(3);
  await expect(page.getByTestId('dashboard-hint')).toContainText('Dites à l’assistant');
  // The star does not wait for a board: it is how a person without one finds it.
  await expect(page.getByTestId('dashboard-star')).toBeVisible();
  await expect(page.getByTestId('dashboard-count')).toHaveCount(0); // an empty board says no count
  await page.screenshot({ path: `${shots}/1-vide.png`, fullPage: true });

  await page.getByTestId('dashboard-proposal').first().getByTestId('dashboard-add').click();
  await expect(cells(page)).toHaveCount(1);
  await expect(page.getByTestId('dashboard-block')).toHaveAttribute('data-state', 'ok');
  await expect(page.getByTestId('dashboard-star')).toBeVisible();
  await expect(page.getByTestId('dashboard-proposal')).toHaveCount(0);
  await page.screenshot({ path: `${shots}/1-ajoute.png`, fullPage: true });
});

test('the gestures move, resize and remove a block, and the undo goes back until there is nothing left, without an error', async ({ page }) => {
  // On banc, which no other test writes: the undo history holds only this test's own gestures.
  expect((await put(page, 'banc', 'a1', partitions('banc'))).ok()).toBe(true);
  expect((await put(page, 'banc', 'a2', issues('banc'))).ok()).toBe(true);
  await page.goto('/c/banc/dashboard');
  await expect(cells(page)).toHaveCount(2);
  expect(await order(page)).toEqual(['a1', 'a2']);

  // a1 and a2 sit side by side on the first row: one cell to the left, a2 covers a1, which goes below it.
  await cells(page).nth(1).focus();
  await page.keyboard.press('ArrowLeft');
  await expect.poll(() => order(page)).toEqual(['a2', 'a1']);

  const before = (await (await page.request.get(base('banc'))).json()).blocks.find((b: { id: string }) => b.id === 'a2');
  await cells(page).first().focus();
  await page.keyboard.press('Shift+ArrowRight');
  await expect
    .poll(async () => (await (await page.request.get(base('banc'))).json()).blocks.find((b: { id: string }) => b.id === 'a2').w)
    .toBeGreaterThan(before.w);

  await gesture(cells(page).first(), 'remove');
  await expect(cells(page)).toHaveCount(1);
  await page.screenshot({ path: `${shots}/2-gestes.png`, fullPage: true });

  // A board emptied by a gesture offers its three proposals again.
  await cells(page).first().focus();
  await page.keyboard.press('Delete');
  await expect(cells(page)).toHaveCount(0);
  await expect(page.getByTestId('dashboard-proposal')).toHaveCount(3);

  const undo = page.getByTestId('dashboard-undo');
  // Undo is disabled while a write and the reading of the scopes that follows it run: each click waits for it to come back, and the
  // loop ends on the server's 409, not on a disabled button sampled in the middle of a write.
  for (let i = 0; i < 40; i++) {
    await expect(undo).toBeEnabled();
    const [r] = await Promise.all([page.waitForResponse((r) => r.url().endsWith('/dashboard/undo')), undo.click()]);
    if (r.status() === 409) break;
  }
  await expect(undo).toBeDisabled();
  await expect(page.locator('.banner.warn')).toHaveCount(0);
});

test('the global board is empty without proposals; a block of a cluster carries the pastille of its cluster', async ({ page }) => {
  await page.goto('/dashboard');
  await expect(page.getByTestId('dashboard-title')).toContainText('Mon tableau · global');
  await expect(page.getByTestId('dashboard-hint')).toBeVisible();
  await expect(page.getByTestId('dashboard-proposal')).toHaveCount(0);
  await page.screenshot({ path: `${shots}/3-global-vide.png`, fullPage: true });

  expect((await put(page, undefined, 'g1', partitions('demo'))).ok()).toBe(true);
  await page.goto('/dashboard');
  await expect(cells(page)).toHaveCount(1);
  await expect(page.getByTestId('dashboard-pastille')).toHaveText('demo');
  await expect(page.getByTestId('dashboard-block')).toHaveAttribute('data-state', 'ok');
  await page.screenshot({ path: `${shots}/3-global.png`, fullPage: true });
});

test('a heat map draws a row per object, a cluster state a row per cluster', async ({ page }) => {
  test.setTimeout(150_000);
  expect((await put(page, 'demo', 'h1', { form: 'heat', object: 'group', selection: { mode: 'top', n: 3, by: 'group_lag' }, measure: 'group_lag', window: '1h' })).ok()).toBe(true);
  const route = '/api/v1/clusters/demo/dashboard/blocks/h1/data';
  const rowsOf = async () => ((await (await page.request.get(route)).json()).heat?.rows ?? []) as { cells: (number | null)[] }[];
  // The collection has to have drawn a point before the heat map has something to show.
  await expect.poll(async () => (await rowsOf()).some((r) => r.cells.some((c) => c !== null)), { timeout: 90_000, intervals: [2000] }).toBe(true);
  const expected = (await rowsOf()).length;
  await page.goto('/c/demo/dashboard');
  await expect(page.getByTestId('dashboard-block')).toHaveAttribute('data-state', 'ok');
  await expect(page.getByTestId('dashboard-heat')).toBeVisible();
  await expect(page.getByTestId('dashboard-heat').getByTestId('heat-row')).toHaveCount(expected);
  await page.screenshot({ path: `${shots}/8-chaleur.png`, fullPage: true });

  expect((await put(page, undefined, 'g2', { form: 'cluster_state', object: 'cluster', selection: { mode: 'names', names: ['demo', 'perdu'] }, measure: '', clusters: ['demo', 'perdu'] })).ok()).toBe(true);
  await page.goto('/dashboard');
  await expect(page.getByTestId('dashboard-clusters')).toBeVisible();
  const rows = page.getByTestId('dashboard-cluster-row');
  await expect(rows).toHaveCount(2);
  await expect(rows.nth(0)).toHaveAttribute('data-state', 'ok');
  await expect(rows.nth(0).getByTestId('dashboard-cluster-level')).toBeVisible();
  await expect(rows.nth(1)).toHaveAttribute('data-state', 'unreachable');
  await page.screenshot({ path: `${shots}/9-etat.png`, fullPage: true });
});

test('an object that has left the collection stays in its block, said absent from the collection', async ({ page }) => {
  test.setTimeout(150_000);
  const topic = `dash-gone-${Date.now().toString(36)}`;
  await act(page, { kind: 'topic.create', topic, partitions: 3, replication: 3 }, 'atelier');
  const block = { form: 'indicator', object: 'topic', selection: { mode: 'names', names: [topic] }, measure: 'topic_size', clusters: ['atelier'] };
  // The collection has to see the topic before a block can name it, and to have drawn a point of it before it leaves.
  await expect.poll(async () => (await put(page, 'atelier', 'd1', block)).status(), { timeout: 60_000, intervals: [1000] }).toBe(200);
  await page.goto('/c/atelier/dashboard');
  await expect(page.getByTestId('dashboard-block')).toHaveAttribute('data-state', 'ok');
  await expect(page.getByTestId('dashboard-gone')).toHaveCount(0);

  await act(page, { kind: 'topic.delete', topic }, 'atelier');
  await expect
    .poll(
      async () => {
        await page.reload();
        await expect(page.getByTestId('dashboard-block')).toBeVisible();
        return page.getByTestId('dashboard-gone').count();
      },
      { timeout: 90_000, intervals: [2000] },
    )
    .toBe(1);
  // The line says « 1 objet absent »; the name and the date are in its bubble (aria-description carries its text).
  await expect(page.getByTestId('dashboard-gone')).toContainText('1 objet absent');
  await expect(page.getByTestId('dashboard-gone')).toHaveAttribute('aria-description', new RegExp(`${topic} absent de la collecte depuis le`));
  await page.screenshot({ path: `${shots}/5-disparu.png`, fullPage: true });
});

test('a cluster that cannot be reached greys its block and dates it', async ({ page }) => {
  expect((await put(page, 'perdu', 'p1', partitions('perdu'))).ok()).toBe(true);
  await page.goto('/c/perdu/dashboard');
  const block = page.getByTestId('dashboard-block');
  await expect(block).toHaveAttribute('data-state', 'unreachable');
  await expect(block.getByTestId('dashboard-fresh')).toContainText('cluster injoignable');
  await page.screenshot({ path: `${shots}/6-injoignable.png`, fullPage: true });
});

test('the board opens while the assistant works, shows each block as it is placed and stays open at the end of the answer', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 950 });
  await page.goto('/c/demo');
  // Notes that a cell has been shown as just placed (data-live, kept only by an animation): no wait on a duration.
  await page.evaluate(() => {
    new MutationObserver(() => {
      if (document.querySelector('[data-testid="dashboard-cell"][data-live="1"]')) (window as any).__liveSeen = true;
    }).observe(document.documentElement, { subtree: true, attributes: true, attributeFilter: ['data-live'], childList: true });
  });
  await page.getByTestId('assistant-toggle').click();
  await page.getByTestId('assistant-input').fill('Épingle-moi deux indicateurs');
  await page.getByTestId('assistant-input').press('Enter');

  // The board opens at the first block, the answer is not finished.
  await expect(page).toHaveURL(/\/c\/demo\/dashboard$/);
  const live1 = page.locator('[data-testid="dashboard-cell"][data-block=live1]');
  await expect(live1).toBeVisible();
  await expect(page.getByTestId('assistant-panel')).not.toContainText('Les deux blocs');
  await expect(page.locator('[data-block=live2]')).toHaveCount(0);
  await page.waitForFunction(() => (window as any).__liveSeen === true);
  await page.screenshot({ path: `${shots}/7-direct.png`, fullPage: true });
  // The second turn of the model waits on this gate: until here, the second block and the answer cannot exist.
  expect((await page.request.get(`http://127.0.0.1:${llmPort}/release/direct`)).ok()).toBe(true);

  await expect(page.locator('[data-testid="dashboard-cell"][data-block=live2]')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('assistant-assistant').last()).toContainText('Les deux blocs', { timeout: 30_000 });
  await expect(cells(page)).toHaveCount(2);
  await expect(page).toHaveURL(/\/c\/demo\/dashboard$/);
  await expect(page.getByTestId('assistant-panel')).toBeVisible();
});

test('a curve of the assistant over 24 h is pinned to the board of its cluster; a curve of 30 minutes carries no pin', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 950 });
  await page.goto('/c/demo');
  // The demo cluster has a past of its own after a few seconds of its replay: two readings of a series at least.
  await expect
    .poll(async () => {
      const now = Date.now();
      const r = await page.request.get(`/api/v1/clusters/demo/series?kind=group_total&key=analytics&step=300&from=${now - 3_600_000}&to=${now}`);
      return r.ok() ? ((await r.json()).points?.length ?? 0) : 0;
    }, { timeout: 60_000, intervals: [1000] })
    .toBeGreaterThan(1);
  await page.getByTestId('assistant-toggle').click();
  const ask = async (q: string) => {
    await page.getByTestId('assistant-input').fill(q);
    await page.getByTestId('assistant-input').press('Enter');
  };
  const blocks = async () => ((await (await page.request.get(base('demo'))).json()).blocks ?? []).length;
  const before = await blocks();

  // A curve of the last 30 minutes: no pin.
  await ask('Montre la courbe du retard');
  const short = page.getByTestId('assistant-assistant').last().getByTestId('answer-chart');
  await expect(short).toBeVisible();
  await expect(short.getByTestId('pin-button')).toHaveCount(0);

  // A curve of the last 24 h: the pin writes the block, the bubble says where, its link opens the board.
  await ask('Montre la courbe à épingler');
  const card = page.getByTestId('assistant-assistant').last().getByTestId('answer-chart');
  await expect(card).toBeVisible();
  await expect(card.getByTestId('pin-button')).toBeVisible();
  await card.getByTestId('pin-button').click();
  await expect(card.getByTestId('pin-bubble')).toContainText('Épinglé à votre tableau de demo');
  await page.screenshot({ path: `${shots}/10-epingle.png`, fullPage: true });
  await card.getByTestId('pin-open').click();
  await expect(page).toHaveURL(/\/c\/demo\/dashboard$/);
  await expect(cells(page)).toHaveCount(before + 1);
  expect(await blocks()).toBe(before + 1);
  // The pinned curve is drawn in colour: the bare mode of a block once left its series without a stroke.
  const line = page.locator('[data-testid="dashboard-block"][data-form="line"]').last().getByTestId('chart-line').first();
  await expect(line).toBeVisible();
  expect(await line.evaluate((e) => getComputedStyle(e).stroke)).not.toBe('none');
});

test('the delay pin of the activity of a group puts its indicator on the board of its cluster', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 950 });
  const blocks = async (): Promise<Record<string, unknown>[]> => (await (await page.request.get(base('demo'))).json()).blocks ?? [];
  const before = (await blocks()).length;
  await page.goto('/c/demo/g/analytics');
  // The pin sits under the figures of the activity of the group, in the live view only.
  const pin = page.getByTestId('group-pin-lag');
  await expect(pin).toBeVisible({ timeout: 30_000 });
  await pin.click();
  await expect(page.getByTestId('pin-bubble')).toContainText('Épinglé à votre tableau de demo');
  await page.screenshot({ path: `${shots}/11-punaise.png` });
  // Pinned once; a click on the words of the bubble stays on the group, it does not leave it.
  await expect(pin).toBeDisabled();
  await page.getByTestId('pin-bubble').click({ position: { x: 8, y: 8 } });
  await expect(page).toHaveURL(/\/c\/demo\/g\/analytics(\?|$)/);
  const after = await blocks();
  expect(after).toHaveLength(before + 1);
  expect(after.find((b) => b.measure === 'group_delay')).toMatchObject({
    form: 'indicator',
    object: 'group',
    selection: { mode: 'names', names: ['analytics'] },
    reduce: 'each',
    window: 'now',
  });
  await page.getByTestId('pin-open').click();
  await expect(page).toHaveURL(/\/c\/demo\/dashboard$/);
  await expect(cells(page)).toHaveCount(before + 1);
});

// Lot 4e: every block is readable and does not overflow at each of its three sizes, in the narrowest grid (the column of the assistant
// open). The sets are fixed by the API; the checks bear on rectangles only, with no clock, no threshold in ms and no order. The helpers (`sweep`, `checkFits`…) are in dashboard-fit.ts.
const longTitle = 'Un titre très long, coupé au milieu sans toucher les gestes'; // 60 characters at most
// A series has to have drawn a point before a line or a heat map has something to show.
const points = (cluster: string, id: string, heat: boolean) => async () => {
  const route = `${base(cluster)}/blocks/${id}/data`;
  await expect
    .poll(
      async () => {
        const d = await (await fetch0(route)).json();
        return heat ? (d.heat?.rows ?? []).some((r: { cells: (number | null)[] }) => r.cells.some((c) => c !== null)) : (d.objects ?? []).some((o: { points?: unknown[] }) => (o.points?.length ?? 0) > 1);
      },
      { timeout: 90_000, intervals: [2000] },
    )
    .toBe(true);
};
let fetch0: (u: string) => Promise<{ json: () => Promise<any> }>;
test.beforeEach(({ page }) => {
  fetch0 = (u) => page.request.get(u);
});

test('the curve of an indicator and the line of a block say the value and the time under the pointer in the bubble', async ({ page }) => {
  test.setTimeout(240_000);
  const ind = { form: 'indicator', object: 'broker', selection: { mode: 'top', n: 1, by: 'broker_disk' }, measure: 'broker_disk', window: '1h' };
  const line = { form: 'line', object: 'broker', selection: { mode: 'top', n: 2, by: 'broker_disk' }, measure: 'broker_disk', window: '1h' };
  expect((await put(page, 'demo', 'r1', ind)).ok()).toBe(true);
  expect((await put(page, 'demo', 'r2', line)).ok()).toBe(true);
  await points('demo', 'r1', false)();
  await points('demo', 'r2', false)();
  await page.goto('/c/demo/dashboard');
  const bubble = page.getByTestId('readout');
  const spark = page.locator('[data-block=r1] [data-testid$=-serie]').first();
  await spark.scrollIntoViewIfNeeded();
  const sb = (await spark.boundingBox())!;
  await page.mouse.move(sb.x + sb.width / 2, sb.y + sb.height / 2);
  await page.mouse.move(sb.x + sb.width / 2 + 1, sb.y + sb.height / 2);
  await expect(bubble).toBeVisible();
  await expect(bubble).toContainText(/\d/);
  const plot = page.locator('[data-block=r2]').getByTestId('chart-plot');
  await plot.scrollIntoViewIfNeeded();
  const pb = (await plot.boundingBox())!;
  await page.mouse.move(pb.x + pb.width / 2, pb.y + pb.height / 2);
  await page.mouse.move(pb.x + pb.width / 2 + 1, pb.y + pb.height / 2);
  await expect(bubble).toBeVisible();
  await expect(bubble).not.toHaveText('');
  await expect(plot.locator(':scope > title')).toHaveCount(0);
});

test('fits: an indicator is not clipped at its three sizes, global board with pastille and long title, then an unreachable cluster', async ({ page }) => {
  test.setTimeout(240_000);
  // A figure alone keeps its 24 px, whatever the size of its block (0.59): it does not fill the biggest.
  await sweep(page, 'indicator', undefined, 'f1', { ...partitions('demo'), title: longTitle }, '/dashboard', { filled: false });
  // The smallest block of the global board, with the pastille of its cluster and a short title: the ↗ and the gestures stay in it.
  await sweep(page, 'indicator', undefined, 'f9', { ...partitions('demo'), title: 'Partitions' }, '/dashboard', { only: true });
  await sweep(page, 'indicator', 'perdu', 'f2', partitions('perdu'), '/c/perdu/dashboard', { drawn: false });
  // One figure with its series: the curve beside it takes the room the figure leaves.
  await sweep(page, 'indicator', 'demo', 'f8', { form: 'indicator', object: 'broker', selection: { mode: 'top', n: 1, by: 'broker_disk' }, measure: 'broker_disk', window: '1h' }, '/c/demo/dashboard', { ready: points('demo', 'f8', false) });
});

test('fits: a line of four objects at its three sizes, long title', async ({ page }) => {
  test.setTimeout(300_000);
  const block = { form: 'line', object: 'broker', selection: { mode: 'top', n: 4, by: 'broker_disk' }, measure: 'broker_disk', window: '1h', title: longTitle };
  expect((await put(page, 'demo', 'f3', block)).ok()).toBe(true);
  await points('demo', 'f3', false)();
  await sweep(page, 'line', 'demo', 'f3', block, '/c/demo/dashboard');
});

/** The lines of a list cut by the end: what is shown and the « + N autres » add up to the objects of the selection, nothing is cut by the body. */
const listCut = (kind: 'bars' | 'heat', expected: number) => async (cell: Locator, i: number, size: string) => {
  const rows = kind === 'bars' ? cell.getByTestId('chart-bar') : cell.locator('[data-testid=heat-row]:not(.fold)');
  const shown = await rows.count();
  const more = cell.getByTestId('dashboard-more');
  const hasMore = (await more.count()) > 0;
  if (i === 0) await expect(more, `${kind} ${size}: the smallest size cuts the list and says « + N autres »`).toBeVisible();
  const n = hasMore ? Number(/\d+/.exec((await more.textContent()) ?? '')?.[0] ?? NaN) : 0; // a line of the page, or of the drawing
  expect(shown + n, `${kind} ${size}: ${shown} lines shown + ${n} more = the ${expected} objects`).toBe(expected);
  const body = await rect(cell.getByTestId('dashboard-body'));
  for (let k = 0; k < shown; k++) expect(inside(await rect(rows.nth(k)), body), `${kind} ${size}: line ${k} is not cut by the body`).toBe(true);
  if (hasMore) expect(inside(await rect(more), body), `${kind} ${size}: the « + N autres » line is not cut by the body`).toBe(true);
};
// The topics of the e2e cluster: many enough to be cut by the end (the selections of groups are four).
// The simulated cluster `wide` (2,000 topics) carries them: `demo` has only six.
const topicCount = async (page: Page) => ((await (await page.request.get('/api/v1/clusters/wide/topics?limit=10000')).json()).items as unknown[]).length;

test('fits: bars of ten topics at their three sizes, cut by the end and said', async ({ page }) => {
  test.setTimeout(240_000);
  const topics = await topicCount(page);
  expect(topics, 'the cluster wide has more than ten topics').toBeGreaterThan(10);
  const block = { form: 'bars', object: 'topic', selection: { mode: 'top', n: 10, by: 'topic_size' }, measure: 'topic_size', window: 'now' };
  await sweep(page, 'bars', 'wide', 'f4', block, '/c/wide/dashboard', { each: listCut('bars', Math.min(10, topics)) });
});

test('fits: a heat map of thirty topics at its three sizes, cut by the end and said', async ({ page }) => {
  test.setTimeout(300_000);
  const topics = await topicCount(page);
  expect(topics, 'the cluster wide has more than ten topics').toBeGreaterThan(10);
  const block = { form: 'heat', object: 'topic', selection: { mode: 'top', n: 30, by: 'topic_size' }, measure: 'topic_size', window: '1h' };
  expect((await put(page, 'wide', 'f5', block)).ok()).toBe(true);
  await points('wide', 'f5', true)();
  await sweep(page, 'heat', 'wide', 'f5', block, '/c/wide/dashboard', { each: listCut('heat', Math.min(30, topics)) });
});

test('fits: a flow at its three sizes, the legend under the drawing', async ({ page }) => {
  test.setTimeout(240_000);
  const block = { form: 'flow', object: 'topic', selection: { mode: 'top', n: 10, by: 'topic_rate' }, measure: '', window: 'now' };
  await sweep(page, 'flow', 'demo', 'f6', block, '/c/demo/dashboard');
});

test('fits: a cluster state, with the cluster that cannot be reached, at its three sizes', async ({ page }) => {
  test.setTimeout(240_000);
  const block = { form: 'cluster_state', object: 'cluster', selection: { mode: 'names', names: ['demo', 'perdu'] }, measure: '', clusters: ['demo', 'perdu'] };
  // Whatever the height of a card, what it says keeps off its edges.
  const tight = (cell: Locator) =>
    cell.evaluate((root) =>
      [...root.querySelectorAll('[data-testid=dashboard-cluster-row][data-state=ok]')].flatMap((card) => {
        const c = card.getBoundingClientRect();
        return [...card.querySelectorAll('.name, .verdict, .cause, .range, .mini')].flatMap((e) => {
          const r = e.getBoundingClientRect();
          return r.height && (r.top < c.top + 3 || r.bottom > c.bottom - 3) ? [`${e.className} at ${Math.round(r.top - c.top)} to ${Math.round(r.bottom - c.top)} of ${Math.round(c.height)}`] : [];
        });
      }),
    );
  await sweep(page, 'cluster_state', undefined, 'f7', block, '/dashboard', { each: async (cell, _i, size) => expect(await tight(cell), `two clusters at ${size}`).toEqual([]) });
  // One cluster alone: the miniature is as wide as the row, the phrase under it. The phrase has the width of the row (it is not shortened
  // from the width of its own text), and in the miniature a rack name ends before the dot of its rack.
  const alone = { ...block, selection: { mode: 'names', names: ['demo'] }, clusters: ['demo'] };
  let disksChecked = 0; // the sizes where the check of the disks was played
  await sweep(page, 'cluster_state', undefined, 'f8', alone, '/dashboard', {
    each: async (cell, _i, size) => {
      const got = await cell.evaluate((root) => {
        const out: string[] = [];
        root.querySelectorAll<HTMLElement>('[data-layout=stack] .cause').forEach((c) => {
          const bot = c.parentElement!;
          if (c.clientWidth < bot.clientWidth * 0.8) out.push(`phrase ${c.clientWidth} px in a row of ${bot.clientWidth} px: « ${c.textContent} »`);
        });
        root.querySelectorAll('[data-testid=fleet-miniature] text.rk').forEach((t) => {
          const dot = t.nextElementSibling;
          if (dot && t.getBoundingClientRect().right > dot.getBoundingClientRect().left) out.push(`rack name ${t.textContent} under its dot`);
        });
        return out;
      });
      expect(got, `cluster alone at ${size}`).toEqual([]);
      expect(await tight(cell), `cluster alone at ${size}`).toEqual([]);
      // Without the small drawing, a card that has the room for a line still says the disks.
      const row = cell.getByTestId('dashboard-cluster-row').first();
      if ((await row.getByTestId('fleet-miniature').count()) === 0 && ((await row.boundingBox())?.height ?? 0) >= 92) {
        disksChecked++;
        await expect(row.getByTestId('dashboard-cluster-disk'), `disks said without the drawing at ${size}`).toBeVisible();
      }
    },
  });
  expect(disksChecked, 'a size has a card without its drawing and with the room for the disks: the check was played').toBeGreaterThanOrEqual(1);
});
