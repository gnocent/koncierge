import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The pastille of the header (v29, lot I1, figure 1): whether Koncierge manages to
// watch, never whether a cluster is well. `sain` reads two clusters that are well (green); `ecoute` reads `mute` (a broker
// that does not answer) and `agents` (agents that do not answer): orange, and its bubble says which.

test.beforeEach(() => {
  test.setTimeout(150_000);
});

const badge = (page: Page) => page.getByTestId('health-badge');

/** Waits until the health that the account reads says that a source is outside its limit. */
async function limited(page: Page) {
  await expect
    .poll(
      async () => {
        const r = await page.request.get('/api/v1/koncierge/health');
        if (!r.ok()) return false;
        const h = await r.json();
        const mute = h.clusters.find((c: { id: string }) => c.id === 'mute')?.cells.find((c: { source: string }) => c.source === 'metadata');
        const agents = h.clusters.find((c: { id: string }) => c.id === 'agents')?.cells.find((c: { source: string }) => c.source === 'agents');
        return mute?.state === 'partial' && agents?.state === 'partial';
      },
      { timeout: 120_000, intervals: [1000] },
    )
    .toBe(true);
}

test('a green pastille on the home, on a cluster, and on the settings, always first the word Surveillance', async ({ page }) => {
  await login(page, 'sain');
  await expect(badge(page)).toHaveAttribute('data-level', 'ok');
  await expect(badge(page)).toContainText('Surveillance');
  await expect(badge(page)).toContainText('normale');
  await page.goto('/c/banc');
  await expect(badge(page)).toHaveAttribute('data-level', 'ok');
  // The bubble first says what is at stake, then what the pastille does not say.
  await badge(page).hover();
  const bubble = page.locator('.tip-bubble');
  await expect(bubble).toContainText('Surveillance normale');
  await expect(bubble).toContainText('Koncierge lit ses 2 clusters à jour');
  await expect(bubble).toContainText('Elle ne dit pas si vos clusters vont bien');
  // The settings are the super administrators': the pastille is in every header.
  await page.context().clearCookies();
  await login(page, 'supa');
  await page.goto('/settings');
  await expect(badge(page)).toBeVisible();
});

test('an orange pastille names the broker that does not answer, and a click leads to the page', async ({ page }) => {
  await login(page, 'ecoute');
  await limited(page);
  await page.goto('/c/mute');
  await expect(badge(page)).toHaveAttribute('data-level', 'warn', { timeout: 30_000 });
  await expect(badge(page)).toContainText('dégradée');
  await badge(page).hover();
  const bubble = page.locator('.tip-bubble');
  await expect(bubble).toContainText('Surveillance dégradée : 2 sources hors limite');
  await expect(bubble).toContainText('le broker 7 ne répond pas à Koncierge');
  await expect(bubble).toContainText('ses chiffres sont les derniers lus');
  await expect(bubble).toContainText('muets sur');
  await expect(bubble).toContainText('dit si Koncierge arrive à surveiller');
  await badge(page).click();
  await expect(page).toHaveURL(/\/koncierge\/health$/);
});

test('the pastille is in the header of the list of the clusters too, and never hides behind a long search', async ({ page }) => {
  await login(page, 'sain');
  await page.setViewportSize({ width: 1100, height: 800 });
  await expect(badge(page)).toBeVisible();
  const box = await badge(page).boundingBox();
  expect(box && box.x + box.width).toBeLessThanOrEqual(1100);
});
