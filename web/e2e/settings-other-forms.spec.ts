import { test, expect, type Page } from '@playwright/test';
import { liveURL, PASSWORDS, startLiveDirectoryServer, type LiveDirectoryServer } from './live-directory-server';
import { prefs } from './frame-helpers';
import { noTour } from './helpers';

// The forms of the alerts (the simple fields), the assistant, the export and the directory (F5). They need a server in which the assistant
// writes no key inline (the server of the other specs keeps that section in the file), and a directory that answers for the test of the
// account: the live directory server, with the sections below added to its configuration. Every call is a call of the real API.
test.describe.configure({ mode: 'serial' });
test.use({ baseURL: liveURL });

const RULES = [
  { name: 'cpu-hot', metric: 'broker.process_cpu', op: '>', value: 0.4, severity: 'severe', for: '24h' },
  { name: 'lag-bill', metric: 'group.lag_messages', op: '>', value: 100000, for: '24h', match: '^bill' },
];

let server: LiveDirectoryServer;
test.beforeAll(async () => {
  test.setTimeout(240_000);
  server = await startLiveDirectoryServer({
    files: { 'llm.key': 'llm-secret\n' },
    yaml: (secrets) => `alerts:
  min_duration: 2m
  saturation_days: 7
  rules:
    - {name: cpu-hot, metric: broker.process_cpu, op: ">", value: 0.4, severity: severe, for: 24h}
    - {name: lag-bill, metric: group.lag_messages, op: ">", value: 100000, for: 24h, match: "^bill"}
assistant:
  url: http://127.0.0.1:9/v1
  model: spec-model
  api_key_file: ${secrets}/llm.key
  alert_comments: 0
  models:
    - {name: spec-other, label: Other}
export:
  interval: 1m
  otlp: {url: "http://127.0.0.1:9"}
`,
  });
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

async function call(page: Page, method: 'GET' | 'PUT', path: string, data?: unknown) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return page.request.fetch(`/api/v1${path}`, { method, data, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
}
const section = async (page: Page, key: string) => (await call(page, 'GET', `/settings/sections/${key}`)).json();
const value = async (page: Page, key: string) => (await section(page, key)).value;
const saved = async (page: Page) => (await (await call(page, 'GET', '/settings')).json()).saved as number;

const open = async (page: Page, key: string) => {
  await signIn(page, 'alice');
  await page.goto(`/settings?section=${key}&edit=1`);
  await expect(page.getByTestId('settings-form')).toBeVisible();
};

/** Edits a field, sees the diff, saves with a comment, and returns the number of the version saved. */
async function saveFrom(page: Page, comment: string) {
  const before = await saved(page);
  await page.getByTestId('settings-form-diff').click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  expect(await saved(page)).toBe(before);
  await page.getByLabel('Commentaire').fill(comment);
  await page.getByRole('button', { name: `Enregistrer la version ${before + 1}` }).click();
  await expect(page.getByTestId('settings-saved')).toContainText(`Version ${before + 1} enregistrée`);
  expect(await saved(page)).toBe(before + 1);
  return before + 1;
}

test('the alerts: a global threshold changed in the form is saved, and the rules that the form does not know are counted and kept', async ({ page }) => {
  await open(page, 'alerts');
  expect(await value(page, 'alerts')).toMatchObject({ min_duration: '2m', saturation_days: 7, rules: RULES });
  await expect(page.getByTestId('settings-field:min_duration')).toHaveValue('2m');
  // The lists of rules are not fields: the note counts them and says where they are changed.
  const note = page.getByTestId('settings-advanced');
  await expect(note).toContainText('1 réglage avancé');
  await note.locator('summary').click();
  await expect(note).toContainText('rules');
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();

  // A value that cannot be: said at once, "Voir le diff" is off.
  await page.getByTestId('settings-field:saturation_days').fill('-2');
  await expect(page.getByTestId('settings-form-errors')).toContainText('erreur');
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  await page.getByTestId('settings-field:saturation_days').fill('9');
  await expect(page.getByTestId('settings-form-errors')).toHaveCount(0);

  const n = await saveFrom(page, 'e2e: a threshold from the form');
  const after = await value(page, 'alerts');
  expect(after).toMatchObject({ saturation_days: 9, min_duration: '2m' });
  // The rules are what they were, to the last field.
  expect(after.rules).toEqual(RULES);
  const versions = (await (await call(page, 'GET', '/settings/versions?limit=1')).json()).versions;
  expect(versions[0]).toMatchObject({ id: n, source: 'ui', comment: 'e2e: a threshold from the form', sections: ['alerts'] });
  expect((await section(page, 'alerts')).text).toContain('cpu-hot');
});

test('the assistant: a field changed in the form is seen in the diff and saved as the next version, the key stays a file of the secrets', async ({ page }) => {
  await open(page, 'assistant');
  const before = await value(page, 'assistant');
  expect(before).toMatchObject({ url: 'http://127.0.0.1:9/v1', model: 'spec-model', alert_comments: 0 });
  await expect(page.getByTestId('settings-field:model')).toHaveValue('spec-model');
  await expect(page.getByTestId('settings-secret:api_key_file')).toContainText('llm.key');
  // The key is chosen among the files of the secrets: there is no field in which to type one.
  await expect(page.locator('input[type="password"]')).toHaveCount(0);
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();

  await page.getByTestId('settings-field:model').fill('spec-model-2');
  await page.getByTestId('settings-group:extras').locator('summary').click();
  await page.getByTestId('settings-toggle:mcp:true').click();
  await page.getByTestId('settings-form-diff').click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  const diff = page.getByTestId('settings-diff');
  await expect(diff).toContainText('spec-model-2');
  await expect(diff).toContainText('mcp');
  await page.getByRole('button', { name: 'Revenir au formulaire' }).click();
  await saveFrom(page, 'e2e: the assistant from the form');
  expect(await value(page, 'assistant')).toMatchObject({ model: 'spec-model-2', mcp: true, url: 'http://127.0.0.1:9/v1', models: before.models });
});

test('the assistant: the models are a list of rules, and a model with no name is said in line', async ({ page }) => {
  await open(page, 'assistant');
  await page.getByTestId('settings-group:models').locator('summary').first().click();
  await page.getByTestId('settings-add:models').click();
  await expect(page.getByTestId('settings-form-errors')).toContainText('erreur');
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  await page.getByTestId('settings-field:models[1].name').fill('spec-model-2');
  await expect(page.getByTestId('settings-rule:models[1]').getByTestId('settings-field-error')).toContainText('déjà');
  await page.getByTestId('settings-field:models[1].name').fill('spec-third');
  await expect(page.getByTestId('settings-form-errors')).toHaveCount(0);
  await saveFrom(page, 'e2e: a third model');
  expect((await value(page, 'assistant')).models.map((m: { name: string }) => m.name)).toEqual(['spec-other', 'spec-third']);
});

test('the export: a field changed in the form is seen in the diff and saved as the next version', async ({ page }) => {
  await open(page, 'export');
  expect(await value(page, 'export')).toMatchObject({ interval: '1m', otlp: { url: 'http://127.0.0.1:9' } });
  await expect(page.getByTestId('settings-field:otlp.url')).toHaveValue('http://127.0.0.1:9');
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  // An interval under 15 s is said at once.
  await page.getByTestId('settings-field:interval').fill('5s');
  await expect(page.getByTestId('settings-group:general')).toContainText('1 erreur');
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  await page.getByTestId('settings-field:interval').fill('30s');
  await page.getByTestId('settings-form-diff').click();
  await expect(page.getByTestId('settings-diff')).toContainText('30s');
  await page.getByRole('button', { name: 'Revenir au formulaire' }).click();
  await saveFrom(page, 'e2e: the export from the form');
  expect(await value(page, 'export')).toMatchObject({ interval: '30s', otlp: { url: 'http://127.0.0.1:9' } });
});

/** The proof of a change of the directory, typed once: the account tried, its password, and the current password of alice. */
const fillProof = async (page: Page) => {
  await page.getByTestId('settings-ldap-account').fill('alice');
  await page.getByTestId('settings-ldap-account-password').fill(PASSWORDS.alice);
  await page.getByTestId('settings-ldap-current').fill(PASSWORDS.alice);
};
const VIEWERS = 'cn=kafka-viewers,ou=groups,dc=example,dc=org';
/** What the address, the storages and the console hold: no password typed. (The fields of the page hold them while the proof is kept: that is the memory of the screen.) */
const nowhereElse = async (page: Page, logs: string[]) => {
  const everywhere = await page.evaluate(() => JSON.stringify([document.documentElement.outerHTML, location.href, { ...localStorage }, { ...sessionStorage }]));
  expect(everywhere).not.toContain(PASSWORDS.alice);
  expect(logs.join('\n')).not.toContain(PASSWORDS.alice);
};

test('the directory: nothing is saved without the test of a real account on the draft as it stands, and the proof is typed once', async ({ page }) => {
  const logs: string[] = [];
  page.on('console', (m) => logs.push(m.text()));
  // What leaves for the settings of the directory: the proof is in the test and in the save, never in the trial of the diff.
  const sent: { url: string; dry: boolean; proof: boolean }[] = [];
  page.on('request', (r) => {
    if (r.method() === 'GET' || !r.url().includes('/settings/')) return;
    const body = r.postDataJSON() ?? {};
    sent.push({ url: new URL(r.url()).pathname, dry: body.dry_run === true, proof: 'ldap_test' in body && 'current_password' in body });
  });
  await open(page, 'auth.ldap');
  const current = await section(page, 'auth.ldap');
  const ldap = current.value as { url: string; reader_groups: string[]; bind_password_file: string };
  await expect(page.getByTestId('settings-field:url')).toHaveValue(ldap.url);
  await expect(page.getByTestId('settings-secret:bind_password_file')).toContainText('ldap-bind.pw');
  // The password of the service account is a file to choose: no field takes a password but the proof of the test.
  await expect(page.locator('input[type="password"]')).toHaveCount(2);
  const before = await saved(page);

  // A change of a group: "Voir le diff" is held back until a test has succeeded.
  await page.getByTestId('settings-add:reader_groups').click();
  await page.getByTestId(`settings-field:reader_groups[${ldap.reader_groups.length}]`).fill(VIEWERS);
  const diff = page.getByTestId('settings-form-diff');
  await expect(diff).toBeDisabled();
  await expect(page.getByText('Grisé : essayez d’abord un compte réel')).toBeVisible();
  // The server holds the same line for a write: the change without the proof is refused, and nothing is written. The trial (dry_run)
  // asks for none, says that the write will, and writes nothing.
  const changed = { base_version: current.base_version, value: { ...ldap, reader_groups: [...ldap.reader_groups, 'cn=x,dc=example,dc=org'] } };
  const refused = await call(page, 'PUT', '/settings/sections/auth.ldap', changed);
  expect(refused.status()).toBe(422);
  expect((await refused.json()).code).toBe('ldap_needs_test');
  const trial = await call(page, 'PUT', '/settings/sections/auth.ldap', { ...changed, dry_run: true });
  expect(trial.status()).toBe(200);
  expect(await trial.json()).toMatchObject({ status: 'dry_run', changed: ['auth.ldap'] });
  expect(await saved(page)).toBe(before);
  sent.length = 0;

  // The proof is typed once, for the test. The test is a test of this draft; the fields keep what was typed, in the memory of the screen.
  await fillProof(page);
  await page.getByTestId('settings-ldap-test').click();
  const result = page.getByTestId('settings-ldap-result');
  await expect(result).toHaveAttribute('data-ok', 'true');
  await expect(result.locator('[data-fact="role"]')).toContainText('opérateur');
  await expect(page.getByTestId('settings-ldap-account-password')).toHaveValue(PASSWORDS.alice);
  await expect(diff).toBeEnabled();

  // Any change of a field takes the test away, even one that is put back afterwards, and the passwords with it.
  const added = page.getByTestId(`settings-field:reader_groups[${ldap.reader_groups.length}]`);
  await added.fill(VIEWERS + '2');
  await expect(result).toHaveCount(0);
  await expect(diff).toBeDisabled();
  await expect(page.getByText('Grisé : essayez d’abord un compte réel')).toBeVisible();
  await expect(page.getByTestId('settings-ldap-account-password')).toHaveValue('');
  await expect(page.getByTestId('settings-ldap-current')).toHaveValue('');
  await added.fill(VIEWERS);
  await expect(result).toHaveCount(0);
  await expect(diff).toBeDisabled();
  await fillProof(page);
  await expect(diff).toBeDisabled(); // typed, but not tried on this draft
  await page.getByTestId('settings-ldap-test').click();
  await expect(result).toHaveAttribute('data-ok', 'true');
  await expect(diff).toBeEnabled();

  // The diff does not ask for the proof again, and the save does not either: the proof that was kept goes with it.
  await diff.click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  await expect(page.getByTestId('settings-diff')).toContainText('kafka-viewers');
  expect(await saved(page)).toBe(before);
  await expect(page.getByTestId('settings-ldap-kept')).toBeVisible();
  await expect(page.locator('input[type="password"]')).toHaveCount(0);
  const save = page.getByRole('button', { name: `Enregistrer la version ${before + 1}` });
  await expect(save).toBeEnabled();
  await save.click();
  await expect(page.getByTestId('settings-saved')).toContainText(`Version ${before + 1} enregistrée`);
  await expect(page.getByTestId('settings-ldap-result').locator('[data-fact="super_admin"]')).toContainText('oui');
  expect(await saved(page)).toBe(before + 1);
  expect((await value(page, 'auth.ldap')).reader_groups).toEqual([...ldap.reader_groups, VIEWERS]);

  // What left: two tests (one per click), the trial of the diff with no proof, the save with it.
  expect(sent.filter((x) => x.url.endsWith('/ldap/test')).length).toBe(2);
  const writes = sent.filter((x) => x.url.includes('/sections/auth.ldap'));
  expect(writes.map((x) => ({ dry: x.dry, proof: x.proof }))).toEqual([
    { dry: true, proof: false },
    { dry: false, proof: true },
  ]);

  // The save spent the proof: back to the form, nothing is left in the fields; and no password anywhere else.
  await page.getByTestId('settings-form-again').click();
  await expect(page.getByTestId('settings-ldap-account-password')).toHaveValue('');
  await expect(page.getByTestId('settings-ldap-current')).toHaveValue('');
  await nowhereElse(page, logs);
});

test('the directory: the proof is gone when the section is left, and the YAML text takes it once too', async ({ page }) => {
  const logs: string[] = [];
  page.on('console', (m) => logs.push(m.text()));
  const sent: { dry: boolean; proof: boolean }[] = [];
  page.on('request', (r) => {
    if (r.method() === 'PUT' && r.url().includes('/sections/auth.ldap')) {
      const body = r.postDataJSON() ?? {};
      sent.push({ dry: body.dry_run === true, proof: 'ldap_test' in body });
    }
  });
  await open(page, 'auth.ldap');
  const current = await section(page, 'auth.ldap');
  await page.getByTestId('settings-add:reader_groups').click();
  await page.getByTestId(`settings-field:reader_groups[${(current.value as { reader_groups: string[] }).reader_groups.length}]`).fill(VIEWERS + '-left');
  await fillProof(page);
  await page.getByTestId('settings-ldap-test').click();
  await expect(page.getByTestId('settings-ldap-result')).toHaveAttribute('data-ok', 'true');
  await expect(page.getByTestId('settings-form-diff')).toBeEnabled();

  // Leaving the section: what was typed does not wait for the way back. The draft of the form is kept by the page, the test and the proof are not.
  await page.locator('[data-section="alerts"]').click();
  await expect(page.getByRole('region', { name: 'Alertes' })).toBeVisible();
  await page.locator('[data-section="auth.ldap"]').click();
  await expect(page.getByTestId('settings-ldap-account-password')).toHaveValue('');
  await expect(page.getByTestId('settings-ldap-current')).toHaveValue('');
  await expect(page.getByTestId('settings-ldap-result')).toHaveCount(0);
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  await page.getByRole('button', { name: 'Annuler', exact: true }).click();

  // The YAML text: the check asks for no proof; typed once (for the test or straight for the save), it goes with the save.
  const before = await saved(page);
  await page.getByTestId('settings-tab-yaml').click();
  const area = page.getByTestId('settings-text');
  const text = await area.inputValue();
  const edited = text.replace(/(reader_groups: \[[^\]]*)\]/, `$1, "${VIEWERS}-yaml"]`);
  expect(edited).not.toBe(text);
  await area.fill(edited);
  const check = page.getByRole('button', { name: 'Vérifier' });
  await expect(check).toBeEnabled();
  sent.length = 0;
  await check.click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  const save = page.getByRole('button', { name: /^Enregistrer/ });
  await expect(save).toBeDisabled();
  await fillProof(page);
  await page.getByTestId('settings-ldap-test').click();
  await expect(page.getByTestId('settings-ldap-result')).toHaveAttribute('data-ok', 'true');
  await expect(save).toBeEnabled();
  // A change of the text takes the proof away.
  await area.fill(edited + '\n');
  await expect(page.getByTestId('settings-ldap-account-password')).toHaveValue('');
  await area.fill(edited); // the text that was checked again: the check holds, the proof does not
  await expect(save).toBeDisabled();
  await fillProof(page);
  await expect(save).toBeEnabled();
  await save.click();
  await expect(page.getByTestId('settings-saved')).toContainText(`Version ${before + 1} enregistrée`);
  expect(await saved(page)).toBe(before + 1);
  expect(sent.filter((x) => x.dry).every((x) => !x.proof)).toBe(true);
  expect(sent.filter((x) => !x.dry).map((x) => x.proof)).toEqual([true]);
  await expect(page.getByTestId('settings-ldap-account-password')).toHaveValue('');
  await expect(page.getByTestId('settings-ldap-current')).toHaveValue('');
  await nowhereElse(page, logs);
});

test('the directory: a test that does not succeed is said with what it saw, and keeps "Voir le diff" off', async ({ page }) => {
  await open(page, 'auth.ldap');
  // An address that nothing answers at: the test stops at the connection.
  await page.getByTestId('settings-field:url').fill('ldaps://127.0.0.1:1');
  await page.getByTestId('settings-ldap-account').fill('alice');
  await page.getByTestId('settings-ldap-account-password').fill(PASSWORDS.alice);
  await page.getByTestId('settings-ldap-current').fill(PASSWORDS.alice);
  await page.getByTestId('settings-ldap-test').click();
  const result = page.getByTestId('settings-ldap-result');
  await expect(result).toHaveAttribute('data-ok', 'false');
  await expect(result).toHaveAttribute('data-stage', 'connect');
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  await expect(page.getByText('Grisé : essayez d’abord un compte réel')).toBeVisible();
  await page.getByRole('button', { name: 'Annuler', exact: true }).click();
  await expect(page.getByTestId('settings-field:url')).not.toHaveValue('ldaps://127.0.0.1:1');
});
