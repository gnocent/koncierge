import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { openReading } from './messages-ask';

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
const shown = (page: Page) => page.locator('li.message .offset').allTextContents();
const search = (page: Page) => new URL(page.url()).searchParams;

async function open(page: Page, query = 'partition=0') {
  await page.goto(`/c/banc/t/clickstream?tab=messages&${query}`);
  // The window is the body of « Depuis une date ».
  await page.getByTestId('messages-how-date').click();
  await expect(page.getByTestId('messages-window-yesterday')).toBeVisible();
}

test('Yesterday fills both bounds, puts them in the address, and reads the day before and nothing else', async ({ page }) => {
  await open(page);
  // The bounds are taken from the day of the test, then compared with those the page computed at the click.
  const [from, until] = [midnight(-1), midnight(0)];
  await page.getByTestId('messages-window-yesterday').click();

  await expect(page.getByTestId('messages-from')).toHaveValue(new RegExp(`^${fieldOf(from).replace(/:00$/, '(:00)?')}$`));
  await expect(page.getByTestId('messages-until')).toHaveValue(new RegExp(`^${fieldOf(until).replace(/:00$/, '(:00)?')}$`));
  await expect(page.getByTestId('messages-window-yesterday')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('messages-zone')).toContainText(ZONE);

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
  await expect(page.locator('li.message')).toHaveCount(0);
  await page.getByTestId('messages-read').click();
  await expect.poll(() => shown(page)).toEqual(items.map((m) => String(m.offset)));

  // No date on screen is out of the day before.
  const dates = await page.locator('li.message .date').allTextContents();
  expect(dates.length).toBe(items.length);
  for (const d of dates) expect(d).toContain(dayOf(from));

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

  const empty = page.getByTestId('messages-window-empty');
  await expect(empty).toBeVisible();
  await expect(empty).toContainText('Aucun message du');
  await expect(empty).toContainText('01/01/2020');
  await expect(empty).toContainText('02/01/2020');
  await expect(empty).toContainText('sur la partition 0');
  await expect(page.getByTestId('messages-log-start')).toContainText(/commence à l’offset \d/);
  await expect(page.locator('li.message')).toHaveCount(0);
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

  await expect(status(page)).toHaveAttribute('data-stopped', 'until');
  await expect(status(page)).toContainText('fin de la fenêtre');
  await expect(status(page)).toContainText('messages, offsets');
  await expect(page.getByTestId('messages-next')).toHaveCount(0);
  await expect(page.getByTestId('messages-end')).toHaveCount(0);
  await expect(page.getByTestId('messages-window-empty')).toHaveCount(0);
  const dates = await page.locator('li.message').count();
  expect(dates).toBeGreaterThan(0);
  expect(dates).toBeLessThan(50);
});

test('an inverted window is an error said as such, not an empty list', async ({ page }) => {
  const at = Math.floor((Date.now() - 3_600_000) / 1000) * 1000;
  await openReading(page, `/c/banc/t/clickstream?tab=messages&partition=0&from=${at}&until=${at - 1000}`);
  await expect(page.getByTestId('messages-error')).toBeVisible();
  await expect(page.getByTestId('messages-window-empty')).toHaveCount(0);
  await expect(page.locator('li.message')).toHaveCount(0);
});

test('a full page in a window says the window goes on, and offers no Previous; without a window, Previous is there', async ({ page }) => {
  // The day before holds some hundreds of messages on the partition: the first page stops on its limit, not on the bound.
  await openReading(page, `/c/banc/t/clickstream?tab=messages&partition=0&from=${midnight(-1)}&until=${midnight(0)}`);
  await expect(status(page)).toHaveAttribute('data-stopped', 'limit');
  await expect(status(page)).toContainText('arrêté : 100 messages atteints, la fenêtre se poursuit');
  await expect(page.getByTestId('messages-next')).toBeVisible();

  await page.getByTestId('messages-next').click();
  await expect.poll(() => shown(page).then((o) => o[0])).not.toBe('0');
  await expect(status(page)).toContainText('la fenêtre se poursuit');
  await expect(page.getByTestId('messages-prev')).toHaveCount(0);

  // The same page of the log with no window: the reading stops on its limit with nothing said of a window, and Previous is offered.
  await open(page, 'partition=0&offset=100');
  await expect(status(page)).toHaveAttribute('data-stopped', 'limit');
  await expect(status(page)).not.toContainText('la fenêtre se poursuit');
  await expect(page.getByTestId('messages-prev')).toBeVisible();
});
