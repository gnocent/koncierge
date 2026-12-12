import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { filterBlock, openReading } from './messages-ask';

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

async function addBlock(page: Page, on: string, op: string, group: 'and' | 'or' = 'and') {
  await page.getByTestId(group === 'and' ? 'messages-fb-add' : 'messages-fb-or-add').click();
  const i = (await page.getByTestId(new RegExp(`^messages-fb-${group}\\d+$`)).count()) - 1;
  await page.getByTestId(`messages-fb-${group}${i}-on-${on}`).click();
  await page.getByTestId(`messages-fb-${group}${i}-op-${op}`).click();
  return `messages-fb-${group}${i}`;
}

test('no filter says that everything read is kept; a block takes what it looks at, and its operators follow', async ({ page }) => {
  await page.goto(OPEN);
  await expect(page.getByTestId('messages-fb-none')).toContainText('Aucun filtre');
  await page.getByTestId('messages-fb-add').click();
  const ops = (on: string) => page.locator(`[data-testid^="messages-fb-and0-op-"]`).evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')!.replace('messages-fb-and0-op-', '')));
  for (const [on, expected] of [
    ['key', ['eq', 'ne', 'contains', 'null']],
    ['value', ['contains', 'fields_contain']],
    ['field', ['eq', 'ne', 'gt', 'contains', 'absent', 'present']],
    ['header', ['eq', 'ne', 'contains', 'absent', 'present']],
    ['message', ['size_ge', 'schema_id', 'undecodable', 'tombstone']],
  ] as const) {
    await page.getByTestId(`messages-fb-and0-on-${on}`).click();
    expect(await ops(on)).toEqual(expected);
  }
  // Field and header have two zones, a name and a value; a null key, none; a size, a unit.
  await page.getByTestId('messages-fb-and0-on-field').click();
  await page.getByTestId('messages-fb-and0-op-eq').click();
  await expect(page.getByTestId('messages-fb-and0-name')).toBeVisible();
  await expect(page.getByTestId('messages-fb-and0-value')).toBeVisible();
  await page.getByTestId('messages-fb-and0-op-absent').click();
  await expect(page.getByTestId('messages-fb-and0-value')).toHaveCount(0);
  await page.getByTestId('messages-fb-and0-on-message').click();
  await expect(page.getByTestId('messages-fb-and0-unit-KiB')).toBeVisible();
  await page.getByTestId('messages-fb-and0-on-key').click();
  await page.getByTestId('messages-fb-and0-op-null').click();
  await expect(page.getByTestId('messages-fb-and0-value')).toHaveCount(0);
  await page.getByTestId('messages-fb-clear').click();
  await expect(page.getByTestId('messages-fb-none')).toBeVisible();
});

test('a value of the wrong type is refused beside its block, which stops « Lire »', async ({ page }) => {
  await page.goto(OPEN);
  const id = await addBlock(page, 'field', 'gt');
  await page.getByTestId(`${id}-name`).fill('amount');
  await page.getByTestId(`${id}-value`).fill('mille');
  await expect(page.getByTestId(`${id}-fault`)).toContainText('« mille » n’est pas un nombre');
  await expect(page.getByTestId(`${id}-fault`)).toContainText('« égal » ou « contient »');
  await expect(read(page)).toBeDisabled();
  await page.getByTestId(`${id}-value`).fill('600');
  await expect(page.getByTestId(`${id}-fault`)).toHaveCount(0);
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
  const id = await addBlock(page, 'key', 'ne');
  await page.getByTestId(`${id}-value`).fill('k-3');
  await read(page).click();
  await expect(status(page)).toContainText('1 trouvé sur 3 parcourus');
  expect(search(page).get('key')).toBe('k-');
  expect(search(page).get('field')).toBe('status=paid');
  expect(JSON.parse(search(page).get('where')!)).toEqual({ and: [{ on: 'key', op: 'ne', value: 'k-3' }] });

  // Loaded again, the address fills the three blocks, and reads nothing until « Lire ».
  await page.reload();
  await expect(page.getByTestId('messages-key')).toHaveValue('k-');
  await expect(page.getByTestId('messages-field-path')).toHaveValue('status');
  await expect(page.getByTestId('messages-field')).toHaveValue('paid');
  await expect(page.getByTestId('messages-fb-and2-value')).toHaveValue('k-3');
  await expect(page.getByTestId('messages-fb-count')).toContainText('3 blocs sur 8');
  await expect(page.locator('li.message')).toHaveCount(0);
  await read(page).click();
  await expect(status(page)).toContainText('1 trouvé sur 3 parcourus');
});

test('a link that carries `where` fills its blocks, a size is told in its unit, and « Lire » reads', async ({ page }) => {
  const where = JSON.stringify({ and: [{ on: 'message', op: 'size_ge', value: '2048' }, { on: 'key', op: 'eq', value: 'k-2' }] });
  await page.goto(`${OPEN}&where=${encodeURIComponent(where)}`);
  await expect(page.getByTestId('messages-fb-and0-op-size_ge')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('messages-fb-and0-value')).toHaveValue('2');
  await expect(page.getByTestId('messages-fb-and0-unit-KiB')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('messages-fb-and1-op-eq')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.locator('li.message')).toHaveCount(0);
  await read(page).click();
  // 2 Kio is more than any of these messages: nothing is kept.
  await expect(status(page)).toContainText('0 trouvé');
  await page.getByTestId('messages-fb-and0-unit-B').click();
  await page.getByTestId('messages-fb-and0-value').fill('10');
  await read(page).click();
  await expect(status(page)).toContainText('1 trouvé sur 3 parcourus');
  await openReading(page, OPEN);
  await expect(page.locator('li.message')).toHaveCount(3);
});

// The group « OU », the sentence that says the blocks in words, the limits, and the keyboard (step 23).
test('a group « OU » keeps the messages that hold one of its blocks, besides all the « ET »', async ({ page }) => {
  await page.goto(OPEN);
  for (const k of ['k-1', 'k-3']) {
    const id = await addBlock(page, 'key', 'eq', 'or');
    await page.getByTestId(`${id}-value`).fill(k);
  }
  await expect(page.getByTestId('messages-fb-or-head')).toContainText('Et au moins un de ces blocs');
  await expect(page.getByTestId('messages-fb-or-count')).toContainText('2 blocs sur 4');
  await expect(page.getByTestId('messages-fb-plain')).toHaveText('En clair : garde les messages dont la clé est égale à « k-1 » ou dont la clé est égale à « k-3 ».');
  await read(page).click();
  await expect(status(page)).toContainText('2 trouvés sur 3 parcourus');
  expect(JSON.parse(search(page).get('where')!)).toEqual({ or: [{ on: 'key', op: 'eq', value: 'k-1' }, { on: 'key', op: 'eq', value: 'k-3' }] });

  // The « ET » blocks hold as well: only k-3 has an amount over 600.
  const and = await addBlock(page, 'field', 'gt');
  await page.getByTestId(`${and}-name`).fill('amount');
  await page.getByTestId(`${and}-value`).fill('600');
  await expect(page.getByTestId('messages-fb-plain')).toContainText('dont amount est supérieur à 600, et dont la clé est égale à « k-1 » ou');
  await read(page).click();
  await expect(status(page)).toContainText('1 trouvé sur 3 parcourus');

  // Loaded again, the address gives the group back.
  await page.reload();
  await expect(page.getByTestId('messages-fb-or1-value')).toHaveValue('k-3');
  await expect(page.getByTestId('messages-fb-and0-name')).toHaveValue('amount');
});

test('the sentence names a size, a schema, a tombstone, and the limits stop the blocks at 8 and 4', async ({ page }) => {
  await page.goto(OPEN);
  const size = await addBlock(page, 'message', 'size_ge');
  await page.getByTestId(`${size}-value`).fill('16');
  await addBlock(page, 'message', 'tombstone', 'or');
  await addBlock(page, 'message', 'undecodable', 'or');
  await expect(page.getByTestId('messages-fb-plain')).toHaveText('En clair : garde les messages de 16 Kio ou plus, et qui sont des tombstones ou qui sont indécodables.');
  for (let n = 1; n < 8; n++) await page.getByTestId('messages-fb-add').click();
  await expect(page.getByTestId('messages-fb-count')).toContainText('8 blocs sur 8');
  await expect(page.getByTestId('messages-fb-add')).toBeDisabled();
  await page.getByTestId('messages-fb-or-add').click();
  await page.getByTestId('messages-fb-or-add').click();
  await expect(page.getByTestId('messages-fb-or-count')).toContainText('4 blocs sur 4');
  await expect(page.getByTestId('messages-fb-or-add')).toBeDisabled();
  // A condition finer than that is made on the export, and the link says how.
  await page.getByTestId('messages-fb-cold').click();
  await expect(page.getByTestId('messages-fb-cold-note')).toContainText('« Exporter »');
});

test('the up arrow in a field recalls the filters read before, the down arrow comes back, and Ctrl+Enter reads', async ({ page }) => {
  await page.goto(OPEN);
  await filterBlock(page, 'key', 'k-1');
  await page.getByTestId('messages-key').press('Control+Enter');
  await expect(status(page)).toContainText('1 trouvé sur 3 parcourus');
  expect(search(page).get('key')).toBe('k-1');

  await page.goto(OPEN);
  await filterBlock(page, 'value', 'draft');
  await page.getByTestId('messages-value').press('ArrowUp');
  await expect(page.getByTestId('messages-key')).toHaveValue('k-1');
  await expect(page.getByTestId('messages-value')).toHaveCount(0);
  await page.getByTestId('messages-key').press('ArrowDown');
  await expect(page.getByTestId('messages-value')).toHaveValue('draft');
});
