import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { openReading } from './messages-ask';

// v32, lot R0: the result of a reading. `banc` is `small`.
test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the sort of the page read orders the messages on screen by size and goes back to the reading order', async ({ page }) => {
  const answer = page.waitForResponse((r) => /\/topics\/orders\/messages\?/.test(r.url()) && r.status() === 200);
  await openReading(page, '/c/banc/t/orders?tab=messages&partition=0&offset=0');
  const items = ((await (await answer).json()) as { items: { offset: number; size?: number }[] }).items;
  expect(items.length).toBeGreaterThan(1);
  const rows = () => page.locator('[data-testid^="message-"][data-partition]').evaluateAll((els) => els.map((e) => Number(e.getAttribute('data-testid')!.slice(8))));
  await expect(page.getByTestId('messages-sort-note')).toContainText(`tri des ${items.length} messages lus`);
  expect(await rows()).toEqual(items.map((m) => m.offset));
  const bySize = items.map((m, i) => ({ m, i })).sort((a, b) => (b.m.size ?? 0) - (a.m.size ?? 0) || a.i - b.i).map(({ m }) => m.offset);
  const status = page.getByTestId('messages-status');
  const statusBefore = await status.innerText();
  await page.getByTestId('messages-sort-size').click();
  expect(await rows()).toEqual(bySize);
  // The sort is for the lines only: the range and the counts keep the order of reading.
  expect(await status.innerText()).toBe(statusBefore);
  await page.getByTestId('messages-sort-read').click();
  expect(await rows()).toEqual(items.map((m) => m.offset));
});

test('« Filtrer sur » a value of an unfolded message adds a block and waits for « Lire »', async ({ page }) => {
  await openReading(page, '/c/banc/t/orders?tab=messages&partition=0&offset=0');
  await page.locator('[data-testid^="message-"][data-partition] button.line').first().click();
  const pick = page.locator('[data-testid^="pick-f:"]:not([disabled])').first();
  await expect(pick).toBeVisible();
  const reads: string[] = [];
  page.on('request', (r) => /\/topics\/orders\/messages\?/.test(r.url()) && reads.push(r.url()));
  const before = page.url();
  await expect(page.getByTestId('messages-fb-none')).toBeVisible();
  await pick.click();
  await expect(page.getByTestId('message-picks-said')).toContainText('attend « Lire »');
  await expect(page.getByTestId('messages-fb-count')).toContainText('1');
  await page.waitForTimeout(600);
  expect(reads).toEqual([]);
  expect(page.url()).toBe(before);
  const answer = page.waitForResponse((r) => /\/topics\/orders\/messages\?/.test(r.url()) && r.status() === 200);
  await page.getByTestId('messages-read').click();
  // The request itself carries the block (not the address of the page).
  const asked = new URL((await answer).url()).searchParams.get('where') ?? '';
  expect(asked).toContain('"field"');
});

test('« Filtrer sur » carries the value as written: quotes, backslash, a number never rewritten', async ({ page }) => {
  await page.route(/\/topics\/orders\/messages\?/, async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    const text = '{"q":"a\\"b","p":"C:\\\\x","n":1.10,"big":12345678901234567890}';
    // The filtered reading that « Lire » asks may find nothing.
    if (body.items[0]) body.items[0].value = { text, format: 'json', size: text.length };
    await route.fulfill({ response: r, json: body });
  });
  await openReading(page, '/c/banc/t/orders?tab=messages&partition=0&offset=0');
  await page.locator('[data-testid^="message-"][data-partition] button.line').first().click();
  for (const f of ['q', 'p', 'n', 'big']) await expect(page.getByTestId(`pick-f:${f}`)).toBeEnabled();
  for (const f of ['q', 'p', 'n', 'big']) await page.getByTestId(`pick-f:${f}`).click();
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
    m.masked = [{ path: 'value.customer.email', rule: 'r1', method: 'mask', category: 'pii' }];
    await route.fulfill({ response: r, json: body });
  });
  await openReading(page, '/c/banc/t/orders?tab=messages&partition=0&offset=0');
  await page.locator('[data-testid^="message-"][data-partition] button.line').first().click();
  await expect(page.getByTestId('pick-f:customer.email')).toBeDisabled();
  await expect(page.getByTestId('pick-ne-f:customer.email')).toHaveCount(0);
  await expect(page.getByTestId('pick-f:status')).toBeEnabled();
});

// Messages with headers: the simulator writes none, so the answer of the page read gets them.
const ORIGINS = ['sales', '@group', 'checkout-web-europe-ouest-canary', '@masked'];
async function withHeaders(page: import('@playwright/test').Page, group: string) {
  await page.route(/\/topics\/orders\/messages\?/, async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    body.items.slice(0, 4).forEach((m: Record<string, unknown>, i: number) => {
      const who = ORIGINS[i] === '@group' ? group : ORIGINS[i] === '@masked' ? 'secret-app' : ORIGINS[i];
      m.headers = { 'source-app': who, 'trace-id': `4bf92f35${i}`, traceparent: '00-abc' };
      if (ORIGINS[i] === '@masked') m.masked = [{ path: 'headers.source-app', rule: 'r1', method: 'mask', category: 'pii' }];
    });
    await route.fulfill({ response: r, json: body });
  });
}

test('the origin of a message is a column with a link to a team or to a group that reads the topic, and the headers are columns kept by topic', async ({ page }) => {
  const log = (await (await page.request.get('/api/v1/clusters/banc/topics/orders/log')).json()) as { partitions: { groups: { group: string }[] | null }[] };
  const group = log.partitions.flatMap((p) => p.groups ?? [])[0]?.group;
  expect(group).toBeTruthy();
  await withHeaders(page, group);
  await openReading(page, '/c/banc/t/orders?tab=messages&partition=0&offset=0');
  const origins = page.getByTestId('message-origin');
  await expect(origins).toHaveCount(0);
  const requests: string[] = [];
  page.on('request', (r) => /\/api\//.test(r.url()) && !/\/(health|log)(\?|$)/.test(r.url()) && requests.push(r.url()));
  await page.getByTestId('result-columns-origin').click();
  await expect(origins.nth(0)).toContainText('sales');
  await expect(origins.nth(0).getByTestId('message-origin-link')).toHaveAttribute('href', /\/org\?.*team=sales/);
  await expect(origins.nth(1).getByTestId('message-origin-link')).toHaveAttribute('href', new RegExp(`/g/${encodeURIComponent(group)}`));
  await expect(origins.nth(2)).toContainText('checkout-web-europe-ouest-canary');
  await expect(origins.nth(2).getByTestId('message-origin-link')).toHaveCount(0);
  await expect(origins.nth(3).getByTestId('message-origin-masked')).toBeVisible();
  await expect(origins.nth(3)).not.toContainText('secret-app');
  await expect(origins.nth(3).getByTestId('message-origin-link')).toHaveCount(0);
  // `traceparent` is a trace, not an origin: a header column shows it as any other.
  await page.getByTestId('result-columns-h-trace-id').click();
  await expect(page.getByTestId('head-col-trace-id')).toBeVisible();
  await expect(page.getByTestId('message-col-trace-id').first()).toContainText('4bf92f35');
  await page.waitForTimeout(500);
  expect(requests).toEqual([]);
  // Kept for the topic, in this browser.
  await page.reload();
  await expect(page.getByTestId('head-col-trace-id')).toBeVisible();
  // The link is beside the button that unfolds the line, not inside it; a click on it leads away and unfolds nothing.
  await expect(page.locator('button a')).toHaveCount(0);
  // The column of the origin is kept for the topic too.
  await page.getByTestId('message-origin-link').first().click();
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
  await openReading(page, '/c/banc/t/orders?tab=messages&partition=0&offset=0');
  const listed = lists.length;
  const asked = maskings.length;
  await page.clock.fastForward(45_000);
  await expect.poll(() => lists.length).toBeGreaterThan(listed);
  await page.waitForTimeout(500);
  expect(maskings.length).toBe(asked);
});
