import { test, expect, type Page } from '@playwright/test';
import { actionCall, login } from './helpers';
import { msgSide } from './donnees-helpers';
import type { ActionRun, ProducedOutcome } from '../src/lib/api';

// The mode « Produire » of the screen Messages (v26, step 26-6): a gesture of 1 to 100 messages, previewed before it is written.
// Everything runs on the simulator: `atelier` is open to actions and to the writing of messages and declares the simulated
// registry; `relais` is open to the writing too and submits the messages to a second operator. Every test makes the topics it
// writes to, under names used once.
const stamp = Date.now().toString(36);
let serial = 0;
const unique = (prefix: string) => `${prefix}-${stamp}-${serial++}`;

/** An action run behind the interface, on a cluster, to set a test up. */
async function make(page: Page, cluster: string, body: Record<string, unknown>) {
  const plan = await (await actionCall(page, 'plan', body, cluster)).json();
  const r = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint, confirm: plan.confirm, execution_token: plan.execution_token }, cluster);
  expect(r.ok(), await r.text()).toBe(true);
}

async function newTopic(page: Page, cluster = 'atelier', partitions = 3) {
  const topic = unique('batch');
  await make(page, cluster, { kind: 'topic.create', topic, partitions, replication: 3 });
  return topic;
}

/** The form of a topic, on a cluster. */
async function openForm(page: Page, topic: string, cluster = 'atelier') {
  await page.goto(`/c/${cluster}/messages?mode=produce&topic=${topic}`);
  await expect(page.getByTestId('produce-batch')).toBeVisible();
}

const msg = (page: Page, i: number) => page.getByTestId(`produce-msg-${i}`);
const field = (page: Page, i: number, what: 'key' | 'value' | 'headers') => page.getByTestId(`produce-msg-${i}-${what}`);
const counter = (page: Page) => page.getByTestId('produce-counter');
const preview = (page: Page) => page.getByTestId('action-preview-button');

test.describe('the mode Produire, open or closed', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('an operator of a cluster open to the writing has Lire and Produire as blocks, and the mode is in the address', async ({ page }) => {
    await page.goto('/c/atelier/messages');
    const mode = page.getByTestId('messages-mode');
    await expect(mode.getByRole('button')).toHaveCount(2);
    await expect(mode.getByRole('button', { name: 'Lire' })).toHaveAttribute('aria-pressed', 'true');
    await expect(mode.getByRole('button', { name: 'Produire' })).toBeEnabled();
    await expect(page.getByTestId('messages-produce-closed')).toHaveCount(0);

    await msgSide(page, 'produce');
    await expect(page).toHaveURL(/mode=produce/);
    await expect(mode.getByRole('button', { name: 'Produire' })).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('messages-pick')).toContainText('pour y produire');
    // Writing reads nothing: the reading of the topic is not drawn.
    await page.getByTestId('messages-topic-search').fill('orders');
    await page.getByTestId('messages-topic-found-orders').click();
    await expect(page.getByTestId('messages-form')).toHaveCount(0);

    await msgSide(page, 'read');
    await expect(page).not.toHaveURL(/mode=produce/);
    await expect(page.getByTestId('messages-form')).toBeVisible();
  });

  test('a cluster that does not open the writing keeps the block, switched off, and says why', async ({ page }) => {
    // `wide` is open to actions, not to the writing of messages: the setting actions.produce is closed there.
    await page.goto('/c/wide/messages');
    const block = page.getByTestId('messages-mode').getByRole('button', { name: 'Produire' });
    await expect(block).toBeDisabled();
    await expect(page.getByTestId('messages-produce-closed')).toContainText('La production de messages est fermée sur Wide');
    await expect(page.getByTestId('messages-produce-closed')).toContainText('actions.produce');
    // The address cannot force it open.
    await page.goto('/c/wide/messages?mode=produce');
    await expect(page.getByTestId('messages-mode').getByRole('button', { name: 'Lire' })).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('messages-produce-closed')).toBeVisible();
    // A cluster closed to every action says the same.
    await page.goto('/c/banc/messages');
    await expect(page.getByTestId('messages-produce-closed')).toContainText('La production de messages est fermée sur Banc');
  });
});

test('a reader has no way to produce, and the role is what the reason says', async ({ page }) => {
  await login(page, 'lecteur');
  await page.goto('/c/atelier/messages?mode=produce');
  await expect(page.getByTestId('messages-mode').getByRole('button', { name: 'Produire' })).toBeDisabled();
  await expect(page.getByTestId('messages-produce-closed')).toContainText('Produire demande le rôle opérateur');
  await expect(page.getByTestId('messages-produce-closed')).toContainText('Votre rôle sur Atelier : lecteur');
  await expect(page.getByTestId('messages-mode').getByRole('button', { name: 'Lire' })).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('produce-batch')).toHaveCount(0);
});

test.describe('the form of a gesture', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('it starts with one empty message, which cannot be previewed; messages are added, duplicated, removed and counted', async ({ page }) => {
    const topic = await newTopic(page);
    await openForm(page, topic);
    await expect(page.getByTestId('produce-counter-messages')).toHaveText('1');
    await expect(page.getByTestId('produce-counter-bytes')).toHaveText('0 B');
    await expect(preview(page)).toBeDisabled();
    await expect(page.getByTestId('produce-problem')).toContainText('Corrigez le message 1');
    await expect(page.getByTestId('produce-msg-0-fault')).toContainText('Message vide');
    // The only message cannot be removed.
    await expect(page.getByTestId('produce-msg-0-remove')).toBeDisabled();

    // 2 bytes of key, 5 of value, 1 + 1 of header.
    await field(page, 0, 'key').fill('k1');
    await field(page, 0, 'value').fill('hello');
    await field(page, 0, 'headers').fill('a=b');
    await expect(page.getByTestId('produce-counter-bytes')).toHaveText('9 B');
    await expect(page.getByTestId('produce-msg-0-size')).toHaveText('9 B');
    await expect(preview(page)).toBeEnabled();
    await expect(page.getByTestId('produce-problem')).toHaveCount(0);

    await page.getByTestId('produce-add').click();
    await expect(page.getByTestId('produce-counter-messages')).toHaveText('2');
    await expect(page.getByTestId('produce-msg-1-fault')).toBeVisible();
    await expect(preview(page)).toBeDisabled();
    await field(page, 1, 'value').fill('xx');
    await expect(page.getByTestId('produce-counter-bytes')).toHaveText('11 B');

    // A copy comes right after its model, and is its own message afterwards.
    await page.getByTestId('produce-msg-0-duplicate').click();
    await expect(page.getByTestId('produce-counter-messages')).toHaveText('3');
    await expect(field(page, 1, 'key')).toHaveValue('k1');
    await expect(field(page, 1, 'value')).toHaveValue('hello');
    await expect(field(page, 1, 'headers')).toHaveValue('a=b');
    await expect(field(page, 2, 'value')).toHaveValue('xx');
    await field(page, 1, 'value').fill('changed');
    await expect(field(page, 0, 'value')).toHaveValue('hello');

    await page.getByTestId('produce-msg-2-remove').click();
    await expect(page.getByTestId('produce-counter-messages')).toHaveText('2');
    await expect(msg(page, 2)).toHaveCount(0);
    // A card folds to its header and opens again.
    await page.getByTestId('produce-msg-0-toggle').click();
    await expect(field(page, 0, 'value')).toHaveCount(0);
    await expect(page.getByTestId('produce-msg-0-size')).toBeVisible();
    await page.getByTestId('produce-msg-0-toggle').click();
    await expect(field(page, 0, 'value')).toHaveValue('hello');
  });

  test('the ceiling of 100 messages switches Add and Duplicate off, and says it', async ({ page }) => {
    const topic = await newTopic(page);
    await openForm(page, topic);
    await field(page, 0, 'value').fill('x');
    for (let i = 1; i < 100; i++) await page.getByTestId('produce-msg-0-duplicate').click();
    await expect(page.getByTestId('produce-counter-messages')).toHaveText('100');
    await expect(counter(page)).toContainText('sur 100');
    await expect(page.getByTestId('produce-add')).toBeDisabled();
    await expect(page.getByTestId('produce-msg-0-duplicate')).toBeDisabled();
    await expect(page.getByTestId('produce-full')).toContainText('100 messages au plus');
    // The gesture of 100 is whole: it can be previewed.
    await expect(preview(page)).toBeEnabled();
    await page.getByTestId('produce-msg-99-remove').click();
    await expect(page.getByTestId('produce-add')).toBeEnabled();
    await expect(page.getByTestId('produce-full')).toHaveCount(0);
    await page.screenshot({ path: 'test-results/produce-batch/ceiling-messages.png' });

    // The server holds the same bound, whatever the form says.
    const body = { kind: 'message.produce', topic, messages: Array.from({ length: 101 }, () => ({ value: 'x' })) };
    const r = await actionCall(page, 'plan', body);
    expect(r.status()).toBe(400);
    expect((await r.json()).code).toBe('produce_batch_size');
  });

  test('the ceiling of 1 MiB turns the counter, says why, and leaves no preview', async ({ page }) => {
    const topic = await newTopic(page);
    await openForm(page, topic);
    await field(page, 0, 'value').fill('a'.repeat(1_600_000));
    await expect(page.getByTestId('produce-counter-bytes')).toHaveText('1,5 MiB');
    await expect(counter(page)).toHaveClass(/bad/);
    await expect(page.getByTestId('produce-problem')).toContainText('1 MiB au plus');
    await expect(preview(page)).toBeDisabled();
    await page.screenshot({ path: 'test-results/produce-batch/ceiling-bytes.png' });
    await field(page, 0, 'value').fill('a'.repeat(1000));
    await expect(counter(page)).not.toHaveClass(/bad/);
    await expect(preview(page)).toBeEnabled();
  });

  test('a JSON is checked for its syntax where it is typed, and the preview waits for it', async ({ page }) => {
    const topic = await newTopic(page);
    await openForm(page, topic);
    await expect(page.getByTestId('produce-value-format-help')).toContainText('Aucun schéma, pas d’octet magique');
    await page.getByTestId('produce-value-format-json').click();
    await expect(page.getByTestId('produce-value-format-help')).toContainText('seule la syntaxe est vérifiée');
    await field(page, 0, 'value').fill('{"event_id": "e-1", "type": "click",}');
    await expect(page.getByTestId('produce-msg-0-fault')).toContainText('Valeur : JSON invalide');
    await expect(field(page, 0, 'value')).toHaveAttribute('aria-invalid', 'true');
    await expect(preview(page)).toBeDisabled();
    await field(page, 0, 'value').fill('{"event_id": "e-1", "type": "click"}');
    await expect(page.getByTestId('produce-msg-0-fault')).toHaveCount(0);
    await expect(preview(page)).toBeEnabled();
    // An empty value is no JSON; the key is checked the same way once it is JSON too.
    await field(page, 0, 'value').fill('');
    await expect(page.getByTestId('produce-msg-0-fault')).toContainText('un JSON est attendu');
    await field(page, 0, 'value').fill('{}');
    await page.getByTestId('produce-key-format-json').click();
    await field(page, 0, 'key').fill('nope');
    await expect(page.getByTestId('produce-msg-0-fault')).toContainText('Clé : JSON invalide');
    await field(page, 0, 'key').fill('"k-1"');
    await expect(preview(page)).toBeEnabled();
  });

  test('the partition is automatic, or picked once for the whole gesture', async ({ page }) => {
    const topic = await newTopic(page, 'atelier', 3);
    await openForm(page, topic);
    await field(page, 0, 'value').fill('hello');
    await expect(page.getByTestId('produce-partition-mode-auto')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('produce-partition-auto')).toContainText('La clé choisit');
    await page.getByTestId('produce-partition-mode-chosen').click();
    await expect(page.getByTestId('produce-partition-0')).toBeVisible();
    await expect(page.getByTestId('produce-partition-2')).toBeVisible();
    await expect(page.getByTestId('produce-partition-3')).toHaveCount(0);
    await expect(page.getByTestId('produce-problem')).toContainText('Choisissez une partition');
    await expect(preview(page)).toBeDisabled();
    await page.getByTestId('produce-partition-1').click();
    await expect(preview(page)).toBeEnabled();
    await page.getByTestId('produce-partition-mode-auto').click();
    await expect(page.getByTestId('produce-partition-1')).toHaveCount(0);
    await expect(preview(page)).toBeEnabled();
  });

  test('Avro and JSON Schema are offered where there is a registry, by a subject of that type', async ({ page }) => {
    const topic = await newTopic(page);
    await openForm(page, topic);
    await expect(page.getByTestId('produce-value-format-avro')).toBeVisible();
    await field(page, 0, 'value').fill('{"id":"O-1"}');
    await page.getByTestId('produce-value-format-avro').click();
    // No subject carries this topic's name: the list of the registry comes straight, and the preview waits for a whole choice.
    await expect(page.getByTestId('produce-value-subjects')).toBeVisible();
    await expect(preview(page)).toBeDisabled();
    await expect(page.getByTestId('produce-problem')).toContainText('choisissez le sujet et la version');
    // A subject of another type is said, not taken.
    await page.getByTestId('produce-value-subjects-clickstream-value').click();
    await expect(page.getByTestId('produce-value-wrongtype')).toContainText('clickstream-value est de type JSON Schema, pas Avro');
    await expect(preview(page)).toBeDisabled();
    await page.getByTestId('produce-value-subjects-orders-value').click();
    await expect(page.getByTestId('produce-value-wrongtype')).toHaveCount(0);
    await expect(page.getByTestId('produce-value-version-latest')).toBeVisible();
    await expect(preview(page)).toBeEnabled();
    // The format of the key is its own, and so is the choice of its schema.
    await page.getByTestId('produce-key-format-avro').click();
    await expect(preview(page)).toBeDisabled();
    await page.getByTestId('produce-key-format-text').click();
    await expect(preview(page)).toBeEnabled();
    // The same subjects, picked for JSON Schema: the other type is the one said.
    await page.getByTestId('produce-value-format-jsonschema').click();
    await page.getByTestId('produce-value-subjects-orders-value').click();
    await expect(page.getByTestId('produce-value-wrongtype')).toContainText('est de type Avro, pas JSON Schema');
    await page.getByTestId('produce-value-subjects-clickstream-value').click();
    await expect(preview(page)).toBeEnabled();
  });

  test('a cluster without a registry offers Text and JSON only', async ({ page }) => {
    const topic = await newTopic(page, 'relais');
    await openForm(page, topic, 'relais');
    await expect(page.getByTestId('produce-value-format-text')).toBeVisible();
    await expect(page.getByTestId('produce-value-format-json')).toBeVisible();
    await expect(page.getByTestId('produce-value-format-avro')).toHaveCount(0);
    await expect(page.getByTestId('produce-key-format-jsonschema')).toHaveCount(0);
  });
});

test.describe('the preview, obligatory before any write', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  /** What the server says it will do for these messages, asked as the form asks. */
  async function planned(page: Page, topic: string, messages: unknown[], extra: Record<string, unknown> = {}) {
    const r = await actionCall(page, 'plan', { kind: 'message.produce', topic, messages, ...extra });
    expect(r.ok(), await r.text()).toBe(true);
    return r.json();
  }

  test('it says for each message the partition and how it is chosen, the bytes, and what holds for the whole gesture', async ({ page }) => {
    const topic = await newTopic(page, 'atelier', 4);
    await openForm(page, topic);
    await field(page, 0, 'key').fill('k-a');
    await field(page, 0, 'value').fill('first');
    await page.getByTestId('produce-add').click();
    await field(page, 1, 'key').fill('k-b');
    await field(page, 1, 'value').fill('second');
    await field(page, 1, 'headers').fill('trace-id=t1');
    await page.getByTestId('produce-add').click();
    await field(page, 2, 'value').fill('no key');
    await expect(page.getByTestId('produce-steps').locator('li.on')).toHaveText('Saisie');
    await expect(page.getByTestId('action-preview')).toHaveCount(0);
    await preview(page).click();

    const table = page.getByTestId('produce-preview-table');
    await expect(table).toBeVisible();
    await expect(table.locator('tbody tr')).toHaveCount(3);
    // The partitions are the server's own calculation, for the same messages.
    const truth = await planned(page, topic, [
      { key: 'k-a', value: 'first' },
      { key: 'k-b', value: 'second', headers: { 'trace-id': 't1' } },
      { value: 'no key' },
    ]);
    const rows = truth.after.messages as { partition: number; partition_by: string; bytes: number }[];
    expect(rows.map((m) => m.partition_by)).toEqual(['key', 'key', 'client']);
    for (const i of [0, 1]) {
      await expect(page.getByTestId(`produce-preview-partition-${i}`)).toHaveText(new RegExp(`^\\s*${rows[i].partition}\\s*par la clé\\s*$`));
      await expect(page.getByTestId(`produce-preview-row-${i}`)).toHaveAttribute('data-partition', String(rows[i].partition));
    }
    // Nothing decides without a key: the client picks, and the page promises no partition.
    await expect(page.getByTestId('produce-preview-partition-2')).toHaveText('choisie par le client');
    await expect(page.getByTestId('produce-preview-row-2')).toHaveAttribute('data-by', 'client');
    // 3 + 5, then 3 + 6 + 8 (the header name and its value), then 6.
    await expect(page.getByTestId('produce-preview-bytes-0')).toHaveText('8 B');
    await expect(page.getByTestId('produce-preview-bytes-1')).toHaveText('19 B');
    await expect(page.getByTestId('produce-preview-bytes-2')).toHaveText('6 B');
    await expect(page.getByTestId('produce-preview-conformity-0')).toHaveText('sans schéma');
    await expect(page.getByTestId('produce-preview-total')).toHaveText('33 B sur 1 MiB · 3 messages sur 100');
    await expect(page.getByTestId('produce-preview-topic')).toContainText('4 partitions');
    // The header added, and why its value is not shown.
    await expect(page.getByTestId('produce-preview-header')).toContainText('koncierge-produced');
    await expect(page.getByTestId('produce-preview-header')).toContainText('identifiant de l’entrée d’audit');
    // Several messages: not atomic, said as a warning that does not stop the write.
    await expect(page.getByTestId('action-warning-not_atomic')).toContainText('écriture non atomique');
    await expect(page.getByTestId('action-confirm')).toBeEnabled();
    await expect(page.getByTestId('action-confirm')).toHaveText('Écrire 3 messages');
    await expect(page.getByTestId('produce-steps').locator('li.on')).toContainText('Aperçu');
    // Nothing is written by a preview.
    const log = await (await page.request.get(`/api/v1/clusters/atelier/topics/${topic}/log`)).json();
    expect(log.partitions.reduce((n: number, p: { end: number }) => n + p.end, 0)).toBe(0);
  });

  test('a partition picked is the one of every message, and one message alone is not said to be non atomic', async ({ page }) => {
    const topic = await newTopic(page, 'atelier', 3);
    await openForm(page, topic);
    await field(page, 0, 'key').fill('whatever');
    await field(page, 0, 'value').fill('one');
    await page.getByTestId('produce-partition-mode-chosen').click();
    await page.getByTestId('produce-partition-2').click();
    await preview(page).click();
    await expect(page.getByTestId('produce-preview-partition-0')).toHaveText(/^\s*2\s*choisie\s*$/);
    await expect(page.getByTestId('produce-preview-row-0')).toHaveAttribute('data-by', 'chosen');
    await expect(page.getByTestId('action-warning-not_atomic')).toHaveCount(0);
    await expect(page.getByTestId('action-confirm')).toHaveText('Écrire 1 message');
  });

  test('a change of the form takes the preview away, and with it the button that writes', async ({ page }) => {
    const topic = await newTopic(page);
    await openForm(page, topic);
    await field(page, 0, 'value').fill('one');
    await preview(page).click();
    await expect(page.getByTestId('action-confirm')).toBeEnabled();
    await field(page, 0, 'value').fill('one, changed');
    await expect(page.getByTestId('action-preview')).toHaveCount(0);
    await expect(page.getByTestId('action-confirm')).toHaveCount(0);
    await expect(page.getByTestId('produce-steps').locator('li.on')).toHaveText('Saisie');
    await preview(page).click();
    await expect(page.getByTestId('action-confirm')).toBeEnabled();
    await page.getByTestId('produce-add').click();
    await expect(page.getByTestId('action-confirm')).toHaveCount(0);
  });

  test('a header reserved to Koncierge refuses the message that types it, whatever its case', async ({ page }) => {
    const topic = await newTopic(page);
    await openForm(page, topic);
    await field(page, 0, 'value').fill('fine');
    await page.getByTestId('produce-add').click();
    await field(page, 1, 'value').fill('not fine');
    await field(page, 1, 'headers').fill('Koncierge-Produced=act-1');
    await preview(page).click();
    await expect(page.getByTestId('action-blocker-produce_header_reserved')).toContainText('Message 2');
    await expect(page.getByTestId('action-blocker-produce_header_reserved')).toContainText('koncierge-produced est ajouté par Koncierge');
    await expect(page.getByTestId('produce-msg-1-blocker-produce_header_reserved')).toBeVisible();
    await expect(page.getByTestId('produce-msg-0-blocker-produce_header_reserved')).toHaveCount(0);
    await expect(page.getByTestId('action-confirm')).toBeDisabled();
  });

  test('a message over the limit of the topic is refused with its number and the two sizes', async ({ page }) => {
    const topic = unique('batch-small');
    await make(page, 'atelier', { kind: 'topic.create', topic, partitions: 1, replication: 3, config: { 'max.message.bytes': '2000' } });
    await openForm(page, topic);
    await field(page, 0, 'value').fill('small');
    await page.getByTestId('produce-add').click();
    await field(page, 1, 'value').fill('x'.repeat(5000));
    await preview(page).click();
    await expect(page.getByTestId('action-blocker-message_too_large')).toContainText('Message 2');
    // The size is the one of the batch on the wire (the value of 5000 bytes, the framing of its record, the header koncierge-produced and the header of the batch), not the 4,9 KiB of the value alone.
    await expect(page.getByTestId('action-blocker-message_too_large')).toContainText('5 KiB une fois emballé');
    await expect(page.getByTestId('action-blocker-message_too_large')).toContainText('pour 2 KiB au plus');
    await expect(page.getByTestId('produce-preview-topic')).toContainText('max.message.bytes 2');
    await expect(page.getByTestId('action-confirm')).toBeDisabled();
    await page.getByTestId('produce-msg-1-remove').click();
    await preview(page).click();
    await expect(page.getByTestId('action-confirm')).toBeEnabled();
  });

  test('a JSON Schema message that does not conform is refused with the path of the field, the others stay conform', async ({ page }) => {
    const topic = await newTopic(page);
    await openForm(page, topic);
    await page.getByTestId('produce-value-format-jsonschema').click();
    await page.getByTestId('produce-value-subjects-clickstream-value').click();
    await field(page, 0, 'value').fill('{"session":"s-1","page":"/home"}');
    await page.getByTestId('produce-add').click();
    // `page` is a string in the schema; `session` is required.
    await field(page, 1, 'value').fill('{"session":"s-2","page":123}');
    await page.getByTestId('produce-add').click();
    await field(page, 2, 'value').fill('{"page":"/x"}');
    await preview(page).click();

    await expect(page.getByTestId('produce-preview-conformity-0')).toHaveText('conforme');
    await expect(page.getByTestId('produce-preview-conformity-1')).toContainText('refusé');
    await expect(page.getByTestId('produce-preview-conformity-1')).toContainText('page');
    await expect(page.getByTestId('produce-preview-conformity-2')).toContainText('refusé');
    await expect(page.getByTestId('produce-preview-row-1')).toHaveAttribute('data-conformity', 'refused');
    await expect(page.getByTestId('produce-preview-schema-0')).toContainText(/^clickstream-value v1 · id \d+$/);
    await expect(page.getByTestId('produce-preview-value-schema')).toContainText('JSON Schema');
    // The blocker is the server's, with the number of the message and the field in the words of the schema.
    await expect(page.getByTestId('action-blocker-encode_failed').first()).toContainText('Message 2');
    await expect(page.getByTestId('produce-msg-1-blocker-encode_failed')).toContainText('Valeur refusée par le schéma');
    await expect(page.getByTestId('produce-msg-1-blocker-encode_failed')).toContainText('page');
    await expect(page.getByTestId('produce-msg-0-blocker-encode_failed')).toHaveCount(0);
    await expect(page.getByTestId('action-confirm')).toBeDisabled();
    await page.screenshot({ path: 'test-results/produce-batch/refused-jsonschema.png' });
  });

  test('an Avro message that conforms says its schema, its id and its encoded size', async ({ page }) => {
    const topic = await newTopic(page);
    await openForm(page, topic);
    await page.getByTestId('produce-value-format-avro').click();
    await page.getByTestId('produce-value-subjects-orders-value').click();
    const order = '{"id":"O-1","customer":"C-1","amount":12.5,"currency":"EUR","channel":"web"}';
    await field(page, 0, 'key').fill('C-1');
    await field(page, 0, 'value').fill(order);
    await preview(page).click();
    const truth = await planned(page, topic, [{ key: 'C-1', value: order }], { value_schema: { subject: 'orders-value', latest: true } });
    const m = truth.after.messages[0];
    await expect(page.getByTestId('produce-preview-schema-0')).toHaveText(`orders-value v${m.value_schema.version} · id ${m.value_schema.id}`);
    await expect(page.getByTestId('produce-preview-conformity-0')).toHaveText('conforme');
    // The bytes are the encoded ones, not the text typed.
    expect(m.bytes).not.toBe(order.length + 3);
    await expect(page.getByTestId('produce-preview-bytes-0')).toHaveAttribute('title', /valeur/);
    await expect(page.getByTestId('produce-preview-value-schema')).toContainText('Avro');
    await expect(page.getByTestId('action-confirm')).toBeEnabled();
  });

  test('a topic that moved between the preview and the write sends back to the preview, and nothing is written', async ({ page }) => {
    const topic = await newTopic(page, 'atelier', 2);
    await openForm(page, topic);
    await field(page, 0, 'key').fill('k-1');
    await field(page, 0, 'value').fill('before the move');
    await preview(page).click();
    await expect(page.getByTestId('produce-preview-topic')).toContainText('2 partitions');
    // The topic gets a partition behind the form: where a key goes may change, so the plan is stale.
    await make(page, 'atelier', { kind: 'topic.partitions', topic, partitions: 3 });
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('action-stale')).toContainText('Le cluster a bougé depuis l’aperçu : rien n’a été écrit');
    await expect(page.getByTestId('produce-preview-topic')).toContainText('3 partitions');
    const log = await (await page.request.get(`/api/v1/clusters/atelier/topics/${topic}/log`)).json();
    expect(log.partitions.reduce((n: number, p: { end: number }) => n + p.end, 0)).toBe(0);
    // The preview shown now is the one that can be confirmed.
    await expect(page.getByTestId('action-confirm')).toBeEnabled();
  });
});

const partial: ProducedOutcome = {
  status: 'partial',
  total: 4,
  written: 2,
  refused: 1,
  unknown: 1,
  messages: [
    { index: 0, state: 'written', partition: 0, offset: 10 },
    { index: 1, state: 'refused', partition: 0, error: 'Message too large for the topic (max.message.bytes 1048588)' },
    { index: 2, state: 'unknown', partition: 0, error: 'request timed out: the leader of the partition did not answer' },
    { index: 3, state: 'written', partition: 0, offset: 11 },
  ],
};

/** Four messages in JSON on one partition of a new topic, previewed and confirmed; the execution is answered with `partial` (see the comment of the tests that use it). */
async function writeFour(page: Page) {
  const topic = await newTopic(page, 'atelier', 1);
  await openForm(page, topic);
  await page.getByTestId('produce-value-format-json').click();
  await page.getByTestId('produce-partition-mode-chosen').click();
  await page.getByTestId('produce-partition-0').click();
  for (let i = 0; i < 4; i++) {
    if (i) await page.getByTestId('produce-add').click();
    await field(page, i, 'key').fill(`cus-${i}`);
    await field(page, i, 'value').fill(`{"n":${i}}`);
  }
  await page.route('**/actions/execute', (route) => route.fulfill({ json: { result: partial, warning: { code: 'partial_write', detail: '2 written, 1 refused, 1 unknown' } } satisfies { result: ProducedOutcome } & Partial<ActionRun> }));
  await preview(page).click();
  await page.getByTestId('action-confirm').click();
  return topic;
}

test.describe('the result', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('a gesture is written, the result says partitions and offsets, and the messages are read back in the mode Lire', async ({ page }) => {
    const topic = await newTopic(page, 'atelier', 3);
    await openForm(page, topic);
    const values = ['first', 'second', 'third'];
    for (const [i, v] of values.entries()) {
      if (i) await page.getByTestId('produce-add').click();
      await field(page, i, 'key').fill(`key-${i}`);
      await field(page, i, 'value').fill(v);
    }
    await field(page, 0, 'headers').fill('trace-id=t-0');
    await preview(page).click();
    const announced = await Promise.all([0, 1, 2].map(async (i) => Number(await page.getByTestId(`produce-preview-row-${i}`).getAttribute('data-partition'))));
    await page.getByTestId('action-confirm').click();

    await expect(page.getByTestId('produce-written')).toContainText(`3 messages écrits dans ${topic}`);
    await expect(page.getByTestId('produce-result').getByTestId('produce-steps')).toHaveAttribute('data-at', 'write');
    await expect(page.getByTestId('produce-journal')).toBeVisible();
    // Not a partial write: no warning, no error.
    await expect(page.getByTestId('produce-partial')).toHaveCount(0);
    await expect(page.getByTestId('action-error')).toBeHidden();
    // The partition announced by the preview is the one written (the simulator places keys as the Java client does).
    const rows = page.getByTestId('produce-result-table').locator('tbody tr');
    await expect(rows).toHaveCount(3);
    const written: { partition: number; offset: number }[] = [];
    for (let i = 0; i < 3; i++) {
      const cells = await rows.nth(i).locator('td').allTextContents();
      written.push({ partition: Number(cells[2]), offset: Number(cells[4].replace(/\s/g, '')) });
      expect(cells[1]).toBe(`key-${i}`);
      expect(written[i].partition).toBe(announced[i]);
    }

    // The messages are in the topic, each with the header that carries the entry of the journal.
    for (const [i, w] of written.entries()) {
      const r = await page.request.get(`/api/v1/clusters/atelier/topics/${topic}/messages?partition=${w.partition}&offset=${w.offset}&limit=1`);
      const m = (await r.json()).items[0] as { key: { text: string }; value: { text: string }; headers?: Record<string, string> };
      expect(m.value.text).toBe(values[i]);
      expect(m.headers?.['koncierge-produced']).toMatch(/^act-\d+$/);
    }
    expect(new Set(await Promise.all(written.map(async (w) => (await (await page.request.get(`/api/v1/clusters/atelier/topics/${topic}/messages?partition=${w.partition}&offset=${w.offset}&limit=1`)).json()).items[0].headers['koncierge-produced']))).size).toBe(1);

    // « Lire autour » opens the reading of the mode Lire at that offset.
    await page.getByTestId('produce-result-read-1').click();
    await expect(page).toHaveURL(new RegExp(`topic=${topic}.*partition=${written[1].partition}.*around=${written[1].offset}|around=${written[1].offset}.*partition=${written[1].partition}`));
    await expect(page.getByTestId('messages-mode').getByRole('button', { name: 'Lire' })).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('messages-status')).toContainText(/\d+ messages/);
    await expect(page.getByTestId('messages-screen').locator('..').getByText('second').locator('visible=true').first()).toBeVisible();
    await page.screenshot({ path: 'test-results/produce-batch/read-back.png' });
  });

  test('a new gesture starts from an empty form that asks for its own preview, the formats kept', async ({ page }) => {
    const topic = await newTopic(page, 'atelier', 1);
    await openForm(page, topic);
    await page.getByTestId('produce-value-format-json').click();
    await field(page, 0, 'value').fill('{"n":1}');
    await preview(page).click();
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('produce-written')).toBeVisible();
    await page.getByTestId('produce-new').click();
    await expect(page.getByTestId('produce-result')).toHaveCount(0);
    await expect(page.getByTestId('produce-counter-messages')).toHaveText('1');
    await expect(field(page, 0, 'value')).toHaveValue('');
    await expect(page.getByTestId('produce-value-format-json')).toHaveAttribute('aria-pressed', 'true');
    // The same text again: the old preview does not come back, a new one is asked for.
    await field(page, 0, 'value').fill('{"n":1}');
    await expect(page.getByTestId('action-confirm')).toHaveCount(0);
    await expect(page.getByTestId('produce-steps')).toHaveAttribute('data-at', 'input');
    await preview(page).click();
    await expect(page.getByTestId('action-confirm')).toBeEnabled();
  });

  test('a cluster that does not open the writing refuses the gesture itself, whatever the form says', async ({ page }) => {
    const r = await actionCall(page, 'plan', { kind: 'message.produce', topic: 'orders', messages: [{ value: 'x' }] }, 'wide');
    expect(r.status()).toBe(403);
    expect((await r.json()).code).toBe('produce_actions_disabled');
  });

  // The simulator acknowledges everything it is given: a write that Kafka takes in part (a refusal in the middle, a leader that does
  // not answer) is proved at the bench (step 26-B), with a real Kafka. Here the page is proved on an answer of the execution built with
  // the types of the project, the preview being the simulator's own: the rendering of the three cases, and what « go on » takes again.
  test.describe('a write that Kafka took in part (answer built here, not a real partial write)', () => {
    test('it is a warning, not a success and not an error, that says what is written, refused and uncertain', async ({ page }) => {
      await writeFour(page);
      const warning = page.getByTestId('produce-partial');
      await expect(warning).toBeVisible();
      await expect(page.getByTestId('produce-partial-count')).toHaveText('Écriture partielle : 2 écrits, 1 refusé, 1 sans réponse.');
      await expect(warning).toContainText('Relancer le geste entier les écrirait une seconde fois');
      // Only the count is in bold; the explanation is in the regular weight.
      expect(await page.getByTestId('produce-partial-count').evaluate((el) => Number(getComputedStyle(el).fontWeight))).toBeGreaterThanOrEqual(600);
      expect(await page.getByTestId('produce-partial-unknown').evaluate((el) => Number(getComputedStyle(el).fontWeight))).toBeLessThan(600);
      await expect(page.getByTestId('produce-partial-unknown')).toContainText('Kafka a peut-être écrit ce message');
      await expect(page.getByTestId('produce-written')).toHaveCount(0);
      await expect(page.getByTestId('action-error')).toBeHidden();
      await expect(page.getByTestId('produce-result')).toHaveAttribute('data-status', 'partial');
      // What is wrong comes first, with the reason of Kafka; what is written is folded below, with its offsets.
      const table = page.getByTestId('produce-result-table');
      await expect(table.locator('tbody tr')).toHaveCount(2);
      await expect(page.getByTestId('produce-result-row-1')).toHaveAttribute('data-state', 'refused');
      await expect(page.getByTestId('produce-result-row-1')).toContainText('cus-1');
      await expect(page.getByTestId('produce-result-error-1')).toContainText('max.message.bytes 1048588');
      await expect(page.getByTestId('produce-result-read-1')).toHaveCount(0);
      await expect(page.getByTestId('produce-result-row-2')).toHaveAttribute('data-state', 'unknown');
      await expect(page.getByTestId('produce-result-maybe-2')).toHaveText('Kafka a peut-être écrit');
      await expect(page.getByTestId('produce-result-done')).not.toHaveAttribute('open', '');
      await page.getByTestId('produce-result-done').locator('summary').click();
      await expect(page.getByTestId('produce-result-done').getByTestId('produce-result-row-0')).toContainText('10');
      await expect(page.getByTestId('produce-result-done').getByTestId('produce-result-row-3')).toContainText('11');
      await page.screenshot({ path: 'test-results/produce-batch/partial.png' });
    });

    test('« go on with the refused » fills a new input with those messages only, in the same format, and asks for a new preview', async ({ page }) => {
      await writeFour(page);
      await expect(page.getByTestId('produce-retry')).toHaveText('Reprendre avec le refusé');
      await page.getByTestId('produce-retry').click();
      await expect(page.getByTestId('produce-result')).toHaveCount(0);
      await expect(page.getByTestId('produce-counter-messages')).toHaveText('1');
      await expect(field(page, 0, 'key')).toHaveValue('cus-1');
      await expect(field(page, 0, 'value')).toHaveValue('{"n":1}');
      // The uncertain message and the written ones are not in it; the format and the partition are the gesture's.
      await expect(page.getByTestId('produce-value-format-json')).toHaveAttribute('aria-pressed', 'true');
      await expect(page.getByTestId('produce-partition-0')).toHaveAttribute('aria-pressed', 'true');
      await expect(page.getByTestId('action-confirm')).toHaveCount(0);
      await expect(page.getByTestId('produce-steps')).toHaveAttribute('data-at', 'input');
      await expect(preview(page)).toBeEnabled();
    });

    test('the uncertain message has no button to send it again: the result says it may be written and links to the end of its partition', async ({ page }) => {
      const topic = await writeFour(page);
      await expect(page.getByTestId('produce-result')).toBeVisible();
      // What Kafka may have written is never put back in the form by a button; the way out is to read the partition first.
      await expect(page.getByTestId('produce-retry-unknown')).toHaveCount(0);
      await expect(page.getByTestId('produce-retry')).toHaveText('Reprendre avec le refusé');
      const check = page.getByTestId('produce-result-check-2');
      await expect(check).toHaveText('Lire la fin de la partition 0');
      await expect(check).toHaveAttribute('href', /\/messages\?.*partition=0/);
      await expect(check).toHaveAttribute('href', /around=/);
      await expect(check).toHaveAttribute('href', new RegExp(`topic=${topic}`));
      // The refused message has none: only an uncertain one may have been written.
      await expect(page.getByTestId('produce-result-check-1')).toHaveCount(0);
      await check.click();
      await expect(page.getByTestId('messages-mode')).toBeVisible();
      await expect(page).toHaveURL(/partition=0/);
    });
  });
});

test.describe('on a cluster that submits the messages to a second operator', () => {
  test('the preview ends on a request, nothing is written, and the request is told', async ({ page }) => {
    await login(page, 'croise');
    const topic = await newTopic(page, 'relais', 2);
    await openForm(page, topic, 'relais');
    await field(page, 0, 'key').fill('k-1');
    await field(page, 0, 'value').fill('waits for a second operator');
    await preview(page).click();
    await expect(page.getByTestId('approval-note')).toContainText('Sur Relais, les actions de messages demandent l’accord d’un second opérateur');
    await expect(page.getByTestId('action-confirm')).toHaveText('Soumettre pour approbation');
    await page.getByTestId('approval-reason').fill('Rejeu de commandes perdues');
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('approval-sent-text')).toContainText('Demande n°');
    await expect(page.getByTestId('approval-sent-link')).toBeVisible();
    await expect(page.getByTestId('produce-result')).toHaveCount(0);
    const log = await (await page.request.get(`/api/v1/clusters/relais/topics/${topic}/log`)).json();
    expect(log.partitions.reduce((n: number, p: { end: number }) => n + p.end, 0)).toBe(0);
  });
});

test.describe('the approver of a gesture of messages', () => {
  /** Signs in as another account on the same page: the session goes, the next one opens. */
  async function as(page: Page, user: string) {
    await page.context().clearCookies();
    await login(page, user);
  }

  /** Asks, as the account of the page, for a gesture on `relais`, which that cluster submits to a second operator: the request's number. */
  async function submit(page: Page, body: Record<string, unknown>) {
    const plan = await (await actionCall(page, 'plan', body, 'relais')).json();
    const r = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint, reason: 'for the test' }, 'relais');
    expect(r.status(), await r.text()).toBe(202);
    return (await r.json()).approval.id as number;
  }

  const card = 'jane.doe@example.com';
  const pan = '4111111111111111';
  const sensitive = JSON.stringify({ customer: { email: card, name: 'Jane' }, card: { pan }, amount: 5 });

  test('the approver reads the key, the value and the headers of the messages, approves, and the gesture is written under the approval', async ({ page }) => {
    await login(page, 'croise');
    const topic = await newTopic(page, 'relais', 1);
    const id = await submit(page, {
      kind: 'message.produce',
      topic,
      partition: 0,
      messages: [{ key: 'c-1', value: '{"order":1}', headers: { 'x-trace': 't-77' } }, { value: 'second message' }],
    });

    await as(page, 'admin');
    await page.goto(`/c/relais/approvals?approval=${id}`);
    const now = page.getByTestId('approval-now');
    await expect(now.getByTestId('produce-preview-table')).toBeVisible();
    await expect(now.getByTestId('produce-content')).toContainText('Contenu des messages');
    await expect(now.getByTestId('produce-content-key-0')).toHaveText('c-1');
    await expect(now.getByTestId('produce-content-value-0')).toContainText('"order"');
    await expect(now.getByTestId('produce-content-headers-0')).toHaveText('x-trace=t-77');
    await expect(now.getByTestId('produce-content-value-1')).toHaveText('second message');
    // The content is what the preview of now adds to the one of the request: it is not a change of the gesture, and nothing says so.
    await expect(page.getByTestId('approval-changed')).toHaveCount(0);
    // Nothing is masked here: nothing says so.
    await expect(now.getByTestId('produce-content-masked-0')).toHaveCount(0);
    await expect(now.getByTestId('produce-preview-row-0')).toContainText('c-1');
    await page.screenshot({ path: 'test-results/produce-batch/approver.png' });

    await page.getByTestId('approval-approve').click();
    await expect(page.getByTestId('approval-state')).toContainText('Exécutée');
    // The content goes with the decision: the executed request shows no message.
    await expect(page.getByTestId('produce-content')).toHaveCount(0);
    const r = await page.request.get(`/api/v1/clusters/relais/topics/${topic}/messages?partition=0&offset=0&limit=10`);
    const items = (await r.json()).items as { key: { text: string }; value: { text: string }; headers?: Record<string, string> }[];
    // The reading shows a JSON value in its own layout.
    expect(JSON.parse(items[0].value.text)).toEqual({ order: 1 });
    expect(items[1].value.text).toBe('second message');
    expect(items[0].headers?.['x-trace']).toBe('t-77');
    expect(items[0].headers?.['koncierge-produced']).toMatch(/^act-\d+$/);
  });

  test('the content is masked by the rights of whoever reads it: the approver sees the masks, an exempted one and the author see the text', async ({ page }) => {
    await login(page, 'croise');
    // The rules of the server of the specs hide the email and the card of the topics `masked.*`, and the key.
    const topic = `masked.batch-${stamp}-${serial++}`;
    await make(page, 'relais', { kind: 'topic.create', topic, partitions: 1, replication: 3 });
    const id = await submit(page, { kind: 'message.produce', topic, partition: 0, messages: [{ key: 'auth-98765', value: sensitive, headers: { 'x-user-id': 'user-4242' } }] });
    // The author reads what they typed.
    await page.goto(`/c/relais/approvals?approval=${id}`);
    await expect(page.getByTestId('approval-now').getByTestId('produce-content-value-0')).toContainText(card);
    await expect(page.getByTestId('approval-now').getByTestId('produce-content-masked-0')).toHaveCount(0);

    await as(page, 'admin');
    await page.goto(`/c/relais/approvals?approval=${id}`);
    const now = page.getByTestId('approval-now');
    await expect(now.getByTestId('produce-content-value-0')).toBeVisible();
    // The clear text is nowhere on the page, and what is hidden says by which rule.
    await expect(page.locator('body')).not.toContainText(card);
    await expect(page.locator('body')).not.toContainText(pan);
    await expect(page.locator('body')).not.toContainText('auth-98765');
    await expect(page.locator('body')).not.toContainText('user-4242');
    const masked = now.getByTestId('produce-content-masked-0');
    await expect(masked).toContainText('value.customer.email');
    await expect(masked).toContainText('pii-email');
    await expect(masked).toContainText('value.card.pan');
    await expect(masked).toContainText('pci-card');
    await expect(masked).toContainText('headers.x-user-id');
    await expect(masked).toContainText('key');
    // What the rules do not aim at stays readable.
    await expect(now.getByTestId('produce-content-value-0')).toContainText('Jane');
    await page.screenshot({ path: 'test-results/produce-batch/approver-masked.png' });

    // `dpo` is exempted from the rules: the text as typed, and no mask.
    await as(page, 'dpo');
    await page.goto(`/c/relais/approvals?approval=${id}`);
    await expect(page.getByTestId('approval-now').getByTestId('produce-content-value-0')).toContainText(card);
    await expect(page.getByTestId('approval-now').getByTestId('produce-content-masked-0')).toHaveCount(0);
  });

  test('a value that a rule aims at and that cannot be decoded is hidden whole, and the approver is told', async ({ page }) => {
    await login(page, 'croise');
    const topic = `masked.whole-${stamp}-${serial++}`;
    await make(page, 'relais', { kind: 'topic.create', topic, partitions: 1, replication: 3 });
    const id = await submit(page, { kind: 'message.produce', topic, partition: 0, messages: [{ key: 'k', value: `plain text with ${card}, no JSON` }] });
    await as(page, 'admin');
    await page.goto(`/c/relais/approvals?approval=${id}`);
    await expect(page.getByTestId('produce-content-whole-0')).toContainText('Valeur cachée en entier');
    await expect(page.locator('body')).not.toContainText(card);
    await expect(page.getByTestId('produce-content-value-0')).toHaveCount(0);
  });
});

test.describe('on a narrow screen and in the dark', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  /** The screen is what is under the header of the application: its box must hold all of its content, the tables and the dumps scrolling inside theirs. */
  const fits = (page: Page) => page.evaluate(() => { const m = document.querySelector('main')!; return m.scrollWidth <= m.clientWidth; });

  /** The WCAG ratio between the colour of the text of an element and the background it stands on (the layers under it composed). */
  const contrast = (page: Page, testid: string) =>
    page.getByTestId(testid).first().evaluate((el) => {
      const canvas = document.createElement('canvas').getContext('2d', { willReadFrequently: true })!;
      const rgba = (css: string) => {
        canvas.clearRect(0, 0, 1, 1);
        canvas.fillStyle = '#000';
        canvas.fillStyle = css;
        canvas.fillRect(0, 0, 1, 1);
        const [r, g, b, a] = canvas.getImageData(0, 0, 1, 1).data;
        return [r, g, b, a / 255];
      };
      const over = (top: number[], under: number[]) => [0, 1, 2].map((i) => top[i] * top[3] + under[i] * (1 - top[3])).concat(1);
      let ground = [255, 255, 255, 1];
      const layers: number[][] = [];
      for (let n: Element | null = el; n; n = n.parentElement) layers.push(rgba(getComputedStyle(n).backgroundColor));
      for (const l of layers.reverse()) ground = over(l, ground);
      const text = over(rgba(getComputedStyle(el).color), ground);
      const lum = (c: number[]) => {
        const [r, g, b] = c.slice(0, 3).map((v) => { const x = v / 255; return x <= 0.03928 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4; });
        return 0.2126 * r + 0.7152 * g + 0.0722 * b;
      };
      const [hi, lo] = [lum(text), lum(ground)].sort((a, b) => b - a);
      return (hi + 0.05) / (lo + 0.05);
    });

  test('the form, the preview with a refusal and the result do not scroll the page sideways at 390 px', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 800 });
    const topic = await newTopic(page);
    await openForm(page, topic);
    expect(await fits(page), 'the form').toBe(true);
    await page.getByTestId('produce-value-format-jsonschema').click();
    await page.getByTestId('produce-value-subjects-clickstream-value').click();
    const long = 'k'.repeat(120);
    await field(page, 0, 'key').fill(long);
    await field(page, 0, 'value').fill(`{"session":"${'s'.repeat(150)}","page":123}`);
    await field(page, 0, 'headers').fill(`trace-id=${'t'.repeat(100)}`);
    await page.getByTestId('produce-add').click();
    await field(page, 1, 'value').fill('{"session":"s-1","page":"/ok"}');
    expect(await fits(page), 'the form with long texts').toBe(true);
    await preview(page).click();
    await expect(page.getByTestId('produce-preview-conformity-0')).toContainText('refusé');
    expect(await fits(page), 'the preview').toBe(true);
    await page.screenshot({ path: 'test-results/produce-batch/narrow-preview.png', fullPage: true });
  });

  test('the partial result fits a narrow screen too', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 800 });
    await writeFour(page);
    await expect(page.getByTestId('produce-partial')).toBeVisible();
    expect(await fits(page), 'the result').toBe(true);
    await page.screenshot({ path: 'test-results/produce-batch/narrow-partial.png', fullPage: true });
  });

  test('the approver reads long contents on a narrow screen', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 800 });
    await page.context().clearCookies();
    await login(page, 'croise');
    const topic = await newTopic(page, 'relais', 1);
    const body = { kind: 'message.produce', topic, partition: 0, messages: [{ key: 'k'.repeat(100), value: 'v'.repeat(400), headers: { long: 'h'.repeat(100) } }] };
    const plan = await (await actionCall(page, 'plan', body, 'relais')).json();
    const r = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint }, 'relais');
    const id = (await r.json()).approval.id as number;
    await page.context().clearCookies();
    await login(page, 'admin');
    await page.goto(`/c/relais/approvals?approval=${id}`);
    await expect(page.getByTestId('produce-content-0')).toBeVisible();
    // The page of the approvals itself is wider than a narrow screen already (its list and its detail, which this work did not touch):
    // what is proved here is that the contents stay in their box, the long texts folding or scrolling inside it.
    const box = await page.getByTestId('approval-now').evaluate((el) => ({ inside: el.scrollWidth <= el.clientWidth, right: el.getBoundingClientRect().right }));
    expect(box.inside, 'the preview of now holds its content').toBe(true);
    expect(box.right).toBeLessThanOrEqual(390);
  });

  test('in the dark the words that matter keep a ratio of 4.5: the fault, the refusal, the warning, the counter, the mask', async ({ page }) => {
    await page.emulateMedia({ colorScheme: 'dark' });
    const topic = await newTopic(page);
    await openForm(page, topic);
    await page.getByTestId('produce-value-format-json').click();
    await field(page, 0, 'value').fill('{"broken":');
    await expect(page.getByTestId('produce-msg-0-fault')).toBeVisible();
    const seen: Record<string, number> = { fault: await contrast(page, 'produce-msg-0-fault') };
    await field(page, 0, 'value').fill('a'.repeat(1_600_000));
    await page.getByTestId('produce-value-format-text').click();
    await expect(page.getByTestId('produce-problem')).toBeVisible();
    seen.problem = await contrast(page, 'produce-problem');
    seen.counter = await contrast(page, 'produce-counter-bytes');
    await field(page, 0, 'value').fill('{"session":"s-1","page":123}');
    await page.getByTestId('produce-value-format-jsonschema').click();
    await page.getByTestId('produce-value-subjects-clickstream-value').click();
    await page.getByTestId('produce-add').click();
    await field(page, 1, 'value').fill('{"session":"s-2","page":"/ok"}');
    await preview(page).click();
    await expect(page.getByTestId('produce-preview-conformity-0')).toContainText('refusé');
    seen.refused = await contrast(page, 'produce-preview-conformity-0');
    seen.conform = await contrast(page, 'produce-preview-conformity-1');
    seen.notAtomic = await contrast(page, 'action-warning-not_atomic');
    seen.blocker = await contrast(page, 'produce-msg-0-blocker-encode_failed');
    seen.header = await contrast(page, 'produce-preview-header');
    await page.screenshot({ path: 'test-results/produce-batch/dark-preview.png' });
    for (const [what, ratio] of Object.entries(seen)) expect(ratio, `${what}: ${ratio.toFixed(2)}`).toBeGreaterThanOrEqual(4.5);
  });

  test('in the dark the partial write and the masks of the approver keep the same ratio', async ({ page }) => {
    await page.emulateMedia({ colorScheme: 'dark' });
    await writeFour(page);
    await expect(page.getByTestId('produce-partial')).toBeVisible();
    const seen: Record<string, number> = {
      warning: await contrast(page, 'produce-partial'),
      count: await contrast(page, 'produce-partial-count'),
      error: await contrast(page, 'produce-result-error-1'),
      refused: await contrast(page, 'produce-result-row-1'),
    };
    await page.screenshot({ path: 'test-results/produce-batch/dark-partial.png' });
    await page.context().clearCookies();
    await login(page, 'croise');
    const topic = `masked.dark-${stamp}-${serial++}`;
    await make(page, 'relais', { kind: 'topic.create', topic, partitions: 1, replication: 3 });
    const body = { kind: 'message.produce', topic, partition: 0, messages: [{ key: 'k-1', value: '{"customer":{"email":"a.b@example.com"}}' }] };
    const plan = await (await actionCall(page, 'plan', body, 'relais')).json();
    const id = ((await (await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint }, 'relais')).json()).approval.id) as number;
    await page.context().clearCookies();
    await login(page, 'admin');
    await page.goto(`/c/relais/approvals?approval=${id}`);
    await expect(page.getByTestId('produce-content-masked-0')).toBeVisible();
    seen.masked = await contrast(page, 'produce-content-masked-0');
    seen.value = await contrast(page, 'produce-content-value-0');
    await page.screenshot({ path: 'test-results/produce-batch/dark-approver.png' });
    for (const [what, ratio] of Object.entries(seen)) expect(ratio, `${what}: ${ratio.toFixed(2)}`).toBeGreaterThanOrEqual(4.5);
  });
});
