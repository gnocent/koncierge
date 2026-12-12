import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The form of the masking (train 2, F4), on the bricks of the form of the teams: a rule added, seen in the diff, saved and in force; a rule
// removed, which is a weakening to confirm; a rule that cannot be (the browser says it, or the server does, in line); the empty list.
// Every call is a call of the real API.
//
// What it saves stays in the database of the server of the specs, which the others share. The masking is put in force at once: the spec
// adds a rule of a topic that no other spec reads, and goes back to the version it found at the end (afterAll).
test.describe.configure({ mode: 'serial' });

async function call(page: Page, method: 'GET' | 'PUT' | 'POST', path: string, data?: unknown) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return page.request.fetch(`/api/v1${path}`, { method, data, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
}
const overview = async (page: Page) => (await call(page, 'GET', '/settings')).json();
interface Rule {
  name: string;
  topics?: string[];
  fields?: string[];
  method?: string;
  category?: string;
}
const rules = async (page: Page) => ((await (await call(page, 'GET', '/settings/sections/masking')).json()).value?.rules ?? []) as Rule[];

const open = async (page: Page, query = '') => {
  await page.goto(`/settings?section=masking${query}`);
  await expect(page.getByRole('heading', { name: 'Réglages' })).toBeVisible();
  await expect(page.getByTestId('settings-form')).toBeVisible();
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

test('the form of the masking shows the rules of the server in their order, with the method taken among blocks and no drop-down list', async ({ page }) => {
  await login(page, 'supa');
  await open(page);
  const list = await rules(page);
  expect(list.length).toBeGreaterThan(0);
  for (const [i, r] of list.entries()) {
    await expect(page.getByTestId(`settings-rule:rules[${i}]`)).toContainText(r.name);
    if (i > 0) await page.getByTestId(`settings-rule:rules[${i}]`).locator('summary').click();
    await expect(page.getByTestId(`settings-field:rules[${i}].name`)).toHaveValue(r.name);
    await expect(page.getByTestId(`settings-field:rules[${i}].topics[0]`)).toHaveValue(r.topics?.[0] ?? '');
    await expect(page.getByTestId(`settings-toggle:rules[${i}].method:${r.method}`)).toHaveAttribute('aria-pressed', 'true');
  }
  // The 16 methods of the configuration are blocks, one of which is taken; there is no <select>.
  await expect(page.getByTestId('settings-rule:rules[0]').locator('[data-testid^="settings-toggle:rules[0].method:"]')).toHaveCount(16);
  await expect(page.locator('select')).toHaveCount(0);
  // Nothing is changed: nothing to see nor to save.
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
});

test('a rule added in the form is seen in the diff, confirmed as a weakening, saved as the next version and in force', async ({ page }) => {
  await login(page, 'supa');
  await open(page);
  const before = (await overview(page)).saved;
  const n = (await rules(page)).length;
  await page.getByTestId('settings-add:rules').click();
  // A new rule has no name, no topic and no field: said at once, and the diff is off.
  await expect(page.getByTestId('settings-form-errors')).toContainText('erreur');
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  await expect(page.getByTestId(`settings-rule:rules[${n}]`)).toContainText('3 erreurs');
  await page.getByTestId(`settings-field:rules[${n}].name`).fill('e2e-form-rule');
  await page.getByTestId(`settings-field:rules[${n}].category`).fill('E2E');
  await page.getByTestId(`settings-add:rules[${n}].topics`).click();
  await page.getByTestId(`settings-field:rules[${n}].topics[0]`).fill('e2e-form-masking.*');
  await page.getByTestId(`settings-add:rules[${n}].fields`).click();
  await page.getByTestId(`settings-field:rules[${n}].fields[0]`).fill('value.nothing');
  await page.getByTestId(`settings-toggle:rules[${n}].method:last-4`).click();
  await expect(page.getByTestId(`settings-toggle:rules[${n}].method:last-4`)).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('settings-form-errors')).toHaveCount(0);
  await expect(page.getByTestId('settings-form-diff')).toBeEnabled();

  // Step 2: the diff of the YAML text, the weakening to tick, and nothing is saved yet.
  await page.getByTestId('settings-form-diff').click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  const diff = page.getByTestId('settings-diff');
  await expect(diff.locator('[data-diff-section="masking"]')).toContainText('Masquage');
  await expect(diff).toContainText('e2e-form-rule');
  await expect(diff).toContainText('e2e-form-masking.*');
  await expect(page.getByTestId('settings-masking-note')).toContainText('seront coupés');
  const box = page.getByTestId('settings-weaker');
  await expect(box.locator('[data-weaker="masking_rule_added"]')).toContainText('e2e-form-rule');
  const save = page.getByRole('button', { name: `Enregistrer la version ${before + 1}` });
  await expect(save).toBeDisabled();
  expect((await overview(page)).saved).toBe(before);
  // Back to the form keeps the draft.
  await page.getByRole('button', { name: 'Retour au formulaire' }).click();
  await expect(page.getByTestId(`settings-field:rules[${n}].name`)).toHaveValue('e2e-form-rule');
  await page.getByTestId('settings-form-diff').click();

  // Step 3: confirmed, saved as the next version.
  await page.getByLabel('Commentaire').fill('e2e: a rule of masking from the form');
  await page.getByTestId('settings-weaker-confirm').check();
  await expect(save).toBeEnabled();
  await save.click();
  await expect(page.getByTestId('settings-saved')).toContainText(`Version ${before + 1} enregistrée`);
  await expect(page.getByTestId('settings-saved').locator('[data-applied="masking"]')).toContainText('appliquée à chaud');
  const o = await overview(page);
  expect(o.saved).toBe(before + 1);
  const versions = (await (await call(page, 'GET', '/settings/versions?limit=1')).json()).versions;
  expect(versions[0]).toMatchObject({ id: before + 1, actor: 'supa', source: 'ui', comment: 'e2e: a rule of masking from the form', sections: ['masking'] });
  // The rule is in force: the section holds it, last, with what was typed and chosen.
  expect((await rules(page))[n]).toMatchObject({ name: 'e2e-form-rule', topics: ['e2e-form-masking.*'], fields: ['value.nothing'], method: 'last-4', category: 'E2E' });
  expect(o.sections.find((s: { key: string }) => s.key === 'masking')).toMatchObject({ state: 'applied', apply: 'hot' });

  // The form reads it again, and so does the YAML text.
  await page.getByTestId('settings-form-again').click();
  await expect(page.getByTestId(`settings-rule:rules[${n}]`)).toContainText('e2e-form-rule');
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  await page.getByTestId('settings-tab-yaml').click();
  await expect(page.getByTestId('settings-text')).toHaveValue(/name: e2e-form-rule/);
});

test('a rule removed in the form is a weakening: nothing is saved until it is confirmed, and the section is as it was before', async ({ page }) => {
  await login(page, 'supa');
  await open(page);
  const before = (await overview(page)).saved;
  const list = await rules(page);
  const n = list.length - 1;
  expect(list[n].name).toBe('e2e-form-rule');
  await page.getByTestId(`settings-rule:rules[${n}]`).locator('summary').click();
  await page.getByTestId(`settings-rule-remove:rules[${n}]`).click();
  await expect(page.getByTestId(`settings-rule:rules[${n}]`)).toHaveCount(0);

  await page.getByTestId('settings-form-diff').click();
  await expect(page.getByTestId('settings-valid')).toBeVisible();
  const box = page.getByTestId('settings-weaker');
  await expect(box.locator('[data-weaker="masking_rule_removed"]')).toContainText('e2e-form-rule');
  const save = page.getByRole('button', { name: `Enregistrer la version ${before + 1}` });
  await expect(save).toBeDisabled();
  // The server holds it back too, without the confirmation.
  const refused = await call(page, 'PUT', '/settings/sections/masking', {
    base_version: before,
    value: { ...(await (await call(page, 'GET', '/settings/sections/masking')).json()).value, rules: list.slice(0, n) },
  });
  expect([refused.status(), (await refused.json()).code]).toEqual([409, 'confirm_weaker']);
  expect((await overview(page)).saved).toBe(before);
  await box.getByTestId('settings-weaker-confirm').check();
  await save.click();
  await expect(page.getByTestId('settings-saved')).toBeVisible();
  expect((await overview(page)).saved).toBe(before + 1);
  expect((await rules(page)).map((r) => r.name)).not.toContain('e2e-form-rule');
});

test('a rule that cannot be is stopped: the browser says what is obvious, the server what only it can tell, in line, and nothing is saved', async ({ page }) => {
  await login(page, 'supa');
  await open(page);
  const before = (await overview(page)).saved;
  const n = (await rules(page)).length;
  await page.getByTestId('settings-add:rules').click();
  // A name that another rule has is said at once.
  await page.getByTestId(`settings-field:rules[${n}].name`).fill((await rules(page))[0].name);
  await expect(page.getByTestId(`settings-rule:rules[${n}]`).getByTestId('settings-field-error').first()).toContainText('déjà');
  await page.getByTestId(`settings-field:rules[${n}].name`).fill('e2e-form-bad');
  // No topic and no field: said under each list, and the diff is off.
  const errors = page.getByTestId(`settings-rule:rules[${n}]`).getByTestId('settings-field-error');
  await expect(errors).toHaveText(['Il faut au moins un topic.', 'Il faut au moins un champ.']);
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  await page.getByTestId(`settings-add:rules[${n}].fields`).click();
  await page.getByTestId(`settings-field:rules[${n}].fields[0]`).fill('value.nothing');
  await page.getByTestId(`settings-add:rules[${n}].topics`).click();
  // A topic name with a space: the browser lets it through (the form of a name is the server's), the server refuses on that line.
  await page.getByTestId(`settings-field:rules[${n}].topics[0]`).fill('e2e bad');
  await expect(page.getByTestId('settings-form-errors')).toHaveCount(0);
  await page.getByTestId('settings-form-diff').click();
  await expect(page.getByTestId('settings-error')).toBeVisible();
  await expect(errors.first()).toContainText('expected a topic name');
  await expect(page.getByTestId('settings-form-diff')).toBeDisabled();
  expect((await overview(page)).saved).toBe(before);
  // Fixed: the error goes with the edit.
  await page.getByTestId(`settings-field:rules[${n}].topics[0]`).fill('e2e-form-bad.*');
  await expect(errors).toHaveCount(0);
  await expect(page.getByTestId('settings-form-diff')).toBeEnabled();
  // Discarding gives the saved rules back.
  await page.getByRole('button', { name: 'Annuler les modifications' }).click();
  await expect(page.getByTestId(`settings-rule:rules[${n}]`)).toHaveCount(0);
  expect((await overview(page)).saved).toBe(before);
});

test('with no rule, the list says that nothing is masked and offers to add one; the exemptions wait for a rule', async ({ page }) => {
  await login(page, 'supa');
  await open(page);
  const n = (await rules(page)).length;
  expect(n).toBeGreaterThan(0);
  for (let i = n - 1; i >= 0; i--) {
    if (i > 0) await page.getByTestId(`settings-rule:rules[${i}]`).locator('summary').click();
    await page.getByTestId(`settings-rule-remove:rules[${i}]`).click();
  }
  const empty = page.getByTestId('settings-rules-empty');
  await expect(empty).toContainText('Aucune règle de masquage.');
  await expect(empty).toContainText('Rien n’est masqué');
  await expect(page.getByTestId('settings-masking-exempt')).toContainText('sans effet tant qu’il n’y a pas de règle');
  await expect(page.locator('fieldset.exempt')).toHaveAttribute('disabled', '');
  // The one button adds a rule, and the exemptions are open to edit again.
  await page.getByTestId('settings-add:rules').click();
  await expect(page.getByTestId('settings-rules-empty')).toHaveCount(0);
  await expect(page.locator('fieldset.exempt')).not.toHaveAttribute('disabled', '');
  // Nothing was saved: the draft goes.
  await page.getByRole('button', { name: 'Annuler les modifications' }).click();
  await expect(page.getByTestId('settings-rules-empty')).toHaveCount(0);
  expect((await rules(page)).length).toBe(n);
});
