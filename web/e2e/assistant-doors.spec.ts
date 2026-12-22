import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { emptyURL, startEmptyServer, type EmptyServer } from './empty-server';

// The doors of the home with no cluster and the entries of the assistant "Add a cluster", on a server of their own that holds no cluster:
// the demo is added, Koncierge restarts itself and the screen goes to « Collecte lancée ». The tests run in order: the add is made once.
test.describe.configure({ mode: 'serial' });

test.describe('portes de l’assistant', () => {
  test.use({ baseURL: emptyURL });
  let server: EmptyServer;
  test.beforeAll(async () => {
    test.setTimeout(240_000);
    server = await startEmptyServer();
  });
  test.afterAll(async () => {
    await server?.stop();
  });

  test('sans cluster, l’accueil montre deux portes ; « + Ajouter » des réglages ouvre l’assistant ; un refus est dit avec sa raison', async ({ page }) => {
    test.setTimeout(120_000);
    await login(page);
    await expect(page.getByTestId('doors-demo')).toContainText('Essayer avec un cluster simulé');
    await expect(page.getByTestId('doors-own')).toBeVisible();

    await page.goto('/settings?section=clusters');
    await page.getByTestId('settings-cluster-add').click();
    await expect(page).toHaveURL(/\/clusters\/new$/);
    await expect(page.getByTestId('wizard-page')).toBeVisible();

    // A refusal of the server (a move or a replay running cannot be provoked on a server with no cluster): the answer of the POST is
    // replaced for this test only, with the body and the code the server writes.
    await page.goto('/');
    await page.route('**/api/v1/clusters', (route) =>
      route.request().method() === 'POST'
        ? route.fulfill({ status: 409, contentType: 'application/json', body: JSON.stringify({ error: 'a move is running', code: 'operation_running' }) })
        : route.continue(),
    );
    await page.getByTestId('doors-demo').click();
    await expect(page.getByTestId('doors-failure')).toContainText('Un déplacement ou un rejeu est en cours');
    await expect(page.getByTestId('doors-demo')).toBeEnabled();
    await page.unroute('**/api/v1/clusters');
  });

  test('« Essayer avec un cluster simulé » ajoute la démo, Koncierge se relance et la collecte est lancée', async ({ page }) => {
    test.setTimeout(180_000);
    await login(page);
    await page.getByTestId('doors-demo').click();
    await expect(page.getByTestId('wizard-added')).toBeVisible();
    await expect(page.getByTestId('wizard-added')).toHaveAttribute('data-phase', 'done', { timeout: 90_000 });
    await expect(page.getByTestId('wizard-added')).toContainText('Collecte lancée');
    const list = await (await page.request.get('/api/v1/clusters')).json();
    expect(JSON.stringify(list)).toContain('"id":"demo"');
    await page.goto('/');
    await expect(page.getByTestId('doors-demo')).toHaveCount(0);
  });
});
