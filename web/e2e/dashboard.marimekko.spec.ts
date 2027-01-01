import { test, expect, type Locator, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, openNarrow, sizesOf, sweep } from './dashboard-fit';

// The form `marimekko` of the dashboard: one column per topic of `lente`, as wide as its size, one cell per broker. Two partitions of
// web.clickstream.raw.v1 are very heavy and broker 7 has been emptied. The screen is compared with the answer the page itself has received.
const cluster = 'lente';
const block = { form: 'marimekko', object: 'topic', selection: { mode: 'top', n: 12, by: 'topic_size' }, measure: 'topic_size', window: 'now', clusters: [cluster] };
const path = `/c/${cluster}/dashboard`;

type Part = { name: string; rack: string; empty: boolean };
type Topic = { name: string; bytes: number; gap: string; cells: { bytes: number; hot: boolean }[] };
type Served = { marimekko?: { by: string; parts: Part[]; topics: Topic[] } };

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, cluster);
});
test.afterEach(async ({ page }) => empty(page, cluster));

/** The sizes come from the current topology, but `lente` takes minutes to start: the block has its columns once it has them. */
async function served(page: Page, id: string) {
  await expect
    .poll(async () => ((await (await page.request.get(`${base(cluster)}/blocks/${id}/data`)).json()) as Served).marimekko?.topics.length ?? 0, { timeout: 600_000, intervals: [5_000] })
    .toBeGreaterThan(1);
}

/** The last answer of the block that the page has received. */
function received(page: Page, id: string) {
  const last: { data: Served } = { data: {} };
  page.on('response', async (r) => {
    if (!r.url().includes(`/blocks/${id}/data`) || !r.ok()) return;
    try {
      last.data = (await r.json()) as Served;
    } catch {
      // The page left before the body was read: the next answer replaces it.
    }
  });
  return last;
}

const columnsOnScreen = (cell: Locator) =>
  cell.getByTestId('marimekko-column').evaluateAll((els) =>
    els.map((e) => ({
      name: e.getAttribute('data-name')!,
      bytes: Number(e.getAttribute('data-bytes')),
      gap: e.getAttribute('data-gap')!,
      others: Number(e.getAttribute('data-others')),
      width: Number(e.querySelector('rect.plot')?.getAttribute('width')),
      outlined: e.querySelectorAll('rect.hot').length,
      cells: Array.from(e.querySelectorAll('[data-testid=marimekko-cell]'), (c) => ({
        part: c.getAttribute('data-part')!,
        bytes: Number(c.getAttribute('data-bytes')),
        hot: c.getAttribute('data-hot') === 'true',
      })),
    })),
  );

/** A cell is outlined when its broker holds twice the equal share of its rack, known when every broker of the rack holds some of the topic. */
const twice = (parts: Part[], t: Topic, i: number) => {
  const rack = t.cells.filter((_, k) => parts[k].rack === parts[i].rack).map((c) => c.bytes);
  return t.cells[i].hot && rack.every((b) => b > 0) && (t.cells[i].bytes * rack.length) / rack.reduce((a, b) => a + b, 0) >= 2;
};

/** The columns the answer gives, given the names the drawing keeps as their own: the rest is summed into one, last and unnamed. */
function expected(s: Served, kept: string[]) {
  const { parts, topics } = s.marimekko!;
  const rest = topics.filter((t) => !kept.includes(t.name));
  const column = (name: string, list: Topic[]) => {
    const sums = parts.map((p, i) => ({ part: p.name, bytes: list.reduce((a, t) => a + t.cells[i].bytes, 0), hot: name !== '' && list[0].gap !== 'missing' && list[0].cells[i].hot }));
    const gap = (['missing', 'kept'] as const).find((g) => list.some((t) => t.gap === g)) ?? '';
    const drawn = sums.filter((c) => c.bytes > 0);
    return { name, bytes: list.reduce((a, t) => a + t.bytes, 0), gap, others: name ? 0 : list.length, outlined: name && gap !== 'missing' ? parts.filter((_, i) => twice(parts, list[0], i)).length : 0, cells: drawn };
  };
  const own = topics.filter((t) => kept.includes(t.name)).map((t) => column(t.name, [t]));
  return rest.length ? [...own, column('', rest)] : own;
}

/** The screen says what the answer says, column by column and cell by cell. Returns what was read. */
async function sameAsAnswer(cell: Locator, last: { data: Served }) {
  let read!: Awaited<ReturnType<typeof columnsOnScreen>>;
  await expect(async () => {
    const drawn = await columnsOnScreen(cell);
    expect(drawn.length).toBeGreaterThan(1);
    const kept = drawn.map((c) => c.name).filter(Boolean);
    const sort = (l: { name: string; cells: { part: string }[] }[]) =>
      l.map((c) => ({ ...c, cells: [...c.cells].sort((a, b) => a.part.localeCompare(b.part)) })).sort((a, b) => a.name.localeCompare(b.name));
    const noWidth = drawn.map(({ width, ...c }) => c);
    expect(sort(noWidth)).toEqual(sort(expected(last.data, kept)));
    expect(drawn.reduce((a, c) => a + c.bytes, 0)).toBe(last.data.marimekko!.topics.reduce((a, t) => a + t.bytes, 0));
    read = drawn;
  }).toPass({ timeout: 30_000 });
  return read;
}

/** The case the specs is about: a broker far above its share, and one with nothing. */
function hasTheCase(s: Served) {
  const { parts, topics } = s.marimekko!;
  expect(topics.some((t) => t.cells.some((c) => c.hot)), 'a cell of the answer is hot').toBe(true);
  expect(parts.some((p) => p.empty), 'a broker of the answer is empty').toBe(true);
}

test('the columns of a marimekko at its three sizes are those of the answer', async ({ page }) => {
  test.setTimeout(720_000);
  const last = received(page, 'mk-size');
  await sweep(page, 'marimekko', cluster, 'mk-size', block, path, {
    ready: () => served(page, 'mk-size'),
    each: async (cell, i, size) => {
      const drawn = await sameAsAnswer(cell, last);
      hasTheCase(last.data);
      // The empty broker is written on the left of the columns, at every size.
      const emptied = last.data.marimekko!.parts.filter((p) => p.empty).map((p) => p.name);
      const marks = cell.getByTestId('marimekko-empty-broker');
      expect((await marks.evaluateAll((els) => els.map((e) => e.getAttribute('data-broker')!))).sort(), size).toEqual([...emptied].sort());
      const lines = cell.getByTestId('marimekko-rack').filter({ has: page.getByTestId('marimekko-empty-broker') });
      const left = (await cell.getByTestId('marimekko-column').first().locator('rect.plot').first().boundingBox())!.x;
      for (const line of await lines.all()) {
        await expect(line, size).toContainText(/vide|empty/);
        const box = (await line.boundingBox())!;
        expect(box.x + box.width, size).toBeLessThanOrEqual(left + 1);
      }
      if (i !== 2) return;
      expect(drawn.some((c) => c.cells.some((x) => x.hot)), 'a cell far above its share is marked').toBe(true);
      // The widths follow the sizes.
      const [a, b] = drawn.filter((c) => c.name !== '').sort((x, y) => y.bytes - x.bytes);
      expect(a.width / b.width / (a.bytes / b.bytes), `${a.name} and ${b.name}`).toBeGreaterThan(0.98);
      expect(a.width / b.width / (a.bytes / b.bytes), `${a.name} and ${b.name}`).toBeLessThan(1.02);
    },
  });
});

test('the hover reads a cell and the column of the others, a click leads to the page of the topic', async ({ page }) => {
  test.setTimeout(720_000);
  const [, def] = await sizesOf(page, 'marimekko');
  expect((await put(page, cluster, 'mk-hover', { ...block, ...def })).ok()).toBe(true);
  await served(page, 'mk-hover');
  const last = received(page, 'mk-hover');
  await openNarrow(page, path);
  const cell = cells(page).first();
  const drawn = await sameAsAnswer(cell, last);
  const tip = page.locator('#tip-bubble');
  const column = (name: string) => cell.locator(`[data-testid=marimekko-column][data-name="${name}"]`);
  const tallest = (name: string, part?: string) => {
    const cellsOf = drawn.find((c) => c.name === name)!.cells;
    const pick = part ?? cellsOf.reduce((a, b) => (b.bytes > a.bytes ? b : a)).part;
    return { part: pick, rect: column(name).locator(`[data-testid=marimekko-cell][data-part="${pick}"] rect.plot`) };
  };

  const top = drawn.filter((c) => c.name !== '').reduce((a, b) => (b.bytes > a.bytes ? b : a));
  const one = tallest(top.name);
  const rack = last.data.marimekko!.parts.find((p) => p.name === one.part)!.rack;
  expect(rack, 'the broker has a rack').not.toBe('');
  await expect(async () => {
    await one.rect.hover();
    await expect(tip).toContainText(top.name, { timeout: 1000 });
    await expect(tip).toContainText(`broker ${one.part} (${rack})`, { timeout: 1000 });
  }).toPass({ timeout: 30_000 });

  expect(drawn.some((c) => c.others > 1), 'some topics are gathered at the default size').toBe(true);
  await expect(async () => {
    await tallest('').rect.hover();
    await expect(tip).toBeVisible({ timeout: 1000 });
    const text = (await tip.textContent()) ?? '';
    const kept = drawn.map((c) => c.name);
    const gathered = last.data.marimekko!.topics.filter((t) => !kept.includes(t.name));
    for (const t of gathered) expect(text.replace(/\u00a0/g, " ")).toContain(`${t.name} : `);
  }).toPass({ timeout: 30_000 });

  const href = `/c/${cluster}/t/${encodeURIComponent(top.name)}`;
  await expect(column(top.name).locator('xpath=..')).toHaveAttribute('href', href);
  await one.rect.click();
  await expect(page).toHaveURL(new RegExp(href.replace(/\./g, '\\.')));
});

test('the marimekko in the light and the dark theme', async ({ page }) => {
  test.setTimeout(720_000);
  const [, def] = await sizesOf(page, 'marimekko');
  expect((await put(page, cluster, 'mk-theme', { ...block, ...def })).ok()).toBe(true);
  await served(page, 'mk-theme');
  for (const [theme, name] of [['light', 'clair'], ['dark', 'sombre']]) {
    await page.addInitScript((th) => localStorage.setItem('koncierge.theme', th), theme);
    await openNarrow(page, path);
    const cell = cells(page).first();
    await expect(cell.getByTestId('marimekko-cell').first()).toBeVisible({ timeout: 60_000 });
    await cell.screenshot({ path: `../captures/v059-rendus/marimekko-${name}.png` });
  }
});
