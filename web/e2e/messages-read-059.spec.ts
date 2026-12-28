import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { piece, readSaid } from './messages-say';

// The sentence of Data › Messages and what it brings, on `atelier`, with a topic of its own.
const TOPIC = `read059.${Date.now().toString(36)}`;
const on = (query = '') => `/c/atelier/messages?topic=${TOPIC}${query && `&${query}`}`;

let seeded: Promise<void> | undefined;
async function seed(page: Page) {
  await act(page, { kind: 'topic.create', topic: TOPIC, partitions: 3, replication: 3 });
  for (let n = 1; n <= 6; n++) await act(page, { kind: 'message.produce', topic: TOPIC, partition: n % 3, key: `k-${n}`, value: JSON.stringify({ id: n }) });
}

test.beforeEach(async ({ page }) => {
  await login(page);
  seeded ??= seed(page);
  await seeded;
});

test('opening reads nothing, « Lire » reads the last messages of every partition', async ({ page }) => {
  const reads: string[] = [];
  page.on('request', (r) => /\/api\/.*\/messages\?/.test(r.url()) && reads.push(r.url()));
  await page.goto(on());
  await expect(piece(page, 'what')).toContainText('les 100 derniers');
  await expect(piece(page, 'topic')).toContainText(TOPIC);
  await expect(piece(page, 'partitions')).toContainText('toutes');
  await expect(page.getByTestId('messages-read')).toBeEnabled();
  expect(reads).toHaveLength(0);
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('messages-status')).toContainText('6 messages lus');
  await expect(page.locator('[data-testid^="message-row-"]')).toHaveCount(6);
});

test('an address with a partition and an offset reads by itself, a subset waits for « Lire »', async ({ page }) => {
  await page.goto(on('partition=1&offset=0'));
  await expect(page.getByTestId('messages-status')).toContainText('2 messages lus');
  await readSaid(page, on('partition=0-1'));
  await expect(piece(page, 'partitions')).toContainText('0-1');
  await expect(page.getByTestId('messages-status')).toContainText('4 messages lus');
});

test('no topic: the sentence waits, a card chooses one', async ({ page }) => {
  await page.goto('/c/atelier/messages');
  await expect(piece(page, 'topic')).toContainText('à choisir');
  await expect(page.getByTestId('messages-read')).toBeDisabled();
  await page.getByTestId('messages-pick').getByTestId('messages-topic-search').fill(TOPIC);
  await page.getByTestId(`messages-topic-${TOPIC}`).click();
  await expect(page).toHaveURL(new RegExp(`topic=${TOPIC}`));
  await expect(page.getByTestId('messages-read')).toBeEnabled();
});

test('the views of before leave the address', async ({ page }) => {
  await page.goto(on('view=table'));
  await expect(page).not.toHaveURL(/view=/);
});

test('the tabs: keys, saved readings and the journal; a reading of a subset is saved as such', async ({ page }) => {
  await readSaid(page, on('partition=0-1'));
  await expect(page.getByTestId('messages-status')).toContainText('4 messages lus');
  await page.getByTestId('messages-save-action').click();
  const name = `subset ${TOPIC}`;
  await page.getByTestId('save-name').fill(name);
  await page.getByTestId('save-submit').click();
  await expect(page.getByTestId('messages-saved-done')).toBeVisible();
  await page.getByTestId('messages-mode-saved').click();
  const kept = page.getByTestId('saved-reads').locator('[data-testid^="saved-"]').filter({ hasText: name });
  await expect(kept.getByTestId('saved-line')).toContainText('partitions 0-1');
  await kept.getByTestId('saved-open').click();
  await expect(page).not.toHaveURL(/mode=/);
  await expect(piece(page, 'partitions')).toContainText('0-1');
  await page.getByTestId('messages-mode-keys').click();
  await expect(page.getByTestId('messages-keys')).toBeVisible();
  await expect(page.getByTestId('messages-mode-journal')).toHaveAttribute('href', new RegExp(`show=reads&object=${TOPIC}`));
});

test('the lines stand under the verdict and its figures; a click chooses one, without reading again', async ({ page }) => {
  await page.goto(on());
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('messages-top-verdict')).toContainText('6 messages lus');
  await expect(page.getByTestId('messages-top-keys')).toContainText('6');
  const reads: string[] = [];
  page.on('request', (r) => /\/messages\?/.test(r.url()) && reads.push(r.url()));
  const row = page.getByTestId('message-row-1-0');
  await row.click();
  await expect(row).toHaveAttribute('aria-pressed', 'true');
  await expect(page).toHaveURL(/m=1-0/);
  expect(reads).toHaveLength(0);
});

test('columns or JSON: the choice is in the address and kept, the chosen message unfolds under its line', async ({ page }) => {
  await page.goto(on());
  await page.getByTestId('messages-read').click();
  // Documents of one shape: the columns, until a person says otherwise.
  await expect(page.getByTestId('messages-view-columns')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('message-doc')).toHaveCount(0);
  await page.getByTestId('messages-view-json').click();
  await expect(page).toHaveURL(/view=json/);
  await expect(page.getByTestId('messages-columns')).toHaveCount(0);
  await expect(page.getByTestId('message-line-json')).toHaveCount(6);
  await expect(page.getByTestId('message-doc')).toContainText('"id"');
  const second = page.locator('[data-testid^="message-row-"]').nth(1);
  await second.click();
  await expect(second).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('message-doc')).toBeVisible();
  // Kept for the topic: an address that says no view reads as JSON again.
  await page.goto(on());
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('messages-view-json')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('messages-view-columns').click();
  await expect(page).toHaveURL(/view=columns/);
  await expect(page.getByTestId('message-line-json')).toHaveCount(0);
});

test('documents of no common shape: read as JSON, nothing to look at', async ({ page }) => {
  const topic = `${TOPIC}.varied`;
  await act(page, { kind: 'topic.create', topic, partitions: 1, replication: 3 });
  const docs = [{ login: 'sso' }, { export: 'csv', rows: 3 }, { denied: 'role' }, { refund: 12 }];
  for (const [n, doc] of docs.entries()) await act(page, { kind: 'message.produce', topic, partition: 0, key: `k-${n}`, value: JSON.stringify(doc) });
  await page.goto(`/c/atelier/messages?topic=${topic}`);
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('messages-view-json')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('messages-top-verdict')).toContainText('aucune ne domine');
  await expect(page.getByTestId('messages-top-verdict')).not.toContainText('à regarder');
  await page.getByTestId('messages-view-columns').click();
  await expect(page.getByTestId('messages-list')).not.toContainText('absent');
});

// I4: the boxes before « Lire » are clickable. Nothing is read by a click.
test('a partition box is chosen, then narrows the sentence; a group box is chosen, then starts the sentence at its position', async ({ page }) => {
  const reads: string[] = [];
  page.on('request', (r) => /\/api\/.*\/messages\?/.test(r.url()) && reads.push(r.url()));
  await page.goto(on());
  await page.getByTestId('messages-before-part-1').click();
  await expect(page).toHaveURL(/lu=partition(%3A|:)1/);
  await expect(page.getByTestId('messages-pick-partition')).toContainText('Partition 1');
  await expect(page.getByTestId('messages-pick-partition')).toContainText('Leader : broker');
  await expect(page.getByTestId('messages-before-glass')).toHaveCount(1);
  await page.getByTestId('messages-before-part-1').click();
  await expect(page).toHaveURL(/partition=1/);
  await expect(piece(page, 'partitions')).toContainText('1');
  // Escape lets go of the choice.
  await page.keyboard.press('Escape');
  await expect(page).not.toHaveURL(/lu=/);
  expect(reads).toHaveLength(0);
});
