import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { rmSync, writeFileSync } from 'node:fs';
import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { fallbackURL, startFallbackServer, type FallbackServer } from './fallback-server';
import { panel, prefs } from './frame-helpers';
import { chooseHow } from './messages-ask';

// What the start does with a version of the settings that it cannot apply, seen on a second server of the specs that this spec stops and
// starts again over its own database (fallback-server.ts): a version is saved whose file of a secret is not there (the save opens no
// file), the server restarts, and refuses it. Every answer on this screen is the one of the real server.
test.describe.configure({ mode: 'serial' });
test.use({ baseURL: fallbackURL });

let server: FallbackServer;
test.beforeAll(async () => {
  test.setTimeout(240_000);
  server = await startFallbackServer();
});
test.afterAll(() => server?.stop());

const password = process.env.KONCIERGE_BOOTSTRAP_PASSWORD ?? '';

async function call(page: Page, method: 'GET' | 'PUT' | 'POST', path: string, data?: unknown) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return page.request.fetch(`/api/v1${path}`, { method, data, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
}
/** A write that confirms what a dry run of it shows, as the screen does (the boolean alone confirms nothing: 27-R5). */
async function callConfirmed(page: Page, method: 'PUT' | 'POST', path: string, data: Record<string, unknown>) {
  const shown = await (await call(page, method, path, { ...data, dry_run: true })).json();
  return call(page, method, path, { ...data, confirm_weaker: true, confirmed: shown.weaker ?? [] });
}
/** What the screens say when the masking that the database owns is not loaded (the messages and the actions are closed: 503 masking_unavailable). */
const CLOSED = 'Les messages et les actions sont fermés : le serveur a démarré sans ses réglages de masquage. Un super administrateur doit réparer les réglages.';
const overview = async (page: Page) => (await call(page, 'GET', '/settings')).json();
const open = async (page: Page, query = '') => {
  await page.goto(`/settings${query}`);
  await expect(page.getByRole('heading', { name: 'Réglages' })).toBeVisible();
};

interface Refused {
  version: number;
  actor: string;
  reason: string;
  section?: string;
  line?: number;
}

test('a version that the start refused is said with its reason, the version in force and the line to correct; nothing asks for a restart', async ({ page }) => {
  const logs: string[] = [];
  page.on('console', (m) => logs.push(m.text()));
  await login(page, 'admin');
  // A version whose file of a secret is not there: the save opens no file, it goes through (and its application at once fails).
  const read = await (await call(page, 'GET', '/settings/sections/masking')).json();
  const wrong = (read.text as string).replace(/hash_key_file: .*/, `hash_key_file: ${server.secrets}/missing.key`);
  const r = await callConfirmed(page, 'PUT', '/settings/sections/masking', { base_version: read.base_version, text: wrong, current_password: password });
  expect(r.status(), await r.text()).toBe(200);
  await server.restart();

  const o = await overview(page);
  expect(o.fallback).toMatchObject({ applied: 1, degraded: false, current_refused: true });
  // A version in force still holds the masking: nothing is closed.
  expect(o.masking_closed).toBe(false);
  const refused: Refused = o.fallback.refused[0];
  expect(refused).toMatchObject({ version: 2, actor: 'admin', section: 'masking', line: 2 });

  await open(page);
  const banner = page.getByTestId('settings-fallback');
  await expect(banner).toHaveAttribute('data-mode', 'refused');
  await expect(banner).toContainText('La version 2 a été refusée au démarrage');
  await expect(banner).toContainText(refused.reason);
  await expect(banner).toContainText('admin');
  await expect(banner).toContainText('La version 1 est en vigueur');
  await expect(banner).toContainText('À corriger');
  await expect(page.getByTestId('settings-masking-closed')).toHaveCount(0);
  // A restart would refuse it again: the screen does not ask for one.
  await expect(page.getByTestId('settings-restart')).toHaveCount(0);
  await expect(page.getByText('Redémarrage demandé')).toHaveCount(0);
  await expect(page.getByTestId('settings-versions-line')).toContainText('refusée au démarrage');
  // The section that holds it says so, and which version is in force.
  const block = page.locator('[data-section="masking"]');
  await expect(block.locator('.sign')).toHaveAttribute('data-state', 'refused');
  await expect(block).toContainText('refusée au démarrage');
  await block.click();
  await expect(page.getByTestId('settings-state')).toContainText('Refusée au démarrage');
  await expect(page.getByTestId('settings-state')).toContainText('version 1');
  // On the other pages, a strip says it to the super administrators too.
  await page.getByRole('link', { name: 'Koncierge' }).click();
  await expect(page.getByTestId('fallback-strip')).toContainText('refusée au démarrage');
  await expect(page.getByTestId('restart-strip')).toHaveCount(0);

  // The link goes to the section and to the line that holds the error.
  await open(page, '?tab=yaml');
  await banner.getByRole('link', { name: /Masquage, ligne 2/ }).click();
  await expect(page).toHaveURL(/section=masking/);
  const area = page.getByTestId('settings-text');
  await expect(area).toHaveValue(wrong);
  await expect.poll(() => area.evaluate((e: HTMLTextAreaElement) => e.value.slice(e.selectionStart, e.selectionEnd))).toBe(`  hash_key_file: ${server.secrets}/missing.key`);

  // Corrected from the screen, with the password that a file of a secret that moves asks for: the version is in force again.
  await area.fill(wrong.replace('missing.key', 'hash.key'));
  await page.getByRole('button', { name: 'Vérifier' }).click();
  const box = page.getByTestId('settings-weaker');
  await expect(box.locator('[data-weaker="secret_file_moved"]')).toBeVisible();
  await box.getByTestId('settings-weaker-confirm').check();
  await box.getByTestId('settings-weaker-password').fill(password);
  await page.getByRole('button', { name: /^Enregistrer/ }).click();
  await expect(page.getByTestId('settings-saved')).toContainText('Version 3 enregistrée');
  const after = await overview(page);
  expect(after).toMatchObject({ saved: 3, applied: 3, restart_required: false });
  expect(after.fallback.current_refused).toBe(false);
  await expect(page.getByTestId('settings-fallback')).toHaveAttribute('data-mode', 'past');
  await expect(page.getByTestId('settings-fallback')).toContainText('la version 3 est en vigueur');
  await expect(page.locator('[data-section="masking"] .sign')).not.toHaveAttribute('data-state', 'refused');
  const everywhere = await page.evaluate(() => JSON.stringify([document.documentElement.outerHTML, location.href, { ...localStorage }, { ...sessionStorage }]));
  expect(everywhere).not.toContain(password);
  expect(logs.join('\n')).not.toContain(password);
});

test('no version holds: the screen says that only the sections of the file are in force and that only an import repairs, and an import repairs', async ({ page }) => {
  await login(page, 'admin');
  // The file of the secret goes (every version that a start confirmed names it), and the file is cut down to what only it holds.
  rmSync(`${server.secrets}/hash.key`);
  await server.restart({ bootstrapOnly: true });
  const o = await overview(page);
  expect(o.fallback).toMatchObject({ degraded: true, applied: 0, current_refused: true });
  expect((o.fallback.refused as Refused[]).map((r) => r.version)).toEqual([3, 1]);
  // The masking is among the sections that the database owns and that the start did not load: the messages are closed.
  expect(o.masking_closed).toBe(true);

  await open(page, '?tab=yaml');
  const banner = page.getByTestId('settings-fallback');
  await expect(banner).toHaveAttribute('data-mode', 'degraded');
  await expect(banner).toContainText('Mode dégradé');
  await expect(banner).toContainText('seules les sections du fichier sont en vigueur');
  await expect(banner).toContainText('seul l’import');
  await expect(banner.locator('[data-refused-version]')).toHaveCount(2);
  await expect(banner.getByTestId('settings-masking-closed')).toContainText('Les messages et les actions sont fermés pour tout le monde jusqu’à la réparation');
  await expect(page.getByTestId('settings-restart')).toHaveCount(0);
  // Nothing is edited in the sections, nor gone back to; the import is open.
  await expect(page.getByTestId('settings-text')).toHaveAttribute('readonly', '');
  await expect(page.getByRole('button', { name: 'Vérifier' })).toHaveCount(0);
  await expect(page.getByRole('button', { name: /^Enregistrer/ })).toHaveCount(0);
  // The buttons that save and go back are replaced by a sentence that sends to the import (the server refuses them: 409 repair_mode).
  await expect(page.getByTestId('settings-readonly')).toContainText('seul l’import répare');
  await expect(page.getByTestId('settings-readonly').getByRole('link', { name: 'Aller à l’import' })).toHaveAttribute('href', '/settings?view=exchange');
  const read = await (await call(page, 'GET', '/settings/sections/masking')).json();
  const save = await call(page, 'PUT', '/settings/sections/masking', { base_version: read.base_version, text: read.text, comment: 'e2e' });
  expect([save.status(), (await save.json()).code]).toEqual([409, 'repair_mode']);
  await panel(page, 'settings-view-versions');
  await expect(page.getByRole('button', { name: 'Revenir à cette version' })).toHaveCount(0);
  await expect(page.getByTestId('settings-repair-versions')).toContainText('seul un import répare');
  await expect(page.getByTestId('settings-repair-versions').getByRole('link', { name: 'Aller à l’import' })).toBeVisible();
  await panel(page, 'settings-view-exchange');
  const tryIt = page.getByRole('button', { name: 'Essayer sans rien enregistrer' });
  await page.getByRole('button', { name: 'coller son texte' }).click();
  await page.getByTestId('settings-import-text').fill(`masking:\n  hash_key_file: ${server.secrets}/hash.key\n  rules:\n    - {name: pii-key, topics: ['masked.*'], fields: [key], method: last-4, category: PII}\n    - {name: pii-mail, topics: ['masked.*'], fields: [value.mail], method: email, category: PII}\n`);
  await expect(tryIt).toBeEnabled();

  // The repair: the file of the secret is back, the import is tried, confirmed and applied.
  writeFileSync(`${server.secrets}/hash.key`, '0123456789abcdef0123456789abcdef\n');
  await tryIt.click();
  const preview = page.getByTestId('settings-preview');
  await expect(preview.locator('[data-imported="masking"]')).toBeVisible();
  await preview.getByTestId('settings-weaker-confirm').check();
  await page.getByRole('button', { name: /^Appliquer/ }).click();
  await expect(page.getByTestId('settings-imported')).toContainText('Version 4 créée par l’import');
  // Nothing is put in force in the repair mode: the result says that it is applied at the next normal start.
  await expect(page.getByTestId('settings-imported')).toContainText('prochain démarrage normal');
  await expect(page.getByTestId('settings-imported')).toHaveAttribute('data-applies', 'restart');

  // A start with the repaired version holds: no fall back is said any more.
  await server.restart();
  expect((await overview(page)).fallback).toBeUndefined();
  expect((await overview(page)).masking_closed).toBe(false);
  await open(page);
  await expect(page.getByTestId('settings-fallback')).toHaveCount(0);
  await expect(page.getByTestId('settings-masking-closed')).toHaveCount(0);
  expect(((await (await call(page, 'GET', '/settings/sections/masking')).json()).text as string)).toContain('pii-mail');
});

test('after a fall back from a version that no longer reads, the editor says which version its text is and which one the save replaces', async ({ page }) => {
  await login(page, 'admin');
  const o = await overview(page);
  const current: number = o.saved;
  const exported = await (await call(page, 'GET', '/settings/export?scope=settings')).text();
  // A version that a release has since hardened against: its text carries a field that the code no longer knows. The save refuses such a
  // text, so it is put in the database as a version that an earlier release saved would be, while the server is stopped.
  const hardened = `${exported.trimEnd()}\nteams:\n  - name: e2e-old\n    topics: ['^old$']\n    bogus: 1\n`;
  const sql = `INSERT INTO setting_version (id, ts, actor, source, parent, yaml, sha, comment, confirmed) VALUES (${current + 1}, ${Date.now()}, 'admin', 'ui', ${current}, '${hardened.replaceAll("'", "''")}', '${createHash('sha256').update(hardened).digest('hex')}', 'e2e: a version that no longer reads', 0);`;
  await server.restart({ beforeStart: () => void execFileSync('sqlite3', [server.database, sql]) });

  const fb = (await overview(page)).fallback;
  expect(fb).toMatchObject({ applied: current, degraded: false, current_refused: true });
  expect(fb.refused[0]).toMatchObject({ version: current + 1 });
  const read = await (await call(page, 'GET', '/settings/sections/masking')).json();
  expect(read).toMatchObject({ text_version: current, replaces: current + 1, base_version: current + 1 });

  await open(page, '?section=masking&tab=yaml');
  const note = page.getByTestId('settings-replaces');
  await expect(note).toContainText(`Texte de la version ${current} en vigueur`);
  await expect(note).toContainText(`l’enregistrement remplacera la version ${current + 1}, refusée au démarrage`);
  const area = page.getByTestId('settings-text');
  const lines = (await area.inputValue()).split('\n');
  lines.splice(1, 0, '  # e2e: written over the refused version');
  await area.fill(lines.join('\n'));
  await page.getByRole('button', { name: 'Vérifier' }).click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  await page.getByRole('button', { name: /^Enregistrer/ }).click();
  // The result says it too, and the version that was refused is no longer the current one.
  await expect(page.getByTestId('settings-saved')).toContainText(`Version ${current + 2} enregistrée`);
  await expect(page.getByTestId('settings-saved')).toContainText(`remplace la version ${current + 1}, refusée au démarrage`);
  await expect(page.getByTestId('settings-replaces')).toHaveCount(0);
  expect((await overview(page)).fallback.current_refused).toBe(false);
});

test('with -settings-from-yaml the screen says the same of the file, and the import stays open to repair', async ({ page }) => {
  await login(page, 'admin');
  await server.restart({ fromYaml: true });
  await open(page, '?tab=yaml');
  const banner = page.getByTestId('settings-from-yaml');
  await expect(banner).toContainText('seul l’import');
  await expect(page.getByTestId('settings-text')).toHaveAttribute('readonly', '');
  await panel(page, 'settings-view-exchange');
  await page.getByRole('button', { name: 'coller son texte' }).click();
  await page.getByTestId('settings-import-text').fill('masking:\n  rules: []\n');
  await expect(page.getByRole('button', { name: 'Essayer sans rien enregistrer' })).toBeEnabled();
  // Whatever the server answers is shown as it is: a preview, or its refusal.
  await page.getByRole('button', { name: 'Essayer sans rien enregistrer' }).click();
  await expect(page.getByTestId('settings-preview').or(page.getByTestId('settings-import-error'))).toBeVisible();
});

test('the masking that the database owns is not loaded: the messages, the tail, the export and the actions say it in clear, the settings say it for everybody', async ({ page }) => {
  await login(page, 'admin');
  // An export takes a reading that was made: a second tab reads the messages while the masking is still in force, and is kept.
  // The cluster writes a secret inline: it is in the file only, which keeps it here for a normal start.
  await server.restart({ bootstrapOnly: true, keepClusters: true });
  const held = await page.context().newPage();
  await held.goto('/c/banc/t/orders?tab=messages&partition=0&offset=0');
  await expect(held.getByTestId('messages-status')).toBeVisible();
  // The database holds the masking; the file that the server is started on (-settings-from-yaml) holds the cluster, which writes a secret
  // inline and so is not in the database: the cluster is there, the masking is not loaded. Every answer below is the one of the real server.
  await server.restart({ fromYaml: true, keepClusters: true });
  const o = await overview(page);
  expect(o).toMatchObject({ from_yaml: true, masking_closed: true });

  // The server closes what shows or writes messages, whoever asks, with a code of its own.
  const read = await call(page, 'GET', '/clusters/banc/topics/orders/messages?partition=0&offset=0&limit=5');
  expect([read.status(), (await read.json()).code]).toEqual([503, 'masking_unavailable']);

  // The settings say it first, for everybody, in the banner of the mode.
  await open(page);
  const banner = page.getByTestId('settings-from-yaml');
  await expect(banner).toContainText('seul l’import');
  await expect(banner.getByTestId('settings-masking-closed')).toContainText('fermés pour tout le monde jusqu’à la réparation');
  await expect(page.getByTestId('settings-masking-closed')).toHaveCount(1);

  // Reading: a closed state, said by the sentence alone, not "Erreur : the masking rules are not in force (...)" in English with a code.
  const reads: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/messages?')) reads.push(r.url());
  });
  await page.goto('/c/banc/t/orders?tab=messages&partition=0&offset=0');
  await expect(page.getByTestId('messages-error')).toHaveText(CLOSED);
  // Nothing asks again by itself.
  await page.waitForTimeout(1500);
  expect(reads).toHaveLength(1);

  // The live tail (the browser gives an EventSource no body: the screen asks once to know why).
  await chooseHow(page, 'tail');
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('messages-top-verdict')).toContainText(CLOSED);
  await expect(page.getByTestId('messages-read')).toHaveText('Lire');

  // The export, from the reading made before: the screen that was refused has nothing to export.
  await expect(page.getByTestId('messages-export')).toHaveCount(0);
  await held.getByTestId('messages-export').locator('summary').click();
  await held.getByTestId('export-button').click();
  await held.getByTestId('export-go').click();
  await expect(held.getByTestId('export-error')).toContainText(CLOSED);
  await expect(held.getByTestId('export-error')).not.toContainText('503');
  await held.close();

  // Producing a message: the preview is the action that is refused.
  await page.goto('/c/banc/messages?mode=produce&topic=orders');
  await page.getByTestId('produce-value').fill('{"n":1}');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-error')).toHaveText(CLOSED);

  // In English, the same sentence, in English.
  await page.goto('/c/banc/t/orders?tab=messages&partition=0&offset=0');
  await prefs(page).lang('en');
  await page.reload();
  await expect(page.getByTestId('messages-error')).toContainText('The messages and the actions are closed: the server started without its masking settings. A super administrator must repair the settings.');
  await prefs(page).lang('fr');

  // Restarted without the flag: the masking of the database is loaded again and the messages are read.
  await server.restart();
  expect((await overview(page)).masking_closed).toBe(false);
  await page.goto('/c/banc/t/orders?tab=messages&partition=0&offset=0');
  await expect(page.getByTestId('messages-status')).toBeVisible();
});
