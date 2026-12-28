import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { openReading } from './messages-ask';
import { piece } from './messages-say';

// v32, lot R0: the result of a reading. `banc` is `small`.
test.beforeEach(async ({ page }) => {
  await login(page);
});

// The lines of the list, newest first: only those that show whole are mounted.
const rows = (page: Page) => page.locator('[data-testid^="message-row-"]');
const offsets = (page: Page) => rows(page).evaluateAll((els) => els.map((e) => Number(e.getAttribute('data-testid')!.split('-').pop())));
/** The line of a field in the column of the chosen message, opened so that « Filtrer sur » and « Exclure » show. */
async function fieldOf(page: Page, name: string) {
  const line = page.getByTestId('message-json').getByRole('listitem').filter({ has: page.locator('.name').getByText(name, { exact: true }) });
  const head = line.locator('button[aria-expanded]');
  if ((await head.getAttribute('aria-expanded')) !== 'true') await head.click();
  return line;
}
const filterOn = async (page: Page, name: string) => (await fieldOf(page, name)).getByRole('button', { name: 'Filtrer sur' });
const conditions = (page: Page) => piece(page, 'where');
/** An address that says a partition and an offset reads by itself: one reading, waited for with what follows it, before requests are counted. */
async function readOnce(page: Page, url: string) {
  await page.goto(url);
  await expect(page.getByTestId('messages-status')).toContainText('messages lus');
  await page.waitForLoadState('networkidle');
}

test('the sort of the page read orders the messages on screen by size and goes back to the reading order', async ({ page }) => {
  const answer = page.waitForResponse((r) => /\/topics\/orders\/messages\?/.test(r.url()) && r.status() === 200);
  await openReading(page, '/c/banc/t/orders?tab=messages&partition=0&offset=0');
  const items = ((await (await answer).json()) as { items: { offset: number; timestamp: number; size?: number }[] }).items;
  expect(items.length).toBeGreaterThan(1);
  const status = page.getByTestId('messages-status');
  await expect(status).toContainText(`${items.length} messages lus`);
  const written = [...items].sort((a, b) => b.timestamp - a.timestamp || b.offset - a.offset);
  const bySize = [...written].sort((a, b) => (b.size ?? 0) - (a.size ?? 0));
  /** The mounted lines are the first of the order asked. */
  const inOrder = async (list: typeof items) => {
    await expect(async () => {
      const shown = await offsets(page);
      expect(shown.length).toBeGreaterThan(1);
      expect(shown).toEqual(list.slice(0, shown.length).map((m) => m.offset));
    }).toPass();
  };
  await inOrder(written);
  const statusBefore = await status.innerText();
  await page.getByTestId('messages-sort-size').click();
  await inOrder(bySize);
  // The sort is for the lines only: the counts do not change.
  expect(await status.innerText()).toBe(statusBefore);
  await page.getByTestId('messages-sort-written').click();
  await inOrder(written);
});

test('« Filtrer sur » a value of an unfolded message adds a block and waits for « Lire »', async ({ page }) => {
  await openReading(page, '/c/banc/t/orders?tab=messages&partition=0&offset=0');
  await rows(page).first().click();
  const pick = page.getByTestId('message-json').locator('li.on');
  await expect(pick.getByRole('button', { name: 'Filtrer sur' })).toBeEnabled();
  const name = (await pick.locator('.name').innerText()).trim();
  const reads: string[] = [];
  page.on('request', (r) => /\/topics\/orders\/messages\?/.test(r.url()) && reads.push(r.url()));
  const status = page.getByTestId('messages-status');
  const statusBefore = await status.innerText();
  await expect(conditions(page)).toContainText('sans condition');
  await expect(page.getByTestId('messages-again')).toHaveCount(0);
  await pick.getByRole('button', { name: 'Filtrer sur' }).click();
  await expect(conditions(page)).not.toContainText('sans condition');
  await expect(conditions(page)).toContainText(name);
  await expect(page.getByTestId('messages-again')).toContainText('À relire');
  // What is shown was read without the condition: its count does not speak of it.
  expect(await status.innerText()).toBe(statusBefore);
  await page.waitForTimeout(600);
  expect(reads).toEqual([]);
  const answer = page.waitForResponse((r) => /\/topics\/orders\/messages\?/.test(r.url()) && r.status() === 200);
  await page.getByTestId('messages-read').click();
  // The request itself carries the block.
  const q = new URL((await answer).url()).searchParams;
  expect(`${q.get('field') ?? ''}${q.get('where') ?? ''}`).toContain(name);
  await expect(page.getByTestId('messages-again')).toHaveCount(0);
});

test('« Filtrer sur » carries the value as written: quotes, backslash, a number never rewritten', async ({ page }) => {
  await page.route(/\/topics\/orders\/messages\?/, async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    const text = '{"q":"a\\"b","p":"C:\\\\x","n":1.10,"big":12345678901234567890}';
    // The filtered reading that « Lire » asks may find nothing. The cells are what the server says of the fields.
    const cells = { q: { kind: 'string', text: 'a"b' }, p: { kind: 'string', text: 'C:\\x' }, n: { kind: 'number', text: '1.10' }, big: { kind: 'number', text: '12345678901234567890' } };
    if (body.items[0]) Object.assign(body.items[0], { value: { text, format: 'json', size: text.length }, cells, shape: undefined });
    await route.fulfill({ response: r, json: body });
  });
  await openReading(page, '/c/banc/t/orders?tab=messages&partition=0&offset=0&m=0-0');
  for (const f of ['q', 'p', 'n', 'big']) await expect(await filterOn(page, f)).toBeEnabled();
  for (const f of ['q', 'p', 'n', 'big']) await (await filterOn(page, f)).click();
  const answer = page.waitForResponse((r) => /\/topics\/orders\/messages\?/.test(r.url()) && r.status() === 200);
  await page.getByTestId('messages-read').click();
  const asked = JSON.parse(new URL((await answer).url()).searchParams.get('where') ?? '{}') as { and?: { name?: string; value?: string }[] };
  const by = Object.fromEntries((asked.and ?? []).map((b) => [b.name, b.value]));
  expect(by).toMatchObject({ q: 'a"b', p: 'C:\\x', n: '1.10', big: '12345678901234567890' });
});

test('« Filtrer sur » is off on a nested field that the masking hid, and on the others it stays on', async ({ page }) => {
  await page.route(/\/topics\/orders\/messages\?/, async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    const m = body.items[0];
    const text = '{"status":"paid","customer":{"email":"j***@***"}}';
    m.value = { text, format: 'json', size: text.length };
    m.cells = { status: { kind: 'string', text: 'paid' }, 'customer.email': { kind: 'string', text: 'j***@***' } };
    delete m.shape;
    m.masked = [{ path: 'value.customer.email', rule: 'r1', method: 'mask', category: 'pii' }];
    await route.fulfill({ response: r, json: body });
  });
  await openReading(page, '/c/banc/t/orders?tab=messages&partition=0&offset=0&m=0-0');
  const email = await fieldOf(page, 'customer.email');
  await expect(email.getByRole('button', { name: 'Filtrer sur' })).toBeDisabled();
  await expect(email.getByRole('button', { name: 'Exclure' })).toBeDisabled();
  await expect(await filterOn(page, 'status')).toBeEnabled();
});

// Messages with headers: the simulator writes none, so the answer of the page read gets them.
const ORIGINS = ['sales', '@group', 'checkout-web-europe-ouest-canary', '@masked'];
/** The newest four get an origin, so that their lines are on screen; their offsets are given back in the order of `ORIGINS`. */
async function withHeaders(page: Page, group: string) {
  const given: number[] = [];
  await page.route(/\/topics\/orders\/messages\?/, async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    body.items.slice(-4).forEach((m: Record<string, unknown>, i: number) => {
      given[i] = m.offset as number;
      const who = ORIGINS[i] === '@group' ? group : ORIGINS[i] === '@masked' ? 'secret-app' : ORIGINS[i];
      m.headers = { 'source-app': who, 'trace-id': `4bf92f35${i}`, traceparent: '00-abc' };
      if (ORIGINS[i] === '@masked') m.masked = [{ path: 'headers.source-app', rule: 'r1', method: 'mask', category: 'pii' }];
    });
    await route.fulfill({ response: r, json: body });
  });
  return given;
}

test('the origin of a message is said with a link to a team or to a group that reads the topic, and the columns are kept by topic', async ({ page }) => {
  const log = (await (await page.request.get('/api/v1/clusters/banc/topics/orders/log')).json()) as { partitions: { groups: { group: string }[] | null }[] };
  const group = log.partitions.flatMap((p) => p.groups ?? [])[0]?.group;
  expect(group).toBeTruthy();
  const given = await withHeaders(page, group!);
  await readOnce(page, '/c/banc/t/orders?tab=messages&partition=0&offset=0');
  const origin = page.getByTestId('message-origin');
  const link = page.getByTestId('message-origin-link');
  const choose = (i: number) => page.getByTestId(`message-row-0-${given[i]}`).click();
  const requests: string[] = [];
  page.on('request', (r) => /\/api\//.test(r.url()) && !/\/(health|log)(\?|$)/.test(r.url()) && requests.push(r.url()));
  await choose(0);
  await expect(origin).toContainText('sales');
  await expect(link).toHaveAttribute('href', /\/org\?.*team=sales/);
  await choose(1);
  await expect(link).toHaveAttribute('href', new RegExp(`/g/${encodeURIComponent(group!)}`));
  await choose(2);
  await expect(origin).toContainText('checkout-web-europe-ouest-canary');
  await expect(link).toHaveCount(0);
  await choose(3);
  await expect(page.getByTestId('message-origin-masked')).toBeVisible();
  await expect(origin).not.toContainText('secret-app');
  await expect(link).toHaveCount(0);
  // `traceparent` is a trace, not an origin: it is a header as any other.
  await expect(page.getByTestId('message-headers')).toContainText('4bf92f35');
  await expect(page.getByTestId('message-headers')).toContainText('traceparent');
  // A column taken off the list.
  await page.getByTestId('messages-columns').click();
  const kept = page.locator('[data-testid^="messages-column-"]:checked').first();
  const column = (await kept.getAttribute('data-testid'))!;
  await kept.click();
  await expect(page.getByTestId(column)).not.toBeChecked();
  await page.waitForTimeout(500);
  expect(requests).toEqual([]);
  // Kept for the topic, in this browser.
  await page.reload();
  await page.getByTestId('messages-columns').click();
  await expect(page.getByTestId(column)).not.toBeChecked();
  // The line is one button, with no link inside; the link of the column leads away.
  await expect(page.locator('button a')).toHaveCount(0);
  await choose(0);
  await link.click();
  await expect(page).toHaveURL(/\/org\?.*team=sales/);
});


test('the masking of a topic is not asked again when the list of the clusters is read again and says the same', async ({ page }) => {
  // A cluster with approvals re-reads the list every 20 s: the list changes by value only when something in it does.
  await page.route(/\/api\/v1\/clusters$/, async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    for (const c of body.items) if (c.id === 'banc') c.approval = c.approval?.length ? c.approval : ['operator'];
    await route.fulfill({ response: r, json: body });
  });
  await page.clock.install();
  const maskings: string[] = [];
  const lists: string[] = [];
  page.on('request', (r) => {
    if (/\/topics\/orders\/masking/.test(r.url())) maskings.push(r.url());
    if (/\/api\/v1\/clusters$/.test(r.url())) lists.push(r.url());
  });
  await readOnce(page, '/c/banc/t/orders?tab=messages&partition=0&offset=0');
  const listed = lists.length;
  const asked = maskings.length;
  await page.clock.fastForward(45_000);
  await expect.poll(() => lists.length).toBeGreaterThan(listed);
  await page.waitForTimeout(500);
  expect(maskings.length).toBe(asked);
});
