import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { filterBlock, openReading, type FilterKind } from './messages-ask';

// The four filters of a reading of messages (key, value, header, field), carried by the address. The topic is made here, on
// `atelier` (open to actions) and no rule masks it, so that no other spec sees it: two messages of JSON with headers, then a text.
const stamp = Date.now().toString(36);
const topic = `filters.${stamp}`;
const page0 = `/c/atelier/t/${topic}?tab=messages&partition=0&offset=0`;

let seeded: Promise<void> | undefined;

async function seed(page: Page) {
  await act(page, { kind: 'topic.create', topic, partitions: 1, replication: 3 });
  const json = (country: string) => JSON.stringify({ customer: { country }, n: 1 });
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'a', value: json('FR'), headers: { 'trace-id': '7f3a91', source: 'checkout' } });
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'b', value: json('DE'), headers: { 'trace-id': '9b0042', source: 'mobile' } });
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'c', value: 'plain text, no JSON here' });
}

test.beforeEach(async ({ page }) => {
  await login(page);
  seeded ??= seed(page);
  await seeded;
});

const status = (page: Page) => page.getByTestId('messages-status');

async function read(page: Page, filters: Record<string, string>) {
  await page.goto(page0);
  await expect(page.getByTestId('messages-form')).toBeVisible();
  for (const [name, text] of Object.entries(filters)) await filterBlock(page, name as FilterKind, text);
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toBeVisible();
}

test('a header is filtered by its name, then by its name and a text', async ({ page }) => {
  await read(page, { header: 'trace-id' });
  await expect(page).toHaveURL(/header=trace-id/);
  await expect(status(page)).toContainText('2 trouvés sur 3 parcourus');
  await expect(page.locator('li.message')).toHaveCount(2);

  await filterBlock(page, 'header', 'source=checkout');
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('1 trouvé sur 3 parcourus');
  await expect(page.locator('li.message')).toHaveCount(1);

  await filterBlock(page, 'header', 'source=nowhere');
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('0 trouvé sur 3 parcourus');
  // No rule on this topic: no note of masking.
  await expect(page.getByTestId('masking-filter-note')).toHaveCount(0);
  await expect(page.getByTestId('masking-field-note')).toHaveCount(0);
});

test('a field is filtered by its path, then by its path and a text, and the values that are not JSON are counted', async ({ page }) => {
  await read(page, { field: 'customer.country=FR' });
  await expect(page).toHaveURL(/field=customer\.country%3DFR/);
  await expect(status(page)).toContainText('1 trouvé sur 3 parcourus');
  await expect(status(page)).toContainText('1 n’est pas du JSON');
  await expect(page.locator('li.message')).toHaveCount(1);
  // Part of the messages are JSON: no banner, the status line says it.
  await expect(page.getByTestId('messages-not-json')).toHaveCount(0);

  await filterBlock(page, 'field', 'customer.country');
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('2 trouvés sur 3 parcourus');
  await page.screenshot({ path: 'test-results/messages-filters/field.png' });
});

test('the four filters go together, and stay in the address', async ({ page }) => {
  await page.goto(`${page0}&key=a&value=${encodeURIComponent('"FR"')}&header=trace-id&field=${encodeURIComponent('customer.country=FR')}`);
  await expect(page.getByTestId('messages-key')).toHaveValue('a');
  await expect(page.getByTestId('messages-value')).toHaveValue('"FR"');
  await expect(page.getByTestId('messages-header-name')).toHaveValue('trace-id');
  await expect(page.getByTestId('messages-field-path')).toHaveValue('customer.country');
  await expect(page.getByTestId('messages-field')).toHaveValue('FR');
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('1 trouvé sur 3 parcourus');

  // One more condition that the message does not meet: nothing is left.
  await filterBlock(page, 'header', 'source=mobile');
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('0 trouvé sur 3 parcourus');
});

test('a filter on a field of a topic of text says that nothing there is JSON', async ({ page }) => {
  const url = '/api/v1/clusters/atelier/topics/legacy-events/messages?partition=0&offset=0&limit=50&field=customer.country%3DFR';
  const body = await (await page.request.get(url)).json();
  expect(body.not_json).toBe(body.scanned);
  expect(body.scanned).toBeGreaterThan(0);

  await openReading(page, '/c/atelier/t/legacy-events?tab=messages&partition=0&offset=0&field=customer.country%3DFR');
  await expect(page.getByTestId('messages-not-json')).toContainText(`${body.scanned} message`);
  await expect(page.getByTestId('messages-not-json')).toContainText('du JSON : un filtre par champ ne peut rien y retenir.');
  await expect(page.getByTestId('messages-not-json')).toContainText('« La valeur contient » les cherche.');
  await expect(status(page)).toContainText('0 trouvé');
  await expect(page.locator('li.message')).toHaveCount(0);
  await page.screenshot({ path: 'test-results/messages-filters/not-json.png' });

  // The value filter, which the banner points at, finds them.
  await filterBlock(page, 'field', '');
  await filterBlock(page, 'value', 'legacy-');
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('messages-not-json')).toHaveCount(0);
  await expect(page.locator('li.message')).toHaveCount(body.scanned);
});

test('an empty name or path is said invalid beside its block, which stops « Lire » (the server refuses it too: Go tests)', async ({ page }) => {
  await page.goto(`${page0}&field=${encodeURIComponent('=x')}`);
  await expect(page.getByTestId('messages-fb-and0-fault')).toContainText('Donnez le chemin du champ');
  await expect(page.getByTestId('messages-read')).toBeDisabled();
  await page.goto(`${page0}&header=${encodeURIComponent('=x')}`);
  await expect(page.getByTestId('messages-fb-and0-fault')).toContainText('Donnez le nom de l’en-tête');
  await expect(page.getByTestId('messages-read')).toBeDisabled();
});

test('a long header or path is cut in its field, whole in the tooltip', async ({ page }) => {
  // Each of the two zones of a block holds half of the text of before: the text is long enough for each one to cut it.
  const header = `x-b3-parentspanid-forwarded-for-the-whole-chain-of-services-through-every-gateway-of-the-edge-proxy-fleet=${'00f067aa0ba902b7'.repeat(10)}`;
  const field = `payload.customer.addresses.billing.postalCode.country.region.district.zone.sector.block.lot=${'75011'.repeat(24)}`;
  await page.goto(`${page0}&header=${encodeURIComponent(header)}&field=${encodeURIComponent(field)}`);
  const cut = (text: string) => [text.slice(0, text.indexOf('=')), text.slice(text.indexOf('=') + 1)];
  // Each zone of a block, the name and the value, holds its whole text in a bubble.
  for (const [id, text] of [['messages-header-name', cut(header)[0]], ['messages-header', cut(header)[1]], ['messages-field-path', cut(field)[0]], ['messages-field', cut(field)[1]]]) {
    const input = page.getByTestId(id);
    await expect(input).toHaveValue(text);
    await expect(input).toHaveAttribute('title', text);
    expect(await input.evaluate((e: HTMLInputElement) => e.scrollWidth > e.clientWidth), id).toBe(true);
  }
  // The form stays inside the page.
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.screenshot({ path: 'test-results/messages-filters/long.png' });
});
