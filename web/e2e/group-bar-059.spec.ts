import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { groupUrl, openRemoval, readsTwoTopics } from './conso-helpers';

// 0.59: the bar of a group has one deletion, that asks what to delete, and Transfer outside a topic. On `atelier`, the cluster open to actions.
test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the choice of what to delete is read and left with the keyboard', async ({ page }) => {
  await page.goto(groupUrl('atelier', 'analytics', 'members'));
  const button = page.getByTestId('group-action-remove');
  const menu = page.getByRole('menu');
  const lines = menu.getByRole('menuitem');
  await button.focus();
  await page.keyboard.press('Enter');
  await expect(menu).toBeVisible();
  await expect(lines).toHaveCount(3);
  await expect(lines.nth(0)).toBeFocused();
  for (const i of [1, 2, 0]) {
    await page.keyboard.press('ArrowDown');
    await expect(lines.nth(i)).toBeFocused();
  }
  await page.keyboard.press('ArrowUp');
  await expect(lines.nth(2)).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(menu).toHaveCount(0);
  await expect(button).toBeFocused();
  await expect(button).toHaveAttribute('aria-expanded', 'false');
});

test('a click elsewhere shuts the choice, and a line chosen opens its form', async ({ page }) => {
  await page.goto(groupUrl('atelier', 'analytics', 'members'));
  const menu = page.getByRole('menu');
  await openRemoval(page);
  await page.locator('h1').click();
  await expect(menu).toHaveCount(0);
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await openRemoval(page);
  await page.getByTestId('group-action-delete').click();
  await expect(page.getByTestId('action-panel')).toBeVisible();
  await expect(menu).toHaveCount(0);
});

test('Transfer, for a group that reads several topics, asks for the topic first', async ({ page }) => {
  await readsTwoTopics(page, 'atelier', 'analytics');
  await page.goto(groupUrl('atelier', 'analytics', 'members'));
  await page.getByTestId('group-action-transfer').click();
  await expect(page.getByTestId('transfer-topic')).toBeVisible();
  const see = page.getByTestId('action-preview-button');
  await expect(see).toBeDisabled();
  await page.getByTestId('transfer-target-filter').fill('billing');
  await page.getByTestId('transfer-target-billing').click();
  await expect(page.getByTestId('transfer-target-picked')).toHaveText('billing');
  await expect(see).toBeDisabled();
  await page.getByTestId('transfer-topic-orders').click();
  await expect(see).toBeEnabled();
});
