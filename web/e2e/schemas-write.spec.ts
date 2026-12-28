import { test, expect, type Page } from '@playwright/test';
import { act, actionCall, login } from './helpers';

// The schemas written from the screen of the Schema Registry of `atelier`: a version registered
// (of a subject that does not exist yet, then of one that does: compatible, already known,
// incompatible), a version and a subject deleted softly, then for good, a deletion that the
// registry refuses because another schema refers to the version. The registry is shared by all
// the specs (schemas.spec.ts counts its 8 subjects): each test works on subjects named e2e-write-*
// and removes them, for good, whatever happens. (e2e/serve.sh)

const WRITTEN = ['e2e-write-register-value', 'e2e-write-delete-value'];

const v1 = '{"type":"record","name":"Evt","namespace":"e2e","fields":[{"name":"id","type":"string"}]}';
const v2 = '{"type":"record","name":"Evt","namespace":"e2e","fields":[{"name":"id","type":"string"},{"name":"note","type":["null","string"],"default":null}]}';
const bad = '{"type":"record","name":"Evt","namespace":"e2e","fields":[{"name":"id","type":"string"},{"name":"must","type":"string"}]}';

test.beforeEach(async ({ page }) => {
  await login(page);
});

// Whatever a test left: deleted softly, then for good.
test.afterEach(async ({ page }) => {
  for (const subject of WRITTEN) {
    for (const permanent of [false, true]) {
      const body = { kind: 'schema.delete', subject, scope: 'subject', permanent };
      const plan = await actionCall(page, 'plan', body);
      if (!plan.ok()) break;
      const p = await plan.json();
      if (p.blockers?.length) continue;
      await actionCall(page, 'execute', { ...body, fingerprint: p.fingerprint, confirm: p.confirm });
    }
  }
});

const rows = (page: Page, subject: string) => page.locator(`[data-testid="schema-row"][data-subject="${subject}"]`);
const preview = async (page: Page) => {
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'schema.register');
};

test('a version is registered: a new subject first, then a compatible one, one the registry knows, an incompatible one', async ({ page }) => {
  const subject = WRITTEN[0];
  await page.goto('/c/atelier/schemas?as=table');
  await page.getByTestId('schemas-new').click();
  await expect(page.getByTestId('action-panel')).toHaveAttribute('aria-label', 'Nouveau sujet');
  // The form is in the page, as wide as the drawing: the column on the right is too narrow for the text of a schema.
  await expect(page.getByTestId('side-panel').getByTestId('action-panel')).toHaveCount(0);
  // Nothing to preview before there is a name and a schema; the type is in blocks.
  await expect(page.getByTestId('action-preview-button')).toBeDisabled();
  await expect(page.getByTestId('schema-register-type-AVRO')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('schema-register-type-PROTOBUF')).toHaveAttribute('aria-pressed', 'false');
  await page.getByTestId('schema-register-name').fill(subject);
  await page.getByTestId('schema-register-text').fill(v1);
  await preview(page);
  await expect(page.getByTestId('action-warning-new_subject')).toBeVisible();
  await expect(page.getByTestId('plan-register-version')).toContainText('aucune');
  await expect(page.getByTestId('plan-register-version')).toContainText('v1');
  await expect(page.getByTestId('plan-register-id')).toContainText('rendu par le registre après l’enregistrement');
  // A preview writes nothing.
  expect((await page.request.get(`/api/v1/clusters/atelier/schemas/${subject}`)).status()).toBe(404);
  await page.screenshot({ path: 'test-results/schemas-write/register-new.png' });

  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(page.getByTestId('action-done')).toContainText(`Version 1 de ${subject} enregistrée, id `);
  // The screen goes to the subject, where it is read again.
  await expect(page).toHaveURL(new RegExp(`subject=${subject}`));
  await expect(page.getByTestId('schema-subject')).toHaveText(subject);
  // A subject opens on the difference; its text is a view of its own, the versions on the rail above every view.
  await page.getByTestId('schema-view-text').click();
  await expect(page.getByTestId('schema-version-1')).toHaveAttribute('aria-pressed', 'true');

  // A new version: the text starts from the last one, the type is the subject's.
  await page.getByTestId('schema-register-open').click();
  await expect(page.getByTestId('schema-register-text')).toHaveValue(/"name": "Evt"/);
  await expect(page.getByTestId('schema-register-type-AVRO')).toHaveAttribute('aria-pressed', 'true');
  // The schema of the last version again (as the simulated registry compares: the text it holds): the registry knows it, and says which.
  await page.getByTestId('schema-register-text').fill(v1);
  await preview(page);
  await expect(page.getByTestId('action-warning-already_registered')).toContainText('version 1, id ');
  await expect(page.getByTestId('plan-register-id')).not.toContainText('rendu par le registre');
  const known = (await page.getByTestId('plan-register-id').textContent())?.trim() ?? '';

  await page.getByTestId('schema-register-text').fill(v2);
  await preview(page);
  await expect(page.getByTestId('action-warning-already_registered')).toHaveCount(0);
  await expect(page.getByTestId('action-said')).toContainText('Compatible : le registre accepte ce schéma comme version 2, au niveau BACKWARD');
  await expect(page.getByTestId('plan-register-version')).toContainText('v1');
  await expect(page.getByTestId('plan-register-version')).toContainText('v2');
  await expect(page.getByTestId('action-confirm')).toBeEnabled();
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  const done = (await page.getByTestId('action-done').textContent()) ?? '';
  expect(done).toMatch(/Version 2 de e2e-write-register-value enregistrée, id \d+/);
  expect(done).not.toContain(`id ${known}.`);
  await expect(page.getByTestId('schema-version-2')).toHaveAttribute('aria-pressed', 'true');
  // With no version asked, the text view compares the two last ones: a click reads this one alone.
  await page.getByTestId('schema-version-2').click();
  await expect(page.getByTestId('schema-text')).toContainText('"name": "note"');
  expect((await (await page.request.get(`/api/v1/clusters/atelier/schemas/${subject}`)).json()).versions).toEqual([1, 2]);

  // Incompatible: the reason of the registry, as it gives it, and no way to run. The subject gets
  // a level of its own first: the global level is shared with the other specs, which may leave it
  // elsewhere than BACKWARD (seen in a run of several files, not alone).
  {
    // Already its own BACKWARD (a subject of this name deleted and made again keeps its level): no_change, nothing to do.
    const level = { kind: 'schema.compat', subject, level: 'BACKWARD' };
    const plan = await (await actionCall(page, 'plan', level)).json();
    if (!plan.blockers?.length) await act(page, level);
  }
  // The page is read again once the level is its own, so that nothing redraws the panel under the typing.
  await page.goto(`/c/atelier/schemas?subject=${subject}&as=table`);
  await expect(page.getByTestId('schema-subject')).toHaveText(subject);
  await page.getByTestId('schema-register-open').click();
  await expect(page.getByTestId('schema-register-text')).not.toHaveValue('');
  await page.getByTestId('schema-register-text').fill(bad);
  await expect(page.getByTestId('schema-register-text')).toHaveValue(bad);
  await preview(page);
  const reason = page.getByTestId('action-blocker-incompatible').first();
  if (!(await reason.count())) {
    // Said in the failure, the plan as the API gives it for the same request.
    const plan = await (await actionCall(page, 'plan', { kind: 'schema.register', subject, schema: bad, schema_type: 'AVRO' })).json();
    console.log('plan of the incompatible schema:', JSON.stringify({ blockers: plan.blockers, warnings: plan.warnings, after: plan.after }));
  }
  await expect(reason).toContainText('Incompatible avec le registre : Incompatibility{type:READER_FIELD_MISSING_DEFAULT_VALUE');
  await expect(reason).toContainText('message:must}');
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
  await expect(page.getByTestId('action-hint')).toContainText('Bloqué');
  await page.screenshot({ path: 'test-results/schemas-write/register-incompatible.png' });
  expect((await (await page.request.get(`/api/v1/clusters/atelier/schemas/${subject}`)).json()).versions).toEqual([1, 2]);
});

test('a version, then a subject, is deleted softly and greyed, then deleted for good', async ({ page }) => {
  const subject = WRITTEN[1];
  await act(page, { kind: 'schema.register', subject, schema: v1, schema_type: 'AVRO' });
  await act(page, { kind: 'schema.register', subject, schema: v2, schema_type: 'AVRO' });
  await page.goto(`/c/atelier/schemas?subject=${subject}&as=table`);
  await page.getByTestId('schema-view-text').click();
  await expect(page.getByTestId('schema-version-2')).toHaveAttribute('aria-pressed', 'true');

  // The registry only removes for good what was deleted first: the screen offers no other order.
  const early = await (await actionCall(page, 'plan', { kind: 'schema.delete', subject, scope: 'version', version: 2, permanent: true })).json();
  expect(early.blockers.map((b: { code: string }) => b.code)).toEqual(['not_deleted_first']);

  // Soft: no name to retype.
  await page.getByTestId('schema-delete-open').click();
  await expect(page.getByTestId('action-panel')).toHaveAttribute('aria-label', `Supprimer ${subject}`);
  await expect(page.getByTestId('schema-delete-scope-version')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('schema-delete-how-soft')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('schema-delete-how-hard')).toBeDisabled();
  await expect(page.getByTestId('plan-schema-delete-version')).toHaveAttribute('data-version', '2');
  await expect(page.getByTestId('plan-schema-delete-version')).toHaveAttribute('data-after', 'soft');
  await expect(page.getByTestId('plan-schema-delete-last')).toContainText('v2');
  await expect(page.getByTestId('plan-schema-delete-last')).toContainText('v1');
  await expect(page.getByTestId('action-retype')).toHaveCount(0);
  await expect(page.getByTestId('action-confirm')).toHaveText('Supprimer en douceur');
  await expect(page.getByTestId('action-confirm')).toBeEnabled();
  await page.screenshot({ path: 'test-results/schemas-write/delete-soft.png' });
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(page.getByTestId('action-done')).toContainText(`${subject} v2 supprimé en douceur`);
  // Still there, drawn apart, with its badge; the last version is now the one that lives.
  await expect(page.getByTestId('schema-version-2')).toContainText('supprimé');
  await expect(page.getByTestId('schema-version-2').locator('rect.gone')).toHaveCount(1);
  await expect(page.getByTestId('schema-version-1')).toContainText('dernière');
  await expect(page.getByTestId('schema-version-1')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('schema-version-2').click();
  await expect(page.getByTestId('schema-version-2').getByTestId('schema-version-deleted')).toBeAttached();
  await expect(page.getByTestId('schema-text')).toContainText('"name": "note"');
  expect((await (await page.request.get(`/api/v1/clusters/atelier/schemas/${subject}/versions/2`)).json()).deleted).toBe(true);

  // The deleted version is deleted for good only: the soft deletion is no more offered.
  await page.getByTestId('schema-delete-open').click();
  await expect(page.getByTestId('schema-delete-how-soft')).toBeDisabled();
  await expect(page.getByTestId('schema-delete-how-hard')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('schema-delete-open').click();

  // The whole subject, softly: both versions are deleted, the subject is greyed in the list.
  await page.getByTestId('schema-version-1').click();
  await page.getByTestId('schema-delete-open').click();
  await page.getByTestId('schema-delete-scope-subject').click();
  await expect(page.getByTestId('plan-schema-delete-version')).toHaveCount(1);
  await expect(page.getByTestId('plan-schema-delete-last')).toContainText('aucune');
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(page.getByTestId('schema-deleted')).toBeVisible();
  await expect(page.getByTestId('schema-deleted-note')).toContainText('supprimé en douceur');
  // The row of the list says it too.
  await page.getByTestId('schemas-back').click();
  await expect(rows(page, subject)).toHaveAttribute('data-deleted', 'true');
  await expect(rows(page, subject).getByTestId('schema-row-deleted')).toBeVisible();
  // The row chooses the subject, the column opens it.
  await rows(page, subject).getByTestId('schema-open').click();
  await page.getByTestId('side-panel').getByTestId('schema-open').click();
  // The list left is the one the way back returns to.
  await expect(page).toHaveURL(/as=table/);
  await expect(page.getByTestId('schema-version-1')).toContainText('supprimé');
  await page.screenshot({ path: 'test-results/schemas-write/deleted.png' });

  // For good: the name of the subject typed again, and the subject is gone.
  await page.getByTestId('schema-delete-open').click();
  await page.getByTestId('schema-delete-scope-subject').click();
  await expect(page.getByTestId('action-panel')).toHaveAttribute('aria-label', `Supprimer définitivement ${subject}`);
  await expect(page.getByTestId('schema-delete-how-hard')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('action-retype')).toBeVisible();
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
  await page.getByTestId('action-typed').fill(subject);
  await expect(page.getByTestId('action-confirm')).toBeEnabled();
  await page.screenshot({ path: 'test-results/schemas-write/delete-hard.png' });
  await page.getByTestId('action-confirm').click();
  await expect(page.getByTestId('action-panel')).toHaveCount(0);
  await expect(page.getByTestId('action-done')).toContainText('supprimé définitivement');
  await expect(rows(page, subject)).toHaveCount(0);
  // Back on the list, no subject open.
  await expect(page.getByTestId('schemas-card')).toBeVisible();
  await expect(page.getByTestId('schema-subject')).toHaveCount(0);
  expect((await page.request.get(`/api/v1/clusters/atelier/schemas/${subject}`)).status()).toBe(404);
});

test('a version that another schema refers to is not deleted: the screen says which', async ({ page }) => {
  // payments-value (Protobuf) imports common-money.
  await page.goto('/c/atelier/schemas?subject=common-money&as=table');
  await expect(page.getByTestId('schema-subject')).toHaveText('common-money');
  await page.getByTestId('schema-delete-open').click();
  const refused = page.getByTestId('action-blocker-referenced');
  await expect(refused).toContainText('La version 1 est référencée par payments-value v1');
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
  await expect(page.getByTestId('action-hint')).toContainText('Bloqué');
  await page.screenshot({ path: 'test-results/schemas-write/delete-referenced.png' });
  // The whole subject is refused the same way.
  await page.getByTestId('schema-delete-scope-subject').click();
  await expect(page.getByTestId('action-blocker-referenced')).toContainText('payments-value v1');
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
  expect((await (await page.request.get('/api/v1/clusters/atelier/schemas/common-money')).json()).versions).toEqual([1]);
});
