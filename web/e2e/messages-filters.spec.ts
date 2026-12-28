import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { filterBlock, openPiece, openReading, type FilterKind } from './messages-ask';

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
const rows = (page: Page) => page.getByTestId(/^message-row-\d+-\d+$/);
const verdict = (page: Page) => page.getByRole('group', { name: 'Verdict' });
/** A reading that found nothing says it in place of the lines, with what it judged. */
async function nothingFound(page: Page, judged: number) {
  await expect(page.getByTestId('messages-empty')).toBeVisible();
  await expect(verdict(page)).toContainText(`Rien trouvé ${judged} jugés`);
}

async function read(page: Page, filters: Record<string, string>) {
  await page.goto(page0);
  await expect(page.getByTestId('messages-read')).toBeEnabled();
  for (const [name, text] of Object.entries(filters)) await filterBlock(page, name as FilterKind, text);
  await page.getByTestId('messages-read').click();
  await expect(status(page).or(page.getByTestId('messages-empty')).first()).toBeVisible();
}

test('a header is filtered by its name, then by its name and a text', async ({ page }) => {
  await read(page, { header: 'trace-id' });
  await expect(page).toHaveURL(/header=trace-id/);
  await expect(status(page)).toContainText('2 trouvés sur 3 parcourus');
  await expect(rows(page)).toHaveCount(2);

  await filterBlock(page, 'header', 'source=checkout');
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('1 trouvé sur 3 parcourus');
  await expect(rows(page)).toHaveCount(1);

  await filterBlock(page, 'header', 'source=nowhere');
  await page.getByTestId('messages-read').click();
  await nothingFound(page, 3);
  // No rule on this topic: no note of masking.
  await expect(page.getByTestId('masking-filter-note')).toHaveCount(0);
  await expect(page.getByTestId('masking-field-note')).toHaveCount(0);
});

test('a field is filtered by its path, then by its path and a text, and the values that are not JSON are counted', async ({ page }) => {
  await read(page, { field: 'customer.country=FR' });
  await expect(page).toHaveURL(/field=customer\.country%3DFR/);
  await expect(status(page)).toContainText('1 trouvé sur 3 parcourus');
  await expect(verdict(page)).toContainText('1 message jugé n’était pas du JSON');
  await expect(rows(page)).toHaveCount(1);
  // Part of the messages are JSON: a note above the lines says it, as the verdict does.
  await expect(page.getByTestId('messages-not-json')).toHaveText('1 n’est pas du JSON');

  await filterBlock(page, 'field', 'customer.country');
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('2 trouvés sur 3 parcourus');
  await page.screenshot({ path: 'test-results/messages-filters/field.png' });
});

test('the four filters go together, and stay in the address', async ({ page }) => {
  await page.goto(`${page0}&key=a&value=${encodeURIComponent('"FR"')}&header=trace-id&field=${encodeURIComponent('customer.country=FR')}`);
  const panel = await openPiece(page, 'where');
  const line = panel.getByTestId('messages-where-line');
  await expect(line.getByRole('listitem')).toHaveCount(4);
  // Each line, picked, fills the form with what the address says of it.
  const pick = (text: RegExp) => line.getByRole('listitem').filter({ hasText: text }).getByRole('button').first().click();
  await pick(/clé /);
  await expect(panel.getByTestId('messages-where-value')).toHaveValue('a');
  await pick(/valeur /);
  await expect(panel.getByTestId('messages-where-value')).toHaveValue('"FR"');
  await pick(/trace-id/);
  await expect(panel.getByTestId('messages-where-name')).toHaveValue('trace-id');
  await pick(/customer\.country/);
  await expect(panel.getByTestId('messages-where-name')).toHaveValue('customer.country');
  await expect(panel.getByTestId('messages-where-value')).toHaveValue('FR');
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('1 trouvé sur 3 parcourus');

  // One more condition that the message does not meet: nothing is left.
  await filterBlock(page, 'header', 'source=mobile');
  await page.getByTestId('messages-read').click();
  await nothingFound(page, 3);
});

test('a filter on a field of a topic of text says that nothing there is JSON', async ({ page }) => {
  const url = '/api/v1/clusters/atelier/topics/legacy-events/messages?partition=0&offset=0&limit=50&field=customer.country%3DFR';
  const body = await (await page.request.get(url)).json();
  expect(body.not_json).toBe(body.scanned);
  expect(body.scanned).toBeGreaterThan(0);

  await openReading(page, '/c/atelier/t/legacy-events?tab=messages&partition=0&offset=0&field=customer.country%3DFR');
  await expect(page.getByTestId('messages-not-json')).toContainText(`${body.scanned} message`);
  await expect(page.getByTestId('messages-not-json')).toContainText('du JSON');
  // Why nothing is kept, and what to do, is in « Que faire ? ».
  await expect(page.getByText('Les valeurs ne sont pas du JSON : chercher un texte dans la valeur plutôt qu’un champ.')).toBeVisible();
  await expect(rows(page)).toHaveCount(0);
  await page.screenshot({ path: 'test-results/messages-filters/not-json.png' });

  // The value filter, which the banner points at, finds them.
  await filterBlock(page, 'field', '');
  await filterBlock(page, 'value', 'legacy-');
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('messages-not-json')).toHaveCount(0);
  await expect(rows(page)).toHaveCount(body.scanned);
});

test('an empty name or path is said invalid beside its block, which stops « Lire » (the server refuses it too: Go tests)', async ({ page }) => {
  for (const [kind, said] of [['field', 'Donnez le chemin du champ'], ['header', 'Donnez le nom de l’en-tête']]) {
    await page.goto(`${page0}&${kind}=${encodeURIComponent('=x')}`);
    const panel = await openPiece(page, 'where');
    await expect(panel.getByTestId('messages-where-fault')).toContainText(said);
    await expect(page.getByTestId('messages-read')).toBeDisabled();
  }
});

test('a long header or path is cut in its field, whole in the tooltip', async ({ page }) => {
  // Each text is as long as a condition takes it (128 for a name, 256 for a value), in wide letters: every zone cuts it.
  const whole = (start: string, length: number) => start + 'W'.repeat(length - start.length);
  const header = `${whole('x-b3-parentspanid-forwarded-for-the-whole-chain-of-services-', 128)}=${whole('00f067aa0ba902b7-', 256)}`;
  const field = `${whole('payload.customer.addresses.billing.postalCode.country.region.', 128)}=${whole('75011-', 256)}`;
  await page.goto(`${page0}&header=${encodeURIComponent(header)}&field=${encodeURIComponent(field)}`);
  const cut = (text: string) => [text.slice(0, text.indexOf('=')), text.slice(text.indexOf('=') + 1)];
  const panel = await openPiece(page, 'where');
  // Each zone of a condition, the name and the value, holds its whole text in a bubble.
  for (const [line, text] of [['x-b3-', header], ['payload.', field]]) {
    await panel.getByTestId('messages-where-line').getByRole('listitem').filter({ hasText: line }).getByRole('button').first().click();
    const [name, value] = cut(text);
    for (const [id, whole] of [['messages-where-name', name], ['messages-where-value', value]]) {
      const input = panel.getByTestId(id);
      await expect(input).toHaveValue(whole);
      await expect(input).toHaveAttribute('title', whole);
      expect(await input.evaluate((e: HTMLInputElement) => e.scrollWidth > e.clientWidth), id).toBe(true);
    }
  }
  // The form stays inside the page.
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  await page.screenshot({ path: 'test-results/messages-filters/long.png' });
});
