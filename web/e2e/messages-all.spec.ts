import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { chooseHow, choosePartitions, closePiece, openPiece, openReading } from './messages-ask';
import { piece } from './messages-say';

// The reading of every partition: the block « Toutes » of the picker, the messages of the
// partitions merged by date, a column that says the partition, « Continuer » by the cursor of the server, and the three zones
// of « Où lire », two of which « Toutes » shuts with their reason. `banc` is `small`: its topic `clickstream` has 12 partitions
// and 60 messages a second over them, since 24 h before the start, so that the last hour holds some thousands of messages
// at any time. This spec needs the server of the reading of every partition (step L1); without it, the reads answer a 400.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const OPEN = '/c/banc/t/clickstream?tab=messages';
const search = (page: Page) => new URL(page.url()).searchParams;
const rows = (page: Page) => page.locator('[data-testid^="message-row-"]');
const status = (page: Page) => page.getByTestId('messages-status');
/** The partition and the offset of the lines on screen, in order: only those that show whole are mounted, the newest first. */
const shown = (page: Page) =>
  rows(page).evaluateAll((els) => els.map((e) => (e as HTMLElement).dataset.testid!.slice('message-row-'.length).split('-').map(Number)).map(([partition, offset]) => ({ partition, offset })));

/** The panel of « what », opened without choosing a way. */
const chooseHowShown = (page: Page) => openPiece(page, 'what');

test('an address with no partition reads nothing, and « Toutes » is its own choice, not the absence of one', async ({ page }) => {
  await page.goto(OPEN);
  await expect(page.getByTestId('messages-before')).toBeVisible();
  // Every partition and the last ones are taken in the sentence; the address says nothing, and nothing is read.
  await expect(piece(page, 'partitions')).toContainText(/toutes (les )?partitions/);
  await expect(piece(page, 'what')).toContainText('les 100 derniers');
  await expect((await chooseHowShown(page)).getByTestId('messages-how-last')).toHaveAttribute('aria-pressed', 'true');
  await closePiece(page, 'what');
  await expect(rows(page)).toHaveCount(0);
  expect(search(page).get('partition')).toBeNull();

  const parts = await openPiece(page, 'partitions');
  await parts.getByTestId('messages-parts-all').click();
  await expect(parts.getByTestId('messages-parts-all')).toHaveAttribute('aria-pressed', 'true');
  await expect.poll(() => search(page).get('partition')).toBe('all');
  // Every one is ticked, the first included.
  await expect(parts.getByTestId('messages-part-0')).toHaveAttribute('aria-pressed', 'true');
});

test('« Toutes » shuts the blocks of offsets with their reason, and « Les derniers » takes over', async ({ page }) => {
  await page.goto(`${OPEN}&partition=0&offset=5`);
  let what = await openPiece(page, 'what');
  await expect(what.getByTestId('messages-how-offset')).toHaveAttribute('aria-pressed', 'true');
  await expect(what.getByTestId('messages-offset')).toHaveValue('5');
  await expect(what.getByTestId('messages-offset')).toBeEnabled();

  await choosePartitions(page, 'all');
  what = await openPiece(page, 'what');
  await expect(what.getByTestId('messages-how-last')).toHaveAttribute('aria-pressed', 'true');
  await expect(what.getByTestId('messages-how-offset')).toHaveAttribute('aria-pressed', 'false');
  await expect(what.getByTestId('messages-how-offset')).toBeDisabled();
  await expect(what.getByTestId('messages-how-offset-why')).toContainText('choisir une partition');
  // The blocks of the offset are not there to be filled.
  for (const id of ['messages-offset', 'messages-until-offset', 'messages-around', 'messages-before', 'messages-after']) await expect(what.getByTestId(id)).toHaveCount(0);
  // « Depuis une date » is open, and takes the last hour.
  await chooseHow(page, 'date');
  await expect(what.getByTestId('messages-how-date')).toHaveAttribute('aria-pressed', 'true');
  await expect(what.getByTestId('messages-from')).not.toHaveValue('');
  await expect.poll(() => search(page).get('from')).toBe('-PT1H');
  expect(search(page).get('until')).toBeNull();
  expect(search(page).get('offset')).toBeNull();

  // The export reads one partition, and says it.
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('100 messages lus');
  // The address now holds the date that was read, for a link that says the same tomorrow.
  const since = search(page).get('from');
  expect(Math.abs(Date.now() - 3_600_000 - Number(since))).toBeLessThan(600_000);
  await page.getByTestId('messages-export').locator('summary').click();
  await expect(page.getByTestId('export-button')).toBeDisabled();
  await expect(page.getByTestId('export-button')).toHaveAttribute('title', /une seule partition/);

  // Back to one partition: the ways open again, the dates stay.
  await choosePartitions(page, 3);
  expect(search(page).get('from')).toBe(since);
  what = await openPiece(page, 'what');
  await expect(what.getByTestId('messages-how-offset')).toBeEnabled();
  await chooseHow(page, 'offset');
  await expect(what.getByTestId('messages-offset')).toBeEnabled();
  await expect(what.getByTestId('messages-around')).toBeEnabled();
  expect(search(page).get('partition')).toBe('3');
  await page.getByTestId('messages-read').click();
  await expect(rows(page).first()).toHaveAttribute('data-testid', /^message-row-3-/);
  await page.getByTestId('messages-export').locator('summary').click();
  await expect(page.getByTestId('export-button')).toBeEnabled();
});

test('every partition is read between dates: the rows are merged by date, say their partition, and the foot counts them', async ({ page }) => {
  await page.goto(OPEN);
  await choosePartitions(page, 'all');
  // « Depuis une date » takes the last hour and waits for « Lire ».
  await chooseHow(page, 'date');
  await expect(page.getByTestId('messages-read')).toBeEnabled();
  await expect(rows(page)).toHaveCount(0);
  const answered = page.waitForResponse((r) => /\/messages\?/.test(r.url()));
  await page.getByTestId('messages-read').click();

  const api = (await (await answered).json()) as { items: { partition: number; offset: number; timestamp: number }[]; partitions_read: number; cursor?: string };
  expect(api.items).toHaveLength(100);
  for (let i = 1; i < api.items.length; i++) expect(api.items[i].timestamp).toBeGreaterThanOrEqual(api.items[i - 1].timestamp);
  await expect(status(page)).toContainText('100 messages lus');
  await expect(rows(page).first()).toBeVisible();
  const list = await shown(page);
  // Merged: more than one partition in the page, and the dates never go forward down the list (the newest first).
  expect(new Set(list.map((r) => r.partition)).size).toBeGreaterThan(1);
  const newest = [...api.items].sort((a, b) => b.timestamp - a.timestamp || b.offset - a.offset || a.partition - b.partition);
  expect(list.map((r) => [r.partition, r.offset])).toEqual(newest.slice(0, list.length).map((m) => [m.partition, m.offset]));

  // How many partitions, and that the window goes on.
  await expect(piece(page, 'partitions')).toContainText(`${api.partitions_read} partitions, sur`);
  await expect(page.getByTestId('messages-next')).toBeVisible();
  // The order is said not to be Kafka's.
  await expect(page.getByTestId('messages-order')).toContainText('pas un ordre garanti par Kafka');
  // Each line says its partition.
  await expect(rows(page).first()).toContainText(`p${list[0].partition}`);
});

test('Continuer goes on by the cursor, after the last date of the page, with no message read twice', async ({ page }) => {
  await page.goto(OPEN);
  await choosePartitions(page, 'all');
  await chooseHow(page, 'date');
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('100 messages lus');
  await expect(rows(page).first()).toBeVisible();
  const first = await shown(page);
  await expect(page.getByTestId('messages-next')).toHaveText('Continuer');

  await page.getByTestId('messages-next').click();
  await expect.poll(() => search(page).get('cursor')).not.toBeNull();
  // The window stays with it.
  expect(search(page).get('partition')).toBe('all');
  expect(search(page).get('from')).not.toBeNull();
  await expect(status(page)).toContainText('100 messages lus');
  await expect.poll(async () => (await shown(page))[0]?.offset).not.toBe(first[0].offset);
  const second = await shown(page);
  const seen = new Set(first.map((r) => `${r.partition}:${r.offset}`));
  for (const r of second) expect(seen.has(`${r.partition}:${r.offset}`)).toBe(false);

  // A new Read starts again: the cursor leaves the address.
  await page.getByTestId('messages-read').click();
  await expect.poll(() => search(page).get('cursor')).toBeNull();
});

test('a permalink of every partition fills the form and waits for « Lire »; without dates it reads the last ones', async ({ page }) => {
  const until = Math.floor((Date.now() - 600_000) / 1000) * 1000;
  await page.goto(`${OPEN}&partition=all&from=${until - 60_000}&until=${until}`);
  await expect((await openPiece(page, 'what')).getByTestId('messages-how-date')).toHaveAttribute('aria-pressed', 'true');
  await closePiece(page, 'what');
  await expect(page.getByTestId('messages-read')).toBeEnabled();
  await expect(page.getByTestId('messages-before')).toContainText('Rien n’est lu avant « Lire »');
  await expect(rows(page)).toHaveCount(0);
  await page.getByTestId('messages-read').click();
  await expect(rows(page).first()).toBeVisible();

  await page.goto(`${OPEN}&partition=all`);
  await expect(page.getByTestId('messages-before')).toContainText('Rien n’est lu avant « Lire »');
  await expect(page.getByTestId('messages-read')).toBeEnabled();
  await expect(piece(page, 'what')).toContainText('les 100 derniers');
  await expect(rows(page)).toHaveCount(0);
});

test('a window with nothing in it, on every partition, says so with its dates', async ({ page }) => {
  // Midnight in the zone of the suite, which changes with the hour of the pass (zone.ts): what the fields and the sentence write.
  await openReading(page, `${OPEN}&partition=all&from=${new Date(2020, 0, 1).getTime()}&until=${new Date(2020, 0, 2).getTime()}`);
  await expect(page.getByTestId('messages-empty')).toBeVisible();
  await expect(page.getByTestId('messages-empty')).toContainText('toutes les partitions');
  await expect(piece(page, 'partitions')).toContainText('12 partitions, sur');
  await expect(piece(page, 'what')).toContainText('01/01');
  await expect((await openPiece(page, 'what')).getByTestId('messages-from')).toHaveValue(/^2020-01-01T/);
  await expect(page.getByTestId('messages-until')).toHaveValue(/^2020-01-02T/);
  await expect(rows(page)).toHaveCount(0);
  await expect(page.getByTestId('messages-next')).toHaveCount(0);
});

test('the zones are exclusive: touching a field takes its zone, and Read reads that zone only', async ({ page }) => {
  await page.goto(`${OPEN}&partition=0`);
  const what = await chooseHow(page, 'offset');
  await what.getByTestId('messages-around').fill('1000');
  await what.getByTestId('messages-around').press('Tab');
  await expect.poll(() => search(page).get('around')).toBe('1000');
  expect(search(page).get('offset')).toBeNull();
  await what.getByTestId('messages-offset').fill('50');
  await what.getByTestId('messages-until-offset').fill('60');
  await what.getByTestId('messages-until-offset').press('Tab');
  await page.getByTestId('messages-read').click();

  // Only the zone in use is in the address, and its field alone is filled.
  await expect.poll(() => search(page).get('offset')).toBe('50');
  expect(search(page).get('until_offset')).toBe('60');
  expect(search(page).get('around')).toBeNull();
  await expect((await openPiece(page, 'what')).getByTestId('messages-around')).toHaveValue('');
  // The end is excluded: the offsets are those from 50 to 59 (the log of the partition may start later, never earlier).
  await expect(rows(page).first()).toBeVisible();
  const offsets = await shown(page).then((l) => l.map((r) => r.offset));
  expect(offsets.length).toBeGreaterThan(0);
  expect(Math.min(...offsets)).toBeGreaterThanOrEqual(50);
  expect(Math.max(...offsets)).toBeLessThan(60);
});
