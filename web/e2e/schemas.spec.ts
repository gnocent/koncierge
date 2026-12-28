import { test, expect, type Page } from '@playwright/test';
import { actionCall, login } from './helpers';
import { domain, prefs, screen, view } from './frame-helpers';
import { topicTab } from './donnees-helpers';

// The Schema Registry of a cluster, read, tested and its levels changed. `atelier`
// declares the simulated one (schema_registry: {sim: true}): 8 subjects named after
// the topics of the small preset, where orders-value has two versions (the second
// adds the field channel), payments-value is Protobuf and refers to common-money,
// clickstream-value is a JSON Schema and audit-log-value has a compatibility level
// of its own (FULL, the registry being BACKWARD). `banc` declares none. `atelier` is
// also open to actions: the server being shared by all the specs, each test that
// changes a level puts it back where it found it. (e2e/serve.sh)

test.beforeEach(async ({ page }) => {
  await login(page);
});

const rows = (page: import('@playwright/test').Page) => page.getByTestId('schema-row');
const row = (page: import('@playwright/test').Page, subject: string) => page.locator(`[data-testid="schema-row"][data-subject="${subject}"]`);

test('the tab is there when the cluster declares a registry, and only then', async ({ page }) => {
  const list = await (await page.request.get('/api/v1/clusters')).json();
  const by = Object.fromEntries(list.items.map((c: { id: string; schema_registry?: boolean }) => [c.id, c.schema_registry]));
  expect([by.atelier, by.banc, by.demo]).toEqual([true, undefined, undefined]);

  await page.goto('/c/banc');
  await expect(page.getByTestId('tab-overview')).toBeVisible();
  await domain(page, 'donnees');
  await expect(page.getByTestId('tab-schemas')).toHaveCount(0);
  await page.goto('/c/banc/t/orders');
  await expect(page.getByTestId('topic-tab-messages')).toBeVisible();
  await expect(page.getByTestId('topic-tab-schemas')).toHaveCount(0);
  // Without a registry the switch of the settings has no Schemas block, and the address that asks for it shows none.
  await topicTab(page, 'config');
  await expect(page.getByTestId('topic-tab-access')).toBeVisible();
  await expect(page.getByTestId('topic-tab-schemas')).toHaveCount(0);
  await page.goto('/c/banc/t/orders?tab=config&view=schemas');
  await expect(page.getByTestId('topic-tab-access')).toBeVisible();
  await expect(page.getByTestId('topic-schemas')).toHaveCount(0);
  // The address of a cluster that has none says so, and so does the API.
  await page.goto('/c/banc/schemas?as=table');
  await expect(page.getByTestId('schemas-none')).toContainText('ne déclare pas de Schema Registry');
  const r = await page.request.get('/api/v1/clusters/banc/schemas');
  expect([r.status(), (await r.json()).code]).toEqual([404, 'no_schema_registry']);

  await page.goto('/c/atelier');
  await screen(page, 'tab-schemas');
  await expect(page).toHaveURL(/\/c\/atelier\/schemas$/);
  await expect(page.getByTestId('tab-schemas')).toHaveAttribute('aria-current', 'page');
  await expect(page.getByTestId('time-band-off')).toContainText('Les schémas se lisent au registre');
  // When the registry was read is in the bubble of the pill of the screen.
  await expect(page.getByTestId('state-pill')).toHaveAttribute('title', /Lu au registre le \d/);
});

test('the head holds four figures, the level and the mode on theirs', async ({ page }) => {
  await page.goto('/c/atelier/schemas?as=table');
  await expect(page.getByTestId('schemas-indicators').locator('.figure')).toHaveCount(4);
  await expect(page.getByTestId('schemas-ind-subjects').locator('b')).toHaveText('8');
  await expect(page.getByTestId('schemas-global')).toContainText(/hérit/);
  await expect(page.getByTestId('schemas-mode')).toHaveAttribute('href', /\/events\?kind=schema/);
  // The count of the changed subjects is the verdict, beside the figures.
  await expect(page.getByTestId('schemas-indicators-verdict')).toBeVisible();
});

test('the subjects are listed with their type, their last version and their level, and the filter narrows them', async ({ page }) => {
  await page.goto('/c/atelier/schemas?as=table');
  await expect(rows(page)).toHaveCount(8);
  await expect(page.getByTestId('schemas-global').locator('b')).toHaveText('BACKWARD');
  await expect(page.getByTestId('schemas-mode').locator('b')).toHaveText('READWRITE');
  await expect(page.getByTestId('schemas-range')).toContainText('1–8 sur 8');
  await expect(row(page, 'orders-value')).toContainText('Avro');
  await expect(row(page, 'orders-value')).toContainText('v2');
  await expect(row(page, 'orders-key')).toContainText('v1');
  await expect(row(page, 'payments-value')).toContainText('Protobuf');
  await expect(row(page, 'clickstream-value')).toContainText('JSON Schema');
  await expect(row(page, 'audit-log-value').getByTestId('schema-row-level')).toHaveText('FULL');
  await expect(row(page, 'orders-value').getByTestId('schema-row-level')).toHaveText('BACKWARD');
  await page.screenshot({ path: 'test-results/schemas/list.png' });

  // Anywhere in the name; the address keeps it, a reload too.
  await page.getByTestId('schemas-filter').fill('ORDERS');
  await expect(page).toHaveURL(/q=ORDERS/);
  await expect(rows(page)).toHaveCount(2);
  await expect(page.getByTestId('schemas-range')).toContainText('1–2 sur 2');
  await page.reload();
  await expect(page.getByTestId('schemas-filter')).toHaveValue('ORDERS');
  await expect(rows(page)).toHaveCount(2);

  await page.getByTestId('schemas-filter').fill('nothing-like-that');
  await expect(page.getByTestId('schemas-empty')).toContainText('Aucun sujet ne correspond');
  await page.getByTestId('schemas-filter').fill('');
  await expect(rows(page)).toHaveCount(8);
});

test('a subject shows its versions on the rail and its schema laid out; each version has its own', async ({ page }) => {
  await page.goto('/c/atelier/schemas?as=table');
  // A row chooses the subject; the column opens it.
  await row(page, 'orders-value').getByTestId('schema-open').click();
  await expect(page).toHaveURL(/lu=subject%3Aorders-value/);
  await page.getByTestId('side-panel').getByTestId('schema-open').click();
  await expect(page).toHaveURL(/[?&]subject=orders-value/);
  await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
  await expect(page.getByTestId('schema-type')).toHaveText('Avro');
  // A subject opens on the difference; the text is its own view, the versions on the rail above every view.
  await page.getByTestId('schema-view-text').click();
  await page.getByTestId('schema-version-2').click();
  // The last version is the one shown, and says it is the last.
  await expect(page.getByTestId('schema-version-2')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('schema-version-2')).toContainText('dernière');
  await expect(page.getByTestId('schema-text')).toContainText('"name": "channel"');
  // Laid out: one key a line, and in the order of the schema.
  const text = (await page.getByTestId('schema-text').textContent()) ?? '';
  expect(text.split('\n').length).toBeGreaterThan(20);
  expect(text.indexOf('"id"')).toBeLessThan(text.indexOf('"customer"'));
  // It follows the global level.
  await expect(page.getByTestId('schema-level')).toContainText('niveau, hérité du global');
  await page.screenshot({ path: 'test-results/schemas/subject.png' });

  await page.getByTestId('schema-version-1').click();
  await expect(page).toHaveURL(/v=1/);
  await expect(page.getByTestId('schema-version-1')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('schema-text')).not.toContainText('channel');
  await page.getByTestId('schema-version-2').click();
  await expect(page).toHaveURL(/v=2/);
  await expect(page.getByTestId('schema-text')).toContainText('channel');

  // A level of its own is told as such.
  await page.goto('/c/atelier/schemas?subject=audit-log-value&as=table');
  await expect(page.getByTestId('schema-level')).toContainText('FULL');
  await expect(page.getByTestId('schema-level')).toContainText('niveau posé sur ce sujet');
  await expect(page.getByTestId('schemas-indicators-verdict')).toContainText('Une seule version'); // nothing to compare
});

test('the difference of two versions names the field that the second adds', async ({ page }) => {
  await page.goto('/c/atelier/schemas?subject=orders-value&as=table');
  // Two versions compared by default: the lines are in the view Text, the older one on the left.
  await page.getByTestId('schema-view-text').click();
  const diff = page.getByTestId('schema-diff');
  await expect(diff).toBeVisible();
  await expect(diff).toHaveAttribute('data-from', '1');
  await expect(diff).toHaveAttribute('data-to', '2');
  await expect(page.getByTestId('schema-diff-title')).toHaveText('Version 1 → version 2');
  // Added lines only, and the field is in them.
  await expect(diff.getByTestId('schema-diff-del')).toHaveCount(0);
  await expect(diff.getByTestId('schema-diff-add').filter({ hasText: '"name": "channel"' })).toHaveCount(1);
  await expect(diff.getByTestId('schema-diff-add').filter({ hasText: '"default": "web"' })).toHaveCount(1);
  await expect(page.getByTestId('schema-diff-summary')).toContainText('−0 retirées');
  // The same lines are the ones of the schema, unchanged around them.
  await expect(diff).toContainText('"name": "currency"');
  await page.screenshot({ path: 'test-results/schemas/diff.png' });

  // The other way round, the same lines are removed: no gesture of the rail puts the older version on the right, the address does.
  await page.goto('/c/atelier/schemas?subject=orders-value&view=text&v=1&with=2');
  await expect(diff).toHaveAttribute('data-from', '2');
  await expect(diff).toHaveAttribute('data-to', '1');
  await expect(diff.getByTestId('schema-diff-add')).toHaveCount(0);
  await expect(diff.getByTestId('schema-diff-del').filter({ hasText: '"name": "channel"' })).toHaveCount(1);

  // A version taken on the rail is read alone.
  await page.getByTestId('schema-version-2').click();
  await expect(page).not.toHaveURL(/with=/);
  await expect(page.getByTestId('schema-diff')).toHaveCount(0);
  await expect(page.getByTestId('schema-text')).toBeVisible();
});

test('the references of a Protobuf schema lead to the subject it imports', async ({ page }) => {
  await page.goto('/c/atelier/schemas?subject=payments-value&as=table');
  await expect(page.getByTestId('schema-type')).toHaveText('Protobuf');
  await page.getByTestId('schema-view-text').click();
  await expect(page.getByTestId('schema-text')).toContainText('import "common/money.proto";');
  await expect(page.getByTestId('schema-text')).toContainText('message Payment {');
  // What it imports is told with the whole schema.
  await page.getByTestId('schema-view-full').click();
  const ref = page.getByTestId('schema-ref');
  await expect(ref).toHaveCount(1);
  await expect(ref).toContainText('common/money.proto');
  await expect(ref).toContainText('version 1');
  await ref.getByTestId('schema-ref-open').click();
  await expect(page).toHaveURL(/subject=common-money&v=1/);
  await expect(page.getByTestId('schema-subject')).toHaveText('common-money');
  await expect(page.getByTestId('schema-text')).toContainText('message Money {');
  await page.getByTestId('schema-view-full').click();
  await expect(page.getByTestId('schema-ref')).toHaveCount(0);
  await expect(page.getByTestId('schema-refs')).toContainText('n’en importe aucun autre');
  await page.screenshot({ path: 'test-results/schemas/protobuf.png' });

  await page.goto('/c/atelier/schemas?subject=clickstream-value&as=table');
  // The tile says « JSON »; its bubble says the whole name.
  await expect(page.getByTestId('schema-type')).toHaveText('JSON');
  await page.getByTestId('schema-id').hover();
  await expect(page.getByRole('tooltip')).toContainText('JSON Schema');
  await page.getByTestId('schema-view-text').click();
  await expect(page.getByTestId('schema-text')).toContainText('"$schema"');
});

test('a subject that is not in the registry says so', async ({ page }) => {
  await page.goto('/c/atelier/schemas?subject=nobody-value&as=table');
  await expect(page.getByTestId('schema-gone')).toContainText('n’est plus au registre');
  const r = await page.request.get('/api/v1/clusters/atelier/schemas/nobody-value');
  expect(r.status()).toBe(404);
});

test('a topic shows the subjects of its key and of its value, and leads to them', async ({ page }) => {
  await page.goto('/c/atelier/t/orders?tab=placement');
  await topicTab(page, 'schemas');
  await expect(page).toHaveURL(/(?=.*tab=config)(?=.*view=schemas)/);
  const items = page.getByTestId('topic-schema');
  await expect(items).toHaveCount(2);
  await expect(items.nth(0)).toHaveAttribute('data-role', 'key');
  await expect(items.nth(0)).toHaveAttribute('data-subject', 'orders-key');
  await expect(items.nth(1)).toHaveAttribute('data-role', 'value');
  await expect(items.nth(1)).toContainText('orders-value');
  await expect(items.nth(1)).toContainText('v2');
  await expect(items.nth(1).getByTestId('topic-schema-level')).toHaveText('BACKWARD');
  await page.screenshot({ path: 'test-results/schemas/topic.png' });
  await items.nth(1).getByTestId('topic-schema-open').click();
  await expect(page).toHaveURL(/\/c\/atelier\/schemas\?subject=orders-value$/);
  await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');

  // Only the subjects that exist; none is said.
  await page.goto('/c/atelier/t/audit-log?tab=schemas');
  await expect(page.getByTestId('topic-schema')).toHaveCount(1);
  await expect(page.getByTestId('topic-schema')).toHaveAttribute('data-subject', 'audit-log-value');
  await page.goto('/c/atelier/t/legacy-events?tab=schemas');
  await expect(page.getByTestId('topic-schemas-none')).toContainText('ni « legacy-events-key » ni « legacy-events-value »');
  await page.getByTestId('topic-schemas-all').click();
  await expect(page).toHaveURL(/\/c\/atelier\/schemas$/);
});

// The second version of orders-value with one more field: one that has a default, which the
// registry takes at the level BACKWARD, and one that has none, which it refuses.
const ORDER =
  '{"type":"record","name":"Order","namespace":"shop.orders","fields":[{"name":"id","type":"string"},{"name":"customer","type":"string"},{"name":"amount","type":"double"},{"name":"currency","type":"string"},{"name":"channel","type":"string","default":"web"}';
const COMPATIBLE = `${ORDER},{"name":"note","type":"string","default":""}]}`;
const INCOMPATIBLE = `${ORDER},{"name":"region","type":"string"}]}`;

async function post(page: Page, path: string, data: unknown) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return page.request.post(`/api/v1${path}`, { data, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
}

/** A subject as the API says it. */
const subjectOf = async (page: Page, name: string) => (await page.request.get(`/api/v1/clusters/atelier/schemas/${name}`)).json();

/** Puts a level back where a test found it: a subject follows the global level again (reset), or the global one is set. */
async function restore(page: Page, body: { subject?: string; level?: string; reset?: boolean }) {
  const action = { kind: 'schema.compat', ...body };
  const plan = await (await actionCall(page, 'plan', action)).json();
  if (!plan.blockers?.length) await actionCall(page, 'execute', { ...action, fingerprint: plan.fingerprint });
}

test('a schema is tested against a subject: incompatible with the reasons of the registry, then compatible, and nothing is registered', async ({ page }) => {
  await page.goto('/c/atelier/schemas?subject=orders-value&as=table');
  await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
  await expect(page.getByTestId('schema-test')).toHaveCount(0);
  await page.getByTestId('schema-test-open').click();
  await expect(page.getByTestId('schema-test')).toBeVisible();
  // The type is the one of the subject, in blocks; the level that applies is told.
  await expect(page.getByTestId('schema-test-type-AVRO')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('schema-test-type-PROTOBUF')).toHaveAttribute('aria-pressed', 'false');
  await expect(page.getByTestId('schema-test-help')).toContainText('BACKWARD');
  await expect(page.getByTestId('schema-test-run')).toBeDisabled();

  await page.getByTestId('schema-test-text').fill(INCOMPATIBLE);
  await page.getByTestId('schema-test-run').click();
  const result = page.getByTestId('schema-test-result');
  await expect(result).toHaveAttribute('data-compatible', 'false');
  await expect(page.getByTestId('schema-test-verdict')).toContainText('Incompatible');
  await expect(page.getByTestId('schema-test-reason')).toHaveCount(1);
  await expect(page.getByTestId('schema-test-reason')).toContainText('READER_FIELD_MISSING_DEFAULT_VALUE');
  await expect(page.getByTestId('schema-test-reason')).toContainText('region');
  await expect(page.getByTestId('schema-test-level')).toHaveAttribute('data-level', 'BACKWARD');
  await expect(page.getByTestId('schema-test-level')).toContainText('Rien n’a été enregistré');
  await page.screenshot({ path: 'test-results/schemas/test-incompatible.png' });

  // An answer is for the schema it was asked for: typing takes it away.
  await page.getByTestId('schema-test-text').fill(COMPATIBLE);
  await expect(result).toHaveCount(0);
  await page.getByTestId('schema-test-run').click();
  await expect(result).toHaveAttribute('data-compatible', 'true');
  await expect(page.getByTestId('schema-test-verdict')).toContainText('Compatible');
  await expect(page.getByTestId('schema-test-reason')).toHaveCount(0);
  await page.screenshot({ path: 'test-results/schemas/test-compatible.png' });

  // A schema that the registry cannot read says so, with its words.
  await page.getByTestId('schema-test-text').fill('{not json');
  await page.getByTestId('schema-test-run').click();
  await expect(page.getByTestId('schema-test-error')).toContainText('Le registre ne lit pas ce schéma');
  await expect(result).toHaveCount(0);

  // Nothing was registered by any of the three: the same versions, the same subjects.
  expect((await subjectOf(page, 'orders-value')).versions).toEqual([1, 2]);
  expect((await (await page.request.get('/api/v1/clusters/atelier/schemas')).json()).total).toBe(8);
  await page.getByTestId('schema-test-close').click();
  await expect(page.getByTestId('schema-test')).toHaveCount(0);
  await page.getByTestId('schema-view-text').click();
  await expect(page.getByTestId('schema-version-2')).toBeVisible();
  await expect(page.getByTestId('schema-version-3')).toHaveCount(0);

  // A Protobuf subject is tested as Protobuf, unless another type is picked: the type is part of what the registry compares.
  await page.goto('/c/atelier/schemas?subject=payments-value&as=table');
  await page.getByTestId('schema-test-open').click();
  await expect(page.getByTestId('schema-test-type-PROTOBUF')).toHaveAttribute('aria-pressed', 'true');
  await page.getByTestId('schema-test-type-JSON').click();
  await expect(page.getByTestId('schema-test-type-JSON')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('schema-test-type-PROTOBUF')).toHaveAttribute('aria-pressed', 'false');
  await page.getByTestId('schema-test-text').fill('{"type":"object"}');
  await page.getByTestId('schema-test-run').click();
  await expect(page.getByTestId('schema-test-result')).toHaveAttribute('data-compatible', 'false');
  await expect(page.getByTestId('schema-test-reason')).toContainText('TYPE_MISMATCH');
});

test('a schema for a subject the registry does not have is compatible by definition; the API says so', async ({ page }) => {
  const r = await post(page, '/clusters/atelier/schemas/brand-new-value/compatibility', { schema: INCOMPATIBLE, type: 'AVRO' });
  expect(r.status()).toBe(200);
  expect(await r.json()).toEqual({ compatible: true, messages: [], level: 'BACKWARD', note: 'new_subject' });
  expect((await page.request.get('/api/v1/clusters/atelier/schemas/brand-new-value')).status()).toBe(404);
  // A version that the subject does not have is not a new subject.
  const v = await post(page, '/clusters/atelier/schemas/orders-value/compatibility', { schema: COMPATIBLE, version: 9 });
  expect(v.status()).toBe(404);
  // Asked without a type, the schema is Avro; one that is no schema is refused with the code of it, and no body at all is a bad request.
  const bad = await post(page, '/clusters/atelier/schemas/orders-value/compatibility', { schema: '{not json' });
  expect([bad.status(), (await bad.json()).code]).toEqual([422, 'invalid_schema']);
  const none = await post(page, '/clusters/atelier/schemas/orders-value/compatibility', {});
  expect(none.status()).toBe(400);
});

test('the level of a subject is changed through its preview, shown in the journal, then goes back to the global one', async ({ page }) => {
  try {
    await page.goto('/c/atelier/schemas?subject=orders-value&as=table');
    await expect(page.getByTestId('schema-level')).toContainText('niveau, hérité du global');
    await page.getByTestId('schema-level-action').click();
    await expect(page.getByTestId('action-panel')).toBeVisible();
    await expect(page.getByTestId('action-help')).toContainText('Ne touche ni aux versions existantes ni aux messages déjà écrits');
    // Seven levels and "follow the global one", none chosen: no preview yet. The one in force is marked.
    for (const level of ['BACKWARD', 'BACKWARD_TRANSITIVE', 'FORWARD', 'FORWARD_TRANSITIVE', 'FULL', 'FULL_TRANSITIVE', 'NONE', 'follow']) {
      await expect(page.getByTestId(`compat-level-${level}`)).toBeVisible();
      await expect(page.getByTestId(`compat-level-${level}`)).toHaveAttribute('aria-pressed', 'false');
    }
    await expect(page.getByTestId('compat-level-follow')).toContainText('actuel');
    await expect(page.getByTestId('action-preview')).toHaveCount(0);

    await page.getByTestId('compat-level-FULL').click();
    await expect(page.getByTestId('compat-level-words')).toContainText('BACKWARD et FORWARD à la fois');
    await expect(page.getByTestId('action-preview')).toBeVisible();
    // Before and after: the level of the subject, the global one, the one that applies.
    await expect(page.getByTestId('plan-compat-own')).toHaveAttribute('data-before', '');
    await expect(page.getByTestId('plan-compat-own')).toHaveAttribute('data-after', 'FULL');
    await expect(page.getByTestId('plan-compat-own')).toContainText('suit le global');
    await expect(page.getByTestId('plan-compat-global')).toHaveAttribute('data-after', 'BACKWARD');
    await expect(page.getByTestId('plan-compat-effective')).toHaveAttribute('data-before', 'BACKWARD');
    await expect(page.getByTestId('plan-compat-effective')).toHaveAttribute('data-after', 'FULL');
    await expect(page.getByTestId('action-warning-compat_none')).toHaveCount(0);
    // Nothing is written by a preview.
    expect((await subjectOf(page, 'orders-value')).level.subject).toBeUndefined();
    await page.screenshot({ path: 'test-results/schemas/level-preview.png' });

    // NONE warns, and the preview follows the choice.
    await page.getByTestId('compat-level-NONE').click();
    await expect(page.getByTestId('action-warning-compat_none')).toBeVisible();
    await expect(page.getByTestId('plan-compat-effective')).toHaveAttribute('data-after', 'NONE');
    await page.screenshot({ path: 'test-results/schemas/level-none.png' });
    await page.getByTestId('compat-level-FULL').click();
    await expect(page.getByTestId('plan-compat-effective')).toHaveAttribute('data-after', 'FULL');
    await expect(page.getByTestId('action-warning-compat_none')).toHaveCount(0);

    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await expect(page.getByTestId('action-done')).toContainText('orders-value');
    // Read again at the registry: the level is the subject's own, in the detail and in the list; the versions are the same.
    await expect(page.getByTestId('schema-level')).toContainText('FULL');
    await expect(page.getByTestId('schema-level')).toContainText('niveau posé sur ce sujet');
    expect((await (await page.request.get('/api/v1/clusters/atelier/schemas?q=orders-value')).json()).items[0].level).toBe('FULL');
    await page.getByTestId('schema-view-text').click();
    await expect(page.getByTestId('schema-version-2')).toBeVisible();
    await expect(page.getByTestId('schema-version-3')).toHaveCount(0);
    expect((await subjectOf(page, 'orders-value')).level).toEqual({ subject: 'FULL', global: 'BACKWARD', effective: 'FULL' });

    // In the journal, with the same before and after.
    await page.goto('/c/atelier/journal');
    await view(page, 'audit-view-table');
    const entry = page.locator('[data-testid="journal-entry"][data-action="action.schema.compat"][data-target="orders-value"]').first();
    await expect(entry).toContainText('Niveau de compatibilité changé');
    // The plan is read in the column, once the line is chosen.
    await entry.locator('td').first().click();
    const sheet = page.getByTestId('audit-sheet-entry');
    await expect(sheet.getByTestId('plan-compat-own')).toHaveAttribute('data-after', 'FULL');
    await expect(sheet.getByTestId('plan-compat-effective')).toHaveAttribute('data-after', 'FULL');

    // It is the level of the subject that judges now.
    const r = await post(page, '/clusters/atelier/schemas/orders-value/compatibility', { schema: INCOMPATIBLE });
    expect(await r.json()).toMatchObject({ compatible: false, level: 'FULL' });

    // The same level again has nothing to change.
    await page.goto('/c/atelier/schemas?subject=orders-value&as=table');
    await page.getByTestId('schema-level-action').click();
    await expect(page.getByTestId('compat-level-FULL')).toContainText('actuel');
    await page.getByTestId('compat-level-FULL').click();
    await expect(page.getByTestId('action-blocker-no_change')).toBeVisible();
    await expect(page.getByTestId('action-confirm')).toBeDisabled();

    // Back to the global level: the level of the subject goes, which checks less than FULL, and the preview says so.
    await page.getByTestId('compat-level-follow').click();
    await expect(page.getByTestId('compat-level-words')).toContainText('suit le niveau global, BACKWARD');
    await expect(page.getByTestId('plan-compat-own')).toHaveAttribute('data-before', 'FULL');
    await expect(page.getByTestId('plan-compat-own')).toHaveAttribute('data-after', '');
    await expect(page.getByTestId('plan-compat-effective')).toHaveAttribute('data-after', 'BACKWARD');
    await expect(page.getByTestId('action-warning-compat_looser')).toContainText('FULL → BACKWARD');
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await expect(page.getByTestId('schema-level')).toContainText('BACKWARD');
    await expect(page.getByTestId('schema-level')).toContainText('niveau, hérité du global');
    expect((await (await page.request.get('/api/v1/clusters/atelier/schemas?q=orders-value')).json()).items[0].level).toBe('BACKWARD');
  } finally {
    await restore(page, { subject: 'orders-value', reset: true });
  }
});

test('the global level is changed from the top of the screen, and the subjects that follow it follow', async ({ page }) => {
  try {
    await page.goto('/c/atelier/schemas?as=table');
    await expect(page.getByTestId('schemas-global').locator('b')).toHaveText('BACKWARD');
    await page.getByTestId('schemas-global-action').click();
    await expect(page.getByTestId('action-panel')).toContainText('Niveau de compatibilité global');
    await expect(page.getByTestId('action-help')).toContainText('ni aux sujets qui ont leur propre niveau');
    // A subject can follow the global level; the registry cannot.
    await expect(page.getByTestId('compat-level-follow')).toHaveCount(0);
    await expect(page.getByTestId('compat-level-BACKWARD')).toContainText('actuel');
    await page.getByTestId('compat-level-BACKWARD_TRANSITIVE').click();
    await expect(page.getByTestId('plan-compat-global')).toHaveAttribute('data-before', 'BACKWARD');
    await expect(page.getByTestId('plan-compat-global')).toHaveAttribute('data-after', 'BACKWARD_TRANSITIVE');
    await expect(page.getByTestId('plan-compat-own')).toHaveCount(0);
    await page.screenshot({ path: 'test-results/schemas/level-global.png' });
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await expect(page.getByTestId('schemas-global').locator('b')).toHaveText('BACKWARD_TRANSITIVE');
    // The subjects that follow it do; the one that has its own level keeps it.
    await expect(row(page, 'orders-value').getByTestId('schema-row-level')).toHaveText('BACKWARD_TRANSITIVE');
    await expect(row(page, 'audit-log-value').getByTestId('schema-row-level')).toHaveText('FULL');
  } finally {
    await restore(page, { level: 'BACKWARD' });
  }
  await page.goto('/c/atelier/schemas?as=table');
  await expect(page.getByTestId('schemas-global').locator('b')).toHaveText('BACKWARD');
  await expect(row(page, 'orders-value').getByTestId('schema-row-level')).toHaveText('BACKWARD');
});

test('a reader tests a schema but is offered no change of level, and the API refuses the change', async ({ browser }) => {
  const context = await browser.newContext({ locale: 'fr-FR', viewport: { width: 1500, height: 950 } });
  const page = await context.newPage();
  await login(page, 'lecteur');
  await page.goto('/c/atelier/schemas?subject=orders-value&as=table');
  await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
  await expect(page.getByTestId('schema-test-open')).toBeVisible();
  await expect(page.getByTestId('schema-level-action')).toHaveCount(0);
  await expect(page.getByTestId('schemas-global-action')).toHaveCount(0);
  await page.getByTestId('schema-test-open').click();
  await page.getByTestId('schema-test-text').fill(INCOMPATIBLE);
  await page.getByTestId('schema-test-run').click();
  await expect(page.getByTestId('schema-test-result')).toHaveAttribute('data-compatible', 'false');
  await expect(page.getByTestId('schema-test-reason')).toContainText('region');
  const body = { kind: 'schema.compat', subject: 'orders-value', level: 'NONE' };
  for (const path of ['plan', 'execute'] as const) {
    const r = await actionCall(page, path, body);
    expect([r.status(), (await r.json()).code]).toEqual([403, 'forbidden']);
  }
  expect((await subjectOf(page, 'orders-value')).level.subject).toBeUndefined();
  // The same in English.
  await prefs(page).lang('en');
  await expect(page.getByTestId('schema-test-help')).toContainText('Nothing is registered');
  await expect(page.getByTestId('schema-test-reason')).toContainText('region');
  await page.getByTestId('schema-test-close').click();
  await expect(page.getByTestId('schema-test-open')).toContainText('Test a schema');
  const saved = page.waitForResponse((r) => r.url().endsWith('/me/prefs') && r.request().method() === 'PUT');
  await prefs(page).lang('fr');
  await saved;
  await context.close();
});

test('a dated view offers no change of level, and says why', async ({ page }) => {
  await page.goto(`/c/atelier/schemas?subject=orders-value&at=${Date.now() - 120_000}&as=table`);
  await expect(page.getByTestId('schema-subject')).toHaveText('orders-value');
  await expect(page.getByTestId('actions-past')).toBeVisible();
  // The gestures stay in place, closed, and the bubble says why.
  await expect(page.getByTestId('schema-level-action')).toHaveAttribute('aria-disabled', 'true');
  // Testing a schema reads the registry as it is: it stays.
  await expect(page.getByTestId('schema-test-open')).toBeVisible();
  // The global level is changed from the list.
  await page.goto(`/c/atelier/schemas?at=${Date.now() - 120_000}`);
  await expect(page.getByTestId('schemas-global-action')).toHaveAttribute('aria-disabled', 'true');
});

test('a reader sees the schemas, in English too', async ({ browser }) => {
  // `lecteur` has the reader role everywhere: the registry is open to every role of the cluster.
  const context = await browser.newContext({ locale: 'fr-FR', viewport: { width: 1500, height: 950 } });
  const page = await context.newPage();
  await login(page, 'lecteur');
  await page.goto('/c/atelier/schemas?as=table');
  await expect(rows(page)).toHaveCount(8);
  await prefs(page).lang('en');
  await expect(page.getByTestId('tab-schemas')).toContainText('Schemas');
  await expect(page.getByTestId('state-pill')).toHaveAttribute('title', /Read from the registry on \d/);
  await expect(page.getByTestId('schemas-filter')).toHaveAttribute('placeholder', 'Filter…');
  await row(page, 'orders-value').getByTestId('schema-open').click();
  await page.getByTestId('side-panel').getByTestId('schema-open').click();
  await page.getByTestId('schema-view-text').click();
  await expect(page.getByTestId('schema-version-2')).toContainText('latest');
  await expect(page.getByTestId('schema-level')).toContainText('level, inherited from the global one');
  await expect(page.getByTestId('schema-diff-title')).toHaveText('Version 1 → version 2');
  await expect(page.getByTestId('schema-diff-summary')).toContainText('removed');
  // Back to French: the language stays in the account.
  const saved = page.waitForResponse((r) => r.url().endsWith('/me/prefs') && r.request().method() === 'PUT');
  await prefs(page).lang('fr');
  await saved;
  await context.close();
});

test('a subject too long for its column wraps after a - or a ., never inside a word', async ({ page }) => {
  await page.goto('/c/atelier/schemas?as=table');
  await expect(rows(page)).toHaveCount(8);
  // A name 13 characters wide (the unit is the one of the monospaced font of the link): audit-log-value and
  // clickstream-value wrap, each word fits.
  await page.addStyleTag({ content: '[data-testid="schema-row"] [data-testid="schema-open"] { min-width: 0 } [data-testid="schema-row"] [data-testid="schema-open"] b { max-width: 13ch }' });
  const cut = await page.evaluate(() => {
    const bad: string[] = [];
    let wrapped = 0;
    for (const a of document.querySelectorAll('[data-testid="schema-open"] b')) {
      const chars: { c: string; top: number }[] = [];
      const walk = document.createTreeWalker(a, NodeFilter.SHOW_TEXT);
      for (let n = walk.nextNode(); n; n = walk.nextNode()) {
        const text = n.textContent ?? '';
        for (let i = 0; i < text.length; i++) {
          const r = document.createRange();
          r.setStart(n, i);
          r.setEnd(n, i + 1);
          chars.push({ c: text[i], top: Math.round(r.getBoundingClientRect().top) });
        }
      }
      for (let i = 1; i < chars.length; i++) {
        if (chars[i].top <= chars[i - 1].top) continue;
        wrapped++;
        if (!'-.'.includes(chars[i - 1].c)) bad.push(chars.map((x) => x.c).join(''));
      }
    }
    return { bad, wrapped };
  });
  expect(cut.wrapped).toBeGreaterThan(0);
  expect(cut.bad).toEqual([]);
});
