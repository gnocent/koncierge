import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The form of the clusters of the settings (F3): the cards, the form of a cluster, the diff and the save, the checks of the browser, the
// weakening to confirm when a gesture is opened, the settings that the form does not draw (kept and counted), a cluster added then removed.
// Every call is a call of the real API; what the form writes is the value of the section, which the server turns into the YAML text.
//
// What it saves stays in the database of the server of the specs, which the others share: the clusters are read at the start of the server
// only, so nothing is put in force, and the spec goes back to the version it found at the end (afterAll). It changes the address of the
// cluster `closed`, which nothing reads (it is never joined), and opens a gesture of `wide` in the draft only: that one is never saved.
test.describe.configure({ mode: 'serial' });

interface Cluster {
  id: string;
  name?: string;
  bootstrap?: string[];
  actions?: Record<string, unknown>;
  [key: string]: unknown;
}

async function call(page: Page, method: 'GET' | 'PUT' | 'POST', path: string, data?: unknown) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return page.request.fetch(`/api/v1${path}`, { method, data, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
}
const overview = async (page: Page) => (await call(page, 'GET', '/settings')).json();
const clusters = async (page: Page) => (await (await call(page, 'GET', '/settings/sections/clusters')).json()).value as Cluster[];
const indexOf = async (page: Page, id: string) => (await clusters(page)).findIndex((c) => c.id === id);

const open = async (page: Page) => {
  await page.goto('/settings?section=clusters');
  await expect(page.getByRole('heading', { name: 'Réglages' })).toBeVisible();
  await expect(page.getByTestId('settings-clusters-cards')).toBeVisible();
};
const card = (page: Page, id: string) => page.locator(`[data-testid^="settings-cluster-card:"][data-id="${id}"]`);
const openCluster = async (page: Page, id: string) => {
  await card(page, id).getByRole('button', { name: 'Modifier' }).click();
  await expect(page.locator('[data-testid^="settings-cluster:["]')).toBeVisible();
};

let baseline = 0;

test.beforeAll(async ({ browser }) => {
  const page = await (await browser.newContext({ locale: 'fr-FR' })).newPage();
  await login(page, 'supa');
  baseline = (await overview(page)).saved;
  await page.context().close();
});

test.afterAll(async ({ browser }) => {
  const page = await (await browser.newContext({ locale: 'fr-FR' })).newPage();
  await login(page, 'supa');
  const now = await overview(page);
  if (now.saved !== baseline) {
    const body = { base_version: now.saved, comment: 'e2e: back to the version found' };
    const shown = await (await call(page, 'POST', `/settings/versions/${baseline}/rollback`, { ...body, dry_run: true })).json();
    const r = await call(page, 'POST', `/settings/versions/${baseline}/rollback`, { ...body, confirm_weaker: true, confirmed: shown.weaker ?? [] });
    expect(r.status(), await r.text()).toBe(200);
  }
  await page.context().close();
});

test('the cards come in the order of the section, each with its brokers, its transport, its gestures and its guard', async ({ page }) => {
  await login(page, 'supa');
  await open(page);
  const list = await clusters(page);
  expect(list.length).toBeGreaterThan(10);
  const ids = await page.locator('[data-testid^="settings-cluster-card:"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-id')));
  expect(ids).toEqual(list.map((c) => c.id));
  // The last card adds a cluster, and nothing is to be saved yet.
  await expect(page.getByTestId('settings-cluster-add')).toBeVisible();
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();

  // A real cluster: its brokers and its transport. A simulated one says so. The gestures that are open, the approvals, the guard.
  await expect(card(page, 'closed')).toContainText('127.0.0.1:1');
  await expect(card(page, 'closed')).toContainText('sans TLS');
  await expect(card(page, 'closed')).toContainText('lecture seule');
  await expect(card(page, 'banc')).toContainText('cluster simulé : small');
  await expect(card(page, 'atelier')).toContainText('écriture, sécurité, production ouvertes');
  await expect(card(page, 'wide')).toContainText('écriture ouverte');
  await expect(card(page, 'approvals')).toContainText('approbation : 2 familles');
  await expect(card(page, 'approvals')).toContainText('Garde : avertit au-delà de 1 000 partitions');
});

test('a broker without a port is said under its line and blocks "Voir le diff"; with a port it is open again', async ({ page }) => {
  await login(page, 'supa');
  await open(page);
  const at = await indexOf(page, 'closed');
  await openCluster(page, 'closed');
  await expect(page.getByTestId(`settings-field:[${at}].id`)).toHaveValue('closed');
  await expect(page.getByTestId(`settings-field:[${at}].bootstrap[0]`)).toHaveValue('127.0.0.1:1');
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();

  await page.getByTestId(`settings-field:[${at}].bootstrap[0]`).fill('127.0.0.1');
  await expect(page.getByTestId(`settings-cluster-group:connection`)).toContainText('1 erreur');
  await expect(page.getByTestId('settings-cluster-group:connection').getByTestId('settings-field-error')).toContainText('sans port');
  await expect(page.getByTestId('settings-form-errors')).toContainText('1 erreur');
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  // The card says it too, when the form is left.
  await page.getByTestId('settings-cluster-back').click();
  await expect(card(page, 'closed').getByTestId('settings-cluster-card-errors')).toContainText('1 erreur');

  await openCluster(page, 'closed');
  await page.getByTestId(`settings-field:[${at}].bootstrap[0]`).fill('127.0.0.1:70000');
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  await page.getByTestId(`settings-field:[${at}].bootstrap[0]`).fill('127.0.0.1:1');
  await expect(page.getByTestId('settings-form-errors')).toHaveCount(0);
  // Back to what is saved: nothing to see.
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
});

test('a broker changed is a diff of one line, saved as the next version, and what the form does not draw is kept as it was', async ({ page }) => {
  await login(page, 'supa');
  await open(page);
  const before = (await overview(page)).saved;
  const was = await clusters(page);
  const at = await indexOf(page, 'closed');
  await openCluster(page, 'closed');
  await page.getByTestId(`settings-field:[${at}].bootstrap[0]`).fill('127.0.0.1:2');
  await expect(page.getByTestId('settings-form-diff')).toBeEnabled();

  // Step 2: one line out, one line in, and nothing is saved yet.
  await page.getByTestId('settings-form-diff').click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  const diff = page.getByTestId('settings-diff');
  await expect(diff.locator('[data-diff-section="clusters"]')).toContainText('Clusters');
  await expect(diff.locator('.dl.del')).toHaveCount(1);
  await expect(diff.locator('.dl.add')).toHaveCount(1);
  await expect(diff.locator('.dl.del')).toContainText('127.0.0.1:1');
  await expect(diff.locator('.dl.add')).toContainText('127.0.0.1:2');
  expect((await overview(page)).saved).toBe(before);

  // Step 3: saved as the next version; the clusters wait for a restart.
  await page.getByLabel('Commentaire').fill('e2e: a broker from the form');
  await page.getByRole('button', { name: `Enregistrer la version ${before + 1}` }).click();
  await expect(page.getByTestId('settings-saved')).toContainText(`Version ${before + 1} enregistrée`);
  const o = await overview(page);
  expect(o.saved).toBe(before + 1);
  const versions = (await (await call(page, 'GET', '/settings/versions?limit=1')).json()).versions;
  expect(versions[0]).toMatchObject({ id: before + 1, actor: 'supa', source: 'ui', comment: 'e2e: a broker from the form', sections: ['clusters'] });

  // The value read back is the one before with that broker, and nothing else: the collection, the simulated registry, the agents, the hosts
  // that the form does not draw are still there.
  const now = await clusters(page);
  expect(now[at].bootstrap).toEqual(['127.0.0.1:2']);
  const expected = structuredClone(was);
  expected[at].bootstrap = ['127.0.0.1:2'];
  expect(now).toEqual(expected);
  const atelier = now.find((c) => c.id === 'atelier')!;
  expect(atelier.collect).toBeDefined();
  expect(atelier.schema_registry).toMatchObject({ sim: true });
  expect(now.find((c) => c.id === 'agents')!.hosts).toMatchObject({ sim: true });

  // The form reads it again: the card shows the new address, and the note counts the settings that are not drawn.
  await page.getByTestId('settings-form-again').click();
  await expect(page.getByTestId(`settings-field:[${at}].bootstrap[0]`)).toHaveValue('127.0.0.1:2');
  await page.getByTestId('settings-cluster-back').click();
  await expect(card(page, 'closed')).toContainText('127.0.0.1:2');
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  const note = page.getByTestId('settings-advanced');
  await expect(note).toContainText('réglages avancés');
  await note.locator('summary').click();
  await expect(note).toContainText(`[${now.findIndex((c) => c.id === 'atelier')}].collect`);
  await expect(note).toContainText(`[${now.findIndex((c) => c.id === 'atelier')}].schema_registry.sim`);
  await expect(note).toContainText(`[${now.findIndex((c) => c.id === 'agents')}].hosts`);
});

test('opening a gesture asks to confirm the weakening at the diff, and nothing is saved without it', async ({ page }) => {
  await login(page, 'supa');
  await open(page);
  const before = (await overview(page)).saved;
  const at = await indexOf(page, 'wide');
  await openCluster(page, 'wide');
  await page.getByTestId('settings-cluster-group:gestures').locator('summary').click();
  await expect(page.getByTestId(`settings-toggle:[${at}].actions.produce:false`)).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId(`settings-toggle:[${at}].actions.produce:true`).click();
  await expect(page.getByTestId('settings-cluster-group:gestures')).toContainText('production ouverte');

  await page.getByTestId('settings-form-diff').click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  const box = page.getByTestId('settings-weaker');
  await expect(box.locator('[data-weaker="actions_produce_opened"]')).toContainText('wide');
  // Not confirmed: the save is off. Confirmed: it is on (and it is not done here).
  const save = page.getByRole('button', { name: `Enregistrer la version ${before + 1}` });
  await expect(save).toBeDisabled();
  await page.getByTestId('settings-weaker-confirm').check();
  await expect(save).toBeEnabled();
  expect((await overview(page)).saved).toBe(before);

  // Back to the form, the draft is put away: the gesture is closed again.
  await page.getByRole('button', { name: 'Retour au formulaire' }).click();
  await page.getByRole('button', { name: 'Annuler les modifications' }).click();
  await expect(page.getByTestId(`settings-toggle:[${at}].actions.produce:false`)).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  expect((await overview(page)).saved).toBe(before);
});

test('an approval family is a block that is ticked, and the guard bounds are numbers; nothing is written until the diff', async ({ page }) => {
  await login(page, 'supa');
  await open(page);
  const at = await indexOf(page, 'approvals');
  await openCluster(page, 'approvals');
  await page.getByTestId('settings-cluster-group:approvals').locator('summary').click();
  await expect(page.getByTestId(`settings-multi:[${at}].actions.approval:destructive`)).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId(`settings-multi:[${at}].actions.approval:security`)).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId(`settings-multi:[${at}].actions.approval:topics`)).toHaveAttribute('aria-pressed', 'false');
  await page.getByTestId(`settings-multi:[${at}].actions.approval:topics`).click();
  await expect(page.getByTestId('settings-cluster-group:approvals')).toContainText('destructive, security, topics');

  await page.getByTestId('settings-cluster-group:guard').locator('summary').click();
  await page.getByTestId(`settings-field:[${at}].actions.guardrails.max_partitions`).fill('200');
  await page.getByTestId(`settings-toggle:[${at}].actions.guardrails.strict:true`).click();
  await page.getByTestId('settings-form-diff').click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  const diff = page.getByTestId('settings-diff');
  await expect(diff).toContainText('topics');
  await expect(diff).toContainText('max_partitions: 200');
  await expect(diff).toContainText('strict: true');
  await page.getByRole('button', { name: 'Retour au formulaire' }).click();
  await page.getByRole('button', { name: 'Annuler les modifications' }).click();
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
});

test('a cluster is added (its form opens, the identifier and a broker are asked, the server accepts it) then removed, and nothing is saved', async ({ page }) => {
  await login(page, 'supa');
  await open(page);
  const before = (await overview(page)).saved;
  const n = (await clusters(page)).length;
  await page.getByTestId('settings-cluster-add').click();
  const form = page.getByTestId(`settings-cluster:[${n}]`);
  await expect(form).toBeVisible();
  // No identifier and no broker: both are said, and the diff is off.
  await expect(page.getByTestId('settings-form-errors')).toContainText('erreurs');
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  // An identifier that another cluster has is said at once.
  await page.getByTestId(`settings-field:[${n}].id`).fill('closed');
  await expect(form.getByTestId('settings-field-error').first()).toContainText('déjà');
  await page.getByTestId(`settings-field:[${n}].id`).fill('e2e-new');
  await page.getByTestId(`settings-field:[${n}].name`).fill('Un cluster dont le nom est très long, pour voir la carte le couper : e2e');
  await page.getByTestId(`settings-add:[${n}].bootstrap`).click();
  await page.getByTestId(`settings-field:[${n}].bootstrap[0]`).fill('e2e-kafka.invalid:9093');
  await expect(page.getByTestId('settings-form-errors')).toHaveCount(0);

  // The server takes what the form writes, and the diff shows the new cluster.
  await page.getByTestId('settings-form-diff').click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  await expect(page.getByTestId('settings-diff')).toContainText('id: e2e-new');
  await expect(page.getByTestId('settings-diff')).toContainText('e2e-kafka.invalid:9093');
  await page.getByRole('button', { name: 'Retour au formulaire' }).click();

  // On the cards: one more, the long name cut with the whole of it on hover.
  await page.getByTestId('settings-cluster-back').click();
  await expect(page.locator('[data-testid^="settings-cluster-card:"]')).toHaveCount(n + 1);
  await expect(card(page, 'e2e-new')).toContainText('e2e-kafka.invalid:9093');
  await expect(card(page, 'e2e-new').locator('.nm')).toHaveAttribute('title', /très long/);
  await expect(page.getByTestId('settings-form-diff')).toBeEnabled();

  // Removed: back to the saved list, nothing to see.
  await openCluster(page, 'e2e-new');
  await page.getByTestId('settings-cluster-remove').click();
  await expect(page.locator('[data-testid^="settings-cluster-card:"]')).toHaveCount(n);
  await expect(card(page, 'e2e-new')).toHaveCount(0);
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  expect((await overview(page)).saved).toBe(before);
});
