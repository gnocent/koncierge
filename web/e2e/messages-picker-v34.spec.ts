import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { openPiece } from './messages-ask';
import { piece } from './messages-say';

// The choice of the topic of Données › Messages (v34, A4, M3): blocks always shown, suggestions from the first letter,
// keyboard and « Lire », the families, the empty state, the topic in the address and « changer ». `atelier` is the simulator.
test.beforeEach(async ({ page }) => {
  await login(page);
});

const panel = (page: import('@playwright/test').Page) => page.getByTestId('messages-topic-panel');

test('the blocks stay while a letter is typed, and the suggestions come under them with their family and rate', async ({ page }) => {
  await page.goto('/c/atelier/messages');
  await expect(page.getByTestId('messages-topic-search')).toHaveAttribute('placeholder', 'Nom de topic, dès la première lettre…');
  await expect(panel(page)).toBeVisible();
  await expect(page.getByTestId('messages-pick')).toBeVisible();
  await page.getByTestId('messages-topic-search').fill('click');
  const one = page.getByTestId('messages-topic-clickstream');
  await expect(one).toBeVisible();
  await expect(one).toContainText('msg/s');
  await expect(panel(page)).toBeVisible();
  await expect(panel(page)).toContainText('↑ ↓ pour choisir · Entrée pour prendre le topic');
});

test('Lire is shut without a suggestion; the keys choose and open, and the topic is in the address', async ({ page }) => {
  await page.goto('/c/atelier/messages');
  await expect(page.getByTestId('messages-read')).toBeDisabled();
  await page.getByTestId('messages-topic-search').fill('click');
  await expect(page.getByTestId('messages-topic-clickstream')).toBeVisible();
  await page.getByTestId('messages-topic-search').press('Enter');
  await expect(page).toHaveURL(/topic=click/);
  await expect(page.getByTestId('messages-pick')).toHaveCount(0);
  await expect(page.getByTestId('messages-read')).toBeEnabled();

  await page.goto('/c/atelier/messages');
  await page.getByTestId('messages-topic-search').fill('orders');
  await page.getByTestId('messages-topic-orders').click();
  await expect(page).toHaveURL(/topic=orders/);
});

test('the arrows move the choice from the first suggestion to another one, and Enter reads that one', async ({ page }) => {
  // `small` has two topics that contain « events »: hot-events and legacy-events (the order of the answer is not assumed).
  await page.goto('/c/atelier/messages');
  const field = page.getByTestId('messages-topic-search');
  await field.fill('events');
  const options = page.getByTestId('messages-topic-found').getByRole('option');
  await expect(options).toHaveCount(2);
  await expect(field).toHaveAttribute('role', 'combobox');
  const first = options.nth(0);
  const second = options.nth(1);
  await expect(first).toHaveAttribute('aria-selected', 'true');
  await field.press('ArrowDown');
  await expect(second).toHaveAttribute('aria-selected', 'true');
  await expect(first).toHaveAttribute('aria-selected', 'false');
  await expect(field).toHaveAttribute('aria-activedescendant', (await second.getAttribute('id')) ?? '');
  const name = ((await second.getAttribute('data-testid')) ?? '').replace('messages-topic-', '');
  expect(['hot-events', 'legacy-events']).toContain(name);
  await field.press('Enter');
  await expect(page).toHaveURL(new RegExp(`[?&]topic=${name}(&|$)`));
});

test('Escape empties the field; a search with no result says so, and offers to clear it', async ({ page }) => {
  await page.goto('/c/atelier/messages');
  const field = page.getByTestId('messages-topic-search');
  await field.fill('zzq-nothing');
  await expect(page.getByTestId('messages-topic-none')).toContainText('Aucun topic ne contient « zzq-nothing »');
  await expect(page.getByTestId('messages-topic-none-family')).toHaveCount(0);
  await page.getByTestId('messages-topic-clear').click();
  await expect(field).toHaveValue('');
  await expect(page.getByTestId('messages-topic-none')).toHaveCount(0);
  await field.fill('click');
  await expect(page.getByTestId('messages-topic-found')).toBeVisible();
  await field.press('Escape');
  await expect(field).toHaveValue('');
});

test('a family filters the suggestions, its token removes the filter', async ({ page }) => {
  // `dense` has more topics than fit as cards: its choice, in the sentence, draws the families.
  await page.goto('/c/dense/messages');
  await openPiece(page, 'topic');
  const families = page.locator('[data-testid^="messages-topic-family-"]:not([data-testid$="-drop"])');
  await expect(families.first()).toBeVisible({ timeout: 15_000 });
  const first = families.first();
  const name = ((await first.getAttribute('data-testid')) ?? '').replace('messages-topic-family-', '');
  await first.click();
  await expect(page.getByTestId('messages-topic-family-drop')).toBeVisible();
  await expect(page.getByTestId('messages-topic-found').locator('.sug .token').first()).toHaveText(name);
  await page.getByTestId('messages-topic-family-drop').click();
  await expect(page.getByTestId('messages-topic-found')).toHaveCount(0);
});

test('a topic chosen leaves one line and « changer » brings the choice back', async ({ page }) => {
  await page.goto('/c/atelier/messages');
  await page.getByTestId('messages-topic-search').fill('orders');
  await page.getByTestId('messages-topic-orders').click();
  await expect(page).toHaveURL(/topic=orders/);
  await expect(piece(page, 'topic')).toContainText('orders');
  await expect(panel(page)).toHaveCount(0);
  await openPiece(page, 'topic');
  await expect(panel(page)).toBeVisible();
  await expect(page).toHaveURL(/topic=orders/);
});

test('a recent topic with no exact line (deleted, or hidden among others) keeps its name', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('koncierge.messages.recent.atelier', JSON.stringify(['ghost.topic.gone'])));
  await page.goto('/c/atelier/messages');
  // Those read lately stand in the column, by their name alone: no figure is said of them.
  const block = page.getByTestId('messages-topic-recent-ghost.topic.gone');
  await expect(block).toBeVisible();
  await expect(block).toHaveText('ghost.topic.gone');
});
