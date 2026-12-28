import { test, expect, type Locator, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, drawing, openNarrow, sizesOf, sweep } from './dashboard-fit';

// The form `thread` of the dashboard: drawn without overflow at its three sizes for a topic and for a group, a topic and its readers (links to the
// topic and to the groups), a group alone, a topic nobody reads, the cursor and the bubble under the pointer. The blocks are written by the real
// routes on the simulated cluster of the e2e server: `clickstream` (written at a steady rate) is read by `clickstream-agg`, `audit-log` by nobody.
const path = '/c/demo/dashboard';
const thread = (name: string, object: 'topic' | 'group' = 'topic') => ({ form: 'thread', object, selection: { mode: 'names', names: [name] }, clusters: ['demo'], window: '1h' });
const regexp = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, 'demo');
});
test.afterEach(async ({ page }) => {
  await empty(page, 'demo');
});

/** Waits until the collection has served something for the block: its thread is there and the object is known. */
async function served(page: Page, id: string) {
  await expect
    .poll(
      async () => {
        const d = await (await page.request.get(`${base('demo')}/blocks/${id}/data`)).json();
        return !!d.thread && !d.thread.lost && (d.thread.produced?.cells ?? []).some((c: number | null) => c !== null);
      },
      { timeout: 90_000, intervals: [2000] },
    )
    .toBe(true);
}

/** Opens the page with the block alone and gives its cell once the thread is drawn. */
async function open(page: Page): Promise<Locator> {
  await openNarrow(page, path);
  const cell = cells(page).first();
  await expect(drawing(cell, 'thread')).toBeVisible();
  return cell;
}

for (const [object, name] of [
  ['topic', 'clickstream'],
  ['group', 'clickstream-agg'],
] as const) {
  test(`a thread of a ${object} is drawn without overflow at its three sizes`, async ({ page }) => {
    test.setTimeout(300_000);
    const block = thread(name, object);
    expect((await put(page, 'demo', `th-${object}`, block)).ok()).toBe(true);
    await served(page, `th-${object}`);
    await sweep(page, 'thread', 'demo', `th-${object}`, block, path, {
      each: async (cell) => {
        await expect(cell.getByTestId('thread-open')).toHaveCount(1);
        await expect(cell.getByTestId('thread-reader').first()).toHaveCount(1);
      },
    });
  });
}

test('a topic: its thread leads to the topic, a reader to its group', async ({ page }) => {
  const [, , max] = await sizesOf(page, 'thread');
  expect((await put(page, 'demo', 'th-t', { ...thread('clickstream'), ...max })).ok()).toBe(true);
  await served(page, 'th-t');
  const cell = await open(page);
  const link = cell.getByTestId('thread-open');
  await expect(link).toHaveAttribute('data-object', 'clickstream');
  await expect(link).toHaveAttribute('href', '/c/demo/t/clickstream');
  const reader = cell.getByTestId('thread-reader').first();
  await expect(reader).toHaveCount(1);
  const group = (await reader.getAttribute('data-reader')) as string;
  expect(group).toBe('clickstream-agg');
  await expect(reader).toHaveAttribute('href', `/c/demo/g/${group}`);
  await expect(cell.getByTestId('thread-reader-name').first()).toHaveAttribute('href', `/c/demo/g/${group}`);
  await reader.click();
  await expect(page).toHaveURL(new RegExp(`${regexp(`/c/demo/g/${group}`)}$`));
});

test('the thread of a topic leads to the page of the topic when clicked', async ({ page }) => {
  expect((await put(page, 'demo', 'th-c', thread('clickstream'))).ok()).toBe(true);
  await served(page, 'th-c');
  const cell = await open(page);
  await cell.getByTestId('thread-open').click();
  await expect(page).toHaveURL(/\/c\/demo\/t\/clickstream$/);
});

test('a group: the thread of the group leads to the page of the group', async ({ page }) => {
  expect((await put(page, 'demo', 'th-g', thread('clickstream-agg', 'group'))).ok()).toBe(true);
  await served(page, 'th-g');
  const cell = await open(page);
  const link = cell.getByTestId('thread-open');
  await expect(link).toHaveAttribute('data-object', 'clickstream-agg');
  await expect(link).toHaveAttribute('href', '/c/demo/g/clickstream-agg');
  await link.click();
  await expect(page).toHaveURL(/\/c\/demo\/g\/clickstream-agg$/);
});

test('a topic nobody reads says so, without error', async ({ page }) => {
  expect((await put(page, 'demo', 'th-n', thread('audit-log'))).ok()).toBe(true);
  await expect
    .poll(async () => (await (await page.request.get(`${base('demo')}/blocks/th-n/data`)).json()).thread?.produced?.cells?.length ?? 0, { timeout: 90_000, intervals: [2000] })
    .toBeGreaterThan(0);
  await openNarrow(page, path);
  const cell = cells(page).first();
  await expect(page.getByTestId('dashboard-block').first()).not.toHaveAttribute('data-state', 'error');
  await expect(cell.getByTestId('dashboard-thread')).toContainText(/aucun lecteur|no reader/);
  await expect(cell.getByTestId('thread-reader')).toHaveCount(0);
});

test('the pointer shows the cursor and a bubble with a time and the production', async ({ page }) => {
  expect((await put(page, 'demo', 'th-h', thread('clickstream'))).ok()).toBe(true);
  await served(page, 'th-h');
  const cell = await open(page);
  await expect(cell.getByTestId('thread-cursor')).toHaveCount(0);
  const box = (await cell.getByTestId('thread-open').locator('rect').boundingBox()) as { x: number; y: number; width: number; height: number };
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
  await expect(cell.getByTestId('thread-cursor')).toHaveCount(1);
  const bubble = page.getByTestId('readout');
  await expect(bubble).toContainText(/\d{1,2}:\d{2}/);
  await expect(bubble).toContainText(/production/i);
  await page.mouse.move(2, 2);
  await expect(cell.getByTestId('thread-cursor')).toHaveCount(0);
});
