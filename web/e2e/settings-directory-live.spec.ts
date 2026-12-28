import { test, expect, type Page } from '@playwright/test';
import { liveURL, PASSWORDS, startLiveDirectoryServer, type LiveDirectoryServer } from './live-directory-server';
import { prefs } from './frame-helpers';
import { noTour } from './helpers';

// The settings of the directory over a directory that answers (e2e/ldapd: the test directory of the authentication tests): a test that
// succeeds, and what it says of the account tried: a super administrator (alice, named in auth.super_admins) or not (bob). The server
// takes a directory in which no super administrator is proven only with an explicit confirmation. Every answer on this screen is the
// one of the real server.
test.describe.configure({ mode: 'serial' });
test.use({ baseURL: liveURL });

let server: LiveDirectoryServer;
test.beforeAll(async () => {
  test.setTimeout(240_000);
  server = await startLiveDirectoryServer();
});
test.afterAll(() => server?.stop());

async function signIn(page: Page, user: 'alice') {
  await noTour(page);
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Connexion' })).toBeVisible();
  await page.getByLabel('Utilisateur').fill(user);
  await page.getByLabel('Mot de passe').fill(PASSWORDS[user]);
  await page.getByRole('button', { name: 'Se connecter' }).click();
  await expect(page.getByRole('heading', { name: 'Clusters', level: 1 })).toBeVisible();
  await prefs(page).lang('fr', { saved: true });
}

const open = async (page: Page, query = '') => {
  // A section opens on its drawing: `edit` asks for its form.
  await page.goto(`/settings${query}${query.includes('section=') ? '&edit=1' : ''}`);
  await expect(page.getByRole('heading', { name: 'Réglages' })).toBeVisible();
};
const overview = async (page: Page) => (await page.request.get('/api/v1/settings')).json();

const proof = {
  account: (page: Page) => page.getByTestId('settings-ldap-account'),
  accountPassword: (page: Page) => page.getByTestId('settings-ldap-account-password'),
  current: (page: Page) => page.getByTestId('settings-ldap-current'),
};
/** The proof of a change of the directory: the account tried and its password, and the current password of alice, who is signed in. */
const fillProof = async (page: Page, account: 'alice' | 'bob') => {
  await proof.account(page).fill(account);
  await proof.accountPassword(page).fill(PASSWORDS[account]);
  await proof.current(page).fill(PASSWORDS.alice);
};
const expectEmptied = async (page: Page) => {
  await expect(proof.accountPassword(page)).toHaveValue('');
  await expect(proof.current(page)).toHaveValue('');
};
/** What the page, its address, its storage, its fields and the console hold of the passwords typed: nothing. */
async function expectKept(page: Page, logs: string[]) {
  const everywhere = await page.evaluate(() =>
    JSON.stringify([document.documentElement.outerHTML, location.href, { ...localStorage }, { ...sessionStorage }, Array.from(document.querySelectorAll('input, textarea')).map((e) => (e as HTMLInputElement).value)]),
  );
  for (const word of [PASSWORDS.alice, PASSWORDS.bob]) {
    expect(everywhere, 'the page').not.toContain(word);
    expect(logs.join('\n'), 'the console').not.toContain(word);
  }
}

const VIEWERS = 'cn=kafka-viewers,ou=groups,dc=example,dc=org';
/** The text of the directory with one more group of readers (dave gets in): a change that the server takes as a change of the directory. */
const withViewers = (text: string) => {
  const out = text.replace(/(reader_groups: \[[^\]]*)\]/, `$1, "${VIEWERS}"]`);
  expect(out).not.toBe(text);
  return out;
};
const withoutViewers = (text: string) => text.replace(`, "${VIEWERS}"`, '');

test('the test of a directory that answers says whether the account tried is a super administrator', async ({ page }) => {
  await signIn(page, 'alice');
  await open(page, '?section=auth.ldap&tab=yaml');
  const area = page.getByTestId('settings-text');
  await area.fill(withViewers(await area.inputValue()));

  // bob is a reader of the directory: the test succeeds, and says that he is not a super administrator, and what that means.
  await fillProof(page, 'bob');
  await page.getByTestId('settings-ldap-test').click();
  const result = page.getByTestId('settings-ldap-result');
  await expect(result).toHaveAttribute('data-ok', 'true');
  await expect(result.locator('[data-fact="account"]')).toContainText('bob');
  await expect(result.locator('[data-fact="role"]')).toContainText('lecteur');
  await expect(result.locator('[data-fact="super_admin"]')).toContainText('non');
  await expect(result.getByTestId('settings-ldap-nosuper')).toContainText('aucun super administrateur prouvé dans cet annuaire');

  // alice is named in auth.super_admins: nothing to warn about.
  await fillProof(page, 'alice');
  await page.getByTestId('settings-ldap-test').click();
  await expect(result.locator('[data-fact="super_admin"]')).toContainText('oui');
  await expect(result.getByTestId('settings-ldap-nosuper')).toHaveCount(0);
  await expect(result.locator('[data-fact="role"]')).toContainText('opérateur');
});

test('a directory in which no super administrator is proven is refused, explained, and saved only with an explicit confirmation', async ({ page }) => {
  const logs: string[] = [];
  page.on('console', (m) => logs.push(m.text()));
  await signIn(page, 'alice');
  await open(page, '?section=auth.ldap&tab=yaml');
  const area = page.getByTestId('settings-text');
  const before = (await overview(page)).saved;
  await area.fill(withViewers(await area.inputValue()));
  await fillProof(page, 'bob');
  await page.getByRole('button', { name: 'Vérifier' }).click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();

  // The save, proved with bob: the server tests the directory, and refuses it for lack of a super administrator.
  await fillProof(page, 'bob');
  const save = page.getByRole('button', { name: /^Enregistrer/ });
  await save.click();
  const error = page.getByTestId('settings-error');
  await expect(error).toContainText('affaiblit une garde que vous n’aviez pas toutes vues');
  await expect(error).toContainText('bob');
  await expect(error.getByTestId('settings-ldap-result').locator('[data-fact="super_admin"]')).toContainText('non');
  // Refused for a confirmation, not for a password: the proof is kept, to be sent again with the confirmation.
  await expect(proof.accountPassword(page)).toHaveValue(PASSWORDS.bob);
  expect((await overview(page)).saved).toBe(before);
  // The way out is said, and is explicit: a box to confirm that names what is not proven. Saving waits for it.
  const box = page.getByTestId('settings-weaker');
  await expect(box.locator('[data-weaker="ldap_no_super_admin"]')).toContainText('Aucun super administrateur prouvé dans cet annuaire');
  await expect(box.locator('[data-weaker="ldap_no_super_admin"]')).toHaveAttribute('data-unconfirmed', 'true');
  await expect(box.getByTestId('settings-weaker-password')).toHaveCount(0);
  await fillProof(page, 'bob');
  await expect(save).toBeDisabled();
  await box.getByTestId('settings-weaker-confirm').check();
  await expect(save).toBeEnabled();
  await save.click();
  await expect(page.getByTestId('settings-saved')).toContainText(`Version ${before + 1} enregistrée`);
  await expect(page.getByTestId('settings-ldap-result').locator('[data-fact="super_admin"]')).toContainText('non');
  expect((await overview(page)).saved).toBe(before + 1);
  await expectKept(page, logs);
});

test('going back to a version that changes the directory offers the proof of the directory, as the section does', async ({ page }) => {
  const logs: string[] = [];
  page.on('console', (m) => logs.push(m.text()));
  await signIn(page, 'alice');
  const o = await overview(page);
  const first = o.saved - 1;
  await open(page, '?view=versions');
  await page.locator(`[data-version="${first}"]`).getByRole('button', { name: 'Revenir à cette version' }).click();
  const box = page.getByTestId('settings-rollback');
  // The preview needs the proof: the box says so and asks for it (the test of the account is run by the save itself).
  await expect(box.getByTestId('settings-ldap')).toBeVisible();
  await expect(box.getByTestId('settings-ldap-test')).toHaveCount(0);
  await fillProof(page, 'alice');
  await box.getByRole('button', { name: 'Vérifier' }).click();
  await expect(box.locator('[data-changed="auth.ldap"]')).toBeVisible();
  await expectEmptied(page);
  const create = box.getByRole('button', { name: `Créer la version ${o.saved + 1}` });
  await expect(create).toBeDisabled();
  await fillProof(page, 'alice');
  await expect(create).toBeEnabled();
  await create.click();
  await expect(page.getByTestId('settings-rolled')).toContainText(`Version ${o.saved + 1} créée, copie de la version ${first}`);
  await expect(page.getByTestId('settings-ldap-result').locator('[data-fact="super_admin"]')).toContainText('oui');
  expect((await (await page.request.get('/api/v1/settings/sections/auth.ldap')).json()).text).not.toContain(VIEWERS);
  await expectKept(page, logs);
});

test('an import that changes the directory is tried with the proof, and a directory without a proven super administrator asks for the confirmation', async ({ page }) => {
  const logs: string[] = [];
  page.on('console', (m) => logs.push(m.text()));
  await signIn(page, 'alice');
  const before = (await overview(page)).saved;
  const text = withViewers(((await (await page.request.get('/api/v1/settings/sections/auth.ldap')).json()).text as string));
  await open(page, '?view=exchange');
  await page.getByRole('button', { name: 'coller son texte' }).click();
  await page.getByTestId('settings-import-text').fill(text);
  const tryIt = page.getByRole('button', { name: 'Essayer sans rien enregistrer' });
  await tryIt.click();
  // Refused for lack of the proof: the fields of the proof are offered, in the preview.
  const preview = page.getByTestId('settings-preview');
  await expect(preview.locator('[data-refused="auth.ldap"]')).toBeVisible();
  await expect(preview.getByTestId('settings-ldap')).toBeVisible();
  await expect(preview.getByTestId('settings-ldap-test')).toHaveCount(0);
  await fillProof(page, 'bob');
  await tryIt.click();
  await expect(preview.locator('[data-imported="auth.ldap"]')).toHaveAttribute('data-status', 'changed');
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  await expectEmptied(page);

  // Applied with bob: refused for lack of a proven super administrator, then confirmed explicitly.
  const apply = page.getByRole('button', { name: /^Appliquer/ });
  await fillProof(page, 'bob');
  await apply.click();
  await expect(page.getByTestId('settings-import-error')).toContainText('affaiblit une garde que vous n’aviez pas toutes vues');
  await expect(preview.locator('[data-weaker="ldap_no_super_admin"]')).toContainText('Aucun super administrateur prouvé dans cet annuaire');
  expect((await overview(page)).saved).toBe(before);
  await fillProof(page, 'bob');
  await expect(apply).toBeDisabled();
  await preview.getByTestId('settings-weaker-confirm').check();
  await apply.click();
  await expect(page.getByTestId('settings-imported')).toContainText(`Version ${before + 1} créée par l’import`);
  await expect(page.getByTestId('settings-ldap-result')).toBeVisible();
  expect((await overview(page)).saved).toBe(before + 1);
  await expectKept(page, logs);
  expect(withoutViewers(text)).not.toContain(VIEWERS);
});

test('a confirmation covers what the box showed: what the test of the directory finds more reopens the box, unticked and marked, and only then is it saved', async ({ page }) => {
  const logs: string[] = [];
  page.on('console', (m) => logs.push(m.text()));
  await signIn(page, 'alice');
  await open(page, '?section=auth.ldap&tab=yaml');
  const area = page.getByTestId('settings-text');
  const before = (await overview(page)).saved;
  // A weakening that the check shows (the certificate of the directory is no longer checked), tried with the account of a reader.
  await area.fill(`${(await area.inputValue()).trimEnd()}\n    insecure_skip_verify: true\n`);
  await fillProof(page, 'bob');
  await page.getByRole('button', { name: 'Vérifier' }).click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  const box = page.getByTestId('settings-weaker');
  await expect(box.locator('[data-weaker]')).toHaveCount(1);
  await expect(box.locator('[data-weaker="ldap_certificate_unchecked"]')).toBeVisible();
  await expect(box.getByTestId('settings-weaker-more')).toHaveCount(0);

  // He confirms what he sees. The server tests the directory with bob and finds a second one: nothing is written.
  const save = page.getByRole('button', { name: /^Enregistrer/ });
  await box.getByTestId('settings-weaker-confirm').check();
  await fillProof(page, 'bob');
  await save.click();
  await expect(page.getByTestId('settings-error')).toContainText('affaiblit une garde que vous n’aviez pas toutes vues');
  expect((await overview(page)).saved).toBe(before);
  // The box is open again with the whole list, the new entry marked, the box unticked; the proof, refused for a confirmation and not for a password, is kept.
  await expect(box.locator('[data-weaker]')).toHaveCount(2);
  await expect(box.getByTestId('settings-weaker-more')).toBeVisible();
  await expect(box.locator('[data-weaker="ldap_no_super_admin"]')).toHaveAttribute('data-unconfirmed', 'true');
  await expect(box.locator('[data-weaker="ldap_certificate_unchecked"]')).not.toHaveAttribute('data-unconfirmed', 'true');
  await expect(box.getByTestId('settings-weaker-confirm')).not.toBeChecked();
  await expect(proof.accountPassword(page)).toHaveValue(PASSWORDS.bob);
  await expect(save).toBeDisabled();
  // Ticked again, the request carries both entries and goes through.
  await box.getByTestId('settings-weaker-confirm').check();
  await save.click();
  await expect(page.getByTestId('settings-saved')).toContainText(`Version ${before + 1} enregistrée`);
  expect((await overview(page)).saved).toBe(before + 1);
  await expectKept(page, logs);
});
