import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The assistant explains by lighting the screen (0.60 e10). fake-llm.mjs answers « explique cet écran » with explain_screen, then
// open_screen on the Flow with three steps (the first without a sentence, the second on one object, the third with its own sentence).
const PATH = '/c/demo/flow?view=path';
const numero = (page: Page) => page.getByTestId('aide-numero');

async function ask(page: Page, text = 'Explique cet écran') {
  await page.getByTestId('assistant-toggle').click();
  await page.getByTestId('assistant-input').fill(text);
  await page.getByTestId('assistant-input').press('Enter');
}

test.beforeEach(async ({ page }) => {
  await page.setViewportSize({ width: 1500, height: 950 });
  await login(page, 'lecteur');
  await page.goto(PATH);
  await expect(page.getByTestId('flow-path')).toBeVisible({ timeout: 30_000 });
});

test('the answer opens the screen and lights the first zone with a number; the guide lists the steps shown', async ({ page }) => {
  await ask(page);
  await expect(numero(page)).toHaveText('1', { timeout: 30_000 });
  await expect(page.getByTestId('aide-voile')).toBeVisible();
  await expect(page.getByTestId('aide-bulle')).toHaveCount(0);
  const guide = page.getByTestId('assistant-guide');
  await expect(guide.getByTestId('assistant-guide-etape')).toHaveCount(1);
  await page.getByTestId('assistant-guide-suivant').click();
  await expect(numero(page)).toHaveText('2');
  await expect(guide.getByTestId('assistant-guide-etape')).toHaveCount(2);
  await expect(guide.getByTestId('assistant-guide-etape').nth(1)).toContainText('Orders reçoit');
  await expect(guide.getByTestId('assistant-guide-etape').nth(1)).toHaveAttribute('aria-current', 'step');
  // A click on a line goes back to its zone.
  await guide.getByTestId('assistant-guide-etape').first().click();
  await expect(numero(page)).toHaveText('1');
  // To the last: Next gives way to Replay (the button is the same place).
  await page.getByTestId('assistant-guide-suivant').click();
  await page.getByTestId('assistant-guide-suivant').click();
  await expect(numero(page)).toHaveText('3');
  await expect(page.getByTestId('assistant-guide-suivant')).toHaveCount(0);
  // Next gives way to Done, which ends the veil; the guide then offers Replay.
  await page.getByTestId('assistant-guide-terminer').click();
  await expect(page.getByTestId('aide-voile')).toHaveCount(0);
  await page.getByTestId('assistant-guide-montrer').click();
  await expect(numero(page)).toHaveText('1');
});

test('0.60 r1: after the last zone a link of the screen can be clicked (Done, or any click on the veil that touches nothing under it)', async ({ page }) => {
  await ask(page);
  await expect(numero(page)).toHaveText('1', { timeout: 30_000 });
  await page.getByTestId('assistant-guide-suivant').click();
  await page.getByTestId('assistant-guide-suivant').click();
  await expect(numero(page)).toHaveText('3');
  const url = page.url();
  await page.getByTestId('aide-voile').locator('xpath=following-sibling::div[contains(@class,"capte")]').click({ position: { x: 5, y: 5 } });
  await expect(page.getByTestId('aide-voile')).toHaveCount(0);
  expect(page.url()).toBe(url);
  await expect(page.getByTestId('assistant-guide-montrer')).toHaveText(/Revoir|Replay/);
  await page.getByTestId('assistant-guide-montrer').click();
  await page.getByTestId('assistant-guide-suivant').click();
  await page.getByTestId('assistant-guide-suivant').click();
  await page.getByTestId('assistant-guide-terminer').click();
  await expect(page.getByTestId('aide-voile')).toHaveCount(0);
  await page.getByRole('navigation', { name: 'Domaines' }).getByRole('link', { name: 'Données' }).click();
  await expect(page).toHaveURL(/tab=topics/);
});

test('Escape ends the veil and keeps the panel; writing a question ends it too; Show lights the zones again', async ({ page }) => {
  await ask(page);
  await expect(numero(page)).toBeVisible({ timeout: 30_000 });
  await page.keyboard.press('Escape');
  await expect(page.getByTestId('aide-voile')).toHaveCount(0);
  await expect(page.getByTestId('assistant-panel')).toBeVisible();
  await expect(page.getByTestId('assistant-guide')).toBeVisible();
  await page.getByTestId('assistant-guide-montrer').click();
  await expect(numero(page)).toHaveText('1');
  await page.getByTestId('assistant-input').fill('a');
  await expect(page.getByTestId('aide-voile')).toHaveCount(0);
  // Another screen: the guide offers Show, which brings the person back.
  await page.getByTestId('assistant-input').fill('');
  await page.goto('/c/demo/topics');
  await page.getByTestId('assistant-guide-montrer').click();
  await expect(page).toHaveURL(/\/flow/);
  await expect(numero(page)).toHaveText('1');
});

test('under 800 px the zone is told in the ordinary bubble, with the sentence of the assistant', async ({ page }) => {
  await ask(page);
  await expect(numero(page)).toBeVisible({ timeout: 30_000 });
  await page.setViewportSize({ width: 390, height: 900 });
  await page.getByTestId('assistant-guide-suivant').click({ force: true }).catch(() => {});
  await expect(page.getByTestId('aide-bulle')).toBeVisible();
  await expect(numero(page)).toHaveCount(0);
});

test('Ask the assistant, in the bubble of the button: the veil ends, the panel opens and the question carries the title of the zone', async ({ page }) => {
  await page.goto(`${PATH}&hl=resume`);
  await expect(page.getByTestId('aide-bulle')).toBeVisible();
  const titre = (await page.getByTestId('aide-titre').textContent())!.trim();
  // The answer waits for the end of the veil to be seen: it lights the screen again, and may come within a third of a second.
  let release: () => void = () => undefined;
  const gate = new Promise<void>((r) => (release = r));
  await page.route('**/assistant/chat', async (route) => {
    await gate;
    await route.continue();
  });
  await page.getByTestId('aide-demander').click();
  await expect(page.getByTestId('aide-voile')).toHaveCount(0);
  await expect(page.getByTestId('assistant-panel')).toBeVisible();
  await expect(page.getByTestId('assistant-user').last()).toContainText(titre);
  release();
  // The answer lights the screen again, from the assistant.
  await expect(numero(page)).toHaveText('1', { timeout: 30_000 });
});

test('0.60 k2: folding the panel ends the veil; Back from the screen ends it too, and the guide offers Show', async ({ page }) => {
  await ask(page);
  await expect(numero(page)).toBeVisible({ timeout: 30_000 });
  await page.getByTestId('side-assistant-title').click();
  await expect(page.getByTestId('aide-voile')).toHaveCount(0);
  await page.getByTestId('side-assistant-title').click();
  await page.getByTestId('assistant-guide-montrer').click();
  await expect(numero(page)).toHaveText('1');
  await page.goBack();
  await expect(page.getByTestId('aide-voile')).toHaveCount(0);
});

test('0.60 k2: a guide whose screen differs only by its tab opens that screen once, then lights its first zone', async ({ page }) => {
  await page.goto('/c/demo/topics');
  const avant = await page.evaluate(() => history.length);
  await ask(page);
  await expect(numero(page)).toHaveText('1', { timeout: 30_000 });
  await expect(page).toHaveURL(/\/flow/);
  expect(await page.evaluate(() => history.length)).toBe(avant + 1);
});

test('0.60 k7: a guide opens its link when the address differs, and keeps what the person had chosen', async ({ page }) => {
  // The table of the same view: the guide speaks of the drawing.
  await page.goto(`${PATH}&lu=topic:orders&as=table`);
  await expect(page.getByTestId('aide-bouton')).toBeVisible({ timeout: 30_000 });
  await ask(page);
  await expect(numero(page)).toHaveText('1', { timeout: 30_000 });
  await expect(page).not.toHaveURL(/[?&]as=table/);
  await expect(page).toHaveURL(/[?&]lu=topic(%3A|:)orders/);
});

test('0.60 k7: « New conversation » ends the veil and the guide', async ({ page }) => {
  await ask(page);
  await expect(numero(page)).toBeVisible({ timeout: 30_000 });
  await page.getByTestId('assistant-new').click();
  await expect(page.getByTestId('aide-voile')).toHaveCount(0);
  await expect(page.getByTestId('assistant-guide')).toHaveCount(0);
});

test('0.60 k7: a line of the guide clicked from another screen opens that guide at that step', async ({ page }) => {
  await ask(page);
  await expect(numero(page)).toHaveText('1', { timeout: 30_000 });
  await page.getByTestId('assistant-guide-suivant').click();
  await expect(numero(page)).toHaveText('2');
  await page.evaluate(() => {
    history.pushState({}, '', '/c/demo/journal');
    dispatchEvent(new PopStateEvent('popstate'));
  });
  await expect(page).toHaveURL(/\/journal/);
  await expect(page.getByTestId('aide-voile')).toHaveCount(0);
  await page.getByTestId('assistant-guide-etape').nth(1).click();
  await expect(page).toHaveURL(/\/flow/);
  await expect(numero(page)).toHaveText('2', { timeout: 15_000 });
});
