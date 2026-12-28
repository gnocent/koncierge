import { test, expect, type Page } from '@playwright/test';
import { login, password } from './helpers';

// The guided tour (0.60 e7): the card that offers it once, then six steps on the end to end drawing of the Flow, the clicks done for
// the person, and the address cleaned at the end. The account state is made up here (the session answer is rewritten and the saving of
// the preferences is caught), because the real account never goes back to "not seen" and the suite shares it.
const bubble = (page: Page) => page.getByTestId('aide-bulle');
const card = (page: Page) => page.getByTestId('visite-carte');
const CHOSEN = /[?&]lu=(topic|family)(%3A|:)/;
const ZOOM = /[?&](family|topic|group|group_family|broker|member)=/;

/** The account that signs in: a new one has no preference at all in the answers of the session and of the sign-in; one that was only
 * offered the tour says that and nothing else (it chose neither a language nor a theme). */
async function account(page: Page, compte: { seen: boolean }) {
  const saved: Record<string, unknown>[] = [];
  for (const path of ['session', 'login'])
    await page.route(`**/api/v1/${path}`, async (route) => {
      const r = await route.fetch();
      if (!r.ok()) return route.fulfill({ response: r });
      const j = await r.json();
      delete j.prefs;
      if (compte.seen) j.prefs = { tour_seen: true };
      await route.fulfill({ response: r, json: j });
    });
  await page.route('**/api/v1/me/prefs', (route) => {
    if (route.request().method() !== 'PUT') return route.continue();
    saved.push(route.request().postDataJSON());
    return route.fulfill({ status: 204 });
  });
  return saved;
}

async function fresh(page: Page, compte: { seen: boolean } = { seen: false }) {
  const saved = await account(page, compte);
  await login(page, 'admin', { tour: false });
  return saved;
}

const start = async (page: Page) => {
  await expect(card(page)).toBeVisible({ timeout: 15_000 });
  await page.getByTestId('visite-commencer').click();
  await expect(page).toHaveURL(/\/c\/[^/]+\/flow\?view=path/);
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'menus', { timeout: 30_000 });
};
const next = (page: Page) => page.getByTestId('aide-suivant').click();

test('the card offers the tour, Start walks the six steps and leaves the address clean', async ({ page }) => {
  const saved = await fresh(page);
  await start(page);
  await expect(card(page)).toBeHidden();
  await next(page);
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'dessin');
  await next(page);
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'ecrit');
  await expect(page).not.toHaveURL(CHOSEN);
  await next(page); // the click is done for the person
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'colonne');
  await expect(page).toHaveURL(CHOSEN);
  await next(page);
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'ecrit');
  await expect(page.getByTestId('aide-titre')).toHaveText('Le second clic');
  await expect(page).not.toHaveURL(ZOOM);
  await next(page); // the second click
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'filtre');
  await expect(page).toHaveURL(ZOOM);
  await next(page);
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'date');
  await expect(page.getByTestId('aide-suivant')).toHaveText('Terminer');
  await next(page);
  await expect(bubble(page)).toBeHidden();
  await expect(page).not.toHaveURL(CHOSEN);
  await expect(page).not.toHaveURL(ZOOM);
  expect(await page.evaluate(() => localStorage.getItem('koncierge.tour'))).toBe('seen');
  expect(saved.some((b) => b.tour_seen === true)).toBe(true);
  await page.reload();
  await page.waitForTimeout(2500);
  await expect(card(page)).toBeHidden();
});

test('the person does what the tour says: a click on the topic, then on the same topic again', async ({ page }) => {
  await fresh(page);
  await start(page);
  await next(page);
  await next(page);
  await expect(page.getByTestId('aide-titre')).toHaveText('Tout se clique');
  const click = async () => {
    const lit = page.getByTestId('aide-voile').locator('rect.cadre');
    let b = await lit.boundingBox();
    // The zone is measured again while the drawing settles: the click waits for it to stay.
    await expect.poll(async () => { const a = b; b = await lit.boundingBox(); return JSON.stringify(a) === JSON.stringify(b); }, { intervals: [400] }).toBe(true);
    await page.mouse.click(b!.x + b!.width / 2, b!.y + b!.height / 2);
  };
  await click();
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'colonne');
  await expect(page).toHaveURL(CHOSEN);
  await next(page);
  await expect(page.getByTestId('aide-titre')).toHaveText('Le second clic');
  await click();
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'filtre');
  await expect(page).toHaveURL(ZOOM);
});

test('Previous undoes what the later steps did, and Escape leaves the address clean', async ({ page }) => {
  await fresh(page);
  await start(page);
  for (let i = 0; i < 5; i++) await next(page);
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'filtre');
  await expect(page).toHaveURL(ZOOM);
  await page.getByTestId('aide-precedent').click();
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'ecrit');
  await expect(page).not.toHaveURL(ZOOM);
  await expect(page).toHaveURL(CHOSEN);
  await page.getByTestId('aide-precedent').click();
  await page.getByTestId('aide-precedent').click();
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'ecrit');
  await expect(page).not.toHaveURL(CHOSEN);
  await next(page);
  await expect(page).toHaveURL(CHOSEN);
  await page.keyboard.press('Escape');
  await expect(bubble(page)).toBeHidden();
  await expect(page).not.toHaveURL(CHOSEN);
});

test('Later keeps the tour in the menu of the account and says so', async ({ page }) => {
  const saved = await fresh(page);
  await expect(card(page)).toBeVisible({ timeout: 15_000 });
  await page.getByTestId('visite-plus-tard').click();
  await expect(card(page)).toContainText('Visite guidée');
  await expect(card(page)).toBeHidden({ timeout: 10_000 });
  expect(saved.some((b) => b.tour_seen === true)).toBe(true);
  await page.locator('header details.user > summary').click();
  await page.getByTestId('menu-visite').click();
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'menus', { timeout: 30_000 });
});

test('the account that says "seen" is not offered the tour', async ({ page }) => {
  await fresh(page, { seen: true });
  await page.reload();
  await expect(page.locator('header details.user > summary')).toBeVisible({ timeout: 15_000 }); // the application is there, in a language
  await page.waitForTimeout(3000);
  await expect(card(page)).toBeHidden();
});

test('390 px: the card is as wide as the window and does not take the focus', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 800 });
  await fresh(page);
  await expect(card(page)).toBeVisible({ timeout: 15_000 });
  const b = (await card(page).boundingBox())!;
  expect(Math.round(b.width)).toBeGreaterThanOrEqual(390 - 24);
  expect(b.x).toBeGreaterThanOrEqual(0);
  expect(b.x + b.width).toBeLessThanOrEqual(390);
  await expect(page.getByTestId('visite-commencer')).not.toBeFocused();
});

// The tour leaves the history as it found it (written, not run): started from an address with a choice, one Back after the tour
// goes there, topic included; the clicks of the tour add no entry.
const fromMenu = async (page: Page) => {
  await page.locator('header details.user > summary').click();
  await page.getByTestId('menu-visite').click();
};

test('the tour does not damage the address it started from and leaves one entry in the history', async ({ page }) => {
  await fresh(page);
  await page.goto('/c/demo/messages?topic=orders');
  const before = await page.evaluate(() => history.length);
  await fromMenu(page);
  await expect(page).toHaveURL(/\/flow\?view=path/);
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'menus', { timeout: 30_000 });
  for (let i = 0; i < 5; i++) await next(page);
  await expect(page).toHaveURL(ZOOM);
  await page.keyboard.press('Escape');
  await expect(bubble(page)).toBeHidden();
  // The flow screen, the choice and the zoom added one entry in all.
  expect(await page.evaluate(() => history.length)).toBe(before + 1);
  await page.goBack();
  await expect(page).toHaveURL(/\/messages\?topic=orders/);
});

test('a cluster drawn by family: the tour clicks a family, twice, with its own words', async ({ page }) => {
  await fresh(page);
  await page.goto('/c/large/flow?view=path'); // more topics than the drawing names one by one: it is made by family
  await fromMenu(page);
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'menus', { timeout: 30_000 });
  await next(page);
  await next(page);
  await expect(bubble(page)).toContainText('famille');
  await next(page);
  await expect(page).toHaveURL(/[?&]lu=family(%3A|:)/);
  await next(page);
  await expect(bubble(page)).toContainText('même famille');
  await next(page);
  await expect(page).toHaveURL(/[?&]family=/);
});

test('the card offered to an account is not that of the next one', async ({ page }) => {
  const compte = { seen: false };
  await fresh(page, compte);
  await expect(card(page)).toBeVisible({ timeout: 15_000 });
  compte.seen = true;
  await page.locator('header details.user > summary').click();
  await page.getByRole('button', { name: 'Se déconnecter' }).click();
  await expect(page.getByRole('heading', { name: 'Connexion' })).toBeVisible();
  await expect(card(page)).toHaveCount(0);
  await page.getByLabel('Utilisateur').fill('admin');
  await page.getByLabel('Mot de passe').fill(password);
  await page.getByRole('button', { name: 'Se connecter' }).click();
  await expect(page.locator('header details.user > summary')).toBeVisible();
  await page.waitForTimeout(3000);
  await expect(card(page)).toHaveCount(0);
});

test.describe('an English browser, an account that never chose a language', () => {
  test.use({ locale: 'en-GB' });
  test('the card and the tour speak English, and the application is there after a reload', async ({ page }) => {
    const compte = { seen: false };
    await account(page, compte);
    await page.goto('/');
    await page.getByLabel('User').fill('admin');
    await page.getByLabel('Password').fill(password);
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expect(card(page)).toContainText('Discover Koncierge', { timeout: 15_000 });
    await page.getByTestId('visite-commencer').click();
    await expect(bubble(page)).toContainText('The menus', { timeout: 30_000 });
    compte.seen = true;
    await page.reload();
    await expect(page.locator('header details.user > summary')).toBeVisible({ timeout: 15_000 });
    await expect(page.locator('html')).toHaveAttribute('lang', 'en');
  });
});

test('a cluster with nothing measured: the tour says so at once, and is still to be seen', async ({ page }) => {
  const saved = await fresh(page);
  await page.route('**/api/v1/clusters', async (route) => {
    const r = await route.fetch();
    const j = await r.json();
    for (const c of j.items ?? []) delete c.read_at;
    await route.fulfill({ response: r, json: j });
  });
  await page.reload();
  await fromMenu(page);
  await expect(page.getByTestId('visite-vide')).toBeVisible({ timeout: 1500 });
  expect(saved.some((b) => b.tour_seen === true)).toBe(false);
  expect(await page.evaluate(() => localStorage.getItem('koncierge.tour'))).toBeNull();
});

test('0.60 k7: leaving the Flow during the tour (Back) ends it', async ({ page }) => {
  await fresh(page);
  await page.goto('/c/demo/journal');
  await fromMenu(page);
  await expect(bubble(page)).toHaveAttribute('data-ancre', 'menus', { timeout: 30_000 });
  for (let i = 0; i < 3; i++) await next(page);
  await page.goBack();
  await expect(page).toHaveURL(/\/journal/);
  await expect(bubble(page)).toHaveCount(0);
  await expect(page.getByTestId('aide-voile')).toHaveCount(0);
  await page.waitForTimeout(800);
  await expect(page).toHaveURL(/\/journal$/);
});
