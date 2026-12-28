import { test, expect } from '@playwright/test';
import { login } from './helpers';

// « About »: the version of the menu is that of the session, the window says it and leads to the published versions, and nothing is asked of a third party.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const open = async (page: import('@playwright/test').Page) => {
  await page.getByLabel(/^(Compte|Account)$/).first().click();
  await page.getByTestId('menu-about').click();
};

test('the version of the menu is that of the session; the window opens, says it and leads to the releases; Escape closes it and gives the focus back', async ({ page }) => {
  const info = await (await page.request.get('/api/v1/session')).json();
  await page.getByLabel(/^(Compte|Account)$/).first().click();
  const entry = page.getByTestId('menu-about');
  await expect(entry).toContainText(info.version);
  await entry.click();
  const dialog = page.getByRole('dialog', { name: 'À propos' });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByTestId('about-version')).toContainText(info.version.replace(/^v/, ''));
  await expect(dialog.getByRole('button', { name: 'Fermer' })).toBeFocused();
  const releases = dialog.getByTestId('about-releases');
  await expect(releases).toHaveAttribute('href', 'https://github.com/gnocent/koncierge/releases');
  await expect(releases).toHaveAttribute('target', '_blank');
  await expect(releases).toHaveAttribute('rel', /noopener/);
  await expect(dialog.getByRole('link', { name: /Documentation/ })).toHaveAttribute('href', /docs\/fr$/);
  await expect(dialog.getByRole('link', { name: /koncierge\.dev/ })).toHaveAttribute('href', 'https://koncierge.dev/fr/');
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await expect(page.getByLabel('Compte').first()).toBeFocused();
});

test('in English, the window and its links follow the language', async ({ page }) => {
  // The choice of a language stays in the account: this one is not saved, the tests that follow read French.
  await page.route('**/api/v1/me/prefs', (route) => (route.request().method() === 'PUT' ? route.fulfill({ status: 204 }) : route.fallback()));
  await page.getByLabel(/^(Compte|Account)$/).first().click();
  // The menu stays open on the choice of a language.
  await page.getByRole('button', { name: 'English' }).click();
  await page.getByTestId('menu-about').click();
  const dialog = page.getByRole('dialog', { name: 'About' });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('link', { name: /Documentation/ })).toHaveAttribute('href', /docs\/en$/);
  await expect(dialog.getByRole('link', { name: /koncierge\.dev/ })).toHaveAttribute('href', 'https://koncierge.dev/en/');
  await dialog.getByRole('button', { name: 'Close' }).click();
  await expect(dialog).toBeHidden();
});

test('at 390 px nothing overflows, and the window asks nothing of GitHub', async ({ page }) => {
  const foreign: string[] = [];
  page.on('request', (r) => {
    if (!r.url().startsWith('http://127.0.0.1') && !r.url().startsWith('http://localhost') && !r.url().startsWith('data:')) foreign.push(r.url());
  });
  await page.setViewportSize({ width: 390, height: 800 });
  await open(page);
  const dialog = page.getByTestId('about-dialog');
  await expect(dialog).toBeVisible();
  const box = (await dialog.boundingBox())!;
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(390);
  expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);
  expect(foreign).toEqual([]);
});
