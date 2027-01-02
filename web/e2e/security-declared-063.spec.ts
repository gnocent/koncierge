import { test, expect, type Page } from '@playwright/test';
import { login, putLang } from './helpers';

// Security, 0.63: what the brokers hide, declared by a super administrator. `schemas59` plays a cluster of the video, whose brokers say neither
// super.users nor the default of a resource without ACL. Declared, both are said with who and when, and never as read; taken back, they are
// unknown again. Nothing goes to Kafka. The specs of the schemas read nothing of it, and the last test leaves the cluster as it was.
test.describe.configure({ mode: 'serial' });

const SHEET = '/c/schemas59/security?open=settings';
type Settings = { super_users?: string[]; super_users_known: boolean; allow_everyone_if_no_acl?: boolean; declared?: { by: string; super_users?: boolean; allow_everyone?: boolean } };
const settings = async (page: Page): Promise<Settings> => (await (await page.request.get('/api/v1/clusters/schemas59/security')).json()).settings;

async function open(page: Page, user: string) {
  await login(page, user);
  await page.goto(SHEET);
  await expect(page.getByTestId('security-settings-sheet')).toBeVisible();
}

async function write(page: Page, name: string) {
  await page.getByTestId('security-declared-input').fill(name);
  await page.getByTestId('security-declared-input').press('Enter');
}

test('what is hidden is declared from the sheet, and each screen says that it was not read', async ({ page }) => {
  await open(page, 'supa');
  expect((await settings(page)).super_users_known).toBe(false);
  await expect(page.getByTestId('security-supers-unknown')).toBeVisible();
  await expect(page.getByTestId('security-sheet-supers-unknown')).toBeVisible();
  await page.getByTestId('security-declared-open').click();
  const names = page.getByTestId('security-declared-names').locator('li');
  await expect(names).toHaveCount(0);

  // What super.users would not take is refused on the spot, the name written stays to be corrected.
  for (const wrong of ['admin', 'User:*', 'User:a;User:b']) {
    await write(page, wrong);
    await expect(page.getByTestId('security-declared-error')).toBeVisible();
    await expect(page.getByTestId('security-declared-input')).toHaveValue(wrong);
    await expect(names).toHaveCount(0);
  }
  await write(page, 'User:admin');
  await expect(page.getByTestId('security-declared-error')).toHaveCount(0);
  await write(page, 'User:intrus');
  await expect(names).toHaveCount(2);
  await names.last().getByTestId('security-declared-remove').click();
  await expect(names).toHaveCount(1);
  // The name being written goes with the rest.
  await page.getByTestId('security-declared-input').fill('User:koncierge');
  await page.getByTestId('security-declared-allow-closed').click();
  await page.screenshot({ path: 'test-results/declared/declared-form.png' });
  await page.getByTestId('security-declared-save').click();

  await expect(page.getByTestId('security-declared-form')).toHaveCount(0);
  await expect(page.getByTestId('security-declared-by')).toContainText('supa');
  await expect(page.getByTestId('security-sheet-supers')).toContainText('koncierge');
  await expect(page.getByTestId('security-supers')).toContainText('2 super.users');
  await expect(page.getByTestId('security-supers')).toContainText(/déclaré/i);
  await expect(page.getByTestId('security-supers-unknown')).toHaveCount(0);
  const now = await settings(page);
  expect(now.super_users).toEqual(['User:admin', 'User:koncierge']);
  expect(now.allow_everyone_if_no_acl).toBe(false);
  expect(now.declared).toMatchObject({ by: 'supa', super_users: true, allow_everyone: true });
  await page.screenshot({ path: 'test-results/declared/declared-said.png' });
});

test('one who is no super administrator reads the declaration and is offered nothing', async ({ page }) => {
  await open(page, 'admin');
  await expect(page.getByTestId('security-declared-by')).toContainText('supa');
  await expect(page.getByTestId('security-declared-open')).toHaveCount(0);
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const refused = await page.request.put('/api/v1/clusters/schemas59/security/declared', { data: { super_users: ['User:mallory'] }, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
  // As the settings: the route is not there for whoever is no super administrator.
  expect(refused.status()).toBe(404);
  expect((await settings(page)).super_users).toEqual(['User:admin', 'User:koncierge']);
});

for (const lang of ['fr', 'en'] as const) {
  for (const width of [1280, 1920]) {
    test(`nothing sticks out of the sheet, ${lang}, ${width} px`, async ({ page }) => {
      await login(page, 'supb');
      await putLang(page, lang);
      await page.setViewportSize({ width, height: 1000 });
      await page.goto(SHEET);
      const sheet = page.getByTestId('security-settings-sheet');
      await expect(sheet.getByTestId('security-declared-by')).toBeVisible();
      await page.screenshot({ path: `test-results/declared/declared-${lang}-${width}.png` });
      await page.getByTestId('security-declared-open').click();
      await expect(page.getByTestId('security-declared-form')).toBeVisible();
      expect(await sheet.evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1);
      await page.screenshot({ path: `test-results/declared/declared-form-${lang}-${width}.png` });
      if (lang === 'en') await putLang(page, 'fr');
    });
  }
}

test('taken back, both are unknown again', async ({ page }) => {
  await open(page, 'supa');
  await page.getByTestId('security-declared-open').click();
  const names = page.getByTestId('security-declared-names').locator('li');
  await expect(names).toHaveCount(2);
  await names.first().getByTestId('security-declared-remove').click();
  await names.first().getByTestId('security-declared-remove').click();
  await page.getByTestId('security-declared-allow-unsaid').click();
  await page.getByTestId('security-declared-save').click();
  await expect(page.getByTestId('security-declared-by')).toHaveCount(0);
  await expect(page.getByTestId('security-supers-unknown')).toBeVisible();
  const now = await settings(page);
  expect(now.declared).toBeUndefined();
  expect(now.super_users_known).toBe(false);
  expect(now.allow_everyone_if_no_acl).toBeUndefined();
});
