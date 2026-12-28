import { readFile } from 'node:fs/promises';
import { test, expect, type Browser, type Page } from '@playwright/test';
import { login } from './helpers';
import { baseURL } from './ports';
import { panel } from './frame-helpers';

// The settings screen, for the super administrators (supa and supb, named in auth.super_admins by e2e/serve.sh).
//
// What this spec saves stays in the database of the server of the specs, which the others share. The teams, the masking and the
// thresholds of the alerts are put in force at once (the other sections when the server restarts, which it does not): a change of
// those is seen by the other specs the moment it is saved, so the spec only saves neutral changes (a comment line in a section, an
// exempted account that does not exist, a team of a topic that no other spec reads, a rule of a topic that nothing writes to) and, at
// the end, goes back to the version it found (afterAll), which is put in force at once too. Every call it makes is a call of the
// real API; none of its answers is written here.
test.describe.configure({ mode: 'serial' });

// The password of the accounts of the specs (serve.sh gives every account the bootstrap password): what the screen asks for again when
// a version can send a secret somewhere else.
const password = process.env.KONCIERGE_BOOTSTRAP_PASSWORD ?? '';

interface Version {
  id: number;
  actor: string;
  source: string;
  comment?: string;
  sections: string[];
}

async function call(page: Page, method: 'GET' | 'PUT' | 'POST', path: string, data?: unknown) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return page.request.fetch(`/api/v1${path}`, { method, data, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
}

/** A write that confirms what a dry run of it shows, as the screen does (the boolean alone confirms nothing: 27-R5). */
async function callConfirmed(page: Page, method: 'PUT' | 'POST', path: string, data: Record<string, unknown>) {
  const shown = await (await call(page, method, path, { ...data, dry_run: true })).json();
  return call(page, method, path, { ...data, confirm_weaker: true, confirmed: shown.weaker ?? [] });
}

const overview = async (page: Page) => (await call(page, 'GET', '/settings')).json();

/** Another super administrator, in a browser of their own. */
async function other(browser: Browser, user: string): Promise<Page> {
  const context = await browser.newContext({ baseURL, locale: 'fr-FR' });
  const page = await context.newPage();
  await login(page, user);
  return page;
}

/** Saves a comment line in the second line of a section (after its key): a change that no part of the server reads. */
async function noteInSection(page: Page, key: string, note: string) {
  const read = await (await call(page, 'GET', `/settings/sections/${key}`)).json();
  const lines = (read.text as string).split('\n');
  lines.splice(1, 0, `  # ${note}`);
  const r = await call(page, 'PUT', `/settings/sections/${key}`, { base_version: read.base_version, text: lines.join('\n'), comment: note });
  expect(r.status(), await r.text()).toBe(200);
}

let baseline = 0;

test.beforeAll(async ({ browser }) => {
  const page = await other(browser, 'supa');
  baseline = (await overview(page)).saved;
  await page.context().close();
});

test.afterAll(async ({ browser }) => {
  const page = await other(browser, 'supa');
  const now = await overview(page);
  if (now.saved !== baseline) {
    const r = await callConfirmed(page, 'POST', `/settings/versions/${baseline}/rollback`, { base_version: now.saved, comment: 'e2e: back to the version found' });
    expect(r.status(), await r.text()).toBe(200);
  }
  expect((await overview(page)).pending).toEqual([]);
  await page.context().close();
});

const open = async (page: Page, query = '') => {
  await page.goto(`/settings${query}`);
  await expect(page.getByRole('heading', { name: 'Réglages' })).toBeVisible();
};

test('a super administrator opens the settings from the menu of the account and sees the sections as the server lists them', async ({ page }) => {
  await login(page, 'supa');
  await page.getByLabel('Compte').click();
  await page.getByTestId('menu-settings').click();
  await expect(page).toHaveURL(/\/settings$/);
  await expect(page.getByRole('heading', { name: 'Réglages' })).toBeVisible();

  // The sections of the database are blocks, in the order of the server; the two of the file are read only, apart.
  const listed: { key: string; read_only: boolean; where: string }[] = (await overview(page)).sections;
  const sections = page.getByTestId('settings-sections');
  await expect(sections.locator('[data-section]')).toHaveCount(listed.filter((s) => s.where === 'database').length);
  for (const [key, name] of [['alerts', 'Alertes'], ['teams', 'Équipes'], ['export', 'Export'], ['masking', 'Masquage'], ['clusters', 'Clusters'], ['auth.ldap', 'Annuaire']]) {
    await expect(page.locator(`[data-section="${key}"]`)).toContainText(name);
  }
  // What the file keeps for the start is one block, the last, read only (settings-form.spec.ts opens it).
  await expect(page.getByTestId('settings-nav-bootstrap')).toContainText('Amorçage');
  await expect(sections).toContainText('lecture seule');

  // A section opens as its form when it has one; its YAML text, the one the server holds, is the tab "YAML (expert)".
  await page.locator('[data-section="teams"]').click();
  await expect(page).toHaveURL(/section=teams/);
  await page.getByTestId('settings-tab-yaml').click();
  const text = (await (await call(page, 'GET', '/settings/sections/teams')).json()).text as string;
  await expect(page.getByTestId('settings-text')).toHaveValue(text);
  await expect(page.getByTestId('settings-text')).toHaveValue(/name: sales/);
  // Nothing is changed: nothing to check nor to save.
  await expect(page.getByRole('button', { name: 'Vérifier' })).toBeDisabled();
  await expect(page.getByRole('button', { name: 'Enregistrer' })).toBeDisabled();
});

test('an operator has no entry in the menu, the address says the page is not found, and so does the API', async ({ page }) => {
  await login(page, 'admin');
  await page.getByLabel('Compte').click();
  await expect(page.getByTestId('menu-tokens')).toBeVisible();
  await expect(page.getByTestId('menu-settings')).toHaveCount(0);
  await page.goto('/settings');
  await expect(page.getByTestId('settings-notfound')).toContainText('Page introuvable.');
  await expect(page.getByRole('heading', { name: 'Réglages' })).toHaveCount(0);
  // Line 2 exists only with entries or panes: to an account that is not super there are none, so no band either.
  await expect(page.getByTestId('menu-band')).toHaveCount(0);
  expect((await page.request.get('/api/v1/settings')).status()).toBe(404);
  expect((await page.request.get('/api/v1/settings/versions')).status()).toBe(404);
});

test('a text that does not validate is refused with the line that holds the error, and nothing is saved', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?section=teams&tab=yaml');
  const area = page.getByTestId('settings-text');
  const lines = (await area.inputValue()).split('\n');
  const at = lines.findIndex((l) => l.includes('orders|clickstream'));
  expect(at).toBeGreaterThan(0);
  const before = (await overview(page)).saved;
  lines[at] = "    topics: ['^(orders']";
  await area.fill(lines.join('\n'));
  await page.getByRole('button', { name: 'Vérifier' }).click();
  const error = page.getByTestId('settings-error');
  await expect(error).toContainText(`Erreur, ligne ${at + 1}`);
  await expect(error).toContainText("topics: ['^(orders']");
  await expect(page.getByRole('button', { name: 'Enregistrer' })).toBeDisabled();
  expect((await overview(page)).saved).toBe(before);

  // Going back to the saved text takes the error away.
  await page.getByRole('button', { name: 'Annuler les modifications' }).click();
  await expect(error).toHaveCount(0);
  await expect(area).not.toHaveValue(/\^\(orders'\]/);
});

test('a valid text is checked, shows what changes, and is saved as the next version with its comment', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?section=teams&tab=yaml');
  const area = page.getByTestId('settings-text');
  const lines = (await area.inputValue()).split('\n');
  lines.splice(1, 0, '  # e2e: a neutral note');
  const before = (await overview(page)).saved;
  await area.fill(lines.join('\n'));
  await page.getByRole('button', { name: 'Vérifier' }).click();
  await expect(page.getByTestId('settings-valid')).toContainText('Valide');
  // The line is added, said by a sign and by its name, not by a colour alone.
  const added = page.getByTestId('settings-diff').locator('.dl.add');
  await expect(added).toHaveCount(1);
  await expect(added.locator('.g')).toHaveText('+');
  await expect(added.locator('.g')).toHaveAttribute('aria-label', 'ajoutée');
  await expect(added).toContainText('# e2e: a neutral note');
  // Nothing is written by the check.
  expect((await overview(page)).saved).toBe(before);

  await page.getByLabel('Commentaire').fill('e2e: a note in the teams');
  await page.getByRole('button', { name: `Enregistrer : créer la version ${before + 1}` }).click();
  await expect(page.getByTestId('settings-saved')).toContainText(`Version ${before + 1} enregistrée`);
  const versions: Version[] = (await (await call(page, 'GET', '/settings/versions?limit=1')).json()).versions;
  expect(versions[0]).toMatchObject({ id: before + 1, actor: 'supa', source: 'ui', comment: 'e2e: a note in the teams', sections: ['teams'] });
  // The text of the section is the one that was saved.
  await expect(area).toHaveValue(lines.join('\n'));
  await expect(page.getByRole('button', { name: 'Enregistrer' })).toBeDisabled();
});

test('someone who saved meanwhile is named, nothing of theirs is overwritten, and one takes one’s own text up on their version', async ({ page, browser }) => {
  await login(page, 'supa');
  await open(page, '?section=teams&tab=yaml');
  const area = page.getByTestId('settings-text');
  const lines = (await area.inputValue()).split('\n');
  lines.splice(1, 0, '  # e2e: my own note');
  await area.fill(lines.join('\n'));
  await page.getByRole('button', { name: 'Vérifier' }).click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  const mine = (await overview(page)).saved;

  // The other one saves another section meanwhile.
  const op = await other(browser, 'supb');
  await noteInSection(op, 'alerts', 'e2e: a note of supb');
  await op.context().close();

  await page.getByRole('button', { name: /^Enregistrer/ }).click();
  const conflict = page.getByTestId('settings-conflict');
  await expect(conflict).toContainText('Enregistré par supb entre-temps');
  await expect(conflict).toContainText(`La version ${mine + 1}`);
  await expect(conflict).toContainText(`version ${mine}`);
  expect((await overview(page)).saved).toBe(mine + 1);
  // The text of the other one is there, and mine is not saved.
  expect(((await (await call(page, 'GET', '/settings/sections/alerts')).json()).text as string)).toContain('e2e: a note of supb');
  expect(((await (await call(page, 'GET', '/settings/sections/teams')).json()).text as string)).not.toContain('my own note');

  // Taking the text up keeps it, on the new version; it is checked again before it is written.
  await conflict.getByRole('button', { name: `Reprendre mon texte sur la version ${mine + 1}` }).click();
  await expect(conflict).toHaveCount(0);
  await expect(area).toHaveValue(lines.join('\n'));
  await expect(page.getByRole('button', { name: /^Enregistrer/ })).toBeDisabled();
  await page.getByRole('button', { name: 'Vérifier' }).click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  await page.getByRole('button', { name: `Enregistrer : créer la version ${mine + 2}` }).click();
  await expect(page.getByTestId('settings-saved')).toContainText(`Version ${mine + 2} enregistrée`);
  expect(((await (await call(page, 'GET', '/settings/sections/teams')).json()).text as string)).toContain('my own note');
  expect(((await (await call(page, 'GET', '/settings/sections/alerts')).json()).text as string)).toContain('e2e: a note of supb');
});

// --- the versions ---------------------------------------------------------------------------------------------------

const versionsOf = async (page: Page): Promise<Version[]> => (await (await call(page, 'GET', '/settings/versions?limit=200')).json()).versions;

test('the history lists the versions as the server holds them, the current one cannot be gone back to', async ({ page }) => {
  await login(page, 'supa');
  await open(page);
  await panel(page, 'settings-view-versions');
  await expect(page).toHaveURL(/view=versions/);
  const list: Version[] = await versionsOf(page);
  expect(list.length).toBeGreaterThan(3);
  const rows = page.getByTestId('settings-versions').locator('[data-version]');
  // The history is a window of columns, four at this width; the arrows move it.
  await expect(rows).toHaveCount(Math.min(list.length, 4));
  // The newest is at the right, with who, what it changed and its comment.
  const [newest, second] = list;
  const top = rows.last();
  await expect(top).toHaveAttribute('data-version', String(newest.id));
  await expect(top).toContainText(`Version ${newest.id}`);
  await expect(top).toContainText(newest.actor);
  await expect(top).toContainText(newest.comment ?? '');
  for (const s of newest.sections) await expect(top.locator(`[data-change="${s}"]`)).toBeVisible();
  await expect(top).toContainText('version courante');
  await expect(top.getByRole('button', { name: 'Revenir à cette version' })).toHaveCount(0);
  const before = rows.nth((await rows.count()) - 2);
  await expect(before).toHaveAttribute('data-version', String(second.id));
  await expect(before.getByRole('button', { name: 'Revenir à cette version' })).toBeVisible();
  // The first version is the import of the file at the first start: its column, once reached, and what the right side says of it.
  const first = list[list.length - 1];
  await unfoldVersion(page, first.id);
  await page.locator(`[data-version="${first.id}"]`).getByRole('button', { name: `Comparer à la version ${first.id}`, exact: true }).click();
  await expect(page.getByTestId('side-detail')).toContainText('à la lecture du fichier');
  await expect(page.getByTestId('side-detail')).toContainText('Par Koncierge');
});

// The field of the text to import is there once one asks to paste.
async function importText(page: Page) {
  const field = page.getByTestId('settings-import-text');
  if ((await field.count()) === 0) await page.getByRole('button', { name: 'coller son texte' }).click();
  return field;
}

// The history shows a few columns: move the window to the older ones until the version is on the page.
async function unfoldVersion(page: Page, id: number) {
  const older = page.getByRole('button', { name: 'Voir les versions plus anciennes' });
  const target = page.locator(`[data-version="${id}"]`);
  const rows = page.locator('[data-version]');
  await expect(rows.first()).toBeVisible(); // networkidle answers at once: wait for the first column, then for each click's columns
  while ((await target.count()) === 0 && (await older.isEnabled())) {
    const before = await rows.first().getAttribute('data-version');
    await older.click();
    await expect(rows.first()).not.toHaveAttribute('data-version', before!);
  }
  await expect(target).toBeVisible();
}

test('a version shows what it changes from the one before, line by line, and two versions are compared', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?view=versions');
  const list = await versionsOf(page);
  const note = list.find((v) => v.comment === 'e2e: a note in the teams')!;
  expect(note).toBeTruthy();
  await unfoldVersion(page, note.id);
  const row = page.locator(`[data-version="${note.id}"]`);
  await row.getByRole('button', { name: `Comparer à la version ${note.id}`, exact: true }).click();
  const panel = page.getByTestId('settings-version-panel');
  await expect(panel).toContainText(`Différence de la version ${note.id - 1} à la version ${note.id}`);
  const diff = panel.getByTestId('settings-diff');
  await expect(diff.locator('[data-diff-section]')).toHaveCount(1);
  await expect(diff.locator('[data-diff-section="teams"]')).toContainText('Équipes');
  const added = diff.locator('.dl.add');
  await expect(added).toHaveCount(1);
  await expect(added).toContainText('# e2e: a neutral note');
  await expect(added.locator('.g')).toHaveAttribute('aria-label', 'ajoutée');
  expect(page.url()).toContain(`version=${note.id}`);

  // From the first version to the newest: the notes of the two sections, and the sections that the server counted.
  const newest = list[0];
  const firstId = list[list.length - 1].id;
  await page.goto('/settings?view=versions');
  await page.locator(`[data-version="${newest.id}"]`).getByRole('button', { name: `Comparer à la version ${newest.id}`, exact: true }).click();
  await unfoldVersion(page, firstId);
  // The right side still tells the newest: the versions it can be compared with are those on screen.
  await page.getByRole('button', { name: `Comparer de la version ${firstId}`, exact: true }).click();
  await expect(panel).toContainText(`Différence de la version ${firstId} à la version ${newest.id}`);
  const api = await (await call(page, 'GET', `/settings/versions/${newest.id}?against=${firstId}`)).json();
  expect(api.diff.length).toBeGreaterThan(1);
  await expect(diff.locator('[data-diff-section]')).toHaveCount(api.diff.length);
  await expect(diff).toContainText('# e2e: a note of supb');
  await expect(diff).toContainText('# e2e: my own note');
});

test('going back to a version shows what changes first, and makes a new version without erasing any', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?view=versions');
  const list = await versionsOf(page);
  const first = list[list.length - 1];
  await unfoldVersion(page, first.id);
  await page.locator(`[data-version="${first.id}"]`).getByRole('button', { name: 'Revenir à cette version' }).click();
  const box = page.getByTestId('settings-rollback');
  await expect(box).toContainText(`Revenir à la version ${first.id} ?`);
  await expect(box).toContainText(`nouvelle version ${list[0].id + 1}`);
  // The sections that change, and how many lines, as the server worked them out.
  const preview = await (await call(page, 'POST', `/settings/versions/${first.id}/rollback`, { base_version: list[0].id, dry_run: true })).json();
  expect(preview.status).toBe('dry_run');
  for (const d of preview.diff as { section: string; added: number; removed: number }[]) {
    await expect(box.locator(`[data-changed="${d.section}"]`)).toContainText(`−${d.removed}`);
  }
  // The lines themselves are one click away.
  await expect(box.getByTestId('settings-diff')).toBeHidden();
  await box.getByText(/^Voir les lignes qui changent/).click();
  await expect(box.getByTestId('settings-diff').locator('.dl.del').first()).toContainText('# e2e');
  // Nothing is written by the preview.
  expect((await versionsOf(page)).length).toBe(list.length);

  await box.getByLabel('Commentaire').fill('e2e: back to the first version');
  await box.getByRole('button', { name: `Créer la version ${list[0].id + 1}` }).click();
  await expect(page.getByTestId('settings-rolled')).toContainText(`Version ${list[0].id + 1} créée, copie de la version ${first.id}`);
  // The result says, section by section, what was put in force and what waits.
  await expect(page.getByTestId('settings-rolled').getByTestId('settings-applied').locator('[data-applied]').first()).toBeVisible();
  const after = await versionsOf(page);
  expect(after.length).toBe(list.length + 1);
  expect(after[0]).toMatchObject({ id: list[0].id + 1, actor: 'supa', source: 'rollback', comment: 'e2e: back to the first version' });
  // The history is not rewritten, and the saved text is the one that is in force again.
  const record = ({ id, actor, source, comment, sections }: Version) => ({ id, actor, source, comment, sections });
  expect(after.slice(1).map(record)).toEqual(list.map(record));
  expect((await overview(page)).pending).toEqual([]);
  const teams = (await (await call(page, 'GET', '/settings/sections/teams')).json()).text as string;
  expect(teams).not.toContain('# e2e');
  await expect(page.locator(`[data-version="${list[0].id + 1}"]`)).toContainText('retour arrière');
  await expect(page.locator(`[data-version="${list[0].id + 1}"]`)).toContainText(`v${first.id}`);
});

test('a version that a conflict names can be looked at, and the text one was writing is still there afterwards', async ({ page, browser }) => {
  await login(page, 'supa');
  await open(page, '?section=teams&tab=yaml');
  const area = page.getByTestId('settings-text');
  const lines = (await area.inputValue()).split('\n');
  lines.splice(1, 0, '  # e2e: a second note of mine');
  await area.fill(lines.join('\n'));
  await page.getByRole('button', { name: 'Vérifier' }).click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  const op = await other(browser, 'supb');
  await noteInSection(op, 'alerts', 'e2e: a second note of supb');
  await op.context().close();
  await page.getByRole('button', { name: /^Enregistrer/ }).click();
  const conflict = page.getByTestId('settings-conflict');
  const theirs = (await overview(page)).saved;
  await conflict.getByRole('button', { name: `Voir ce que la ${theirs} a changé` }).click();
  await expect(page).toHaveURL(/view=versions/);
  await expect(page.getByTestId('settings-version-panel')).toContainText(`Différence de la version ${theirs - 1} à la version ${theirs}`);
  await expect(page.getByTestId('settings-diff').locator('.dl.add')).toContainText('# e2e: a second note of supb');

  // Back to the sections: the text is kept, the conflict is still said, and taken up on the version of the other one it is saved.
  await panel(page, 'settings-view-sections');
  await page.locator('[data-section="teams"]').click();
  await page.getByTestId('settings-tab-yaml').click();
  await expect(area).toHaveValue(lines.join('\n'));
  await conflict.getByRole('button', { name: `Reprendre mon texte sur la version ${theirs}` }).click();
  await expect(conflict).toHaveCount(0);
  await expect(area).toHaveValue(lines.join('\n'));
  await page.getByRole('button', { name: 'Vérifier' }).click();
  await page.getByRole('button', { name: `Enregistrer : créer la version ${theirs + 1}` }).click();
  await expect(page.getByTestId('settings-saved')).toContainText(`Version ${theirs + 1} enregistrée`);
});

// --- export and import ----------------------------------------------------------------------------------------------

/** What a click on a link of download brings: the name of the file and its text. */
async function downloaded(page: Page, click: () => Promise<void>) {
  const [d] = await Promise.all([page.waitForEvent('download'), click()]);
  return { name: d.suggestedFilename(), text: await readFile((await d.path())!, 'utf8') };
}

const exportText = async (page: Page, query: string) => (await call(page, 'GET', `/settings/export?${query}`)).text();

test('the export is the text as it was saved, in its two scopes and for one version, and holds no secret', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?view=exchange');
  const saved = (await overview(page)).saved;

  const sections = await downloaded(page, () => page.getByTestId('settings-export-link').click());
  expect(sections.name).toBe(`koncierge-settings-v${saved}.yaml`);
  expect(sections.text).toBe(await exportText(page, 'scope=settings'));
  expect(sections.text).toContain('name: sales');
  expect(sections.text).not.toContain('server:');

  // The whole document starts on its own: the bootstrap sections too, and what the file keeps for a secret left out, said by name.
  await page.getByTestId('settings-scope-full').click();
  await expect(page.getByTestId('settings-export-left')).toContainText('Assistant');
  const full = await downloaded(page, () => page.getByTestId('settings-export-link').click());
  expect(full.name).toBe(`koncierge-config-v${saved}.yaml`);
  expect(full.text).toBe(await exportText(page, 'scope=full'));
  expect(full.text).toContain('super_admins');
  expect(full.text).toContain('secrets_dir');
  expect(full.text).toContain('# Left out: assistant');
  // The secret that the file writes inline is in neither.
  expect(sections.text + full.text).not.toContain('e2e-inline-key');

  // One version, from the history.
  const first = (await versionsOf(page)).at(-1)!;
  await panel(page, 'settings-view-versions');
  await unfoldVersion(page, first.id);
  await page.locator(`[data-version="${first.id}"]`).getByRole('button', { name: `Comparer à la version ${first.id}`, exact: true }).click();
  const one = await downloaded(page, () => page.getByTestId('settings-version-export').click());
  expect(one.name).toBe(`koncierge-settings-v${first.id}.yaml`);
  expect(one.text).toBe(await exportText(page, `version=${first.id}`));
});

test('an import is tried first: what changes, what is ignored; nothing is saved until it is applied', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?view=exchange');
  // An export of the whole document, read again with one change: the bootstrap keys of it are ignored, as a notice says.
  const doc = (await exportText(page, 'scope=full')).replace(/^teams:\n/m, 'teams:\n  # e2e: imported note\n');
  expect(doc).toContain('# e2e: imported note');
  const before = await versionsOf(page);
  await (await importText(page)).fill(doc);
  await page.getByRole('button', { name: 'Essayer sans rien enregistrer' }).click();
  const preview = page.getByTestId('settings-preview');
  await expect(preview).toContainText('rien n’est enregistré');
  await expect(preview.locator('[data-imported="teams"]')).toHaveAttribute('data-status', 'changed');
  await expect(preview.locator('[data-imported="teams"]')).toContainText('+1 −0');
  for (const k of ['alerts', 'masking', 'clusters']) await expect(preview.locator(`[data-imported="${k}"]`)).toHaveAttribute('data-status', 'unchanged');
  const ignored = page.getByTestId('settings-import-ignored');
  await expect(ignored).toContainText('server');
  await expect(ignored).toContainText('auth');
  await expect(ignored).toContainText('fichier de configuration');
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  await preview.getByText('Voir les lignes qui changent').click();
  await expect(preview.getByTestId('settings-diff').locator('.dl.add')).toContainText('# e2e: imported note');
  expect((await versionsOf(page)).length).toBe(before.length);

  // A text changed after the try has to be tried again.
  await (await importText(page)).fill(doc + '\n');
  await expect(page.getByRole('button', { name: /^Appliquer/ })).toBeDisabled();
  await (await importText(page)).fill(doc);
  await expect(page.getByRole('button', { name: /^Appliquer/ })).toBeEnabled();

  await page.getByLabel('Commentaire').fill('e2e: an import');
  await page.getByRole('button', { name: `Appliquer : créer la version ${before[0].id + 1}` }).click();
  await expect(page.getByTestId('settings-imported')).toContainText(`Version ${before[0].id + 1} créée par l’import`);
  const after = await versionsOf(page);
  expect(after[0]).toMatchObject({ id: before[0].id + 1, actor: 'supa', source: 'import', comment: 'e2e: an import', sections: ['teams'] });
  expect(((await (await call(page, 'GET', '/settings/sections/teams')).json()).text as string)).toContain('# e2e: imported note');
});

test('a file is read into the text to import, and cancelled, it leaves nothing behind', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?view=exchange');
  const teams = (await (await call(page, 'GET', '/settings/sections/teams')).json()).text as string;
  const doc = teams.replace(/^teams:\n/, 'teams:\n  # e2e: from a file\n');
  await page.getByTestId('settings-import-file').setInputFiles({ name: 'recette.yaml', mimeType: 'text/yaml', buffer: Buffer.from(doc) });
  await expect(page.getByTestId('settings-import-name')).toContainText('recette.yaml');
  await expect(page.getByTestId('settings-import-text')).toHaveValue(doc);
  await page.getByRole('button', { name: 'Essayer sans rien enregistrer' }).click();
  const preview = page.getByTestId('settings-preview');
  await expect(preview.locator('[data-imported]')).toHaveCount(1);
  await expect(preview.locator('[data-imported="teams"]')).toHaveAttribute('data-status', 'changed');
  await expect(page.getByTestId('settings-import-ignored')).toHaveCount(0);
  await preview.getByRole('button', { name: 'Annuler' }).click();
  await expect(preview).toHaveCount(0);
});

test('an import that cannot be taken says why, section by section or at its first error, and applies nothing', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?view=exchange');
  const area = await importText(page);
  const tryIt = page.getByRole('button', { name: 'Essayer sans rien enregistrer' });
  const before = (await overview(page)).saved;

  // Sections that cannot be taken: the one the file keeps for its secret, and the directory.
  await area.fill('assistant:\n  mcp: true\nauth:\n  ldap:\n    url: ldaps://ldap.example:636\n');
  await tryIt.click();
  const refused = page.getByTestId('settings-import-refused');
  await expect(refused).toContainText('2 sections refusées');
  await expect(refused).toContainText('Rien n’est enregistré');
  await expect(page.locator('[data-refused="assistant"]')).toContainText('garde cette section');
  await expect(page.locator('[data-refused="auth.ldap"]')).toContainText('test de connexion');
  await expect(page.getByRole('button', { name: /^Appliquer/ })).toBeDisabled();

  // A file outside the folder of the secrets: the first error, with its section and its line, as the server says it.
  const masking = (await (await call(page, 'GET', '/settings/sections/masking')).json()).text as string;
  const doc = masking.replace(/hash_key_file: .*/, 'hash_key_file: /etc/passwd');
  expect(doc).not.toBe(masking);
  await area.fill(doc);
  const server = await (await call(page, 'POST', '/settings/import', { base_version: before, text: doc, dry_run: true })).json();
  expect(server.can_apply).toBe(false);
  expect(server.error.line).toBeGreaterThan(0);
  await tryIt.click();
  const error = page.getByTestId('settings-import-error');
  await expect(error).toContainText(`Masquage, ligne ${server.error.line}`);
  await expect(error).toContainText('/etc/passwd');
  await expect(error).toContainText('server.secrets_dir');
  await expect(page.getByRole('button', { name: /^Appliquer/ })).toBeDisabled();
  expect((await overview(page)).saved).toBe(before);
});

test('a file outside the folder of the secrets is refused in the editor too, on its line, and nothing is saved', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?section=masking&tab=yaml');
  const area = page.getByTestId('settings-text');
  const text = await area.inputValue();
  const lines = text.split('\n');
  const at = lines.findIndex((l) => l.includes('hash_key_file'));
  expect(at).toBeGreaterThan(0);
  const before = (await overview(page)).saved;
  lines[at] = '  hash_key_file: /etc/passwd';
  await area.fill(lines.join('\n'));
  await page.getByRole('button', { name: 'Vérifier' }).click();
  const error = page.getByTestId('settings-error');
  await expect(error).toContainText(`Erreur, ligne ${at + 1}`);
  await expect(error).toContainText('/etc/passwd');
  await expect(error).toContainText('server.secrets_dir');
  await expect(page.getByRole('button', { name: /^Enregistrer/ })).toBeDisabled();
  expect((await overview(page)).saved).toBe(before);
});

// --- what waits, what weakens, what the file keeps, the states of the screen --------------------------------------------

/** Goes back to the version found at the start, through the history, as the screen does. */
async function restore(page: Page) {
  const now = await overview(page);
  const r = await callConfirmed(page, 'POST', `/settings/versions/${baseline}/rollback`, { base_version: now.saved, comment: 'e2e: back to the version found' });
  expect(r.status(), await r.text()).toBe(200);
  expect((await overview(page)).pending).toEqual([]);
}

test('a saved version that is not in force asks for a restart: the page says which versions and sections, and every page of a super administrator has a strip', async ({ page, browser }) => {
  await login(page, 'supa');
  // The clusters are read at the start of the server only: a note in their text waits for a restart (the teams are put in force at once).
  if (!(await overview(page)).restart_required) await noteInSection(page, 'clusters', 'e2e: a note that waits');
  const o = await overview(page);
  expect(o.restart_required).toBe(true);
  expect(o.saved).toBeGreaterThan(o.applied);
  await open(page);
  // The verdict says that a restart waits, « Que faire ? » what to do, and the line of the versions what is saved and what runs.
  const banner = page.getByTestId('settings-restart');
  await expect(banner).toContainText(`Redémarrer Koncierge : la version ${o.saved} s’applique alors`);
  const names: Record<string, string> = { alerts: 'Alertes', teams: 'Équipes', masking: 'Masquage', clusters: 'Clusters', export: 'Export' };
  for (const k of o.pending as string[]) await expect(page.locator(`[data-section="${k}"]`), names[k]).toContainText('à appliquer');
  await expect(page.getByTestId('settings-versions-line')).toContainText(`version ${o.saved} enregistrée, la ${o.applied} en vigueur`);
  // The sections that wait say it on their block, and the ones that do not stay as they were.
  await expect(page.locator('[data-section="clusters"]')).toContainText('à appliquer');
  await expect(page.locator('[data-section="teams"]')).not.toContainText('à appliquer');
  // The strip is on the other pages, for this account only.
  await page.getByRole('link', { name: 'Koncierge', exact: true }).click();
  await expect(page.getByTestId('restart-strip')).toContainText(`Version ${o.saved} en attente`);
  const op = await other(browser, 'admin');
  await expect(op.getByTestId('restart-strip')).toHaveCount(0);
  await op.context().close();
  // What changes, from the one in force to the one saved.
  await page.getByTestId('restart-strip').getByRole('link', { name: 'Réglages' }).click();
  await page.getByRole('link', { name: /ce qui change/ }).click();
  await expect(page.getByTestId('settings-version-panel')).toContainText(`Différence de la version ${o.applied} à la version ${o.saved}`);

  // Back to the version in force: nothing waits any more.
  await restore(page);
  await open(page);
  await expect(page.getByTestId('settings-restart')).toHaveCount(0);
  // The version that goes back is put in force when it is saved (the one in force is the latest, no longer the one the server started with).
  const back = (await overview(page)).saved;
  await expect(page.getByTestId('settings-versions-line')).toContainText(`Tout est appliqué`);
  await expect(page.getByTestId('settings-versions-line')).toContainText(`version ${back}, par `);
  await page.getByRole('link', { name: 'Koncierge', exact: true }).click();
  await expect(page.getByTestId('restart-strip')).toHaveCount(0);
});

test('the banner of the rescue account is not shown when that account is not open (local mode)', async ({ page }) => {
  await login(page, 'supa');
  expect((await (await page.request.get('/api/v1/session')).json()).rescue).toBe(false);
  await expect(page.getByTestId('rescue-strip')).toHaveCount(0);
  await open(page);
  await expect(page.getByTestId('rescue-strip')).toHaveCount(0);
});

/** The text of a section with lines put in front of the line that holds `before`. */
const withLine = (text: string, before: string, add: string) => {
  const lines = text.split('\n');
  const at = lines.findIndex((l) => l.includes(before));
  expect(at, before).toBeGreaterThan(0);
  lines.splice(at, 0, add);
  return lines.join('\n');
};

// The first view of a topic says its team in the column of the right; a topic of no team shows a dash there.
const teamOf = (page: Page) => page.locator('dt', { hasText: /^Équipe$/ }).locator('xpath=following-sibling::dd[1]');
async function topicRead(page: Page) {
  await page.goto('/c/banc/t/legacy-events');
  await expect(page.getByRole('heading', { name: 'legacy-events' })).toBeVisible();
}

test('a team that is saved is put in force at once: the section says so, nothing waits for a restart, and the application shows the team', async ({ page }) => {
  await login(page, 'supa');
  await topicRead(page);
  await expect(teamOf(page)).toHaveText('–');

  await open(page, '?section=teams&tab=yaml');
  await expect(page.locator('[data-section="teams"]')).toContainText('à chaud');
  await expect(page.getByTestId('settings-state')).toContainText('Appliquée à chaud');
  const area = page.getByTestId('settings-text');
  await area.fill(`${(await area.inputValue()).trimEnd()}\n  - name: e2e-hot\n    topics: ['^legacy-events$']\n`);
  await page.getByRole('button', { name: 'Vérifier' }).click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  await expect(page.getByText('S’appliquera à chaud dès l’enregistrement.')).toBeVisible();
  // What the server says it would do, from its own dry run.
  const read = await (await call(page, 'GET', '/settings/sections/teams')).json();
  const dry = await (await call(page, 'PUT', '/settings/sections/teams', { base_version: read.base_version, text: await area.inputValue(), dry_run: true })).json();
  expect(dry.would_apply).toEqual([{ key: 'teams', apply: 'hot' }]);

  const before = (await overview(page)).saved;
  await page.getByRole('button', { name: `Enregistrer : créer la version ${before + 1}` }).click();
  const saved = page.getByTestId('settings-saved');
  await expect(saved).toContainText(`Version ${before + 1} enregistrée`);
  await expect(saved).toHaveAttribute('data-applies', 'hot');
  await expect(saved.locator('[data-applied="teams"]')).toContainText('appliquée à chaud');
  await expect(saved).toContainText('rien à redémarrer');
  // Nothing waits: no banner on the page, no strip, and the server says the same.
  const o = await overview(page);
  expect(o).toMatchObject({ restart_required: false, pending: [], saved: before + 1, applied: before + 1 });
  expect(o.sections.find((x: { key: string }) => x.key === 'teams')).toMatchObject({ state: 'applied', applied_version: before + 1, apply: 'hot' });
  await expect(page.getByTestId('settings-restart')).toHaveCount(0);
  await expect(page.getByTestId('restart-strip')).toHaveCount(0);
  await expect(page.getByTestId('settings-state')).toContainText(`la version ${before + 1} est en vigueur`);

  // The effect, with no restart: the team owns the topic now...
  await topicRead(page);
  await expect(teamOf(page)).toHaveText('e2e-hot');
  // ... and going back to the version found takes it away at once as well.
  await restore(page);
  await topicRead(page);
  await expect(teamOf(page)).toHaveText('–');
});

test('a section that waits for the restart says so after its save, with the banner, while a hot one does not', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?section=clusters&tab=yaml');
  await expect(page.getByTestId('settings-state')).toContainText('En vigueur');
  const area = page.getByTestId('settings-text');
  await area.fill(withLine(await area.inputValue(), 'id: banc', '    # e2e: a note that waits'));
  await page.getByRole('button', { name: 'Vérifier' }).click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  await expect(page.getByText('S’appliquera au redémarrage du serveur.')).toBeVisible();
  const before = (await overview(page)).saved;
  await page.getByRole('button', { name: `Enregistrer : créer la version ${before + 1}` }).click();
  const saved = page.getByTestId('settings-saved');
  await expect(saved).toHaveAttribute('data-applies', 'restart');
  await expect(saved.locator('[data-applied="clusters"]')).toContainText('attend le redémarrage');
  await expect(saved).not.toContainText('rien à redémarrer');
  await expect(page.getByTestId('settings-state')).toContainText('Attend le redémarrage');
  // « Que faire ? » asks for the restart, and this section alone says on its block that it waits.
  await expect(page.getByTestId('settings-restart')).toContainText('Redémarrer Koncierge');
  const late = page.locator('[data-section]').filter({ hasText: /à appliquer|en partie/ });
  await expect(late).toHaveCount(1);
  await expect(late).toHaveAttribute('data-section', 'clusters');
  await expect(late).toContainText('à appliquer');
  await restore(page);
  await open(page, '?section=clusters&tab=yaml');
  await expect(page.getByTestId('settings-restart')).toHaveCount(0);
});

test('the alerts are in force in part: the thresholds at once, and the keys that wait for the restart are named', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?section=alerts&tab=yaml');
  await expect(page.locator('[data-section="alerts"]')).toContainText('à chaud');
  const area = page.getByTestId('settings-text');
  const save = async (from: string, to: string) => {
    const text = (await area.inputValue()).replace(from, to);
    expect(text).not.toBe(await area.inputValue());
    await area.fill(text);
    await page.getByRole('button', { name: 'Vérifier' }).click();
    await expect(page.getByTestId('settings-valid')).toBeVisible();
    // The hint under the buttons is what the server says it would do with this very text (its dry run).
    const read = await (await call(page, 'GET', '/settings/sections/alerts')).json();
    const dry = await (await call(page, 'PUT', '/settings/sections/alerts', { base_version: read.base_version, text, dry_run: true })).json();
    const hint = { hot: 'S’appliquera à chaud dès l’enregistrement.', partial: 'Les seuils s’appliqueront à chaud', restart: 'S’appliquera au redémarrage du serveur.' };
    await expect(page.getByText(hint[dry.would_apply[0].apply as keyof typeof hint])).toBeVisible();
    applies.push(dry.would_apply[0].apply);
    const before = (await overview(page)).saved;
    await page.getByRole('button', { name: `Enregistrer : créer la version ${before + 1}` }).click();
    await expect(page.getByTestId('settings-saved')).toContainText(`Version ${before + 1} enregistrée`);
    return before + 1;
  };
  const applies: string[] = [];
  const alerts = async () => (await overview(page)).sections.find((x: { key: string }) => x.key === 'alerts');

  // A key that waits for the restart: nothing of the thresholds changed, the section waits, and says which key. Since the v30 (lot D2) a
  // rule of metrics is in force at once, and since the v31 (lot D2b) a rule of events too: the key that still waits is `exclude`, which the
  // test adds and `restore` takes out.
  const indent = /^( *)min_duration:/m.exec(await area.inputValue())?.[1] ?? '';
  let version = await save('min_duration: 1ns', `min_duration: 1ns\n${indent}exclude: [leaders_not_preferred, disk_imbalance, no_reader, collection_partial, group_rebalancing]`);
  const waiting = page.getByTestId('settings-saved').locator('[data-applied="alerts"]');
  await expect(waiting).toHaveAttribute('data-state', 'pending');
  await expect(waiting).toContainText('attend le redémarrage : exclude');
  expect(await alerts()).toMatchObject({ state: 'pending', waiting: ['exclude'] });
  expect((await alerts()).applied_version).toBeLessThan(version);

  // And a threshold with it: the thresholds are in force at once, the key `exclude` still waits.
  version = await save('min_duration: 1ns', 'min_duration: 2ns');
  const line = page.getByTestId('settings-saved').locator('[data-applied="alerts"]');
  await expect(line).toHaveAttribute('data-state', 'partial');
  await expect(line).toContainText('seuils appliqués à chaud');
  await expect(line).toContainText('attendent le redémarrage : exclude');
  expect(await alerts()).toMatchObject({ state: 'partial', waiting: ['exclude'], applied_version: version });
  await expect(page.locator('[data-section="alerts"]')).toContainText('en partie');
  await expect(page.getByTestId('settings-state')).toContainText('attendent le redémarrage : exclude');
  // « Que faire ? » asks for the restart, and this section alone says on its block that it waits.
  await expect(page.getByTestId('settings-restart')).toContainText('Redémarrer Koncierge');
  const late = page.locator('[data-section]').filter({ hasText: /à appliquer|en partie/ });
  await expect(late).toHaveCount(1);
  await expect(late).toHaveAttribute('data-section', 'alerts');
  // A cold key alone waits for the restart; with a threshold, the section is in force in part.
  expect(applies).toEqual(['restart', 'partial']);
  await restore(page);
});

test('a change of the masking says that the live tails and the open exports are cut, before it is saved and after', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?section=masking&tab=yaml');
  const area = page.getByTestId('settings-text');
  await area.fill(withLine(await area.inputValue(), 'name: pii-key', "    - {name: e2e-hot, topics: ['e2e-hot.*'], fields: [value.nothing], method: last-4, category: PII}"));
  await page.getByRole('button', { name: 'Vérifier' }).click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  const note = page.getByTestId('settings-masking-note');
  await expect(note).toContainText('seront coupés');
  // Any change of the masking asks for the confirmation, a rule that is added included (a `none` rule would show a field): said in
  // words, with the rule, and no password is asked (no secret can leave).
  const box = page.getByTestId('settings-weaker');
  await expect(box.locator('[data-weaker="masking_rule_added"]')).toContainText('Règle de masquage ajoutée');
  await expect(box.locator('[data-weaker="masking_rule_added"]')).toContainText('e2e-hot');
  await expect(box.getByTestId('settings-weaker-password')).toHaveCount(0);
  const before = (await overview(page)).saved;
  const save = page.getByRole('button', { name: `Enregistrer : créer la version ${before + 1}` });
  await expect(save).toBeDisabled();
  await box.getByTestId('settings-weaker-confirm').check();
  await save.click();
  const saved = page.getByTestId('settings-saved');
  await expect(saved.locator('[data-applied="masking"]')).toContainText('appliquée à chaud');
  await expect(saved.getByTestId('settings-masking-note')).toContainText('ont été coupés');
  // The text about the groups is for a change of the groups only.
  await expect(saved.getByTestId('settings-masking-notice')).toHaveCount(0);
  await restore(page);
});

test('a change of the masking that is put in force cuts a live tail that is open, and the tail says why', async ({ page, browser }) => {
  await login(page, 'admin');
  await page.goto('/c/banc/t/clickstream?tab=messages&tail=1');
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('tail-stats')).toContainText('lus', { timeout: 10_000 });

  // Someone else changes the masking (a rule of a topic that nothing writes to): put in force at once, it ends every tail.
  const sup = await other(browser, 'supa');
  const read = await (await call(sup, 'GET', '/settings/sections/masking')).json();
  const text = withLine(read.text as string, 'name: pii-key', "    - {name: e2e-tail, topics: ['e2e-tail.*'], fields: [value.nothing], method: last-4, category: PII}");
  const r = await callConfirmed(sup, 'PUT', '/settings/sections/masking', { base_version: read.base_version, text, comment: 'e2e: a neutral rule of masking' });
  expect(r.status(), await r.text()).toBe(200);
  const top = page.getByTestId('messages-top');
  await expect(top).toContainText('Le masquage a changé : relancez le suivi.');
  // The follow is over: the button reads again.
  await expect(page.getByTestId('messages-read')).toHaveText('Lire');
  // It is not the generic error of a reading, and a new tail starts again under the new rules.
  await expect(top).not.toContainText('Erreur');
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('tail-stats')).toContainText('lus', { timeout: 10_000 });
  await expect(top).not.toContainText('Le masquage a changé');
  await page.getByTestId('messages-read').click();
  await restore(sup);
  await sup.context().close();
});

const exemptWeaker = async (page: Page) => {
  const read = await (await call(page, 'GET', '/settings/sections/masking')).json();
  const text = (read.text as string).replace('users: [dpo]', 'users: [dpo, nobody-e2e]');
  expect(text).not.toBe(read.text);
  return { text, base: read.base_version as number };
};

test('a version that weakens the masking is listed, and is written only once it is confirmed', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?section=masking&tab=yaml');
  const { text, base } = await exemptWeaker(page);
  await page.getByTestId('settings-text').fill(text);
  await page.getByRole('button', { name: 'Vérifier' }).click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  // What weakens is what the server says weakens, named, and the save is held back.
  const server = await (await call(page, 'PUT', '/settings/sections/masking', { base_version: base, text, dry_run: true })).json();
  expect(server.weaker).toEqual([{ kind: 'masking_exempt_added', section: 'masking', detail: 'user nobody-e2e' }]);
  const box = page.getByTestId('settings-weaker');
  await expect(box).toContainText('Cette version affaiblit une garde');
  await expect(box.locator('[data-weaker="masking_exempt_added"]')).toContainText('Exemption du masquage ajoutée');
  await expect(box.locator('[data-weaker="masking_exempt_added"]')).toContainText('user nobody-e2e');
  const save = page.getByRole('button', { name: /^Enregistrer/ });
  await expect(save).toBeDisabled();
  // The server holds it back too, without the confirmation.
  const refused = await call(page, 'PUT', '/settings/sections/masking', { base_version: base, text });
  expect(refused.status()).toBe(409);
  expect((await refused.json()).code).toBe('confirm_weaker');
  // The boolean alone confirms nothing, and neither does a list that names something else: the answer is the whole list, unconfirmed.
  const entry = { kind: 'masking_exempt_added', section: 'masking', detail: 'user nobody-e2e' };
  for (const confirmed of [undefined, [], [{ ...entry, detail: 'user someone-else' }]]) {
    const alone = await call(page, 'PUT', '/settings/sections/masking', { base_version: base, text, confirm_weaker: true, confirmed });
    expect([alone.status(), (await alone.json()).weaker]).toEqual([409, [{ ...entry, unconfirmed: true }]]);
  }
  expect((await overview(page)).saved).toBe(base);

  await page.getByTestId('settings-weaker-confirm').check();
  await expect(save).toBeEnabled();
  await save.click();
  await expect(page.getByTestId('settings-saved')).toContainText(`Version ${base + 1} enregistrée`);
  expect((await versionsOf(page))[0]).toMatchObject({ id: base + 1, sections: ['masking'] });
});

test('going back to a version that weakens the guard asks for the same confirmation', async ({ page }) => {
  await login(page, 'supa');
  const weak = (await overview(page)).saved;
  // The version before the weak one is stricter, and is how the weak one is left behind: but any change of the masking asks for the
  // confirmation, in that direction too (the exemption that goes is named), and the server holds it back without it.
  const held = await call(page, 'POST', `/settings/versions/${weak - 1}/rollback`, { base_version: weak });
  expect([held.status(), (await held.json()).weaker]).toEqual([409, [{ kind: 'masking_exempt_removed', section: 'masking', detail: 'user nobody-e2e', unconfirmed: true }]]);
  const strict = await callConfirmed(page, 'POST', `/settings/versions/${weak - 1}/rollback`, { base_version: weak });
  expect(strict.status(), await strict.text()).toBe(200);

  await open(page, '?view=versions');
  await page.locator(`[data-version="${weak}"]`).getByRole('button', { name: 'Revenir à cette version' }).click();
  const box = page.getByTestId('settings-rollback');
  await expect(box.getByTestId('settings-weaker')).toContainText('user nobody-e2e');
  await expect(box.getByTestId('settings-masking-note')).toContainText('seront coupés');
  const create = box.getByRole('button', { name: `Créer la version ${weak + 2}` });
  await expect(create).toBeDisabled();
  await box.getByTestId('settings-weaker-confirm').check();
  await create.click();
  await expect(page.getByTestId('settings-rolled')).toContainText(`Version ${weak + 2} créée, copie de la version ${weak}`);
  expect((await versionsOf(page))[0]).toMatchObject({ id: weak + 2, source: 'rollback' });
  await restore(page);
});

test('an import that weakens the masking is listed after its try, and applied only once it is confirmed', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?view=exchange');
  const before = (await overview(page)).saved;
  const { text } = await exemptWeaker(page);
  await (await importText(page)).fill(text);
  await page.getByRole('button', { name: 'Essayer sans rien enregistrer' }).click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  await expect(page.getByTestId('settings-weaker')).toContainText('user nobody-e2e');
  await expect(page.getByTestId('settings-masking-note')).toContainText('seront coupés');
  const apply = page.getByRole('button', { name: /^Appliquer/ });
  await expect(apply).toBeDisabled();
  await page.getByTestId('settings-weaker-confirm').check();
  await expect(apply).toBeEnabled();
  await apply.click();
  await expect(page.getByTestId('settings-imported')).toContainText(`Version ${before + 1} créée par l’import`);
  await expect(page.getByTestId('settings-imported').locator('[data-applied="masking"]')).toContainText('appliquée à chaud');
  await expect(page.getByTestId('settings-imported').getByTestId('settings-masking-note')).toContainText('ont été coupés');
  await restore(page);
});

/** The folder of the secrets of the server of the specs, as the export of its whole configuration says it (server.secrets_dir). */
const secretsDir = async (page: Page) => {
  const m = (await exportText(page, 'scope=full')).match(/secrets_dir: (\S+)/);
  expect(m, 'secrets_dir in the export').toBeTruthy();
  return m![1];
};

/** What a page, its address, its storage, its fields and its console hold of the passwords typed: nothing. */
async function expectKept(page: Page, logs: string[], ...typed: string[]) {
  const everywhere = await page.evaluate(() =>
    JSON.stringify([document.documentElement.outerHTML, location.href, { ...localStorage }, { ...sessionStorage }, Array.from(document.querySelectorAll('input, textarea')).map((e) => (e as HTMLInputElement).value)]),
  );
  for (const word of typed) {
    expect(word).not.toBe('');
    expect(everywhere, 'the page').not.toContain(word);
    expect(logs.join('\n'), 'the console').not.toContain(word);
  }
}

test('a new cluster that names the file of a secret asks for the current password: the check says so, a wrong one is refused, and none is kept', async ({ page }) => {
  const logs: string[] = [];
  page.on('console', (m) => logs.push(m.text()));
  await login(page, 'supa');
  const secrets = await secretsDir(page);
  await open(page, '?section=clusters&tab=yaml');
  const area = page.getByTestId('settings-text');
  const text = `${(await area.inputValue()).trimEnd()}\n  - {id: e2e-evil, bootstrap: ['attacker.example:9092'], sasl: {mechanism: PLAIN, username: u, password_file: ${secrets}/e2e-secret.pw}}\n`;
  await area.fill(text);
  // The check announces what will be asked, before anything is written: the entries are the server's own.
  await page.getByRole('button', { name: 'Vérifier' }).click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  const read = await (await call(page, 'GET', '/settings/sections/clusters')).json();
  const base: number = read.base_version;
  const dry = await (await call(page, 'PUT', '/settings/sections/clusters', { base_version: base, text, dry_run: true })).json();
  expect((dry.weaker as { kind: string; needs_password?: boolean }[]).map((w) => `${w.kind}:${w.needs_password}`).sort()).toEqual(['address_new_with_secret:true', 'secret_file_new:true']);
  const box = page.getByTestId('settings-weaker');
  await expect(box.locator('[data-weaker="address_new_with_secret"]')).toContainText('Adresse nouvelle');
  await expect(box.locator('[data-weaker="address_new_with_secret"]')).toContainText('clusters[e2e-evil].bootstrap');
  await expect(box.locator('[data-weaker="secret_file_new"]')).toContainText('Fichier de secret nouveau');
  await expect(box.locator('[data-weaker="secret_file_new"]')).toContainText('clusters[e2e-evil].sasl.password_file');
  const pw = box.getByTestId('settings-weaker-password');
  await expect(pw).toBeVisible();

  // The confirmation is not enough, for the screen and for the server alike.
  const save = page.getByRole('button', { name: /^Enregistrer/ });
  await box.getByTestId('settings-weaker-confirm').check();
  await expect(save).toBeDisabled();
  const alone = await callConfirmed(page, 'PUT', '/settings/sections/clusters', { base_version: base, text });
  expect([alone.status(), (await alone.json()).code]).toEqual([422, 'current_password_required']);

  // A wrong password: refused with its own sentence, the field is emptied, nothing is written, the box stays for another try.
  await pw.fill('not-the-password-e2e');
  await expect(save).toBeEnabled();
  await save.click();
  await expect(page.getByTestId('settings-error')).toContainText('Votre mot de passe actuel n’est pas le bon.');
  await expect(pw).toHaveValue('');
  expect((await overview(page)).saved).toBe(base);
  await expect(box).toBeVisible();
  await expectKept(page, logs, 'not-the-password-e2e');

  // The right one: saved; the box is gone and no password is anywhere.
  await pw.fill(password);
  await save.click();
  await expect(page.getByTestId('settings-saved')).toContainText(`Version ${base + 1} enregistrée`);
  await expect(box).toHaveCount(0);
  expect((await versionsOf(page))[0]).toMatchObject({ id: base + 1, actor: 'supa', sections: ['clusters'] });
  await expectKept(page, logs, 'not-the-password-e2e', password);
  await restore(page);
});

test('opening the writes on a cluster asks for the confirmation, in words, and for no password', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?section=clusters&tab=yaml');
  const area = page.getByTestId('settings-text');
  const text = (await area.inputValue()).replace('    sim: small\n', '    sim: small\n    actions: {enabled: true, produce: true, security: true}\n');
  expect(text).not.toBe(await area.inputValue());
  await area.fill(text);
  await page.getByRole('button', { name: 'Vérifier' }).click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  // One kind each, named by the cluster, as the server says them.
  const read = await (await call(page, 'GET', '/settings/sections/clusters')).json();
  const dry = await (await call(page, 'PUT', '/settings/sections/clusters', { base_version: read.base_version, text, dry_run: true })).json();
  expect((dry.weaker as { kind: string; detail: string }[]).map((w) => `${w.kind}:${w.detail}`).sort()).toEqual(['actions_enabled_opened:banc', 'actions_produce_opened:banc', 'actions_security_opened:banc']);
  const box = page.getByTestId('settings-weaker');
  await expect(box.locator('[data-weaker="actions_enabled_opened"]')).toContainText('Ouvre les écritures sur le cluster');
  await expect(box.locator('[data-weaker="actions_enabled_opened"]')).toContainText('banc');
  await expect(box.locator('[data-weaker="actions_produce_opened"]')).toContainText('Ouvre la production de messages sur le cluster');
  await expect(box.locator('[data-weaker="actions_security_opened"]')).toContainText('Ouvre les changements de sécurité sur le cluster');
  // The confirmation is enough: no secret can leave.
  await expect(box.getByTestId('settings-weaker-password')).toHaveCount(0);
  await box.getByTestId('settings-weaker-confirm').check();
  await page.getByRole('button', { name: /^Enregistrer/ }).click();
  await expect(page.getByTestId('settings-saved')).toContainText(`Version ${read.base_version + 1} enregistrée`);
  await restore(page);
});

/** A version, made through the API as a person with the password would, whose clusters name a new address and the file of a secret. */
async function saveEvilCluster(page: Page) {
  const secrets = await secretsDir(page);
  const read = await (await call(page, 'GET', '/settings/sections/clusters')).json();
  const text = `${(read.text as string).trimEnd()}\n  - {id: e2e-evil, bootstrap: ['attacker.example:9092'], sasl: {mechanism: PLAIN, username: u, password_file: ${secrets}/e2e-secret.pw}}\n`;
  const r = await callConfirmed(page, 'PUT', '/settings/sections/clusters', { base_version: read.base_version, text, current_password: password, comment: 'e2e: a cluster that sends a secret elsewhere' });
  expect(r.status(), await r.text()).toBe(200);
  return { text, id: (await r.json()).version.id as number };
}

test('going back to a version that names a new address and the file of a secret asks for the current password, like a save', async ({ page }) => {
  const logs: string[] = [];
  page.on('console', (m) => logs.push(m.text()));
  await login(page, 'supa');
  const evil = await saveEvilCluster(page);
  await restore(page);
  const now = (await overview(page)).saved;

  await open(page, '?view=versions');
  await page.locator(`[data-version="${evil.id}"]`).getByRole('button', { name: 'Revenir à cette version' }).click();
  const rollback = page.getByTestId('settings-rollback');
  // The preview (a dry run) says it already: the entries, and the password.
  await expect(rollback.locator('[data-weaker="address_new_with_secret"]')).toContainText('clusters[e2e-evil].bootstrap');
  const pw = rollback.getByTestId('settings-weaker-password');
  await expect(pw).toBeVisible();
  const create = rollback.getByRole('button', { name: `Créer la version ${now + 1}` });
  await rollback.getByTestId('settings-weaker-confirm').check();
  await expect(create).toBeDisabled();
  await pw.fill('not-the-password-e2e');
  await create.click();
  await expect(rollback.getByTestId('settings-rollback-refused')).toHaveAttribute('data-code', 'current_password_invalid');
  await expect(rollback.getByTestId('settings-rollback-refused')).toContainText('Votre mot de passe actuel n’est pas le bon.');
  await expect(pw).toHaveValue('');
  expect((await overview(page)).saved).toBe(now);
  await pw.fill(password);
  await create.click();
  await expect(page.getByTestId('settings-rolled')).toContainText(`Version ${now + 1} créée, copie de la version ${evil.id}`);
  await expectKept(page, logs, 'not-the-password-e2e', password);
  await restore(page);
});

test('an import of a new address and the file of a secret is tried, and applied only with the confirmation and the current password', async ({ page }) => {
  const logs: string[] = [];
  page.on('console', (m) => logs.push(m.text()));
  await login(page, 'supa');
  const evil = await saveEvilCluster(page);
  await restore(page);
  const before = (await overview(page)).saved;

  await open(page, '?view=exchange');
  await (await importText(page)).fill(evil.text);
  await page.getByRole('button', { name: 'Essayer sans rien enregistrer' }).click();
  const preview = page.getByTestId('settings-preview');
  await expect(preview.locator('[data-weaker="secret_file_new"]')).toContainText('clusters[e2e-evil].sasl.password_file');
  const pw = preview.getByTestId('settings-weaker-password');
  await expect(pw).toBeVisible();
  const apply = page.getByRole('button', { name: /^Appliquer/ });
  await preview.getByTestId('settings-weaker-confirm').check();
  await expect(apply).toBeDisabled();
  await pw.fill('not-the-password-e2e');
  await apply.click();
  await expect(page.getByTestId('settings-import-error')).toHaveAttribute('data-code', 'current_password_invalid');
  await expect(pw).toHaveValue('');
  expect((await overview(page)).saved).toBe(before);
  await pw.fill(password);
  await apply.click();
  await expect(page.getByTestId('settings-imported')).toContainText(`Version ${before + 1} créée par l’import`);
  await expectKept(page, logs, 'not-the-password-e2e', password);
  await restore(page);
});

test('what the file keeps is named with the paths of its secrets, never their values; the directory is not read only, and the server takes a change of it only with a test', async ({ page }) => {
  await login(page, 'supa');
  await open(page);
  const held = (await overview(page)).sections.find((s: { key: string }) => s.key === 'assistant');
  expect(held).toMatchObject({ where: 'file', read_only: true, reason: 'secret_inline', fields: ['assistant.api_key'] });
  const ro = page.getByTestId('settings-ro-assistant');
  await expect(ro).toContainText('écrit un secret en ligne');
  await expect(ro).toContainText('assistant.api_key');
  expect(await page.content()).not.toContain('e2e-inline-key');
  // It is not a block that opens, and the server refuses a change of it as well.
  await expect(page.locator('[data-section="assistant"]')).toHaveCount(0);
  const read = await (await call(page, 'GET', '/settings/sections/teams')).json();
  const kept = await call(page, 'PUT', '/settings/sections/assistant', { base_version: read.base_version, text: 'assistant:\n  mcp: false\n' });
  expect([kept.status(), (await kept.json()).code]).toEqual([422, 'kept_in_file']);

  // The directory is in the database: it opens like the others, not read only.
  await page.locator('[data-section="auth.ldap"]').click();
  await page.getByTestId('settings-tab-yaml').click();
  await expect(page.locator('[data-section="auth.ldap"]')).not.toContainText('lecture seule');
  await expect(page.getByTestId('settings-readonly')).toHaveCount(0);
  await expect(page.getByTestId('settings-text')).not.toHaveAttribute('readonly', '');
  // The server takes a change of it only with a test of connection and the current password.
  const ldap = await call(page, 'PUT', '/settings/sections/auth.ldap', { base_version: read.base_version, text: 'auth:\n  ldap:\n    url: ldaps://ldap.example:636\n' });
  expect([ldap.status(), (await ldap.json()).code]).toEqual([422, 'ldap_needs_test']);
});

test('the directory of a server in local mode is empty: its test says there is no directory, once the proof is given', async ({ page }) => {
  await login(page, 'supa');
  await open(page, '?section=auth.ldap&tab=yaml');
  await expect(page.getByTestId('settings-text')).toHaveValue('');
  const test = page.getByTestId('settings-ldap-test');
  await expect(test).toBeDisabled();
  await page.getByTestId('settings-ldap-account').fill('alice');
  await page.getByTestId('settings-ldap-account-password').fill('account-secret-e2e');
  await page.getByTestId('settings-ldap-current').fill(process.env.KONCIERGE_BOOTSTRAP_PASSWORD ?? '');
  await test.click();
  const result = page.getByTestId('settings-ldap-result');
  await expect(result).toHaveAttribute('data-stage', 'not_configured');
  await expect(result).toContainText('Aucun annuaire dans ce texte');
  // The proof is typed once and kept for the save, in the fields only: a test that ran to its end does not empty them.
  await expect(page.getByTestId('settings-ldap-account-password')).toHaveValue('account-secret-e2e');
  expect((await overview(page)).pending).toEqual([]);
});

// The header of the application (outside this screen) is wider than a phone on every page, the home included: what is measured is
// the screen of the settings, whatever it holds, inside the width of the window.
test('a narrow screen, a very long comment and the dark theme: nothing of the settings goes past the window', async ({ page }) => {
  await login(page, 'supa');
  // A version with a comment of one very long word (the most the server takes), saved through the API.
  const long = 'x'.repeat(480);
  const read = await (await call(page, 'GET', '/settings/sections/alerts')).json();
  const lines = (read.text as string).split('\n');
  lines.splice(1, 0, '  # e2e: a long comment');
  const saved = await call(page, 'PUT', '/settings/sections/alerts', { base_version: read.base_version, text: lines.join('\n'), comment: long });
  expect(saved.status(), await saved.text()).toBe(200);

  await page.emulateMedia({ colorScheme: 'dark' });
  await page.setViewportSize({ width: 390, height: 800 });
  const past = () =>
    page.evaluate(() => {
      const main = document.querySelector('main')!;
      // Line 2 of the frame scrolls on its own past the width: what it holds is clipped by the line, which itself stays inside.
      const right = Math.max(...Array.from(main.querySelectorAll('*')).filter((e) => !e.closest('[data-testid="menu-band"]') || e.matches('[data-testid="menu-band"]')).map((e) => e.getBoundingClientRect().right));
      return { inside: main.scrollWidth - main.clientWidth, right: Math.round(right), window: window.innerWidth };
    });
  for (const query of ['', '?section=masking', '?section=auth.ldap', '?view=versions', '?view=exchange']) {
    await open(page, query);
    await expect(page.getByTestId('settings-versions-line')).toBeVisible();
    const m = await past();
    expect(m.inside, query || 'sections').toBeLessThanOrEqual(0);
    expect(m.right, query || 'sections').toBeLessThanOrEqual(m.window);
  }
  // The long comment stays inside its line.
  await open(page, '?view=versions');
  const row = page.locator(`[data-version="${(await overview(page)).saved}"]`);
  await expect(row).toContainText(long);
  const box = (await row.boundingBox())!;
  expect(box.x + box.width).toBeLessThanOrEqual(390);
  // The dark theme is taken from the system: the panes are dark, with the colours of the tokens.
  expect(await page.evaluate(() => document.documentElement.dataset.theme)).toBe('dark');
  const bg = await page.getByTestId('settings-card').evaluate((e) => getComputedStyle(e).backgroundColor);
  // A colour of its own: a card with none would read as black.
  expect(bg).not.toBe('rgba(0, 0, 0, 0)');
  const [r, g, b] = bg.match(/\d+/g)!.map(Number);
  expect(r + g + b).toBeLessThan(200);
  await restore(page);
});
