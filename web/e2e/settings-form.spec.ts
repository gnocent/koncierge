import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The base of the forms of the settings (F2): the order of the sections, the bootstrap block, the tabs and the form of the teams, which
// proves the bricks from the form to the version saved. Every call is a call of the real API (the server F1 gives the value of a section,
// takes it back, and says what the file holds).
//
// What it saves stays in the database of the server of the specs, which the others share. The teams are put in force at once: the spec only
// adds a team of a topic that no other spec reads, and goes back to the version it found at the end (afterAll).
test.describe.configure({ mode: 'serial' });

async function call(page: Page, method: 'GET' | 'PUT' | 'POST', path: string, data?: unknown) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return page.request.fetch(`/api/v1${path}`, { method, data, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
}
const overview = async (page: Page) => (await call(page, 'GET', '/settings')).json();
const team = async (page: Page) => (await (await call(page, 'GET', '/settings/sections/teams')).json()).value as { name: string; topics?: string[] }[];

const open = async (page: Page, query = '') => {
  // The teams open on their drawing: `edit` asks for the form.
  await page.goto(`/settings${query}${query === '?section=teams' ? '&edit=1' : ''}`);
  await expect(page.getByRole('heading', { name: 'Réglages' })).toBeVisible();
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

test('the sections come in the order of the maquette, and the bootstrap block closes the list, read only, without a secret', async ({ page }) => {
  await login(page, 'supa');
  await open(page);
  const listed: { key: string; where: string }[] = (await overview(page)).sections;
  const wanted = ['clusters', 'teams', 'masking', 'alerts', 'auth.ldap', 'assistant', 'export'].filter((k) => listed.some((s) => s.key === k && s.where === 'database'));
  const keys = await page.getByTestId('settings-sections').locator('[data-section]').evaluateAll((els) => els.map((e) => e.getAttribute('data-section')));
  // Two groups: the sections set, then those still at their default.
  const present = (k: string) => (listed.find((s) => s.key === k) as { present?: boolean }).present;
  expect(keys).toEqual([...wanted.filter(present), ...wanted.filter((k) => !present(k))]);
  // The last block of the navigation is the bootstrap, after the sections.
  const blocks = page.getByTestId('settings-sections').locator('.blocks > *');
  await expect(blocks.last()).toHaveAttribute('data-testid', 'settings-nav-bootstrap');
  await expect(blocks.last()).toContainText('Amorçage');
  await expect(blocks.last()).toContainText('lecture seule');

  await page.getByTestId('settings-nav-bootstrap').click();
  await expect(page).toHaveURL(/section=bootstrap/);
  const boot = page.getByTestId('settings-bootstrap');
  await expect(boot).toContainText('ne se change pas ici');
  const file = (await (await call(page, 'GET', '/settings/bootstrap')).json()).path as string;
  await expect(page.getByTestId('settings-boot-file')).toHaveAttribute('title', file);
  // A secret says "défini" or "absent", never its value: the password of the bootstrap is set here, and nowhere on the page.
  await expect(boot.locator('[data-boot="auth.bootstrap_password"] [data-secret]')).toHaveAttribute('data-secret', 'set');
  await expect(boot.locator('[data-boot="auth.bootstrap_password"]')).toContainText('encore là');
  const password = process.env.KONCIERGE_BOOTSTRAP_PASSWORD ?? '';
  expect(password).not.toBe('');
  expect(await boot.innerText()).not.toContain(password);
  expect(JSON.stringify(await (await call(page, 'GET', '/settings/bootstrap')).json())).not.toContain(password);
  // Read only: no field, no button of save.
  await expect(boot.locator('input, textarea, button')).toHaveCount(0);
});

test('a section opens on its form, with the YAML text one tab away', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?section=teams');
  await expect(page.getByTestId('settings-tab-form')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('settings-form')).toBeVisible();
  await expect(page.getByTestId('settings-text')).toHaveCount(0);
  await page.getByTestId('settings-tab-yaml').click();
  await expect(page).toHaveURL(/tab=yaml/);
  await expect(page.getByTestId('settings-text')).toHaveValue(/name: sales/);
  await page.getByTestId('settings-tab-form').click();
  await expect(page.getByTestId('settings-form')).toBeVisible();
});

test('the form of the teams shows the teams of the server, in their order', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?section=teams');
  const teams = await team(page);
  expect(teams.length).toBeGreaterThan(0);
  for (const [i, tm] of teams.entries()) {
    await expect(page.getByTestId(`settings-rule:[${i}]`)).toContainText(tm.name);
    await page.getByTestId(`settings-rule:[${i}]`).locator('summary').click();
    await expect(page.getByTestId(`settings-field:[${i}].name`)).toHaveValue(tm.name);
    await expect(page.getByTestId(`settings-field:[${i}].topics[0]`)).toHaveValue(tm.topics?.[0] ?? '');
  }
  // Nothing is changed: nothing to see nor to save.
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
});

test('a field in error blocks "Voir le diff"; what only the server can tell is said in line, and nothing is saved', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?section=teams&edit=1');
  const before = (await overview(page)).saved;
  const n = (await team(page)).length;
  await page.getByTestId('settings-add:').click();
  // A new team has no name and owns nothing: both are said, and the diff is off.
  await expect(page.getByTestId('settings-form-errors')).toContainText('erreur');
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  await expect(page.getByTestId(`settings-rule:[${n}]`)).toContainText('2 erreurs');
  await page.getByTestId(`settings-field:[${n}].name`).fill('e2e-form-bad');
  await page.getByTestId(`settings-add:[${n}].topics`).click();
  await page.getByTestId(`settings-field:[${n}].topics[0]`).fill('^(e2e-form-bad');
  // The browser cannot tell this expression from one of Go: the diff is open, the server refuses.
  await expect(page.getByTestId('settings-form-errors')).toHaveCount(0);
  await page.getByTestId('settings-form-diff').click();
  await expect(page.getByTestId('settings-error')).toBeVisible();
  await expect(page.getByTestId(`settings-rule:[${n}]`).getByTestId('settings-field-error').first()).toContainText(/regexp|expression/i);
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  expect((await overview(page)).saved).toBe(before);
  // A pattern fixed: the error goes, and a name that another team has is a duplicate said at once.
  await page.getByTestId(`settings-field:[${n}].topics[0]`).fill('^e2e-form-bad\\.');
  await expect(page.getByTestId('settings-form-errors')).toHaveCount(0);
  await page.getByTestId(`settings-field:[${n}].name`).fill((await team(page))[0].name);
  await expect(page.getByTestId(`settings-rule:[${n}]`).getByTestId('settings-field-error')).toContainText('déjà');
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  // Discarding gives the saved teams back.
  await page.getByRole('button', { name: 'Annuler', exact: true }).click();
  await expect(page.getByTestId(`settings-rule:[${n}]`)).toHaveCount(0);
  expect((await overview(page)).saved).toBe(before);
});

test('a team changed in the form is seen in the diff, saved as the next version, and read back as the value of the section', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?section=teams');
  const before = (await overview(page)).saved;
  const n = (await team(page)).length;
  await page.getByTestId('settings-add:').click();
  await page.getByTestId(`settings-field:[${n}].name`).fill('e2e-form');
  await page.getByTestId(`settings-add:[${n}].topics`).click();
  await page.getByTestId(`settings-field:[${n}].topics[0]`).fill('^e2e-form\\.');
  await page.getByTestId(`settings-add:[${n}].groups`).click();
  await page.getByTestId(`settings-field:[${n}].groups[0]`).fill('^e2e-form-');
  await expect(page.getByTestId('settings-form-diff')).toBeEnabled();

  // Step 2: the diff of the YAML text of the section, and nothing is saved yet.
  await page.getByTestId('settings-form-diff').click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  const diff = page.getByTestId('settings-diff');
  await expect(diff.locator('[data-diff-section="teams"]')).toContainText('Équipes');
  await expect(diff).toContainText('e2e-form');
  await expect(diff).toContainText('^e2e-form-');
  expect((await overview(page)).saved).toBe(before);
  // Back to the form keeps the draft.
  await page.getByRole('button', { name: 'Revenir au formulaire' }).click();
  await expect(page.getByTestId(`settings-field:[${n}].name`)).toHaveValue('e2e-form');
  await page.getByTestId('settings-form-diff').click();

  // Step 3: saved as the next version.
  await page.getByLabel('Commentaire').fill('e2e: a team from the form');
  await page.getByRole('button', { name: `Enregistrer la version ${before + 1}` }).click();
  await expect(page.getByTestId('settings-saved')).toContainText(`Version ${before + 1} enregistrée`);
  const o = await overview(page);
  expect(o.saved).toBe(before + 1);
  const versions = (await (await call(page, 'GET', '/settings/versions?limit=1')).json()).versions;
  expect(versions[0]).toMatchObject({ id: before + 1, actor: 'supa', source: 'ui', comment: 'e2e: a team from the form', sections: ['teams'] });
  const teams = await team(page);
  expect(teams[n]).toMatchObject({ name: 'e2e-form', topics: ['^e2e-form\\.'], groups: ['^e2e-form-'] });
  // The teams are put in force at once.
  expect(o.sections.find((s: { key: string }) => s.key === 'teams')).toMatchObject({ state: 'applied', apply: 'hot' });

  // The form reads it again: the team is there, nothing waits to be saved, and the YAML text holds it too.
  await page.getByTestId('settings-form-again').click();
  await expect(page.getByTestId(`settings-rule:[${n}]`)).toContainText('e2e-form');
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  await page.getByTestId('settings-tab-yaml').click();
  await expect(page.getByTestId('settings-text')).toHaveValue(/name: e2e-form/);
});

test('a team removed in the form leaves the section as it was before, and the lock of the version is the one of the YAML editor', async ({ page, browser }) => {
  await login(page, 'supa');
  await open(page, '?section=teams');
  const n = (await team(page)).length - 1;
  expect((await team(page))[n].name).toBe('e2e-form');
  await page.getByTestId(`settings-rule:[${n}]`).locator('summary').click();
  await page.getByTestId(`settings-rule-remove:[${n}]`).click();
  await expect(page.getByTestId(`settings-rule:[${n}]`)).toHaveCount(0);

  // Someone else saves meanwhile: the check of this form is refused (the lock is the version it started from), the other is named, nothing
  // of theirs is overwritten.
  const other = await (await browser.newContext({ locale: 'fr-FR' })).newPage();
  await login(other, 'supb');
  const read = await (await call(other, 'GET', '/settings/sections/teams')).json();
  const text = (read.text as string).replace(/^teams:\n/, 'teams:\n  # e2e: the other\n');
  expect((await call(other, 'PUT', '/settings/sections/teams', { base_version: read.base_version, text, comment: 'e2e: the other' })).status()).toBe(200);
  await other.context().close();

  await page.getByTestId('settings-form-diff').click();
  const conflict = page.getByTestId('settings-conflict');
  await expect(conflict).toContainText('Enregistré par supb entre-temps');
  const now = (await overview(page)).saved;
  // Taking the draft up on the version of the other, then saving, makes the next version.
  await conflict.getByRole('button', { name: /Reprendre mes modifications/ }).click();
  await page.getByTestId('settings-form-diff').click();
  await page.getByRole('button', { name: `Enregistrer la version ${now + 1}` }).click();
  await expect(page.getByTestId('settings-saved')).toBeVisible();
  expect((await team(page)).map((x) => x.name)).not.toContain('e2e-form');
});

test('a diff shown for a version is never saved over another: the form read again after a save of the same super administrator shows the conflict, and nothing is overwritten', async ({ page, browser }) => {
  await login(page, 'supa');
  await open(page, '?section=teams');
  const n = (await team(page)).length;
  await page.getByTestId('settings-add:').click();
  await page.getByTestId(`settings-field:[${n}].name`).fill('e2e-stale');
  await page.getByTestId(`settings-add:[${n}].topics`).click();
  await page.getByTestId(`settings-field:[${n}].topics[0]`).fill('^e2e-stale\\.');
  await page.getByTestId('settings-form-diff').click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();

  // The same administrator, on a second page, saves the next version while the first one waits at the diff.
  const second = await (await browser.newContext({ locale: 'fr-FR' })).newPage();
  await login(second, 'supa');
  const read = await (await call(second, 'GET', '/settings/sections/teams')).json();
  const text = (read.text as string).replace(/^teams:\n/, 'teams:\n  # e2e: the second page\n');
  expect((await call(second, 'PUT', '/settings/sections/teams', { base_version: read.base_version, text, comment: 'e2e: the second page' })).status()).toBe(200);
  await second.context().close();
  const now = (await overview(page)).saved;
  expect(now).toBe(read.base_version + 1);

  // The first page goes to the YAML text and comes back: the old diff is gone, the conflict is shown, and there is no save to press.
  await page.getByTestId('settings-tab-yaml').click();
  await expect(page.getByTestId('settings-text')).toBeVisible();
  await page.getByTestId('settings-tab-form').click();
  const conflict = page.getByTestId('settings-conflict');
  await expect(conflict).toBeVisible();
  await expect(conflict).toContainText('supa');
  await expect(page.getByTestId('settings-valid')).toHaveCount(0);
  await expect(page.getByRole('button', { name: /Enregistrer la version/ })).toHaveCount(0);
  // The tab gives the drawing back: the form is one click further, with the draft as it was left.
  await page.getByTestId('settings-team-edit').click();
  await expect(page.getByTestId(`settings-field:[${n}].name`)).toHaveValue('e2e-stale');
  // Asking for the diff again is a request on the version of the draft: the server refuses it, nothing is written.
  await page.getByTestId('settings-form-diff').click();
  await expect(conflict).toContainText('Enregistré par supa entre-temps');
  expect((await overview(page)).saved).toBe(now);
  // Starting over from the new version drops the draft, and the section is what the second page saved.
  await conflict.getByRole('button', { name: /Repartir de la version/ }).click();
  await expect(page.getByTestId(`settings-rule:[${n}]`)).toHaveCount(0);
  expect((await overview(page)).saved).toBe(now);
  expect((await team(page)).map((x) => x.name)).not.toContain('e2e-stale');
});

test('an item added to a list stays when its identifier is typed then erased (teams, clusters): the item is empty, not gone', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?section=teams');
  const before = (await overview(page)).saved;
  const n = (await team(page)).length;
  await page.getByTestId('settings-add:').click();
  const name = page.getByTestId(`settings-field:[${n}].name`);
  await name.fill('x');
  await name.fill('');
  await expect(page.getByTestId(`settings-rule:[${n}]`)).toBeVisible();
  await expect(name).toHaveValue('');
  await expect(page.getByTestId('settings-form-errors')).toBeVisible();
  await page.getByRole('button', { name: 'Annuler', exact: true }).click();

  // The clusters: « + Ajouter » no longer adds an empty item to the editor, it opens the assistant « Ajouter un cluster » (nothing is drafted).
  await open(page, '?section=clusters');
  await page.getByTestId('settings-cluster-add').click();
  await expect(page).toHaveURL(/\/clusters\/new$/);
  await expect(page.getByTestId('wizard-page')).toBeVisible();
  expect((await overview(page)).saved).toBe(before);
});
