import { test, expect, type Page } from '@playwright/test';
import { issue, login } from './helpers';
import { topicAct } from './donnees-helpers';
import { problems } from './physique-helpers';

// The address of a cluster that comes to answer for another Kafka cluster (v18, step B3b;
// the refusal at execution). `swapped` is `small`
// whose cluster id changes ten seconds after the server starts, and the collection sees it a cycle of topology
// later (see serve.sh); it is open to actions for the refusal of their previews only, nothing is run there.

test.beforeEach(async ({ page }) => {
  test.setTimeout(150_000);
  await login(page);
});

interface Change {
  expected: string;
  received: string;
}

/** Waits until the collection has seen the other id, and gives the two ids the server states. */
async function changed(page: Page): Promise<Change> {
  let found: Change | undefined;
  await expect
    .poll(
      async () => {
        const r = await page.request.get('/api/v1/clusters/swapped/issues');
        if (!r.ok()) return false;
        found = ((await r.json()).items as { kind: string; cluster_change?: Change }[] | undefined)?.find((i) => i.kind === 'cluster_changed')?.cluster_change;
        return !!found?.expected && !!found.received;
      },
      { timeout: 90_000, intervals: [1000] },
    )
    .toBe(true);
  return found as Change;
}

test('the home says that the address answers for another cluster, with the two ids and what follows', async ({ page }) => {
  const ids = await changed(page);
  expect(ids.expected).not.toBe(ids.received);

  await page.goto('/c/swapped');
  await problems(page, 'cluster_changed');
  const card = issue(page, 'cluster_changed');
  await expect(card).toHaveCount(1, { timeout: 90_000 });
  await expect(card).toContainText('L’adresse répond pour un autre cluster');
  const verdict = page.getByTestId('summary-band-verdict');
  await expect(verdict).toHaveAttribute('data-niveau', 'bad');
  await expect(verdict).toContainText('L’adresse répond pour un autre cluster');
  // What it means for the history and the actions is in the bubble of the line.
  await expect(card).toHaveAttribute('aria-description', /L’historique n’est plus écrit et les actions sont refusées.*bootstrap/);

  // Taken, the line says its figures under it.
  await card.click();
  const panel = page.getByTestId('issues-panel');
  await expect(panel).toContainText(`attendu ${ids.expected}`);
  await expect(panel).toContainText(`reçu ${ids.received}`);
  // Since when, as a time of day: no reading is kept while the problem lasts, an age would stay at "0 s".
  await expect(panel).toContainText(/depuis \d{2}:\d{2}/);
  await expect(panel).not.toContainText('depuis 0 s');
});

test('a preview of an action is refused with the ids, and no button runs anything', async ({ page }) => {
  const ids = await changed(page);

  await page.goto('/c/swapped/org?tab=topics');
  await topicAct(page, 'topic-create-action');
  await expect(page.getByTestId('action-panel')).toContainText('Swapped');
  await page.getByTestId('create-name').fill('refuse-by-cluster-changed');
  await page.getByTestId('action-preview-button').click();

  const banner = page.getByTestId('action-cluster-changed');
  await expect(banner).toBeVisible();
  await expect(banner).toContainText('Rien n’a été exécuté');
  await expect(banner).toContainText(`attendu ${ids.expected}`);
  await expect(banner).toContainText(`reçu ${ids.received}`);
  await expect(banner).toContainText('cluster_changed');
  await expect(page.getByTestId('action-hint')).toContainText('refusées tant que son identifiant');
  await expect(page.getByTestId('action-confirm')).toHaveCount(0);
  await expect(page.getByTestId('action-preview')).toHaveCount(0);

  // The server says the same, in its own words: 409 and its code.
  const r = await page.request.post('/api/v1/clusters/swapped/actions/plan', {
    data: { kind: 'topic.create', topic: 'refuse-by-cluster-changed', partitions: 3, replication: 3 },
    headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': ((await (await page.request.get('/api/v1/session')).json()).csrf as string) ?? '' },
  });
  expect(r.status()).toBe(409);
  expect((await r.json()).code).toBe('cluster_changed');
});

test('a run is refused under its preview, whose button stays and runs nothing', async ({ page }) => {
  const ids = await changed(page);

  // Once its id has changed, `swapped` gives no preview of its own. The one shown here is what the server answers
  // for the same action on `atelier`, the same simulated cluster with its id unchanged: the state of a panel
  // whose preview came before the address changed. The run goes to `swapped`, and its refusal is the server's.
  await page.route('**/api/v1/clusters/swapped/actions/plan', (route) => route.continue({ url: route.request().url().replace('/clusters/swapped/', '/clusters/atelier/') }));

  await page.goto('/c/swapped/org?tab=topics');
  await topicAct(page, 'topic-create-action');
  await page.getByTestId('create-name').fill('refuse-at-the-run');
  await page.getByTestId('action-preview-button').click();
  const preview = page.getByTestId('action-preview');
  await expect(preview).toBeVisible();
  await expect(page.getByTestId('action-cluster-changed')).toHaveCount(0);

  const run = page.waitForResponse((r) => r.request().method() === 'POST' && /\/clusters\/swapped\/actions\/execute$/.test(new URL(r.url()).pathname));
  await page.getByTestId('action-confirm').click();
  const refused = await run;
  expect(refused.status()).toBe(409);
  expect((await refused.json()).code).toBe('cluster_changed');

  // The preview stays readable, the refusal is under it, and the button is there and runs nothing.
  await expect(preview).toBeVisible();
  const banner = preview.getByTestId('action-cluster-changed');
  await expect(banner).toBeVisible();
  await expect(banner).toContainText('Rien n’a été exécuté');
  await expect(banner).toContainText(`attendu ${ids.expected}`);
  await expect(banner).toContainText(`reçu ${ids.received}`);
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
  await expect(page.getByTestId('action-hint')).toHaveCount(1);
  await expect(page.getByTestId('action-hint')).toContainText('refusées tant que son identifiant');

  // Nothing was written, on either cluster.
  for (const c of ['swapped', 'atelier']) {
    expect((await page.request.get(`/api/v1/clusters/${c}/topics/refuse-at-the-run`)).status(), c).toBe(404);
  }
});
