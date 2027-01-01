import { test, expect } from '@playwright/test';
import { login } from './helpers';

// A mark that French sets apart (: ; ? ! ») keeps its space with the word before it, so that a line never starts with it; English has no such space.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const theme = (page: import('@playwright/test').Page) => page.locator('header.ln1').getByRole('button', { name: /^(Thème|Theme)\s?:/ }).first();

test('in French a line never starts with a mark: the space before it does not break; in English there is none', async ({ page }) => {
  // The choice of a language is not saved: the tests that follow read French.
  await page.route('**/api/v1/me/prefs', (route) => (route.request().method() === 'PUT' ? route.fulfill({ status: 204 }) : route.fallback()));
  const account = page.getByLabel(/^(Compte|Account)$/).first();
  const reveal = async () => {
    if (!(await theme(page).isVisible())) await account.click();
    await theme(page).waitFor({ state: 'visible' });
  };
  await reveal();
  const fr = (await theme(page).textContent()) ?? '';
  expect(fr).toContain('Thème\u00a0:');
  await page.getByRole('button', { name: 'English' }).click();
  await reveal();
  const en = (await theme(page).textContent()) ?? '';
  expect(en).toContain('Theme:');
  expect(en).not.toContain('\u00a0');
});
