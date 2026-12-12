import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { openReading } from './messages-ask';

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
const rows = (page: Page) => page.locator('li.message');
/** The partitions and the dates of the rows on screen, in order. */
const shown = (page: Page) =>
  rows(page).evaluateAll((els) => els.map((e) => ({ partition: Number((e as HTMLElement).dataset.partition), offset: Number(e.querySelector('.offset')?.textContent), date: e.querySelector('.date')?.textContent ?? '' })));

test('an address with no partition reads nothing, and « Toutes » is its own choice, not the absence of one', async ({ page }) => {
  await page.goto(OPEN);
  await expect(page.getByTestId('messages-hint')).toBeVisible();
  // « Toutes » and « Les derniers » are taken in the form; the address says nothing, and nothing is read.
  await expect(page.getByTestId('messages-partition-every')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('messages-how-last')).toHaveAttribute('aria-pressed', 'true');
  await expect(rows(page)).toHaveCount(0);
  expect(search(page).get('partition')).toBeNull();

  await page.getByTestId('messages-partition-every').click();
  await expect(page.getByTestId('messages-partition-every')).toHaveAttribute('aria-pressed', 'true');
  expect(search(page).get('partition')).toBe('all');
  // No partition block is taken with it.
  await expect(page.getByTestId('messages-partition-0')).toHaveAttribute('aria-pressed', 'false');
});

test('« Toutes » shuts the blocks of offsets with their reason, and « Les derniers » takes over', async ({ page }) => {
  await page.goto(`${OPEN}&partition=0&offset=5`);
  await expect(page.getByTestId('messages-how-offset')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('messages-offset')).toHaveValue('5');
  await expect(page.getByTestId('messages-offset')).toBeEnabled();

  await page.getByTestId('messages-partition-every').click();
  await expect(page.getByTestId('messages-how-last')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('messages-how-offset')).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByTestId('messages-how-offset')).toHaveAttribute('aria-disabled', 'true');
  await expect(page.getByTestId('messages-how-offset-why')).toContainText('Indisponible sur « Toutes »');
  // The blocks of the offset are not there to be filled.
  for (const id of ['messages-offset', 'messages-until-offset', 'messages-around', 'messages-before', 'messages-after']) await expect(page.getByTestId(id)).toHaveCount(0);
  // A click on the shut block takes nothing.
  await page.getByTestId('messages-how-offset').click({ force: true });
  await expect(page.getByTestId('messages-how-last')).toHaveAttribute('aria-pressed', 'true');
  // « Depuis une date » is open, and its blocks take the last hour.
  await page.getByTestId('messages-how-date').click();
  await page.getByTestId('messages-window-hour').click();
  await expect(page.getByTestId('messages-window-hour')).toHaveAttribute('aria-pressed', 'true');

  // The window of the page is in the address: the last hour, to the second.
  await expect.poll(() => Number(search(page).get('until')) - Number(search(page).get('from'))).toBe(3_600_000);
  expect(search(page).get('offset')).toBeNull();

  // The export reads one partition, and says it.
  await expect(page.getByTestId('export-button')).toBeDisabled();
  await expect(page.getByTestId('export-button')).toHaveAttribute('title', /une seule partition/);

  // Back to one partition: the zones open again, the dates stay.
  await page.getByTestId('messages-partition-3').click();
  await expect(page.getByTestId('messages-how-offset')).not.toHaveAttribute('aria-disabled', 'true');
  await page.getByTestId('messages-how-offset').click();
  await expect(page.getByTestId('messages-offset')).toBeEnabled();
  await expect(page.getByTestId('messages-around')).toBeEnabled();
  expect(search(page).get('partition')).toBe('3');
  await expect(page.getByTestId('export-button')).toBeEnabled();
});

test('every partition is read between dates: the rows are merged by date, say their partition, and the foot counts them', async ({ page }) => {
  await page.goto(OPEN);
  await page.getByTestId('messages-partition-every').click();
  // « Depuis une date » takes the last hour and waits for « Lire ».
  await page.getByTestId('messages-how-date').click();
  await page.getByTestId('messages-window-hour').click();
  await expect(page.getByTestId('messages-read')).toBeEnabled();
  await expect(rows(page)).toHaveCount(0);
  await page.getByTestId('messages-read').click();

  await expect(rows(page)).toHaveCount(100);
  const list = await shown(page);
  // Merged: more than one partition in the page, and the dates never go back.
  expect(new Set(list.map((r) => r.partition)).size).toBeGreaterThan(1);
  const asked = await page.request.get(`/api/v1/clusters/banc/topics/clickstream/messages?from=${search(page).get('from')}&until=${search(page).get('until')}&limit=100`);
  expect(asked.ok()).toBe(true);
  const api = (await asked.json()) as { items: { partition: number; offset: number; timestamp: number }[]; partitions_read: number; cursor?: string };
  for (let i = 1; i < api.items.length; i++) expect(api.items[i].timestamp).toBeGreaterThanOrEqual(api.items[i - 1].timestamp);
  expect(list.map((r) => [r.partition, r.offset])).toEqual(api.items.map((m) => [m.partition, m.offset]));

  const status = page.getByTestId('messages-status');
  await expect(status).toContainText(`100 messages lus sur ${api.partitions_read} partitions`);
  await expect(status).toContainText('arrêté : 100 messages atteints, la fenêtre se poursuit');
  // The order is said not to be Kafka's.
  await expect(page.getByTestId('messages-order')).toContainText('pas un ordre garanti par Kafka');
  // The JSON view has a column for the partition; the table has one already.
  await expect(page.locator('li.message [data-testid="message-partition"]').first()).toBeVisible();
  await page.getByTestId('messages-view-table').click();
  const heads = await page.getByTestId('messages-table').locator('thead tr').nth(1).locator('th').allTextContents();
  expect(heads.slice(0, 2).map((x) => x.trim())).toEqual(['Partition', 'Offset']);
});

test('Continuer goes on by the cursor, after the last date of the page, with no message read twice', async ({ page }) => {
  await page.goto(OPEN);
  await page.getByTestId('messages-partition-every').click();
  await page.getByTestId('messages-how-date').click();
  await page.getByTestId('messages-window-hour').click();
  await page.getByTestId('messages-read').click();
  await expect(rows(page)).toHaveCount(100);
  const first = await shown(page);
  await expect(page.getByTestId('messages-next')).toHaveText('Continuer');

  await page.getByTestId('messages-next').click();
  await expect.poll(() => search(page).get('cursor')).not.toBeNull();
  // The window stays with it.
  expect(search(page).get('partition')).toBe('all');
  expect(search(page).get('from')).not.toBeNull();
  await expect(rows(page)).toHaveCount(100);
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
  await expect(page.getByTestId('messages-how-date')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('messages-read')).toBeEnabled();
  await expect(page.getByTestId('messages-hint')).toContainText('Rien n’est lu');
  await expect(rows(page)).toHaveCount(0);
  await page.getByTestId('messages-read').click();
  await expect(rows(page).first()).toBeVisible();

  await page.goto(`${OPEN}&partition=all`);
  await expect(page.getByTestId('messages-hint')).toContainText('Rien n’est lu');
  await expect(page.getByTestId('messages-read')).toBeEnabled();
  await expect(page.getByTestId('messages-read')).toContainText('Lire les 100 derniers');
  await expect(rows(page)).toHaveCount(0);
});

test('a window with nothing in it, on every partition, says so with its dates', async ({ page }) => {
  await openReading(page, `${OPEN}&partition=all&from=${Date.UTC(2020, 0, 1)}&until=${Date.UTC(2020, 0, 2)}`);
  const empty = page.getByTestId('messages-empty');
  await expect(empty).toBeVisible();
  await expect(empty).toContainText('sur aucune des 12 partitions');
  await expect(page.getByTestId('messages-window-empty')).toContainText('01/01/2020');
  await expect(rows(page)).toHaveCount(0);
  await expect(page.getByTestId('messages-view-table')).toHaveCount(0);
  await expect(page.getByTestId('messages-next')).toHaveCount(0);
});

test('the zones are exclusive: touching a field takes its zone, and Read reads that zone only', async ({ page }) => {
  await page.goto(`${OPEN}&partition=0`);
  // One partition, nothing read yet: the zone of offsets is the one in use.
  await expect(page.getByTestId('messages-sub-from')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('messages-around').fill('1000');
  await expect(page.getByTestId('messages-sub-around')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('messages-sub-from')).toHaveAttribute('aria-pressed', 'false');
  await page.getByTestId('messages-offset').fill('50');
  await expect(page.getByTestId('messages-sub-from')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('messages-until-offset').fill('60');
  await page.getByTestId('messages-read').click();

  // Only the zone in use is in the address; what was typed in the other stays in its field.
  await expect.poll(() => search(page).get('offset')).toBe('50');
  expect(search(page).get('until_offset')).toBe('60');
  expect(search(page).get('around')).toBeNull();
  await expect(page.getByTestId('messages-around')).toHaveValue('1000');
  // The end is excluded: the offsets are those from 50 to 59 (the log of the partition may start later, never earlier).
  await expect(rows(page).first()).toBeVisible();
  const offsets = await shown(page).then((l) => l.map((r) => r.offset));
  expect(offsets.length).toBeGreaterThan(0);
  expect(offsets[0]).toBeGreaterThanOrEqual(50);
  expect(offsets[offsets.length - 1]).toBeLessThan(60);
});
