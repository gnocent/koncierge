import { test, expect, type Locator, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { llmPort } from './ports';

// The personal dashboard (lot 3): the empty board and its proposals, the gestures and the undo, the global board, the forms not yet drawn,
// an object that left the collection and a cluster that cannot be reached. Everything runs on the simulated clusters of the e2e server;
// the blocks are written by the real routes of the dashboard. Each test empties the boards it uses before and after itself.
const shots = '../captures/dashboard-lot3'; // the repository's captures/, not versioned
const headers = async (page: Page) => {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' };
};
const base = (cluster?: string) => (cluster ? `/api/v1/clusters/${cluster}/dashboard` : '/api/v1/dashboard');

/** A block of the dashboard of a cluster (`global` for the global one), by the real route. */
async function put(page: Page, cluster: string | undefined, id: string, block: Record<string, unknown>) {
  return page.request.put(`${base(cluster)}/blocks/${id}`, { data: { clusters: [cluster ?? 'demo'], reduce: 'each', window: 'now', ...block }, headers: await headers(page) });
}
const partitions = (cluster: string) => ({ form: 'indicator', object: 'cluster', selection: { mode: 'names', names: [cluster] }, measure: 'cluster_partitions', clusters: [cluster] });
const issues = (cluster: string) => ({ ...partitions(cluster), measure: 'cluster_issues' });

/** Takes every block off a board. */
async function empty(page: Page, cluster?: string) {
  const view = await (await page.request.get(base(cluster))).json();
  for (const b of view.blocks ?? []) await page.request.delete(`${base(cluster)}/blocks/${b.id}`, { headers: await headers(page) });
}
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

const cells = (page: Page) => page.getByTestId('dashboard-cell');
const order = async (page: Page) => cells(page).evaluateAll((els) => els.map((e) => e.getAttribute('data-block')));
const gesture = async (cell: Locator, name: string) => {
  await cell.hover();
  await cell.getByTestId(`dashboard-${name}`).click();
};

test('an empty board of a cluster proposes three blocks and says what to ask; adding one makes the star appear', async ({ page }) => {
  await page.goto('/c/demo/dashboard');
  await expect(page.getByTestId('dashboard-title')).toContainText('Mon tableau · demo');
  await expect(page.getByTestId('dashboard-proposal')).toHaveCount(3);
  await expect(page.getByTestId('dashboard-hint')).toContainText('Dis à l’assistant');
  await expect(page.getByTestId('dashboard-star')).toHaveCount(0);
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

  await gesture(cells(page).nth(1), 'up');
  await expect.poll(() => order(page)).toEqual(['a2', 'a1']);

  const before = (await (await page.request.get(base('banc'))).json()).blocks.find((b: { id: string }) => b.id === 'a2');
  await gesture(cells(page).first(), 'bigger');
  await expect
    .poll(async () => (await (await page.request.get(base('banc'))).json()).blocks.find((b: { id: string }) => b.id === 'a2').w)
    .toBeGreaterThan(before.w);

  await gesture(cells(page).first(), 'remove');
  await expect(cells(page)).toHaveCount(1);
  await page.screenshot({ path: `${shots}/2-gestes.png`, fullPage: true });

  // A board emptied by a gesture offers its three proposals again.
  await gesture(cells(page).first(), 'remove');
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
  await expect(card.getByTestId('pin-bubble')).toContainText('Épinglé à ton tableau de demo');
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

test('the pin of the Lag tile of a group puts its indicator on the board of its cluster', async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 950 });
  const blocks = async (): Promise<Record<string, unknown>[]> => (await (await page.request.get(base('demo'))).json()).blocks ?? [];
  const before = (await blocks()).length;
  await page.goto('/c/demo/g/analytics');
  // The pin shows at the hover of the tile, in the live view only.
  await page.getByTestId('group-tile-lag').hover();
  const pin = page.getByTestId('group-pin-lag');
  await expect(pin).toBeVisible({ timeout: 30_000 });
  await pin.click();
  await expect(page.getByTestId('pin-bubble')).toContainText('Épinglé à ton tableau de demo');
  await page.screenshot({ path: `${shots}/11-punaise.png` });
  // Pinned once; a click on the words of the bubble stays on the group, it does not follow the link of the tile.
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
// open). The sets are fixed by the API; the checks bear on rectangles only, with no clock, no threshold in ms and no order.
const fits = '../captures/dashboard-lot4e'; // the repository's captures/, not versioned
type Size = { w: number; h: number };
/** The three sizes of a form (smallest, default, biggest), read from the catalogue the API serves with the board. */
async function sizesOf(page: Page, form: string): Promise<Size[]> {
  const view = await (await page.request.get(base('demo'))).json();
  const f = (view.forms ?? []).find((x: { name: string }) => x.name === form);
  expect(f, `the catalogue of the API lists the form ${form}`).toBeTruthy();
  return [f.min, f.default, f.max] as Size[];
}
// The drawing of each form, inside the cell.
const drawing = (cell: Locator, form: string) =>
  ({
    indicator: cell.getByTestId('dashboard-indicators'),
    line: cell.getByTestId('answer-chart-bare'),
    bars: cell.getByTestId('answer-chart-bare'),
    heat: cell.getByTestId('dashboard-heat'),
    flow: cell.getByTestId('flow-chart-two'),
    cluster_state: cell.getByTestId('dashboard-clusters'),
  })[form]!;
type Box = { x: number; y: number; width: number; height: number };
const rect = async (l: Locator): Promise<Box> => {
  const b = await l.boundingBox();
  expect(b, 'the element has a rectangle').not.toBeNull();
  return b as Box;
};
const apart = (a: Box, b: Box) => a.x + a.width <= b.x + 1 || b.x + b.width <= a.x + 1 || a.y + a.height <= b.y + 1 || b.y + b.height <= a.y + 1;
const inside = (a: Box, b: Box) => a.x >= b.x - 1 && a.y >= b.y - 1 && a.x + a.width <= b.x + b.width + 1 && a.y + a.height <= b.y + b.height + 1;

/** The page with the column of the assistant open: the narrowest grid. */
async function openNarrow(page: Page, path: string) {
  await page.goto(path);
  const toggle = page.getByTestId('assistant-toggle');
  if ((await toggle.getAttribute('aria-pressed')) !== 'true') await toggle.click();
  await expect(page.getByTestId('assistant-panel')).toBeVisible();
}

/** No text cut: every visible text of the block lies inside the cell and inside each ancestor that clips (overflow, enclosing svg), to 1 px.
 * A text shortened on purpose by an ellipsis is allowed when it carries its whole version in a tip; a figure never is. */
async function noTextCut(cell: Locator, form: string, size: string) {
  const cut = await cell.evaluate((root) => {
    type R = { l: number; t: number; r: number; b: number };
    const box = (b: DOMRect): R => ({ l: b.left, t: b.top, r: b.right, b: b.bottom });
    const within = (a: R, c: R) => a.l >= c.l - 1 && a.t >= c.t - 1 && a.r <= c.r + 1 && a.b <= c.b + 1;
    const fmt = (b: R) => `[${Math.round(b.l)},${Math.round(b.t)} ${Math.round(b.r - b.l)}x${Math.round(b.b - b.t)}]`;
    const cellBox = box(root.getBoundingClientRect());
    const figure = /^[\d\s.,:%+−–-]+(\s?[A-Za-zµ]{1,4}(\/[a-z]+)?)?$/;
    const hasTip = (e: Element | null) => {
      for (let n: Element | null = e; n; n = n.parentElement) {
        if (n.getAttribute('title') || n.getAttribute('aria-label') || n.getAttribute('aria-description')) return true;
        if (n.querySelector(':scope > title')) return true;
        if (n === root) break;
      }
      return false;
    };
    // Visible to the eye: displayed, not transparent, not a hidden-for-sighted text, not inside the gestures bar or a bubble.
    const visible = (e: Element, r: DOMRect) => {
      if (r.width < 1 || r.height < 1) return false;
      for (let n: Element | null = e; n; n = n.parentElement) {
        const cs = getComputedStyle(n);
        if (cs.display === 'none' || cs.visibility === 'hidden' || Number(cs.opacity) === 0) return false;
        if (cs.clipPath !== 'none') return false; // text kept for screen readers only (.sr: 1 px box, clip-path)
        const nb = n.getBoundingClientRect();
        if (n !== root && nb.width <= 2 && nb.height <= 2 && !(n instanceof SVGElement)) return false;
        const role = n.getAttribute('role');
        if (role === 'toolbar' || role === 'tooltip') return false;
        if (n === root) break;
      }
      return true;
    };
    const out: string[] = [];
    const check = (el: Element, text: string, r: DOMRect) => {
      if (!visible(el, r)) return;
      const t = box(r);
      const shape = el.closest('svg') ? 'svg' : 'html';
      let bad = '';
      if (!within(t, cellBox)) bad = `outside the cell ${fmt(cellBox)}`;
      let ellipsis = false;
      for (let n: Element | null = el; n && !bad; n = n.parentElement) {
        const cs = getComputedStyle(n);
        const clips = n instanceof SVGSVGElement || cs.overflowX !== 'visible' || cs.overflowY !== 'visible';
        if (clips && n !== root.parentElement) {
          const c = box(n.getBoundingClientRect());
          if (!within(t, c)) {
            bad = `outside the clipping <${n.tagName.toLowerCase()}> ${fmt(c)}`;
            ellipsis = cs.textOverflow === 'ellipsis' || text.includes('…');
          }
        }
        if (n === root) break;
      }
      if (!bad) return;
      if (ellipsis && hasTip(el) && !figure.test(text.trim())) return; // shortened on purpose, whole version in a tip
      out.push(`${shape} ${fmt(t)} "${text.trim()}" ${bad}`);
    };
    const w = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    for (let n = w.nextNode(); n; n = w.nextNode()) {
      const el = n.parentElement;
      const text = n.textContent ?? '';
      if (!el || !text.trim() || el.closest('svg') || el.closest('script,style')) continue;
      const range = document.createRange();
      range.selectNodeContents(n);
      check(el, text, range.getBoundingClientRect());
    }
    root.querySelectorAll('svg text').forEach((t) => {
      const text = t.textContent ?? '';
      if (text.trim()) check(t, text, t.getBoundingClientRect());
    });
    return out;
  });
  expect(cut, `${form} ${size}: no text cut (shape, rectangle [x,y w x h], text, then the rectangle that cuts it)`).toEqual([]);
}

/** The share of the body's height reached by what the form really draws (shapes of the svg, bars, rows, ribbons and nodes, figure and curve),
 * from its first top to its last bottom: the container is always full, only the drawing says whether the room is used. */
async function filling(cell: Locator, form: string, body: Box): Promise<number> {
  const shapes = ':is(path,polyline,polygon,rect,circle)';
  const sel: Record<string, string> = {
    indicator: `[data-testid=dashboard-indicators] .fig, [data-testid=dashboard-indicators] svg ${shapes}`,
    // A curve's drawing is the whole plot area: axes and grid count with the strokes.
    line: `[data-testid=chart-plot] ${shapes}, [data-testid=chart-plot] line.grid, [data-testid=chart-plot] text.ax, line.grid, text.ax`,
    bars: '.track, [data-testid=dashboard-more]',
    heat: '[data-testid=heat-row], [data-testid=dashboard-more]',
    flow: '[data-testid=flow-chart-two] svg :is(rect,path)', // the nodes (rect) and the ribbons (path), not the labels
    cluster_state: '[data-testid=dashboard-cluster-row], [data-testid=dashboard-cluster-row] *, [data-testid=dashboard-more]',
  };
  const span = await cell.evaluate(
    (root, q) => {
      let top = Infinity;
      let bottom = -Infinity;
      root.querySelectorAll(q).forEach((e) => {
        if (e.closest('defs,clipPath,mask,linearGradient')) return;
        const r = e.getBoundingClientRect();
        if (r.width <= 0 && r.height <= 0) return;
        const svg = e instanceof SVGElement && e.tagName.toLowerCase() === 'rect' ? e.ownerSVGElement : null;
        if (svg) {
          const s = svg.getBoundingClientRect();
          if (r.width >= s.width - 1 && r.height >= s.height - 1) return; // a background, not a drawing
        }
        top = Math.min(top, r.top);
        bottom = Math.max(bottom, r.bottom);
      });
      return { top, bottom };
    },
    sel[form],
  );
  if (span.bottom < span.top) return 0;
  return (Math.min(span.bottom, body.y + body.height) - Math.max(span.top, body.y)) / body.height;
}

/** The checks of one block at one size; `drawn` is false for a cluster that cannot be reached (nothing to draw). Returns the measure of the filling. */
async function checkFits(cell: Locator, form: string, drawn = true, size = '') {
  const body = cell.getByTestId('dashboard-body');
  const bodyBox = await rect(body);
  const over = await body.evaluate((e) => ({ h: e.scrollHeight - e.clientHeight, w: e.scrollWidth - e.clientWidth }));
  expect(over.h, 'the body does not overflow in height').toBeLessThanOrEqual(1);
  expect(over.w, 'the body does not overflow in width').toBeLessThanOrEqual(1);
  let fill = -1;
  if (drawn) {
    const draw = drawing(cell, form);
    await expect(draw).toBeVisible();
    const d = await rect(draw);
    expect(inside(d, await rect(cell)), 'the drawing stays in the cell').toBe(true);
    fill = await filling(cell, form, bodyBox);
    if (form === 'flow') {
      await expect(cell.getByTestId('flow-node').first()).toBeVisible();
      expect(apart(await rect(cell.getByTestId('flow-two-legend')), await rect(draw.locator('.plot'))), 'the legend does not cover the drawing').toBe(true);
    }
    if (form === 'indicator') {
      const v = cell.getByTestId('dashboard-indicators').locator('.fig').first();
      await expect(v).toBeVisible();
      const o = await v.evaluate((e) => e.scrollWidth - e.clientWidth);
      expect(o, 'the figure is not clipped').toBeLessThanOrEqual(1);
      expect(await v.innerText(), 'the figure has no ellipsis').not.toContain('…');
      // The curve beside the figure takes the room the figure leaves: figure + curve fill at least 80 % of the body width.
      const tile = cell.getByTestId('dashboard-indicators').locator('.tile[data-fit="right"]').first();
      if (await tile.count()) {
        const fw = (await rect(v)).width;
        const cw = (await rect(tile.locator('.draw svg').first())).width;
        expect(fw + cw, `${size}: the figure (${Math.round(fw)}) and the curve (${Math.round(cw)}) fill the body (${Math.round(bodyBox.width)})`).toBeGreaterThanOrEqual(0.8 * bodyBox.width);
      }
    }
  }
  await noTextCut(cell, form, size);
  // At the hover, the gestures bar, each of its buttons and the ↗ stay in the cell; the title is hidden or readable and apart from the bar.
  await cell.hover();
  const bar = cell.getByRole('toolbar');
  await expect(bar).toBeVisible();
  const cellBox = await rect(cell);
  expect(inside(await rect(bar), cellBox), `${form} ${size}: the gestures bar stays in the cell`).toBe(true);
  const buttons = bar.getByRole('button');
  for (let i = 0; i < (await buttons.count()); i++) expect(inside(await rect(buttons.nth(i)), cellBox), `${form} ${size}: button ${i} of the gestures stays in the cell`).toBe(true);
  const open = cell.getByTestId('dashboard-open');
  if (await open.count()) expect.soft(inside(await rect(open), cellBox), `${form} ${size}: the ↗ stays in the cell`).toBe(true);
  const title = cell.getByTestId('dashboard-block-title');
  const hidden = await title.evaluate((e) => {
    const cs = getComputedStyle(e);
    return cs.display === 'none' || cs.visibility === 'hidden';
  });
  if (!hidden) {
    const tb = await rect(title);
    expect.soft(tb.width, `${form} ${size}: a title kept at the hover is at least 24 px wide`).toBeGreaterThanOrEqual(24);
    expect.soft(apart(await rect(bar), tb), `${form} ${size}: the gestures do not cover the title`).toBe(true);
  }
  return fill;
}

/** Every size of a form on one block: the block is written, the page opened with the assistant, the checks and the capture made.
 * `only`: the smallest size alone; `each` adds checks of a test to every size (its index in the form's three sizes). */
async function sweep(page: Page, form: string, cluster: string | undefined, id: string, block: Record<string, unknown>, path: string, opts: { drawn?: boolean; only?: boolean; ready?: () => Promise<void>; each?: (cell: Locator, i: number, size: string) => Promise<void> } = {}) {
  const fills: string[] = [];
  const all = await sizesOf(page, form);
  for (const [i, s] of all.entries()) {
    if (opts.only && i > 0) break;
    expect((await put(page, cluster, id, { ...block, ...s })).ok()).toBe(true);
    await opts.ready?.();
    await openNarrow(page, path);
    const cell = cells(page).first();
    await expect(cell).toHaveCount(1);
    await expect(page.getByTestId('dashboard-block').first()).not.toHaveAttribute('data-state', 'error');
    if (opts.drawn !== false) await expect(drawing(cell, form)).toBeVisible();
    if (!cluster && form !== 'cluster_state') await expect(cell.getByTestId('dashboard-pastille')).toBeVisible();
    const size = `${s.w}x${s.h}`;
    const fill = await checkFits(cell, form, opts.drawn !== false, size);
    await opts.each?.(cell, i, size);
    await cell.screenshot({ path: `${fits}/${form}-${id}${opts.drawn === false ? '-perdu' : ''}-${size}.png` });
    fills.push(`${size}:${fill.toFixed(2)}`);
    // Nothing is left empty at the biggest size: what is drawn takes at least 70 % of the height of the body.
    if (i === 2 && opts.drawn !== false) expect.soft(fill, `${form} fill at ${size} (all sizes ${fills.join(' ')})`).toBeGreaterThanOrEqual(0.7);
  }
  await empty(page, cluster);
}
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

test('fits: an indicator is not clipped at its three sizes, global board with pastille and long title, then an unreachable cluster', async ({ page }) => {
  test.setTimeout(240_000);
  await sweep(page, 'indicator', undefined, 'f1', { ...partitions('demo'), title: longTitle }, '/dashboard');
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
  const n = hasMore ? Number(/\d+/.exec(await more.innerText())?.[0] ?? NaN) : 0;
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
  await sweep(page, 'cluster_state', undefined, 'f7', block, '/dashboard');
  // One cluster alone: the miniature is as wide as the row, the phrase under it. The phrase has the width of the row (it is not shortened
  // from the width of its own text), and in the miniature a rack name ends before the dot of its rack.
  const alone = { ...block, selection: { mode: 'names', names: ['demo'] }, clusters: ['demo'] };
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
    },
  });
});
