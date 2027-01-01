import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { chooseHow, choosePartitions, closePiece, filterBlock, openPiece } from './messages-ask';
import { piece } from './messages-say';

// The form of a reading, v29: what to read is a block (the last ones, from a date,
// around an offset), « Toutes » and « Les derniers » are taken when nothing is said, the button says what it reads, and opening
// the tab reads nothing. `banc` is `small`: its topic `clickstream` has 12 partitions and 60 messages a second over them.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const OPEN = '/c/banc/t/clickstream?tab=messages';
const search = (page: Page) => new URL(page.url()).searchParams;
const rows = (page: Page) => page.locator('[data-testid^="message-row-"]');
const status = (page: Page) => page.getByTestId('messages-status');
/** What the bubble of the cost says, one line each. */
const cost = (page: Page) => page.getByTestId('messages-cost');
const read = (page: Page) => page.getByTestId('messages-read');

test('nothing is said: « Toutes » and « Les derniers » are taken, the button says what it reads, and nothing is read', async ({ page }) => {
  const asked: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/api/') && r.url().includes('/messages?')) asked.push(r.url());
  });
  await page.goto(OPEN);
  await expect(piece(page, 'partitions')).toContainText(/toutes (les )?partitions/);
  await expect(piece(page, 'what')).toContainText('les 100 derniers');
  const what = await openPiece(page, 'what');
  await expect(what.getByTestId('messages-how-last')).toHaveAttribute('aria-pressed', 'true');
  await expect(what.getByTestId('messages-count-100')).toHaveAttribute('aria-pressed', 'true');
  await expect(read(page)).toHaveText('Lire');
  await expect(page.getByTestId('messages-before')).toContainText('Rien n’est lu avant « Lire »');
  await page.waitForTimeout(500);
  expect(asked).toEqual([]);
  expect([...search(page).keys()].filter((k) => k !== 'tab')).toEqual([]);

  // The number is chosen, and the sentence follows; still nothing is read.
  await what.getByTestId('messages-count-500').click();
  await expect(piece(page, 'what')).toContainText('les 500 derniers');
  expect(asked).toEqual([]);

  // « Lire » reads: the address says it, and the reading is the last ones of every partition.
  await read(page).click();
  await expect.poll(() => search(page).get('last')).toBe('500');
  await expect(status(page)).toContainText('500 messages lus');
  expect(search(page).get('partition') ?? 'all').toBe('all');
  expect(asked.at(-1)).toContain('last=500');
  expect(asked.at(-1)).not.toMatch(/[?&](from|until|offset)=/);
  expect(asked.at(-1)).not.toMatch(/[?&]partition=\d/);
});

test('each mode has its body and its button; the offset one is shut on « Toutes » and opens on a partition', async ({ page }) => {
  await page.goto(OPEN);
  const what = await chooseHow(page, 'date');
  // The date takes the last hour at once, and the sentence says from when.
  await expect(what.getByTestId('messages-from')).not.toHaveValue('');
  await expect(read(page)).toBeEnabled();
  await expect(piece(page, 'what')).toContainText(/100 (messages )?au plus/);
  await expect(piece(page, 'what')).toContainText('depuis 1 h');

  await expect(what.getByTestId('messages-how-offset')).toBeDisabled();
  await expect(what.getByTestId('messages-how-offset-why')).toContainText('choisir une partition');

  await choosePartitions(page, 3);
  await chooseHow(page, 'offset');
  await page.getByTestId('messages-around').fill('1000');
  await page.getByTestId('messages-around').press('Tab');
  await expect(piece(page, 'what')).toContainText('autour de l’offset 1 000');
  // The other way to place it is a field away.
  await page.getByTestId('messages-offset').fill('5');
  await page.getByTestId('messages-offset').press('Tab');
  await expect(piece(page, 'what')).toContainText('offset 5');
  await expect(page.getByTestId('messages-count-100')).toBeVisible();
  await read(page).click();
  await expect(page).toHaveURL(/offset=5/);
  await expect(status(page)).toContainText('messages lus');
  expect(search(page).get('around')).toBeNull();
});

test('a partition chosen alone reads forward from its start, as it always did, and the last ones of it are a click away', async ({ page }) => {
  await page.goto(OPEN);
  await choosePartitions(page, 2);
  // The sentence keeps the way it says: the last ones of this partition.
  await expect(piece(page, 'what')).toContainText('les 100 derniers');
  // Forward from its start: the offset 0, and what follows it.
  await chooseHow(page, 'offset');
  await page.getByTestId('messages-offset').fill('0');
  await page.getByTestId('messages-offset').press('Tab');
  await read(page).click();
  await expect(status(page)).toContainText('100 messages lus');
  await expect(page.getByTestId('message-row-2-99')).toBeVisible();

  const what = await chooseHow(page, 'last');
  await what.getByTestId('messages-count-50').click();
  await expect(piece(page, 'what')).toContainText('les 50 derniers');
  await read(page).click();
  await expect.poll(() => search(page).get('last')).toBe('50');
  expect(search(page).get('partition')).toBe('2');
  expect(search(page).get('offset')).toBeNull();
  await expect(status(page)).toContainText('50 messages lus');
});

// « Les derniers » read and told (step 20): how N is shared, what the window held, what it could not read.
// The 12 partitions of `clickstream` are the real ones; the pages that cannot be made by the simulator (more partitions than N,
// a compacted topic, an unread partition) are the real page with its `last` told differently.
const patchLast = async (page: Page, last: Record<string, unknown>, drop = 0) =>
  page.route(/\/topics\/clickstream\/messages\?/, async (route) => {
    const r = await route.fetch();
    const j = await r.json();
    if (drop) j.items = j.items.slice(drop);
    await route.fulfill({ response: r, json: { ...j, last: { ...j.last, ...last } } });
  });

test('the last ones of every partition say how N is shared, then what the window held', async ({ page }) => {
  await page.goto(OPEN);
  // N is shared by what each partition holds: no figure of an even share is told before the reading.
  const share = async () => {
    await expect(cost(page)).toHaveAttribute('title', /Répartis entre 12 partitions selon le contenu de chacune/);
    await expect(cost(page)).toHaveAttribute('title', /au prorata/);
    await expect(cost(page)).not.toHaveAttribute('title', /\d+ (à|ou) \d+ messages/);
  };
  await share();
  const what = await openPiece(page, 'what');
  await what.getByTestId('messages-count-500').click();
  await share();
  await what.getByTestId('messages-count-50').click();
  await share();

  await read(page).click();
  await expect(status(page)).toContainText('50 messages lus');
  await expect(piece(page, 'what')).toContainText('les 50 derniers');
  await expect(piece(page, 'partitions')).toContainText(/toutes (les )?partitions/);
  await expect(rows(page).first()).toBeVisible();
  const before = await rows(page).evaluateAll((els) => els.map((e) => (e as HTMLElement).dataset.testid));

  // A partition chosen since does not rewrite what was read.
  await choosePartitions(page, 3);
  await expect(status(page)).toContainText('50 messages lus');
  // Only the lines in view are drawn, one more or less with the height of the line above: the same ones, in the same order.
  const after = await rows(page).evaluateAll((els) => els.map((e) => (e as HTMLElement).dataset.testid));
  const drawn = Math.min(before.length, after.length);
  expect(drawn).toBeGreaterThan(before.length - 3);
  expect(after.slice(0, drawn)).toEqual(before.slice(0, drawn));
});

test('the last ones: fewer messages than offsets, more partitions than N, partitions that time left unread', async ({ page }) => {
  await patchLast(page, { asked: 50, offsets: 50, partitions: 12 }, 7);
  await page.goto(`${OPEN}&last=50`);
  await read(page).click();
  await expect(status(page)).toContainText('43 messages lus');
  const note = page.getByTestId('messages-last-note');
  await expect(note).toContainText('50 offsets lus, 43 messages');
  await note.hover();
  await expect(page.getByRole('tooltip')).toContainText('trous de compaction');

  await page.unroute(/\/topics\/clickstream\/messages\?/);
  await patchLast(page, { asked: 50, offsets: 50, partitions: 60, one_per_partition: true, unread: 2 });
  await read(page).click();
  await expect(page.getByTestId('messages-top')).toContainText('Plus de partitions que de messages demandés : un message de la fin de chacune');
  await expect(page.getByTestId('messages-top')).toContainText('2 partitions pas lues');
});

test('the last ones of a topic of more than 1,000 partitions are shut on « Toutes », which takes dates', async ({ page }) => {
  await page.route(/\/topics\/clickstream\/log/, async (route) => {
    const r = await route.fetch();
    const j = await r.json();
    for (let p = j.partitions.length; p < 1001; p++) j.partitions.push({ partition: p, start: 0, end: 10, groups: null });
    await route.fulfill({ response: r, json: j });
  });
  await page.goto(OPEN);
  const what = await openPiece(page, 'what');
  await expect(what.getByTestId('messages-how-last')).toBeDisabled();
  await expect(what.getByTestId('messages-how-last-why')).toContainText('1 000 partitions au plus');
  await expect(read(page)).toBeDisabled();
  await expect(read(page)).toHaveAttribute('title', '1 000 partitions au plus');
  await chooseHow(page, 'date');
  await expect(what.getByTestId('messages-from')).toBeVisible();
  await expect(read(page)).toBeEnabled();
  // One partition brings it back.
  await choosePartitions(page, 3);
  await chooseHow(page, 'last');
  await expect(what.getByTestId('messages-how-last')).toHaveAttribute('aria-pressed', 'true');
  await expect(what.getByTestId('messages-count-100')).toBeVisible();
  await closePiece(page, 'what');
});

// The cost of the reading, told before it is made (step 21): from the collection alone, so nothing is read and nothing is journalled.
test('each mode tells its cost before « Lire », and filters are said not to lower it', async ({ page }) => {
  const read: string[] = [];
  const estimates: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/messages?')) read.push(r.url());
    if (r.url().includes('/messages/estimate')) estimates.push(r.url());
  });
  await page.goto(OPEN);
  await expect(cost(page)).toHaveAttribute('title', /calculé avant de lire/);
  await expect(cost(page)).toHaveAttribute('title', /Messages lus\s: /);
  await expect(cost(page)).toHaveAttribute('title', /Partitions\s: 12\b/);
  await expect(cost(page)).toHaveAttribute('title', /Durée prévue\s: 5 s au plus/);
  await expect(cost(page)).toContainText('5 s au plus');
  await expect(cost(page)).toContainText(/≈|—/);
  await expect(cost(page)).not.toHaveAttribute('title', /Kafka ne filtre pas côté broker/);
  expect(estimates.at(-1)).toContain('mode=last');
  expect(estimates.at(-1)).toContain('partition=all');

  // The number moves the estimate, and the filters (typed, not yet read) say that they do not lower the cost.
  await (await openPiece(page, 'what')).getByTestId('messages-count-500').click();
  await expect.poll(() => estimates.at(-1) ?? '').toContain('last=500');
  await filterBlock(page, 'key', 'client-');
  await expect(cost(page)).toHaveAttribute('title', /Kafka ne filtre pas côté broker/);
  await filterBlock(page, 'key', '');
  await expect(cost(page)).not.toHaveAttribute('title', /Kafka ne filtre pas côté broker/);

  // A window of dates: what is gone through, and the budget that stops a filtered one.
  await chooseHow(page, 'date');
  await expect(cost(page)).toHaveAttribute('title', /Messages parcourus\s: /);
  await expect.poll(() => estimates.at(-1) ?? '').toContain('mode=date');
  await filterBlock(page, 'value', 'x');
  await expect(cost(page)).toHaveAttribute('title', /budget de 200 000 messages/);

  // An offset names a message on one partition: the estimate follows the centre typed.
  await filterBlock(page, 'value', '');
  await choosePartitions(page, 3);
  await chooseHow(page, 'offset');
  await expect(cost(page)).toHaveAttribute('title', /Partitions\s: 1\b/);
  await page.getByTestId('messages-around').fill('1000');
  await page.getByTestId('messages-around').press('Tab');
  await expect.poll(() => estimates.at(-1) ?? '').toMatch(/mode=around.*around=1000|around=1000.*mode=around/);
  await expect(cost(page)).toHaveAttribute('title', /Messages lus\s: /);

  // Nothing was read, and nothing is in the audit trail for it.
  expect(read).toEqual([]);
});

// A reading that goes on (step 24). The simulator answers at once, so the request is held at the page, the progress is a scripted answer,
// and the stop is the request that frees it: what the server does with them is proved in Go (TestRunningReads).
test('a reading that goes on shows its progress by partition, and « Arrêter et garder » gives back what was found', async ({ page }) => {
  let id = '';
  let release: () => void = () => undefined;
  const held = new Promise<void>((r) => (release = r));
  const deleted: string[] = [];
  await page.route(/\/topics\/clickstream\/messages\?/, async (route) => {
    id = new URL(route.request().url()).searchParams.get('id') ?? '';
    await held;
    const r = await route.fetch();
    const j = await r.json();
    await route.fulfill({ response: r, json: { ...j, stopped: 'stopped' } });
  });
  await page.route(/\/messages\/progress\?/, (route) =>
    route.fulfill({
      json: {
        id,
        elapsed_ms: 2900,
        scanned: 163480,
        kept: 63,
        bytes: 750_000_000,
        partitions: [
          { partition: 0, scanned: 8210, kept: 3, bytes: 1, done: true },
          { partition: 1, scanned: 7020, kept: 2, bytes: 1, done: false },
        ],
      },
    }),
  );
  await page.route(/\/messages\/running\//, (route) => {
    deleted.push(route.request().method() + ' ' + route.request().url());
    release();
    return route.fulfill({ status: 204 });
  });

  await page.goto(OPEN);
  await read(page).click();
  // A quick reading shows nothing of this; this one is slow.
  await expect(page.getByTestId('messages-running')).toBeVisible({ timeout: 5000 });
  expect(id).toMatch(/^[A-Za-z0-9_-]{1,64}$/);
  // The time taken stands against the most it may take, beside « Lire ».
  await expect(cost(page)).toContainText('2,9 s');
  await expect(cost(page)).toContainText('sur 5 s au plus');
  await expect(page.getByTestId('messages-run-scanned')).toContainText(/163\s480 parcourus/);
  await expect(page.getByTestId('messages-run-scanned')).toHaveAttribute('title', /163\s480 parcourus sur 200\s000/);
  await expect(page.getByTestId('messages-run-kept')).toContainText('63 trouvés sur 100');
  // A column by partition: what it went through and kept in its bubble, hatched until it is done.
  const lanes = page.getByTestId('messages-lanes').locator('.lane');
  await expect(lanes.nth(0)).toHaveAttribute('title', /^p0\s: 8\s210 parcourus, 3 gardés$/);
  await expect(lanes.nth(0)).not.toHaveClass(/wait/);
  await expect(lanes.nth(1)).toHaveClass(/wait/);
  await expect(page.getByTestId('messages-stop')).toHaveText('Arrêter et garder');

  await page.getByTestId('messages-stop').click();
  await expect(page.getByTestId('messages-top')).toContainText('arrêtée par vous');
  await expect(page.getByTestId('messages-running')).toHaveCount(0);
  expect(deleted).toEqual([expect.stringContaining(`DELETE `)]);
  expect(deleted[0]).toContain(`/messages/running/${id}`);
});
