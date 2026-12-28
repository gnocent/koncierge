import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { chooseHow, openPiece, openReading } from './messages-ask';

// The window of dates of a reading of messages: the blocks Last hour, Today and Yesterday fill "From" and "To" on the
// clock of the browser, the address carries the two dates, and the reading stops at the end of the window. The
// browser is set in Paris, so that "yesterday" is a day the test computes by itself, with the time zones of Node and
// not those of the page. `banc` is `small`: its topic `clickstream` has 60 messages a second over its 12 partitions,
// since 24 h before the start, so that the window of yesterday (from the start of the log to midnight) holds
// some hundreds of messages on each partition at any hour of the day: it is never empty, whatever the time the test starts.

test.use({ timezoneId: 'Europe/Paris' });

test.beforeEach(async ({ page }) => {
  await login(page);
});

const ZONE = 'Europe/Paris';
const URL_OF = '/api/v1/clusters/banc/topics/clickstream/messages';

/** The calendar fields of an instant in Paris. */
function parisParts(ms: number) {
  const f = new Intl.DateTimeFormat('en-GB', { timeZone: ZONE, hourCycle: 'h23', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit' });
  const p = Object.fromEntries(f.formatToParts(ms).map((x) => [x.type, Number(x.value)]));
  return { y: p.year, m: p.month, d: p.day, h: p.hour, mi: p.minute, s: p.second };
}

/** Midnight in Paris, `days` days from today's: Unix ms. */
function midnight(days: number, now = Date.now()): number {
  const p = parisParts(now);
  const wall = Date.UTC(p.y, p.m - 1, p.d + days);
  for (const hours of [2, 1]) {
    const guess = wall - hours * 3_600_000;
    const q = parisParts(guess);
    if (q.h === 0 && q.mi === 0) return guess;
  }
  throw new Error('no midnight');
}

const two = (n: number) => String(n).padStart(2, '0');
/** 2026-11-15T00:00:00, the value of a field. */
const fieldOf = (ms: number) => {
  const p = parisParts(ms);
  return `${p.y}-${two(p.m)}-${two(p.d)}T${two(p.h)}:${two(p.mi)}:${two(p.s)}`;
};
/** 15/11/2026, the day as the page writes it. */
const dayOf = (ms: number) => {
  const p = parisParts(ms);
  return `${two(p.d)}/${two(p.m)}/${p.y}`;
};

const status = (page: Page) => page.getByTestId('messages-status');
const rows = (page: Page) => page.locator('[data-testid^="message-row-"]');
/** The offsets of the lines on screen: the list draws only those that its height holds. */
const shown = (page: Page) => rows(page).evaluateAll((els) => els.map((e) => (e as HTMLElement).dataset.testid!.split('-').pop()!));
const search = (page: Page) => new URL(page.url()).searchParams;

async function open(page: Page, query = 'partition=0') {
  await page.goto(`/c/banc/t/clickstream?tab=messages&${query}`);
  // The window is the body of « Depuis une date ». An address that carries dates is already there: choosing the way again would replace them.
  if (query.includes('from=')) await openPiece(page, 'what');
  else await chooseHow(page, 'date');
  await expect(page.getByTestId('messages-from')).toBeVisible();
}

/** The reading shows the messages the API gave, all of the day of `from`. */
async function readsTheDay(page: Page, items: { offset: number }[], from: number) {
  // The line may add why the page stops: that is said after the count.
  await expect(status(page)).toHaveText(new RegExp(`^${items.length} messages lus($| ·)`));
  await expect.poll(async () => (await shown(page)).length).toBeGreaterThan(0);
  const offsets = await shown(page);
  // The newest written is at the top of the list.
  expect(offsets).toEqual([...items].reverse().slice(0, offsets.length).map((m) => String(m.offset)));
  // The line writes the time alone, its day is in the bubble: no date on screen is out of the day before.
  const dates = await rows(page).locator('.at').evaluateAll((els) => els.map((e) => e.getAttribute('aria-description') ?? ''));
  for (const d of dates) expect(d).toContain(dayOf(from));
}

test('the day before typed in both fields reads that day and nothing else, and its link keeps the dates', async ({ page }) => {
  await open(page);
  const [from, until] = [midnight(-1), midnight(0)];
  await page.getByTestId('messages-from').fill(fieldOf(from));
  await page.getByTestId('messages-until').fill(fieldOf(until));
  await expect.poll(() => search(page).get('from')).toBe(String(from));
  await expect.poll(() => search(page).get('until')).toBe(String(until));
  // The zone the dates are written in is named beside them, as text or in a bubble.
  const panel = page.getByTestId('messages-panel-what');
  await expect.soft(panel.getByText(ZONE).or(panel.locator(`[title*="${ZONE}"]`)).or(panel.locator(`[aria-description*="${ZONE}"]`)).first()).toBeAttached();

  const asked = await page.request.get(`${URL_OF}?partition=0&from=${from}&until=${until}&limit=100`);
  expect(asked.ok()).toBe(true);
  const items = ((await asked.json()) as { items: { offset: number; timestamp: number }[] | null }).items ?? [];
  expect(items.length).toBeGreaterThan(0);
  for (const m of items) {
    expect(m.timestamp).toBeGreaterThanOrEqual(from);
    expect(m.timestamp).toBeLessThan(until);
  }
  await expect(rows(page)).toHaveCount(0);
  await page.getByTestId('messages-read').click();
  await readsTheDay(page, items, from);

  // The window is kept from one page to the next, which is read forward only.
  const top = (await shown(page))[0];
  await page.getByTestId('messages-next').click();
  await expect.poll(() => shown(page).then((o) => o[0])).not.toBe(top);
  expect(search(page).get('until')).toBe(String(until));
  await expect(page.getByTestId('messages-prev')).toHaveCount(0);

  // A link with the two dates reopens on them.
  await open(page, `partition=0&from=${from}&until=${until}`);
  await expect(page.getByTestId('messages-from')).toHaveValue(new RegExp(`^${fieldOf(from).replace(/:00$/, '(:00)?')}$`));
  await expect(page.getByTestId('messages-until')).toHaveValue(new RegExp(`^${fieldOf(until).replace(/:00$/, '(:00)?')}$`));
});

test('Yesterday fills both bounds, puts them in the address, and reads the day before and nothing else', async ({ page }) => {
  await open(page);
  // The bounds are taken from the day of the test, then compared with those the page computed at the click.
  const [from, until] = [midnight(-1), midnight(0)];
  await page.getByTestId('messages-window-yesterday').click();

  await expect(page.getByTestId('messages-from')).toHaveValue(new RegExp(`^${fieldOf(from).replace(/:00$/, '(:00)?')}$`));
  await expect(page.getByTestId('messages-until')).toHaveValue(new RegExp(`^${fieldOf(until).replace(/:00$/, '(:00)?')}$`));
  await expect(page.getByTestId('messages-window-yesterday')).toHaveAttribute('aria-pressed', 'true');

  // The address holds the dates, not the name of the block.
  await expect.poll(() => search(page).get('from')).toBe(String(from));
  expect(search(page).get('until')).toBe(String(until));
  expect(page.url()).not.toContain('yesterday');

  // The first page is the one the API gives for the same two bounds.
  const asked = await page.request.get(`${URL_OF}?partition=0&from=${from}&until=${until}&limit=100`);
  expect(asked.ok()).toBe(true);
  const api = (await asked.json()) as { items: { offset: number; timestamp: number }[] | null };
  const items = api.items ?? [];
  expect(items.length).toBeGreaterThan(0);
  for (const m of items) {
    expect(m.timestamp).toBeGreaterThanOrEqual(from);
    expect(m.timestamp).toBeLessThan(until);
  }
  // Taking a block reads nothing: the messages of the day come with « Lire ».
  await expect(rows(page)).toHaveCount(0);
  await page.getByTestId('messages-read').click();
  await readsTheDay(page, items, from);

  // The window is kept from one page to the next.
  await page.getByTestId('messages-next').click();
  await expect.poll(() => search(page).get('until')).toBe(String(until));
  // A window is read forward only: no Previous, which could leave it (the block or Read comes back to its start).
  await expect(page.getByTestId('messages-prev')).toHaveCount(0);
});

test('touching Offset, From or To takes the block off, and a link opens on none', async ({ page }) => {
  await open(page);
  const block = page.getByTestId('messages-window-yesterday');
  const taken = (b = block) => expect(b).toHaveAttribute('aria-pressed', 'true');
  const off = (b = block) => expect(b).toHaveAttribute('aria-pressed', 'false');

  await block.click();
  await taken();
  await page.getByTestId('messages-until').fill('2026-01-01T00:00:00');
  await off();

  await block.click();
  await taken();
  await page.getByTestId('messages-from').fill('2026-01-01T00:00:00');
  await off();

  await block.click();
  await taken();
  // The offset is the body of another mode: typed there, it takes the block off when the dates come back.
  await page.getByTestId('messages-how-offset').click();
  await page.getByTestId('messages-offset').fill('5');
  await page.getByTestId('messages-offset').press('Tab');
  await page.getByTestId('messages-how-date').click();
  await off();

  // The last hour is an hour to the second, up to now; the page reads it.
  await page.getByTestId('messages-window-hour').click();
  await taken(page.getByTestId('messages-window-hour'));
  await expect.poll(() => Number(search(page).get('until')) - Number(search(page).get('from'))).toBe(3_600_000);
  expect(Math.abs(Number(search(page).get('until')) - Date.now())).toBeLessThan(60_000);

  // The permalink holds the dates only: reopened, no block is taken, and the fields have the dates.
  const from = Number(search(page).get('from'));
  await open(page, `partition=0&from=${from}&until=${from + 3_600_000}`);
  for (const w of ['hour', 'today', 'yesterday']) await expect(page.getByTestId(`messages-window-${w}`)).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByTestId('messages-from')).toHaveValue(new RegExp(`^${fieldOf(from).replace(/:00$/, '(:00)?')}$`));
});

test('a window with no message says so, with its dates, the partition and where the log starts', async ({ page }) => {
  await open(page);
  // Typed in the form, before the log: nothing was written then.
  await page.getByTestId('messages-from').fill('2020-01-01T00:00:00');
  await page.getByTestId('messages-until').fill('2020-01-02T00:00:00');
  await page.getByTestId('messages-read').click();

  await expect(page.getByTestId('messages-empty')).toBeVisible();
  await expect(page.getByTestId('messages-top')).toContainText('Rien trouvé');
  // The sentence that was read keeps its dates and its partition.
  await expect(page.getByTestId('messages-say-what')).toContainText(/du 01\/01.* au 02\/01/);
  await expect(page.getByTestId('messages-say-partitions')).toContainText('p0');
  await expect(page.getByTestId('messages-log-start')).toContainText(/commence à l’offset \d/);
  await expect(rows(page)).toHaveCount(0);
  expect(search(page).get('until')).toBe(String(Date.UTC(2020, 0, 1, 23)));
  // The window is over: nothing to go on with, and no error.
  await expect(page.getByTestId('messages-next')).toHaveCount(0);
  await expect(page.getByTestId('messages-error')).toHaveCount(0);
});

test('a reading that reaches the bound says the window is over, with no Next', async ({ page }) => {
  // Three seconds, two hours ago: some fifteen messages, well under a page, then the first one dated at the bound.
  const until = Math.floor((Date.now() - 2 * 3_600_000) / 1000) * 1000;
  const from = until - 3000;
  await openReading(page, `/c/banc/t/clickstream?tab=messages&partition=0&from=${from}&until=${until}`);

  await expect(status(page)).toHaveText(/^([1-9]|[1-4]\d) messages lus($| ·)/);
  await expect(rows(page).first()).toBeVisible();
  await expect(page.getByTestId('messages-next')).toHaveCount(0);
  await expect(page.getByTestId('messages-end')).toHaveCount(0);
  await expect(page.getByTestId('messages-empty')).toHaveCount(0);
  // Where the reading ends against what was asked is in the bubble of the verdict.
  const top = page.getByTestId('messages-top');
  await expect(top.locator('[aria-description*="fin de la fenêtre"], [title*="fin de la fenêtre"]').first()).toBeAttached();
});

test('an inverted window is an error said as such, not an empty list', async ({ page }) => {
  const at = Math.floor((Date.now() - 3_600_000) / 1000) * 1000;
  await openReading(page, `/c/banc/t/clickstream?tab=messages&partition=0&from=${at}&until=${at - 1000}`);
  await expect(page.getByTestId('messages-error')).toBeVisible();
  await expect(page.getByTestId('messages-empty')).toHaveCount(0);
  await expect(rows(page)).toHaveCount(0);
});

test('a full page in a window says the window goes on, and offers no Previous; without a window, Previous is there', async ({ page }) => {
  // The day before holds some hundreds of messages on the partition: the first page stops on its limit, not on the bound.
  await openReading(page, `/c/banc/t/clickstream?tab=messages&partition=0&from=${midnight(-1)}&until=${midnight(0)}`);
  await expect(status(page)).toHaveText(/^100 messages lus($| ·)/);
  await expect(page.getByTestId('messages-top').locator('[aria-description*="la fenêtre se poursuit"], [title*="la fenêtre se poursuit"]').first()).toBeAttached();
  await expect(page.getByTestId('messages-next')).toBeVisible();

  await expect.poll(async () => (await shown(page)).length).toBeGreaterThan(0);
  const first = (await shown(page))[0];
  await page.getByTestId('messages-next').click();
  await expect.poll(() => shown(page).then((o) => o[0])).not.toBe(first);
  await expect(page.getByTestId('messages-top').locator('[aria-description*="la fenêtre se poursuit"], [title*="la fenêtre se poursuit"]').first()).toBeAttached();
  await expect(page.getByTestId('messages-prev')).toHaveCount(0);

  // The same page of the log with no window: nothing said of a window, and Previous is offered. A partition and an offset read by themselves.
  await page.goto('/c/banc/t/clickstream?tab=messages&partition=0&offset=100');
  await expect(status(page)).toHaveText('100 messages lus');
  await expect(page.getByTestId('messages-top')).not.toContainText('la fenêtre se poursuit');
  await expect(page.getByTestId('messages-prev')).toBeVisible();
});
