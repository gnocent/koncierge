import { test, expect, type Locator, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, openNarrow, sizesOf, sweep } from './dashboard-fit';

// The form `parallel` of the dashboard: one axis per measure, one line per object. Drawn without overflow at its three sizes; the screen is
// the answer the page received (axes, lines, holes, the broker with no replica, the first places); the hover and the focus read one line
// and its values; a click opens the page of the object. Run on `agents`, where one broker exports no CPU. The blocks are written by the
// real routes.
const cluster = 'agents';
const path = `/c/${cluster}/dashboard`;
const block = {
  form: 'parallel',
  object: 'broker',
  selection: { mode: 'top', n: 12, by: 'broker_replicas' },
  measure: 'broker_disk_ratio',
  measures: ['broker_replicas', 'broker_leaders', 'broker_process_cpu'],
  window: 'now',
};
const topics = { form: 'parallel', object: 'topic', selection: { mode: 'top', n: 8, by: 'topic_rate' }, measure: 'topic_rate', measures: ['topic_size', 'topic_readers'], window: 'now' };

type Row = { name: string; rack: string; empty: boolean; values: (number | null)[]; leads: number[] };
type Served = { axes: { measure: string; unit: string; max: number }[]; rows: Row[] };

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, cluster);
});
test.afterEach(async ({ page }) => {
  await empty(page, cluster);
});

/** The names of the brokers the API of the cluster gives. */
async function brokers(page: Page): Promise<string[]> {
  const got = await (await page.request.get(`/api/v1/clusters/${cluster}/brokers`)).json();
  return (got.brokers as { id: number }[]).map((b) => String(b.id)).sort();
}

/** Waits until the block of the brokers is complete: every broker, the CPU measured by some and not by all, and a first place to read. */
async function served(page: Page, id: string): Promise<Served> {
  const all = await brokers(page);
  let got: Served = { axes: [], rows: [] };
  await expect
    .poll(
      async () => {
        got = (await (await page.request.get(`${base(cluster)}/blocks/${id}/data`)).json()).parallel ?? got;
        const cpu = got.rows.map((r) => r.values[3]);
        return {
          brokers: got.rows.map((r) => r.name).sort(),
          axes: got.axes.filter((a) => a.max > 0).length,
          cpu: cpu.some((v) => v !== null),
          hole: cpu.some((v) => v === null),
          first: got.rows.some((r) => r.leads.length > 0),
        };
      },
      { timeout: 90_000, intervals: [2000] },
    )
    .toEqual({ brokers: all, axes: 4, cpu: true, hole: true, first: true });
  return got;
}

/** The last answer the page itself received for the block. To call before the page is opened. */
function received(page: Page, id: string) {
  let last: Served | undefined;
  page.on('response', async (r) => {
    if (!r.url().includes(`/blocks/${id}/data`) || !r.ok()) return;
    const got = await r.json().catch(() => undefined); // the page may be left before the body is read
    if (got?.parallel) last = got.parallel;
  });
  return () => last;
}

/** What the component says of its drawing. */
const screen = (cell: Locator) =>
  cell.getByTestId('dashboard-parallel').evaluate((root) => {
    const all = (e: Element, q: string) => [...e.querySelectorAll(q)];
    const attr = (e: Element, a: string) => e.getAttribute(a) ?? '';
    return {
      axes: all(root, '[data-testid=parallel-axis]').map((a) => ({
        measure: attr(a, 'data-measure'),
        max: Number(attr(a, 'data-max')),
        head: a.querySelector('text.max')?.textContent ?? '',
        x: Number(attr(a.querySelector('rect')!, 'x')) + Number(attr(a.querySelector('rect')!, 'width')) / 2,
      })),
      objects: all(root, '[data-testid=parallel-object]').map((o) => {
        const lines = all(o, 'path.line');
        return {
          name: attr(o, 'data-name'),
          rack: attr(o, 'data-rack'),
          empty: attr(o, 'data-empty') === 'true',
          lead: attr(o, 'data-lead') === 'true',
          pieces: Number(attr(o, 'data-pieces')),
          strong: lines.filter((p) => p.classList.contains('strong')).length,
          dashed: lines.filter((p) => p.classList.contains('dashed')).length,
          points: all(o, '[data-testid=parallel-point]').map((p) => ({ axis: Number(attr(p, 'data-axis')), value: Number(attr(p, 'data-value')), x: Number(attr(p, 'cx')) })),
          // The end of each command of each path: where the line really passes.
          paths: lines.map((p) =>
            attr(p, 'd')
              .split(/(?=[MC])/)
              .map((c) => Number(c.trim().slice(1).split(' ').pop()!.split(',')[0])),
          ),
        };
      }),
      names: all(root, '[data-testid=parallel-name]').map((n) => n.textContent ?? ''),
    };
  });

/** The runs of two values or more on consecutive axes, as axis numbers: the pieces of a line. */
function pieces(values: (number | null)[]): number[][] {
  const out: number[][] = [[]];
  values.forEach((v, i) => (v === null ? out.push([]) : out[out.length - 1].push(i)));
  return out.filter((p) => p.length > 1);
}

test('the brokers in parallel are drawn without overflow at their three sizes', async ({ page }) => {
  test.setTimeout(300_000);
  const sizes = await sizesOf(page, 'parallel');
  expect((await put(page, cluster, 'pl-fit', block)).ok()).toBe(true);
  const data = await served(page, 'pl-fit');
  await sweep(page, 'parallel', cluster, 'pl-fit', block, path, {
    each: async (cell, i) => {
      await expect(cell.getByTestId('dashboard-empty-series')).toHaveCount(0);
      await expect(cell.getByTestId('parallel-axis')).toHaveCount(data.axes.length);
      await expect(cell.getByTestId('parallel-object')).toHaveCount(data.rows.length);
      await expect(cell.getByTestId('parallel-link')).toHaveCount(data.rows.length);
      // The smallest sizes have no legend.
      await expect(cell.getByTestId('parallel-legend')).toHaveCount(sizes[i].w < 6 || sizes[i].h < 3 ? 0 : 1);
    },
  });
});

test('the screen is the answer the page received: axes, lines, holes and first places', async ({ page }) => {
  const [, , max] = await sizesOf(page, 'parallel');
  expect((await put(page, cluster, 'pl-same', { ...block, ...max })).ok()).toBe(true);
  await served(page, 'pl-same');
  const answer = received(page, 'pl-same');
  await openNarrow(page, path);
  const cell = cells(page).first();
  await expect(cell.getByTestId('dashboard-parallel')).toBeVisible();
  await expect(async () => {
    const data = answer()!;
    expect(data, 'the page received the data of the block').toBeTruthy();
    expect(data.rows.some((r) => r.values.includes(null)), 'the answer has a hole').toBe(true);
    const got = await screen(cell);
    expect(got.axes.map((a) => [a.measure, a.max])).toEqual(data.axes.map((a) => [a.measure, a.max]));
    for (const a of got.axes) expect(a.head, `the largest of ${a.measure} at its head`).toMatch(/\d/);
    expect(got.objects.map((o) => o.name).sort()).toEqual(data.rows.map((r) => r.name).sort());
    for (const r of data.rows) {
      const o = got.objects.find((x) => x.name === r.name)!;
      const known = r.values.flatMap((v, axis) => (v === null ? [] : [{ axis, value: v }]));
      const lead = r.leads.length >= 2;
      expect([o.rack, o.empty, o.lead], `broker ${r.name}: rack, empty, lead`).toEqual([r.rack, r.empty, lead]);
      expect(o.points.map(({ axis, value }) => ({ axis, value })), `broker ${r.name}: its points`).toEqual(known);
      // A hole cuts the line: its paths pass by the axes of each run and by no other.
      const runs = pieces(r.values);
      expect([o.pieces, o.paths.length], `broker ${r.name}: its pieces`).toEqual([runs.length, runs.length]);
      o.paths.forEach((xs, i) => {
        expect(xs.length, `broker ${r.name}: the axes of a piece`).toBe(runs[i].length);
        xs.forEach((x, k) => expect(Math.abs(x - got.axes[runs[i][k]].x), `broker ${r.name}: on its axis`).toBeLessThan(1));
      });
      expect(o.strong, `broker ${r.name}: drawn thick only as a lead`).toBe(lead ? o.paths.length : 0);
      expect(o.dashed, `broker ${r.name}: dashed only with no replica`).toBe(r.empty ? o.paths.length : 0);
    }
    const named = data.rows.filter((r) => (r.leads.length >= 2 || r.empty) && r.values.some((v) => v !== null));
    expect(got.names.length).toBe(named.length);
    for (const r of named) expect(got.names.some((n) => n === `broker ${r.name}` || n.startsWith(`broker ${r.name} `)), `broker ${r.name} is named`).toBe(true);
    for (const r of data.rows.filter((x) => x.empty)) expect(got.names.find((n) => n.startsWith(`broker ${r.name} `))).toMatch(/(vide|empty)$/);
  }).toPass();
});

test('the hover and the focus read one broker, and a click opens its page', async ({ page }) => {
  const [, , max] = await sizesOf(page, 'parallel');
  expect((await put(page, cluster, 'pl-read', { ...block, ...max })).ok()).toBe(true);
  await served(page, 'pl-read');
  const answer = received(page, 'pl-read');
  await openNarrow(page, path);
  const cell = cells(page).first();
  await expect(cell.getByTestId('parallel-axis')).toHaveCount(4);
  const tip = page.locator('#tip-bubble');
  const read = cell.getByTestId('parallel-read');
  const lines = cell.locator('[data-testid=dashboard-parallel] g.lines');
  const object = (name: string) => cell.locator(`[data-testid=parallel-object][data-name="${name}"]`);
  const shapes = (l: Locator) => l.locator('path.line').evaluateAll((p) => p.map((e) => e.getAttribute('d')));

  /** The line read is the one of this broker alone, its values written at each axis but the ones whose head already says them. */
  const reads = async (r: Row, data: Served) => {
    await expect(tip).toBeVisible({ timeout: 2000 });
    await expect(tip).toContainText(new RegExp(`broker ${r.name}\\b`, 'i'), { timeout: 2000 });
    await expect(read).toHaveCount(1, { timeout: 2000 });
    await expect(lines).toHaveClass(/\bdim\b/, { timeout: 2000 });
    expect(await shapes(read)).toEqual(await shapes(object(r.name)));
    const written = r.values.filter((v, i) => v !== null && v !== data.axes[i].max).length;
    await expect(read.getByTestId('parallel-value')).toHaveCount(written, { timeout: 2000 });
    for (const text of await read.getByTestId('parallel-value').allTextContents()) expect(text).toMatch(/\d/);
  };

  let target = '';
  let at = { x: 0, y: 0 };
  await expect(async () => {
    await page.mouse.move(0, 0);
    const data = answer()!;
    expect(data, 'the page received the data of the block').toBeTruthy();
    // Aimed where a broker is alone first, on the axis where the second is the furthest below: no other line is as close.
    const second = (i: number, r: Row) => Math.max(0, ...data.rows.filter((o) => o !== r).map((o) => o.values[i] ?? 0));
    const best = data.rows
      .flatMap((r) => r.leads.map((i) => ({ r, i, gap: 1 - second(i, r) / data.axes[i].max })))
      .sort((a, b) => b.gap - a.gap)[0];
    expect(best, 'a broker is alone first on an axis').toBeTruthy();
    const point = object(best.r.name).locator(`[data-testid=parallel-point][data-axis="${best.i}"]`);
    await point.scrollIntoViewIfNeeded();
    const box = (await point.boundingBox())!;
    at = { x: box.x + box.width / 2, y: box.y + box.height / 2 };
    await page.mouse.move(at.x, at.y);
    await reads(best.r, data);
    target = best.r.name;
  }).toPass();

  await page.mouse.move(0, 0);
  await expect(read).toHaveCount(0);
  await expect(lines).not.toHaveClass(/\bdim\b/);

  // The focus of the keyboard does the same, here on the broker whose line has a hole.
  await expect(async () => {
    const data = answer()!;
    const holed = data.rows.find((r) => r.values.includes(null))!;
    const link = object(holed.name).getByTestId('parallel-link');
    await link.blur();
    await link.focus();
    await reads(holed, data);
    await link.blur();
    await expect(read).toHaveCount(0, { timeout: 2000 });
  }).toPass();

  await expect(object(target).getByTestId('parallel-link')).toHaveAttribute('href', `/c/${cluster}/b/${target}`);
  await page.mouse.click(at.x, at.y);
  await expect(page).toHaveURL(new RegExp(`/c/${cluster}/b/${target}(\\?|$)`));
});

// The twelve brokers may have none first on two axes: among three of them (the fewest the form takes), one is.
test('a broker first on two axes at least is drawn thick and named', async ({ page }) => {
  const [, def] = await sizesOf(page, 'parallel');
  expect((await put(page, cluster, 'pl-lead', { ...block, ...def })).ok()).toBe(true);
  const all = (await served(page, 'pl-lead')).rows;
  // The broker that beats two others on the most axes, and those two others.
  const three = all
    .flatMap((r) => all.flatMap((a) => all.map((b) => [r, a, b])))
    .filter((t) => new Set(t).size === 3)
    .map(([r, a, b]) => ({ names: [r.name, a.name, b.name], won: r.values.filter((v, i) => v !== null && v > Math.max(a.values[i] ?? 0, b.values[i] ?? 0)).length }))
    .sort((x, y) => y.won - x.won)[0];
  expect(three.won, 'a broker beats two others on two axes').toBeGreaterThanOrEqual(2);
  expect((await put(page, cluster, 'pl-lead', { ...block, selection: { mode: 'names', names: three.names }, ...def })).ok()).toBe(true);
  const answer = received(page, 'pl-lead');
  await openNarrow(page, path);
  const cell = cells(page).first();
  await expect(cell.getByTestId('parallel-object')).toHaveCount(3);
  await expect(async () => {
    const data = answer()!;
    const leads = data.rows.filter((r) => r.leads.length >= 2).map((r) => r.name);
    expect(leads.length, 'the answer has a broker first on two axes').toBeGreaterThan(0);
    const got = await screen(cell);
    for (const o of got.objects) {
      expect(o.lead, `broker ${o.name}`).toBe(leads.includes(o.name));
      expect(o.strong, `broker ${o.name}: drawn thick only as a lead`).toBe(o.lead ? o.paths.length : 0);
    }
    for (const name of leads) expect(got.names.some((n) => n === `broker ${name}` || n.startsWith(`broker ${name} `)), `broker ${name} is named`).toBe(true);
    await expect(cell.getByTestId('parallel-legend')).toContainText(/trait épais\s: le premier d’au moins deux axes|thick line: first on two axes or more/, { timeout: 2000 });
  }).toPass();
});

test('topics on three axes are drawn with no legend of racks', async ({ page }) => {
  const [, def] = await sizesOf(page, 'parallel');
  expect((await put(page, cluster, 'pl-topics', { ...topics, ...def })).ok()).toBe(true);
  await expect
    .poll(
      async () => {
        const got: Served | undefined = (await (await page.request.get(`${base(cluster)}/blocks/pl-topics/data`)).json()).parallel;
        return got?.axes.filter((a) => a.max > 0).length ?? 0;
      },
      { timeout: 90_000, intervals: [2000] },
    )
    .toBe(3);
  const answer = received(page, 'pl-topics');
  await openNarrow(page, path);
  const cell = cells(page).first();
  await expect(cell.getByTestId('parallel-axis')).toHaveCount(3);
  await expect(async () => {
    const data = answer()!;
    expect(data.rows.length).toBeGreaterThan(0);
    const got = await screen(cell);
    expect(got.objects.map((o) => o.name).sort()).toEqual(data.rows.map((r) => r.name).sort());
    expect(got.objects.every((o) => o.rack === '' && !o.empty)).toBe(true);
  }).toPass();
  await expect(cell.locator('[data-testid=parallel-legend] i')).toHaveCount(0);
});

for (const [theme, file] of [
  ['light', 'clair'],
  ['dark', 'sombre'],
]) {
  test(`the capture of the brokers in parallel, theme ${theme}`, async ({ page }) => {
    const [, def] = await sizesOf(page, 'parallel');
    expect((await put(page, cluster, 'pl-shot', { ...block, ...def })).ok()).toBe(true);
    await served(page, 'pl-shot');
    await page.addInitScript((th) => localStorage.setItem('koncierge.theme', th), theme);
    await openNarrow(page, path);
    const cell = cells(page).first();
    await expect(cell.getByTestId('parallel-object').first()).toBeVisible();
    await cell.screenshot({ path: `../captures/v059-rendus/parallel-${file}.png` });
  });
}
