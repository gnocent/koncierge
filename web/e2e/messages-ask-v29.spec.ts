import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { filterBlock } from './messages-ask';

// The form of a reading, v29: what to read is a block (the last ones, from a date,
// around an offset), « Toutes » and « Les derniers » are taken when nothing is said, the button says what it reads, and opening
// the tab reads nothing. `banc` is `small`: its topic `clickstream` has 12 partitions and 60 messages a second over them.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const OPEN = '/c/banc/t/clickstream?tab=messages';
const search = (page: Page) => new URL(page.url()).searchParams;
const rows = (page: Page) => page.locator('li.message');
const read = (page: Page) => page.getByTestId('messages-read');

test('nothing is said: « Toutes » and « Les derniers » are taken, the button says what it reads, and nothing is read', async ({ page }) => {
  const asked: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/api/') && r.url().includes('/messages?')) asked.push(r.url());
  });
  await page.goto(OPEN);
  await expect(page.getByTestId('messages-partition-every')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('messages-how-last')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('messages-last-100')).toHaveAttribute('aria-pressed', 'true');
  await expect(read(page)).toHaveText('Lire les 100 derniers messages');
  await expect(page.getByTestId('messages-hint')).toContainText('Rien n’est lu');
  await page.waitForTimeout(500);
  expect(asked).toEqual([]);
  expect([...search(page).keys()].filter((k) => k !== 'tab')).toEqual([]);

  // The number is chosen, and the button follows; still nothing is read.
  await page.getByTestId('messages-last-500').click();
  await expect(read(page)).toHaveText('Lire les 500 derniers messages');
  expect(asked).toEqual([]);

  // « Lire » reads: the address says it, and the reading is the last ones of every partition.
  await read(page).click();
  await expect.poll(() => search(page).get('last')).toBe('500');
  expect(search(page).get('partition')).toBe('all');
  await expect(page.getByTestId('messages-status')).toBeVisible();
  expect(asked.at(-1)).toContain('last=500');
  expect(asked.at(-1)).not.toMatch(/[?&](partition|from|until|offset)=/);
});

test('each mode has its body and its button; the offset one is shut on « Toutes » and opens on a partition', async ({ page }) => {
  await page.goto(OPEN);
  await page.getByTestId('messages-how-date').click();
  await expect(page.getByTestId('messages-body-date')).toBeVisible();
  await expect(page.getByTestId('messages-from')).toBeVisible();
  // Without a date « Lire » says nothing more than itself, and cannot go on « Toutes ».
  await expect(read(page)).toBeDisabled();
  await page.getByTestId('messages-window-hour').click();
  await expect(read(page)).toBeEnabled();
  await expect(read(page)).toContainText('Lire depuis le');

  await expect(page.getByTestId('messages-how-offset')).toHaveAttribute('aria-disabled', 'true');
  await expect(page.getByTestId('messages-how-offset-why')).toContainText('Indisponible sur « Toutes »');

  await page.getByTestId('messages-partition-3').click();
  await expect(page.getByTestId('messages-how-offset')).not.toHaveAttribute('aria-disabled', 'true');
  await page.getByTestId('messages-how-offset').click();
  await expect(page.getByTestId('messages-body-offset')).toBeVisible();
  await page.getByTestId('messages-around').fill('1000');
  await expect(read(page)).toHaveText('Lire autour de l’offset 1 000');
  await expect(page.getByTestId('messages-sub-around')).toHaveAttribute('aria-pressed', 'true');
  // The other way to place it is one click, or one focus, away.
  await page.getByTestId('messages-offset').fill('5');
  await expect(page.getByTestId('messages-sub-from')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('messages-cap')).toBeVisible();
  await read(page).click();
  await expect(page).toHaveURL(/offset=5/);
  await expect(page.getByTestId('messages-status')).toBeVisible();
  expect(search(page).get('around')).toBeNull();
});

test('a partition chosen alone reads forward from its start, as it always did, and the last ones of it are a click away', async ({ page }) => {
  await page.goto(OPEN);
  await page.getByTestId('messages-partition-2').click();
  await expect(page.getByTestId('messages-how-offset')).toHaveAttribute('aria-pressed', 'true');
  await read(page).click();
  await expect(page.getByTestId('messages-status')).toContainText('offsets 0 à');

  await page.getByTestId('messages-how-last').click();
  await page.getByTestId('messages-last-50').click();
  await expect(read(page)).toHaveText('Lire les 50 derniers messages');
  await read(page).click();
  await expect.poll(() => search(page).get('last')).toBe('50');
  expect(search(page).get('partition')).toBe('2');
  expect(search(page).get('offset')).toBeNull();
  await expect(rows(page)).toHaveCount(50);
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
  const share = page.getByTestId('messages-last-share');
  await expect(share).toContainText('Répartis entre 12 partitions selon le contenu de chacune');
  await expect(share).toContainText('au prorata');
  await expect(share).not.toContainText(/\d+ (à|ou) \d+ messages/);
  await page.getByTestId('messages-last-500').click();
  await expect(share).toContainText('selon le contenu de chacune');
  await expect(share).not.toContainText(/\d+ (à|ou) \d+ messages/);
  await page.getByTestId('messages-last-50').click();
  await expect(share).toContainText('selon le contenu de chacune');

  await read(page).click();
  await expect(rows(page)).toHaveCount(50);
  await expect(page.getByTestId('messages-summary')).toContainText('Les 50 derniers · toutes les partitions · lue à');
  await expect(page.getByTestId('messages-last-note')).toHaveText('50 offsets lus');

  // « Modifier la lecture » goes back to the form, on the mode that was read, and reads nothing.
  await page.getByTestId('messages-edit').click();
  await expect(page.getByTestId('messages-how-last')).toBeFocused();

  // A partition chosen since does not rewrite what was read.
  await page.getByTestId('messages-partition-3').click();
  await expect(page.getByTestId('messages-summary')).toContainText('toutes les partitions');
});

test('the last ones: fewer messages than offsets, more partitions than N, partitions that time left unread', async ({ page }) => {
  await patchLast(page, { asked: 50, offsets: 50, partitions: 12 }, 7);
  await page.goto(OPEN);
  await page.getByTestId('messages-last-50').click();
  await read(page).click();
  await expect(rows(page)).toHaveCount(43);
  await expect(page.getByTestId('messages-last-note')).toContainText('50 offsets lus, 43 messages');
  await expect(page.getByTestId('messages-last-note')).toContainText('trous de compaction');

  await page.unroute(/\/topics\/clickstream\/messages\?/);
  await patchLast(page, { asked: 50, offsets: 50, partitions: 60, one_per_partition: true, unread: 2 });
  await read(page).click();
  await expect(page.getByTestId('messages-last-note')).toContainText('un message de la fin de chaque partition non vide a été lu, et les 50 plus récents sont gardés');
  await expect(page.getByTestId('messages-last-note')).toContainText('2 partitions n’ont pas été lues');
});

test('the last ones of a topic of more than 1,000 partitions are shut on « Toutes », which takes dates', async ({ page }) => {
  await page.route(/\/topics\/clickstream\/log/, async (route) => {
    const r = await route.fetch();
    const j = await r.json();
    for (let p = j.partitions.length; p < 1001; p++) j.partitions.push({ partition: p, start: 0, end: 10, groups: null });
    await route.fulfill({ response: r, json: j });
  });
  await page.goto(OPEN);
  await expect(page.getByTestId('messages-how-last')).toHaveAttribute('aria-disabled', 'true');
  await expect(page.getByTestId('messages-how-last-why')).toContainText('plus de 1 000 partitions');
  await expect(page.getByTestId('messages-body-date')).toBeVisible();
  await page.getByTestId('messages-how-last').click({ force: true });
  await expect(page.getByTestId('messages-body-date')).toBeVisible();
  // One partition brings it back.
  await page.getByTestId('messages-partition-3').click();
  await page.getByTestId('messages-how-last').click();
  await expect(page.getByTestId('messages-body-last')).toBeVisible();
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
  const cost = page.getByTestId('messages-cost');
  await expect(cost).toContainText('Coût estimé de cette lecture');
  await expect(page.getByTestId('messages-cost-messages')).toContainText('Messages lus');
  await expect(page.getByTestId('messages-cost-parts')).toContainText('12');
  await expect(page.getByTestId('messages-cost-time')).toContainText('5 s au plus');
  await expect(page.getByTestId('messages-cost-bytes')).toContainText(/≈|inconnu/);
  await expect(page.getByTestId('messages-cost-nobroker')).toHaveCount(0);
  expect(estimates.at(-1)).toContain('mode=last');
  expect(estimates.at(-1)).toContain('partition=all');

  // The number moves the estimate, and the filters (typed, not yet read) say that they do not lower the cost.
  await page.getByTestId('messages-last-500').click();
  await expect.poll(() => estimates.at(-1) ?? '').toContain('last=500');
  await filterBlock(page, 'key', 'client-');
  await expect(page.getByTestId('messages-cost-nobroker')).toContainText('Kafka ne filtre pas côté broker');
  await filterBlock(page, 'key', '');
  await expect(page.getByTestId('messages-cost-nobroker')).toHaveCount(0);

  // A window of dates: what is gone through, and the budget that stops a filtered one.
  await page.getByTestId('messages-how-date').click();
  await page.getByTestId('messages-window-hour').click();
  await expect(page.getByTestId('messages-cost-messages')).toContainText('Messages parcourus');
  await expect.poll(() => estimates.at(-1) ?? '').toContain('mode=date');
  await filterBlock(page, 'value', 'x');
  await expect(page.getByTestId('messages-cost-stops')).toContainText('budget de 200 000 messages');

  // An offset names a message on one partition: the estimate follows the centre typed.
  await filterBlock(page, 'value', '');
  await page.getByTestId('messages-partition-3').click();
  await page.getByTestId('messages-how-offset').click();
  await expect(page.getByTestId('messages-cost-parts')).toHaveText(/1/);
  await page.getByTestId('messages-around').fill('1000');
  await expect.poll(() => estimates.at(-1) ?? '').toMatch(/mode=around.*around=1000|around=1000.*mode=around/);
  await expect(page.getByTestId('messages-cost-messages')).toContainText('Messages lus');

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
  await expect(page.getByTestId('messages-run-time')).toContainText('3 s sur 5 s');
  await expect(page.getByTestId('messages-run-scanned')).toContainText(/163\s480 parcourus sur 200\s000/);
  await expect(page.getByTestId('messages-run-kept')).toContainText('63 trouvés sur 100');
  await expect(page.getByTestId('messages-run-part-0')).toContainText(/8\s210 · 3/);
  await expect(page.getByTestId('messages-run-part-1')).not.toContainText('terminée');
  await expect(page.getByTestId('messages-stop')).toHaveText('Arrêter et garder les 63 trouvés');

  await page.getByTestId('messages-stop').click();
  await expect(page.getByTestId('messages-status')).toContainText('arrêtée par vous');
  await expect(page.getByTestId('messages-running')).toHaveCount(0);
  expect(deleted).toEqual([expect.stringContaining(`DELETE `)]);
  expect(deleted[0]).toContain(`/messages/running/${id}`);
});
