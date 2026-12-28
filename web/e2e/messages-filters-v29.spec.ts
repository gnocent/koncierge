import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { filterBlock, openPiece, openReading } from './messages-ask';
import { piece } from './messages-say';

// The filters as blocks, v29: what a block looks at, the operators that go with it, a value of
// the wrong type refused beside the block, and the address that says the blocks (the five older parameters, and `where` for the rest).
// A topic of `atelier` of its own: three messages k-1 to k-3, a status that is PAID or NEW, an amount of 500, 1,000 and 1,500.
const stamp = Date.now().toString(36);
const TOPIC = `filters29.${stamp}`;
const OPEN = `/c/atelier/messages?topic=${TOPIC}&partition=0&offset=0`;

let seeded: Promise<void> | undefined;
async function seed(page: Page) {
  await act(page, { kind: 'topic.create', topic: TOPIC, partitions: 1, replication: 3 });
  for (let n = 1; n <= 3; n++) await act(page, { kind: 'message.produce', topic: TOPIC, partition: 0, key: `k-${n}`, value: JSON.stringify({ id: n, status: n % 2 ? 'PAID' : 'NEW', amount: n * 500 }) });
}

test.beforeEach(async ({ page }) => {
  await login(page);
  seeded ??= seed(page);
  await seeded;
});

const search = (page: Page) => new URL(page.url()).searchParams;
const read = (page: Page) => page.getByTestId('messages-read');
const status = (page: Page) => page.getByTestId('messages-status');

const where = (page: Page) => openPiece(page, 'where');
const top = (page: Page) => page.getByTestId('messages-top');
const rows = (page: Page) => page.locator('[data-testid^="message-row-"]');
/** The lines of the form, one per condition, as the list of several writes them. */
const lines = (page: Page) => page.getByTestId('messages-where-line').getByRole('listitem');
const pick = (page: Page, i: number) => lines(page).nth(i).getByRole('button').first().click();
const pressed = (page: Page, testid: string) => expect(page.getByTestId(testid)).toHaveAttribute('aria-pressed', 'true');
const value = (page: Page) => page.getByTestId('messages-where-value');

/** The address of an offset reads by itself: its three messages are there before the form, which takes its fields from them. */
async function opened(page: Page) {
  await page.goto(OPEN);
  await expect(status(page)).toContainText('3 messages lus');
}

/** A field that the reading brought has a chip of its own. */
const chip = (on: string) => `messages-where-${on.startsWith('field-') ? on : `on-${on}`}`;

/**
 * Adds a line to « et » or « ou » and says what it looks at (`field-<name>` for a field that the reading brought) and its
 * operator; with no line yet, the chip makes the first « et ».
 */
async function addBlock(page: Page, on: string, op: string, group: 'and' | 'or' = 'and') {
  const panel = await where(page);
  const add = panel.getByTestId(`messages-where-${group}`);
  if (group === 'or' || (await add.isEnabled())) await add.click();
  await panel.getByTestId(chip(on)).click();
  await panel.getByTestId(`messages-where-op-${op}`).click();
}

test('no filter says that everything read is kept; a block takes what it looks at, and its operators follow', async ({ page }) => {
  await opened(page);
  await expect(piece(page, 'where')).toContainText('sans condition');
  const panel = await where(page);
  const ops = () => panel.locator('[data-testid^="messages-where-op-"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.replace('messages-where-op-', '')));
  for (const [on, expected] of [
    ['key', ['eq', 'ne', 'contains', 'null']],
    ['value', ['contains', 'fields_contain']],
    ['field-amount', ['eq', 'ne', 'gt', 'contains', 'absent', 'present']],
    ['header', ['eq', 'ne', 'contains', 'absent', 'present']],
    ['message', ['size_ge', 'schema_id', 'undecodable', 'tombstone']],
  ] as const) {
    await panel.getByTestId(chip(on)).click();
    expect(await ops()).toEqual(expected);
  }
  // Field and header have two zones, a name and a value; a null key, none; a size, a unit.
  // The field is named by its chip, a header by what is typed.
  await panel.getByTestId('messages-where-field-amount').click();
  await panel.getByTestId('messages-where-op-eq').click();
  await expect(panel.getByTestId('messages-where-field-amount')).toHaveAttribute('aria-pressed', 'true');
  await expect(value(page)).toBeVisible();
  await panel.getByTestId('messages-where-on-header').click();
  await panel.getByTestId('messages-where-op-eq').click();
  await expect(panel.getByTestId('messages-where-name')).toBeVisible();
  await expect(value(page)).toBeVisible();
  await panel.getByTestId('messages-where-op-absent').click();
  await expect(value(page)).toHaveCount(0);
  await panel.getByTestId('messages-where-on-message').click();
  await expect(panel.getByRole('button', { name: 'Kio', exact: true })).toBeVisible();
  await panel.getByTestId('messages-where-on-key').click();
  await panel.getByTestId('messages-where-op-null').click();
  await expect(value(page)).toHaveCount(0);
  await panel.getByTestId('messages-where-clear').click();
  await expect(panel.getByTestId('messages-where-clear')).toBeDisabled();
  await expect(piece(page, 'where')).toContainText('sans condition');
});

test('a value of the wrong type is refused beside its block, which stops « Lire »', async ({ page }) => {
  await opened(page);
  await addBlock(page, 'field-amount', 'gt');
  await value(page).fill('mille');
  await expect(page.getByTestId('messages-where-fault')).toContainText('« mille » n’est pas un nombre');
  await expect(page.getByTestId('messages-where-fault')).toContainText('« égal » ou « contient »');
  await expect(read(page)).toBeDisabled();
  await value(page).fill('600');
  await expect(page.getByTestId('messages-where-fault')).toHaveCount(0);
  await expect(read(page)).toBeEnabled();
  await read(page).click();
  await expect(status(page)).toContainText('2 trouvés sur 3 parcourus');
  // It goes to the address as `where`, since « supérieur à » has no older parameter.
  expect(JSON.parse(search(page).get('where')!)).toEqual({ and: [{ on: 'field', name: 'amount', op: 'gt', value: '600' }] });
});

test('the blocks that say « contient » go to the older parameters, the others to `where`, and the address fills them back', async ({ page }) => {
  await page.goto(OPEN);
  await filterBlock(page, 'key', 'k-');
  await filterBlock(page, 'field', 'status=paid');
  await addBlock(page, 'key', 'ne');
  await value(page).fill('k-3');
  await read(page).click();
  await expect(status(page)).toContainText('1 trouvé sur 3 parcourus');
  expect(search(page).get('key')).toBe('k-');
  expect(search(page).get('field')).toBe('status=paid');
  expect(JSON.parse(search(page).get('where')!)).toEqual({ and: [{ on: 'key', op: 'ne', value: 'k-3' }] });

  // Loaded again, the address fills the three blocks, and reads nothing until « Lire ».
  await page.reload();
  await where(page);
  await expect(lines(page)).toContainText(['où clé contient k-', 'et status contient paid', 'et clé n’est pas k-3']);
  await expect(page.getByTestId('messages-where-count')).toContainText('3 blocs sur 8');
  await expect(rows(page)).toHaveCount(0);
  await read(page).click();
  await expect(status(page)).toContainText('1 trouvé sur 3 parcourus');
});

test('a link that carries `where` fills its blocks, a size is told in its unit, and « Lire » reads', async ({ page }) => {
  const link = JSON.stringify({ and: [{ on: 'message', op: 'size_ge', value: '2048' }, { on: 'key', op: 'eq', value: 'k-2' }] });
  await page.goto(`${OPEN}&where=${encodeURIComponent(link)}`);
  const panel = await where(page);
  await pressed(page, 'messages-where-op-size_ge');
  await expect(value(page)).toHaveValue('2');
  await expect(panel.getByRole('button', { name: 'Kio', exact: true })).toHaveAttribute('aria-pressed', 'true');
  await pick(page, 1);
  await pressed(page, 'messages-where-op-eq');
  await expect(rows(page)).toHaveCount(0);
  await read(page).click();
  // 2 Kio is more than any of these messages: nothing is kept.
  await expect(top(page)).toContainText('Rien trouvé');
  await expect(rows(page)).toHaveCount(0);
  await where(page);
  await pick(page, 0);
  await panel.getByRole('button', { name: 'o', exact: true }).click();
  await value(page).fill('10');
  await read(page).click();
  await expect(status(page)).toContainText('1 trouvé sur 3 parcourus');
  await openReading(page, OPEN);
  await expect(rows(page)).toHaveCount(3);
});

// The group « OU », the lines that say the blocks in words, the limits, and the keyboard (step 23).
test('a group « OU » keeps the messages that hold one of its blocks, besides all the « ET »', async ({ page }) => {
  await opened(page);
  for (const k of ['k-1', 'k-3']) {
    await addBlock(page, 'key', 'eq', 'or');
    await value(page).fill(k);
  }
  await expect(page.getByTestId('messages-where-or-count')).toContainText('2 blocs sur 4');
  await expect(lines(page)).toContainText(['ou clé est k-1', 'ou clé est k-3']);
  await read(page).click();
  await expect(status(page)).toContainText('2 trouvés sur 3 parcourus');
  expect(JSON.parse(search(page).get('where')!)).toEqual({ or: [{ on: 'key', op: 'eq', value: 'k-1' }, { on: 'key', op: 'eq', value: 'k-3' }] });

  // The « ET » blocks hold as well: only k-3 has an amount over 600.
  await addBlock(page, 'field-amount', 'gt');
  await value(page).fill('600');
  await expect(lines(page)).toContainText(['où amount > 600', 'ou clé est k-1', 'ou clé est k-3']);
  await read(page).click();
  await expect(status(page)).toContainText('1 trouvé sur 3 parcourus');

  // Loaded again, the address gives the group back.
  await page.reload();
  await where(page);
  await expect(lines(page)).toContainText(['où amount > 600', 'ou clé est k-1', 'ou clé est k-3']);
});

test('the lines name a size, a schema, a tombstone, and the limits stop the blocks at 8 and 4', async ({ page }) => {
  await page.goto(OPEN);
  await addBlock(page, 'message', 'size_ge');
  await value(page).fill('16');
  await addBlock(page, 'message', 'tombstone', 'or');
  await addBlock(page, 'message', 'undecodable', 'or');
  await expect(lines(page)).toContainText(['où taille ≥ 16 Kio', 'ou tombstone', 'ou illisible']);
  const panel = await where(page);
  for (let n = 1; n < 8; n++) await panel.getByTestId('messages-where-and').click();
  await expect(panel.getByTestId('messages-where-count')).toContainText('8 blocs sur 8');
  await expect(panel.getByTestId('messages-where-and')).toBeDisabled();
  await panel.getByTestId('messages-where-or').click();
  await panel.getByTestId('messages-where-or').click();
  await expect(panel.getByTestId('messages-where-or-count')).toContainText('4 blocs sur 4');
  await expect(panel.getByTestId('messages-where-or')).toBeDisabled();
});

test('the up arrow in a field recalls the filters read before, the down arrow comes back, and Ctrl+Enter reads', async ({ page }) => {
  await page.goto(OPEN);
  await filterBlock(page, 'key', 'k-1');
  await where(page);
  await value(page).press('Control+Enter');
  await expect(status(page)).toContainText('1 trouvé sur 3 parcourus');
  expect(search(page).get('key')).toBe('k-1');

  await page.goto(OPEN);
  await filterBlock(page, 'value', 'draft');
  await where(page);
  await value(page).press('ArrowUp');
  await expect(value(page)).toHaveValue('k-1');
  await expect.poll(() => [search(page).get('key'), search(page).get('value')]).toEqual(['k-1', null]);
  await value(page).press('ArrowDown');
  await expect(value(page)).toHaveValue('draft');
  await expect.poll(() => [search(page).get('key'), search(page).get('value')]).toEqual([null, 'draft']);
});
