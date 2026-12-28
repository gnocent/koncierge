import { expect, type Locator, type Page } from '@playwright/test';

// The guard « nothing overflows » of the dashboard blocks, shared by the specs of the forms: the checks of one block at each of its sizes
// (rectangles only, no clock, no threshold in ms, no order). `drawing` and `sel` say, for each form, what its drawing is.
export const headers = async (page: Page) => {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' };
};
export const base = (cluster?: string) => (cluster ? `/api/v1/clusters/${cluster}/dashboard` : '/api/v1/dashboard');

/** A block of the dashboard of a cluster (`global` for the global one), by the real route. */
export async function put(page: Page, cluster: string | undefined, id: string, block: Record<string, unknown>) {
  return page.request.put(`${base(cluster)}/blocks/${id}`, { data: { clusters: [cluster ?? 'demo'], reduce: 'each', window: 'now', ...block }, headers: await headers(page) });
}

/** Takes every block off a board. */
export async function empty(page: Page, cluster?: string) {
  const view = await (await page.request.get(base(cluster))).json();
  for (const b of view.blocks ?? []) await page.request.delete(`${base(cluster)}/blocks/${b.id}`, { headers: await headers(page) });
}

export const cells = (page: Page) => page.getByTestId('dashboard-cell');

export const fits = '../captures/v046-rendus'; // the repository's captures/, not versioned
export type Size = { w: number; h: number };
/** The three sizes of a form (smallest, default, biggest), read from the catalogue the API serves with the board. */
export async function sizesOf(page: Page, form: string): Promise<Size[]> {
  const view = await (await page.request.get(base('demo'))).json();
  const f = (view.forms ?? []).find((x: { name: string }) => x.name === form);
  expect(f, `the catalogue of the API lists the form ${form}`).toBeTruthy();
  return [f.min, f.default, f.max] as Size[];
}
// The drawing of each form, inside the cell.
export const drawing = (cell: Locator, form: string) =>
  ({
    indicator: cell.getByTestId('dashboard-indicators'),
    line: cell.getByTestId('answer-chart-bare'),
    bars: cell.getByTestId('answer-chart-bare'),
    heat: cell.getByTestId('dashboard-heat'),
    peaks: cell.getByTestId('dashboard-peaks'),
    flow: cell.getByTestId('flow-chart-two'),
    cluster_state: cell.getByTestId('dashboard-clusters'),
    multiples: cell.getByTestId('dashboard-multiples'),
    treemap: cell.getByTestId('dashboard-treemap'),
    topology: cell.getByTestId('dashboard-topology'),
    thread: cell.getByTestId('dashboard-thread'),
    events: cell.getByTestId('dashboard-events'),
    saturation: cell.getByTestId('dashboard-saturation'),
    partitions: cell.getByTestId('dashboard-partitions'),
    matrix: cell.getByTestId('dashboard-matrix'),
    calendar: cell.getByTestId('dashboard-calendar'),
    quadrant: cell.getByTestId('dashboard-quadrant'),
    ranking: cell.getByTestId('dashboard-ranking'),
    beforeafter: cell.getByTestId('dashboard-beforeafter'),
    waterfall: cell.getByTestId('dashboard-waterfall'),
    deviation: cell.getByTestId('dashboard-deviation'),
    balance: cell.getByTestId('dashboard-balance'),
    horizon: cell.getByTestId('dashboard-horizon'),
    cumulative: cell.getByTestId('dashboard-cumulative'),
    candles: cell.getByTestId('dashboard-candles'),
    ridges: cell.getByTestId('dashboard-ridges'),
    parallel: cell.getByTestId('dashboard-parallel'),
    marimekko: cell.getByTestId('dashboard-marimekko'),
  })[form]!;
export type Box = { x: number; y: number; width: number; height: number };
export const rect = async (l: Locator): Promise<Box> => {
  const b = await l.boundingBox();
  expect(b, 'the element has a rectangle').not.toBeNull();
  return b as Box;
};
export const apart = (a: Box, b: Box) => a.x + a.width <= b.x + 1 || b.x + b.width <= a.x + 1 || a.y + a.height <= b.y + 1 || b.y + b.height <= a.y + 1;
export const inside = (a: Box, b: Box) => a.x >= b.x - 1 && a.y >= b.y - 1 && a.x + a.width <= b.x + b.width + 1 && a.y + a.height <= b.y + b.height + 1;

/** The page with the column of the assistant open: the narrowest grid. */
export async function openNarrow(page: Page, path: string) {
  await page.goto(path);
  const toggle = page.getByTestId('assistant-toggle');
  if ((await toggle.getAttribute('aria-pressed')) !== 'true') await toggle.click();
  await expect(page.getByTestId('assistant-panel')).toBeVisible();
}

/** No text cut: every visible text of the block lies inside the cell and inside each ancestor that clips (overflow, enclosing svg), to 1 px.
 * A text shortened on purpose by an ellipsis is allowed when it carries its whole version in a tip; a figure never is. */
export async function noTextCut(cell: Locator, form: string, size: string) {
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
      // A text cut by an ellipsis inside the cell is judged on its clipping box below (its rectangle runs past the cell, the eye does not see it).
      const pastCell = !within(t, cellBox);
      let ellipsis = false;
      for (let n: Element | null = el; n && !bad; n = n.parentElement) {
        const cs = getComputedStyle(n);
        const clips = n instanceof SVGSVGElement || cs.overflowX !== 'visible' || cs.overflowY !== 'visible';
        if (clips && n !== root.parentElement) {
          const c = box(n.getBoundingClientRect());
          if (!within(t, c)) {
            bad = `outside the clipping <${n.tagName.toLowerCase()}> ${fmt(c)}`;
            ellipsis = (cs.textOverflow === 'ellipsis' || text.includes('…')) && within(c, cellBox);
          }
        }
        if (n === root) break;
      }
      if (!bad && pastCell) bad = `outside the cell ${fmt(cellBox)}`;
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
export async function filling(cell: Locator, form: string, body: Box): Promise<number> {
  const shapes = ':is(path,polyline,polygon,rect,circle)';
  const sel: Record<string, string> = {
    indicator: `[data-testid=dashboard-indicators] .fig, [data-testid=dashboard-indicators] svg ${shapes}`,
    // A curve's drawing is the whole plot area: axes and grid count with the strokes.
    line: `[data-testid=chart-plot] ${shapes}, [data-testid=chart-plot] line.grid, [data-testid=chart-plot] text.ax, line.grid, text.ax`,
    bars: '.track, [data-testid=dashboard-more]',
    heat: '[data-testid=heat-row], [data-testid=dashboard-more]',
    peaks: '[data-testid=peaks-row], [data-testid=dashboard-more]',
    flow: '[data-testid=flow-chart-two] svg :is(rect,path)', // the nodes (rect) and the ribbons (path), not the labels
    cluster_state: '[data-testid=dashboard-cluster-row], [data-testid=dashboard-cluster-row] *, [data-testid=dashboard-more]',
    // The tiles are the drawing: small curves and « + N », tiles of the treemap, frames of the racks and their brokers.
    multiples: '[data-testid=multiples-tile] rect, [data-testid=multiples-more] rect',
    treemap: '[data-testid=treemap-tile]',
    topology: '[data-testid=topology-broker] :is(rect,path)',
    // Like a curve, the plot area is the drawing: ribbons, grid and the hour ticks.
    thread: '[data-testid=dashboard-thread] svg path, [data-testid=dashboard-thread] line.grid, [data-testid=dashboard-thread] text.tick',
    // The lanes and the marks they carry; the rows of disks and the trajectories beside them.
    events: '[data-testid=events-lane], [data-testid=events-segment], [data-testid=events-instant], [data-testid=events-pile]',
    saturation: '[data-testid=dashboard-saturation-row], [data-testid=dashboard-saturation-trajectory]',
    partitions: '[data-testid=dashboard-partitions-bar] rect:not([fill=transparent]), [data-testid=partitions-time-cell]',
    // The rows of groups, the names of the topics and the bubbles between them.
    matrix: '[data-testid=dashboard-matrix-row], [data-testid=dashboard-matrix-topic], [data-testid=dashboard-matrix-bubble]',
    calendar: '[data-testid=dashboard-calendar-cell]',
    // The band of balance and the bars of the objects measured against it.
    balance: '[data-testid=balance-band], [data-testid=balance-bar]',
    // `.plot` goes on the shapes drawn (curves, candles, ridges, lines, cells), never on a container, which would always be full.
    cumulative: '[data-testid=dashboard-cumulative] .plot',
    candles: '[data-testid=dashboard-candles] .plot',
    ridges: '[data-testid=dashboard-ridges] .plot',
    parallel: '[data-testid=dashboard-parallel] .plot',
    marimekko: '[data-testid=dashboard-marimekko] .plot',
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
export async function checkFits(cell: Locator, form: string, drawn = true, size = '') {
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
 * `only`: the smallest size alone; `filled: false`: a drawing that keeps its size in a bigger block; `each` adds checks of a test to every size (its index in the form's three sizes). */
export async function sweep(page: Page, form: string, cluster: string | undefined, id: string, block: Record<string, unknown>, path: string, opts: { drawn?: boolean; filled?: boolean; only?: boolean; ready?: () => Promise<void>; each?: (cell: Locator, i: number, size: string) => Promise<void> } = {}) {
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
    if (i === 2 && opts.drawn !== false && opts.filled !== false) expect.soft(fill, `${form} fill at ${size} (all sizes ${fills.join(' ')})`).toBeGreaterThanOrEqual(0.7);
  }
  await empty(page, cluster);
}
