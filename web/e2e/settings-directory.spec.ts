import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { directoryURL, startDirectoryServer, type DirectoryServer } from './directory-server';

// The server in directory mode of directory-server.ts: its directory is down, and `admin` is the rescue account (and a super
// administrator). Every answer on this screen is the one of the real server.
test.describe.configure({ mode: 'serial' });
test.use({ baseURL: directoryURL });

let server: DirectoryServer;
test.beforeAll(async () => {
  test.setTimeout(240_000);
  server = await startDirectoryServer();
});
test.afterAll(() => server?.stop());

const open = async (page: Page, query = '') => {
  // A section opens on its drawing: `edit` asks for its form.
  await page.goto(`/settings${query}${query.includes('section=') ? '&edit=1' : ''}`);
  await expect(page.getByRole('heading', { name: 'Réglages' })).toBeVisible();
};

test('the rescue account is open: a banner on every page says so, and what to do once the directory is repaired', async ({ page }) => {
  await login(page, 'admin');
  const session = await (await page.request.get('/api/v1/session')).json();
  expect(session).toMatchObject({ mode: 'ldap', user: 'admin', super: true, rescue: true });
  const strip = page.getByTestId('rescue-strip');
  await expect(strip).toContainText('Compte de secours ouvert');
  await expect(strip).toContainText('redémarrez sans');
  await expect(strip).toContainText('KONCIERGE_BOOTSTRAP_PASSWORD');
  // On the other pages and on the settings, beside the strip of the restart and not instead of it.
  await page.goto('/c/banc');
  await expect(strip).toBeVisible();
  await open(page);
  await expect(strip).toBeVisible();
  await open(page, '?view=versions');
  await expect(strip).toBeVisible();
});

const password = process.env.KONCIERGE_BOOTSTRAP_PASSWORD ?? '';
// The passwords typed here are the ones of the tests, said once so that what is looked for in the page is what was typed.
const SECRET = 'account-secret-e2e';

const proof = {
  account: (page: Page) => page.getByTestId('settings-ldap-account'),
  accountPassword: (page: Page) => page.getByTestId('settings-ldap-account-password'),
  current: (page: Page) => page.getByTestId('settings-ldap-current'),
};
const fillProof = async (page: Page, current = password) => {
  await proof.account(page).fill('alice');
  await proof.accountPassword(page).fill(SECRET);
  await proof.current(page).fill(current);
};
const expectEmptied = async (page: Page) => {
  await expect(proof.accountPassword(page)).toHaveValue('');
  await expect(proof.current(page)).toHaveValue('');
};
const openDirectory = async (page: Page) => {
  await login(page, 'admin');
  await open(page, '?section=auth.ldap&tab=yaml');
  await expect(page.getByTestId('settings-ldap')).toBeVisible();
};
const withFilter = async (page: Page, filter = '(cn=%s)') => {
  const area = page.getByTestId('settings-text');
  const text = (await area.inputValue()).replace(/\(\w+=%s\)/, filter);
  expect(text).not.toBe(await area.inputValue());
  await area.fill(text);
  return text;
};
const saved = async (page: Page) => (await (await page.request.get('/api/v1/settings')).json()).saved as number;

test('the directory is edited like the other sections, and asks for a real account and the current password to verify and to save', async ({ page }) => {
  await openDirectory(page);
  await expect(page.getByTestId('settings-text')).not.toHaveAttribute('readonly', '');
  await expect(page.locator('[data-section="auth.ldap"]')).toContainText('au redémarrage');
  // Nothing is changed: nothing to check, and the test needs the proof as well.
  await expect(page.getByRole('button', { name: 'Vérifier' })).toBeDisabled();
  await expect(page.getByTestId('settings-ldap-test')).toBeDisabled();

  await withFilter(page);
  // Changed, without any proof: the check asks for none (the proof is typed once, for the test or for the save).
  await expect(page.getByRole('button', { name: 'Vérifier' })).toBeEnabled();
  const sent = page.waitForRequest((r) => r.method() === 'PUT' && r.url().includes('/settings/sections/auth.ldap'));
  await page.getByRole('button', { name: 'Vérifier' }).click();
  const body = (await sent).postDataJSON();
  expect(body).toMatchObject({ dry_run: true });
  expect(body).not.toHaveProperty('ldap_test');
  expect(body).not.toHaveProperty('current_password');
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  // The save is what needs it, and says what is missing.
  const save = page.getByRole('button', { name: /^Enregistrer/ });
  await expect(save).toBeDisabled();
  await expect(page.getByText(/Renseignez le compte à essayer et les deux mots de passe/)).toBeVisible();
  await proof.account(page).fill('alice');
  await proof.accountPassword(page).fill(SECRET);
  await expect(save).toBeDisabled();
  await proof.current(page).fill(password);
  await expect(save).toBeEnabled();
});

test('a test of the directory says where it stopped and what it saw, and keeps no password', async ({ page }) => {
  const logs: string[] = [];
  page.on('console', (m) => logs.push(m.text()));
  await openDirectory(page);
  await withFilter(page);
  await fillProof(page);
  await page.getByTestId('settings-ldap-test').click();
  const result = page.getByTestId('settings-ldap-result');
  // The directory of the server does not answer: the real server says it stopped at the connection.
  await expect(result).toHaveAttribute('data-stage', 'connect');
  await expect(result).toHaveAttribute('data-ok', 'false');
  await expect(result).toContainText('Connexion à l’annuaire impossible');
  // A class of error with a sentence that says what to check, not the raw text of the directory (0.44: the raw text no longer leaves the server).
  await expect(result.getByTestId('settings-ldap-error')).toHaveAttribute('data-class', /^(refused|dns|timeout|other)$/);
  await expect(result.getByTestId('settings-ldap-error')).not.toContainText('directory unavailable');
  for (const [fact, text] of [['found', 'non'], ['bound', 'non'], ['groups', '0'], ['role', 'aucun'], ['would_login', 'non']]) {
    await expect(result.locator(`[data-fact="${fact}"]`)).toContainText(text);
  }
  await expect(result.locator('[data-fact="account"]')).toContainText('alice');
  // The test that ran to its end keeps the proof in the fields (typed once, for the save): it is only there.
  await expect(proof.accountPassword(page)).toHaveValue(SECRET);
  // No password stays anywhere else: not in the page, the address, the storage nor the console; and nothing was saved.
  const everywhere = await page.evaluate(() => JSON.stringify([document.documentElement.outerHTML, location.href, { ...localStorage }, { ...sessionStorage }]));
  expect(everywhere).not.toContain(SECRET);
  expect(everywhere).not.toContain(password);
  expect(logs.join('\n')).not.toContain(SECRET);
  expect(logs.join('\n')).not.toContain(password);
  // A change of the text takes the result away: it was the one of another text.
  await withFilter(page, '(sn=%s)');
  await expect(result).toHaveCount(0);
  await expectEmptied(page);
});

test('a save whose test does not succeed writes nothing, and says what the test saw', async ({ page }) => {
  await openDirectory(page);
  const before = await saved(page);
  await withFilter(page);
  await fillProof(page);
  await page.getByRole('button', { name: 'Vérifier' }).click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  await fillProof(page);
  await page.getByRole('button', { name: /^Enregistrer/ }).click();
  const error = page.getByTestId('settings-error');
  await expect(error).toContainText('L’essai de connexion n’a pas abouti : rien n’est enregistré.');
  await expect(error.getByTestId('settings-ldap-result')).toHaveAttribute('data-stage', 'connect');
  await expectEmptied(page);
  expect(await saved(page)).toBe(before);
});

test('a wrong current password is refused with its own sentence, by the test and by the save, and is emptied', async ({ page }) => {
  await openDirectory(page);
  await withFilter(page);
  await fillProof(page, 'not-the-password');
  await page.getByTestId('settings-ldap-test').click();
  const problem = page.getByTestId('settings-ldap-problem');
  await expect(problem).toHaveAttribute('data-code', 'current_password_invalid');
  await expect(problem).toContainText('Votre mot de passe actuel n’est pas le bon.');
  await expectEmptied(page);

  await fillProof(page);
  await page.getByRole('button', { name: 'Vérifier' }).click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  await fillProof(page, 'not-the-password');
  await page.getByRole('button', { name: /^Enregistrer/ }).click();
  await expect(page.getByTestId('settings-error')).toContainText('Votre mot de passe actuel n’est pas le bon.');
  await expectEmptied(page);
});

test('an address without TLS and a certificate that is not checked are weakenings, listed and confirmed like the others', async ({ page }) => {
  await openDirectory(page);
  const area = page.getByTestId('settings-text');
  const base = await area.inputValue();
  await area.fill(base.replace('url: ldaps://127.0.0.1:1', 'url: ldap://127.0.0.1:1\n    insecure_skip_verify: true'));
  await fillProof(page);
  await page.getByRole('button', { name: 'Vérifier' }).click();
  const box = page.getByTestId('settings-weaker');
  await expect(box.locator('[data-weaker="ldap_without_tls"]')).toContainText('Annuaire joint sans TLS');
  await expect(box.locator('[data-weaker="ldap_certificate_unchecked"]')).toContainText('Certificat de l’annuaire non vérifié');
  // The save is held back until it is confirmed.
  await fillProof(page);
  const save = page.getByRole('button', { name: /^Enregistrer/ });
  await expect(save).toBeDisabled();
  await box.getByTestId('settings-weaker-confirm').check();
  await expect(save).toBeEnabled();
});

test('an import that changes the directory is refused for lack of the proof, and the fields of the proof are offered', async ({ page }) => {
  await login(page, 'admin');
  await open(page, '?view=exchange');
  const read = await (await page.request.get('/api/v1/settings/sections/auth.ldap')).json();
  await page.getByRole('button', { name: 'coller son texte' }).click();
  await page.getByTestId('settings-import-text').fill((read.text as string).replace('(uid=%s)', '(cn=%s)'));
  await page.getByRole('button', { name: 'Essayer sans rien enregistrer' }).click();
  await expect(page.locator('[data-refused="auth.ldap"]')).toContainText('Un changement de l’annuaire demande un test de connexion d’un compte réel');
  // The way out is on the spot, not in another section: the proof is asked in the preview (the save itself tries the account).
  await expect(page.getByTestId('settings-preview').getByTestId('settings-ldap')).toBeVisible();
  await expect(page.getByTestId('settings-ldap-test')).toHaveCount(0);
});

test('too many wrong passwords are refused by the brake, with its own sentence', async ({ page }) => {
  await openDirectory(page);
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const text = (await (await page.request.get('/api/v1/settings/sections/auth.ldap')).json()).text as string;
  const test = (current: string) =>
    page.request.post('/api/v1/settings/ldap/test', { data: { text, current_password: current, ldap_test: { name: 'alice', password: SECRET } }, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf } });
  let last = 0;
  for (let i = 0; i < 12 && last !== 429; i++) last = (await test('not-the-password')).status();
  expect(last).toBe(429);
  await withFilter(page);
  await fillProof(page);
  await page.getByTestId('settings-ldap-test').click();
  await expect(page.getByTestId('settings-ldap-problem')).toHaveAttribute('data-code', 'throttled');
  await expect(page.getByTestId('settings-ldap-problem')).toContainText('Trop d’échecs de mot de passe');
});
