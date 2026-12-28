import { test, expect, type Page } from '@playwright/test';
import { actionCall, login } from './helpers';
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
  await expect(page.getByTestId('messages-produce')).toBeVisible();
}

/** Shows message `i`: with several, one is on screen, picked by its tab. */
async function show(page: Page, i: number) {
  if ((await msg(page, i).count()) > 0) await msg(page, i).click();
}
async function fill(page: Page, i: number, what: 'key' | 'value' | 'headers', text: string) {
  await show(page, i);
  await page.getByTestId(`produce-${what}`).fill(text);
}
/** A line of the form of a schema, for the message on screen. */
const line = (page: Page, path: string) => page.getByTestId(`produce-field-${path}`);
const cause = (page: Page, at: string) => page.getByTestId(`produce-cause-${at}`);

const msg = (page: Page, i: number) => page.getByTestId(`produce-msg-${i}`);
const card = (page: Page) => page.getByTestId('produce-card');
const verdict = (page: Page) => page.getByTestId('produce-top-verdict');
const size = (page: Page) => page.getByTestId('produce-top-size');
const count = (page: Page) => page.getByTestId('messages-say-messages');
const preview = (page: Page) => page.getByTestId('action-preview-button');
/** No form and no way to write: a closed screen keeps its sheet and its sentence, with the button off. */
async function noForm(page: Page) {
  for (const id of ['produce-steps', 'produce-value', 'produce-add', 'action-confirm']) await expect(page.getByTestId(id)).toHaveCount(0);
  await expect(preview(page)).toBeDisabled();
}
const stepAt = (page: Page, s: 'write' | 'preview' | 'send') => expect(page.getByTestId(`produce-step-${s}`)).toHaveAttribute('aria-current', 'step');

/** Opens a panel of the sentence, does something in it, closes it. */
async function inPanel(page: Page, piece: 'partition' | 'format', work: () => Promise<unknown>) {
  await page.getByTestId(`messages-say-${piece}`).click();
  await work();
  await page.getByTestId(`messages-say-${piece}`).click();
}
const format = (page: Page, role: 'key' | 'value', f: string) => inPanel(page, 'format', () => page.getByTestId(`produce-${role}-format-${f}`).click());
const bySubject = (page: Page, f: 'avro' | 'jsonschema', subject: string) =>
  inPanel(page, 'format', async () => {
    await page.getByTestId(`produce-value-format-${f}`).click();
    await page.getByTestId(`produce-value-subjects-${subject}`).click();
  });
const choosePartition = (page: Page, p: number) =>
  inPanel(page, 'partition', async () => {
    await page.getByTestId('produce-partition-mode-chosen').click();
    await page.getByTestId(`produce-pick-${p}`).click();
  });

/** From a preview to the written messages: the step that shows what the write does, then the write. */
async function confirm(page: Page) {
  await page.getByTestId('produce-continue').click();
  await page.getByTestId('action-confirm').click();
}
/** The table of the preview, folded at first. */
const table = (page: Page) => page.getByTestId('produce-table-toggle').click();

test.describe('the mode Produire, open or closed', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('an operator of a cluster open to the writing has Lire and Produire at the title, and the mode is in the address', async ({ page }) => {
    await page.goto('/c/atelier/messages');
    const read = page.getByTestId('messages-mode-read');
    await expect(read).toHaveAttribute('aria-current', 'page');
    await expect(page.getByTestId('messages-produce-closed')).toHaveCount(0);

    await page.getByTestId('messages-mode-produce').click();
    await expect(page).toHaveURL(/mode=produce/);
    await expect(page.getByTestId('messages-mode-produce')).toHaveAttribute('aria-current', 'page');
    // Writing reads nothing: the topics are offered, and the reading is not drawn.
    await page.getByTestId('messages-pick').getByTestId('messages-topic-search').fill('orders');
    await page.getByTestId('messages-topic-orders').click();
    await expect(page.getByTestId('messages-produce')).toBeVisible();
    await expect(page.getByTestId('messages-status')).toHaveCount(0);

    await read.click();
    await expect(page).not.toHaveURL(/mode=produce/);
    await expect(page.getByTestId('messages-produce')).toHaveCount(0);
  });

  test('a cluster that does not open the writing draws no form, and says why', async ({ page }) => {
    // `wide` is open to actions, not to the writing of messages: the setting actions.produce is closed there.
    // The address cannot force it open.
    await page.goto('/c/wide/messages?mode=produce');
    await expect(page.getByTestId('messages-produce-closed')).toContainText('La production de messages est fermée sur Wide');
    await expect(page.getByTestId('messages-produce-closed')).toContainText('actions.produce');
    await noForm(page);
    // A cluster closed to every action says the same.
    await page.goto('/c/banc/messages?mode=produce');
    await expect(page.getByTestId('messages-produce-closed')).toContainText('La production de messages est fermée sur Banc');
  });
});

test('a reader has no way to produce, and the role is what the reason says', async ({ page }) => {
  await login(page, 'lecteur');
  await page.goto('/c/atelier/messages?mode=produce');
  await expect(page.getByTestId('messages-produce-closed')).toContainText('Produire demande le rôle opérateur');
  await expect(page.getByTestId('messages-produce-closed')).toContainText('Votre rôle sur Atelier : lecteur');
  await noForm(page);
});

test.describe('the form of a gesture', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('it starts with one empty message, which cannot be previewed; messages are added, duplicated, removed and counted', async ({ page }) => {
    const topic = await newTopic(page);
    await openForm(page, topic);
    await expect(count(page)).toContainText('1 message');
    await expect(size(page)).toContainText('0 o');
    await expect(preview(page)).toBeDisabled();
    await expect(verdict(page)).toContainText('Message à écrire');
    // Headers alone make no message.
    await fill(page, 0, 'headers', 'a=b');
    await expect(page.getByTestId('produce-cause')).toContainText('Message vide');
    await expect(preview(page)).toBeDisabled();
    // The only message cannot be removed.
    await expect(page.getByTestId('produce-remove')).toHaveCount(0);

    // 2 bytes of key, 5 of value, 1 + 1 of header.
    await fill(page, 0, 'key', 'k1');
    await fill(page, 0, 'value', 'hello');
    await expect(size(page)).toContainText('9 o');
    await expect(page.getByTestId('produce-size')).toHaveText('9 o');
    await expect(preview(page)).toBeEnabled();
    await expect(page.getByTestId('produce-cause')).toHaveCount(0);

    await page.getByTestId('produce-add').click();
    await expect(count(page)).toContainText('2 messages');
    await expect(preview(page)).toBeDisabled();
    await fill(page, 1, 'value', 'xx');
    await expect(size(page)).toContainText('11 o');

    // A copy comes right after its model, and is its own message afterwards.
    await show(page, 0);
    await page.getByTestId('produce-duplicate').click();
    await expect(count(page)).toContainText('3 messages');
    await show(page, 1);
    await expect(page.getByTestId('produce-key')).toHaveValue('k1');
    await expect(page.getByTestId('produce-value')).toHaveValue('hello');
    await expect(page.getByTestId('produce-headers')).toHaveValue('a=b');
    await show(page, 2);
    await expect(page.getByTestId('produce-value')).toHaveValue('xx');
    await fill(page, 1, 'value', 'changed');
    await show(page, 0);
    await expect(page.getByTestId('produce-value')).toHaveValue('hello');

    await show(page, 2);
    await page.getByTestId('produce-remove').click();
    await expect(count(page)).toContainText('2 messages');
    await expect(msg(page, 2)).toHaveCount(0);
  });

  test('the ceiling of 100 messages switches Add and Duplicate off, and says it', async ({ page }) => {
    const topic = await newTopic(page);
    await openForm(page, topic);
    await fill(page, 0, 'value', 'x');
    for (let i = 1; i < 100; i++) await page.getByTestId('produce-duplicate').click();
    await expect(count(page)).toContainText('100 messages');
    await expect(count(page)).toContainText('100 au plus');
    await expect(page.getByTestId('produce-add')).toBeDisabled();
    await expect(page.getByTestId('produce-duplicate')).toBeDisabled();
    await expect(page.getByTestId('produce-add')).toHaveAttribute('title', '100 messages au plus');
    // The gesture of 100 is whole: it can be previewed.
    await expect(preview(page)).toBeEnabled();
    await show(page, 99);
    await page.getByTestId('produce-remove').click();
    await expect(page.getByTestId('produce-add')).toBeEnabled();
    await page.screenshot({ path: 'test-results/produce-batch/ceiling-messages.png' });

    // The server holds the same bound, whatever the form says.
    const body = { kind: 'message.produce', topic, messages: Array.from({ length: 101 }, () => ({ value: 'x' })) };
    const r = await actionCall(page, 'plan', body);
    expect(r.status()).toBe(400);
    expect((await r.json()).code).toBe('produce_batch_size');
  });

  test('the ceiling of 1 MiB says why, and leaves no preview', async ({ page }) => {
    const topic = await newTopic(page);
    await openForm(page, topic);
    await fill(page, 0, 'value', 'a'.repeat(1_600_000));
    await expect(size(page)).toContainText('1,5 Mio');
    await expect(verdict(page)).toContainText('1 Mio au plus');
    await expect(preview(page)).toBeDisabled();
    await page.screenshot({ path: 'test-results/produce-batch/ceiling-bytes.png' });
    await fill(page, 0, 'value', 'a'.repeat(1000));
    await expect(verdict(page)).not.toContainText('1 Mio au plus');
    await expect(preview(page)).toBeEnabled();
  });

  test('a JSON is checked for its syntax where it is typed, and the preview waits for it', async ({ page }) => {
    const topic = await newTopic(page);
    await openForm(page, topic);
    await format(page, 'value', 'json');
    await fill(page, 0, 'value', '{"event_id": "e-1", "type": "click",}');
    await expect(cause(page, 'value')).toContainText('Valeur : JSON invalide');
    await expect(page.getByTestId('produce-value')).toHaveAttribute('aria-invalid', 'true');
    await expect(preview(page)).toBeDisabled();
    await fill(page, 0, 'value', '{"event_id": "e-1", "type": "click"}');
    await expect(cause(page, 'value')).toHaveCount(0);
    await expect(preview(page)).toBeEnabled();
    // An empty value is no JSON; the key is checked the same way once it is JSON too.
    await fill(page, 0, 'key', 'nope');
    await fill(page, 0, 'value', '');
    await expect(cause(page, 'value')).toContainText('un JSON est attendu');
    await expect(preview(page)).toBeDisabled();
    await fill(page, 0, 'value', '{}');
    await format(page, 'key', 'json');
    await expect(cause(page, 'key')).toContainText('Clé : JSON invalide');
    await fill(page, 0, 'key', '"k-1"');
    await expect(preview(page)).toBeEnabled();
  });

  test('the partition is the one of the key, or picked once for the whole gesture', async ({ page }) => {
    const topic = await newTopic(page, 'atelier', 3);
    await openForm(page, topic);
    await fill(page, 0, 'value', 'hello');
    await expect(page.getByTestId('messages-say-partition')).toContainText('celle de la clé');
    await inPanel(page, 'partition', async () => {
      await expect(page.getByTestId('produce-partition-mode-auto')).toHaveAttribute('aria-pressed', 'true');
      await page.getByTestId('produce-partition-mode-chosen').click();
      await expect(page.getByTestId('produce-pick-0')).toHaveAttribute('aria-pressed', 'true');
      await expect(page.getByTestId('produce-pick-2')).toBeVisible();
      await expect(page.getByTestId('produce-pick-3')).toHaveCount(0);
      await page.getByTestId('produce-pick-1').click();
    });
    await expect(page.getByTestId('messages-say-partition')).toContainText('partition 1');
    await expect(preview(page)).toBeEnabled();
    await inPanel(page, 'partition', () => page.getByTestId('produce-partition-mode-auto').click());
    await expect(page.getByTestId('messages-say-partition')).toContainText('celle de la clé');
    await expect(preview(page)).toBeEnabled();
  });

  test('Avro and JSON Schema are offered where there is a registry, by a subject of that type', async ({ page }) => {
    const topic = await newTopic(page);
    await openForm(page, topic);
    await fill(page, 0, 'value', '{"id":"O-1"}');
    await page.getByTestId('messages-say-format').click();
    await page.getByTestId('produce-value-format-avro').click();
    // No subject carries this topic's name: the list of the registry comes straight, and the preview waits for a whole choice.
    await expect(page.getByTestId('produce-value-subjects')).toBeVisible();
    await expect(preview(page)).toBeDisabled();
    // A subject of another type is said, not taken.
    await page.getByTestId('produce-value-subjects-clickstream-value').click();
    await expect(page.getByTestId('produce-value-wrongtype')).toContainText('clickstream-value est de type JSON Schema, pas Avro');
    await expect(preview(page)).toBeDisabled();
    await page.getByTestId('produce-value-subjects-orders-value').click();
    await expect(page.getByTestId('produce-value-wrongtype')).toHaveCount(0);
    await expect(page.getByTestId('produce-value-version-latest')).toBeVisible();
    // The format of the key is its own, and so is the choice of its schema.
    await page.getByTestId('produce-key-format-avro').click();
    await expect(preview(page)).toBeDisabled();
    await page.getByTestId('produce-key-format-text').click();
    // The same subjects, picked for JSON Schema: the other type is the one said.
    await page.getByTestId('produce-value-format-jsonschema').click();
    await page.getByTestId('produce-value-subjects-orders-value').click();
    await expect(page.getByTestId('produce-value-wrongtype')).toContainText('est de type Avro, pas JSON Schema');
    await page.getByTestId('produce-value-subjects-clickstream-value').click();
    await expect(page.getByTestId('produce-value-wrongtype')).toHaveCount(0);
  });

  test('a cluster without a registry offers Text and JSON only', async ({ page }) => {
    const topic = await newTopic(page, 'relais');
    await openForm(page, topic, 'relais');
    await inPanel(page, 'format', async () => {
      await expect(page.getByTestId('produce-value-format-text')).toBeVisible();
      await expect(page.getByTestId('produce-value-format-json')).toBeVisible();
      await expect(page.getByTestId('produce-value-format-avro')).toHaveCount(0);
      await expect(page.getByTestId('produce-key-format-jsonschema')).toHaveCount(0);
    });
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
    await fill(page, 0, 'key', 'k-a');
    await fill(page, 0, 'value', 'first');
    await page.getByTestId('produce-add').click();
    await fill(page, 1, 'key', 'k-b');
    await fill(page, 1, 'value', 'second');
    await fill(page, 1, 'headers', 'trace-id=t1');
    await page.getByTestId('produce-add').click();
    await fill(page, 2, 'value', 'no key');
    await stepAt(page, 'write');
    await expect(page.getByTestId('action-confirm')).toHaveCount(0);
    await preview(page).click();
    await table(page);

    const rowsShown = page.getByTestId('produce-preview-table');
    await expect(rowsShown).toBeVisible();
    await expect(rowsShown.locator('tbody tr')).toHaveCount(3);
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
    await expect(page.getByTestId('produce-preview-bytes-0')).toHaveText('8 o');
    await expect(page.getByTestId('produce-preview-bytes-1')).toHaveText('19 o');
    await expect(page.getByTestId('produce-preview-bytes-2')).toHaveText('6 o');
    await expect(page.getByTestId('produce-preview-conformity-0')).toHaveText('sans schéma');
    await expect(page.getByTestId('produce-preview-total')).toHaveText('33 o sur 1 Mio · 3 messages sur 100');
    await expect(page.getByTestId('produce-preview-topic')).toContainText('4 partitions');
    // The header added, and why its value is not shown.
    await expect(page.getByTestId('produce-preview-header')).toContainText('koncierge-produced');
    await expect(page.getByTestId('produce-preview-header')).toContainText('identifiant de l’entrée d’audit');
    // Several messages: not atomic, said as a warning that does not stop the write.
    await expect(page.getByTestId('produce-warning-not_atomic')).toContainText('écriture non atomique');
    await stepAt(page, 'preview');
    // The preview does not write: the button that does comes a step later.
    await expect(page.getByTestId('action-confirm')).toHaveCount(0);
    await page.getByTestId('produce-continue').click();
    await expect(page.getByTestId('action-confirm')).toHaveText('Écrire 3 messages');
    // Nothing is written by a preview.
    const log = await (await page.request.get(`/api/v1/clusters/atelier/topics/${topic}/log`)).json();
    expect(log.partitions.reduce((n: number, p: { end: number }) => n + p.end, 0)).toBe(0);
  });

  test('a partition picked is the one of every message, and one message alone is not said to be non atomic', async ({ page }) => {
    const topic = await newTopic(page, 'atelier', 3);
    await openForm(page, topic);
    await fill(page, 0, 'key', 'whatever');
    await fill(page, 0, 'value', 'one');
    await choosePartition(page, 2);
    await preview(page).click();
    await table(page);
    await expect(page.getByTestId('produce-preview-partition-0')).toHaveText(/^\s*2\s*choisie\s*$/);
    await expect(page.getByTestId('produce-preview-row-0')).toHaveAttribute('data-by', 'chosen');
    await expect(page.getByTestId('produce-warning-not_atomic')).toHaveCount(0);
    await page.getByTestId('produce-continue').click();
    await expect(page.getByTestId('action-confirm')).toHaveText('Écrire 1 message');
  });

  test('a change of the form takes the preview away, and with it the button that writes', async ({ page }) => {
    const topic = await newTopic(page);
    await openForm(page, topic);
    await fill(page, 0, 'value', 'one');
    await preview(page).click();
    await page.getByTestId('produce-continue').click();
    await expect(page.getByTestId('action-confirm')).toBeEnabled();
    await page.getByTestId('produce-back').click();
    await page.getByTestId('produce-back').click();
    await fill(page, 0, 'value', 'one, changed');
    await expect(page.getByTestId('action-confirm')).toHaveCount(0);
    await expect(page.getByTestId('produce-continue')).toHaveCount(0);
    await stepAt(page, 'write');
    await preview(page).click();
    await expect(page.getByTestId('produce-continue')).toBeEnabled();
    await page.getByTestId('produce-back').click();
    await page.getByTestId('produce-add').click();
    await expect(page.getByTestId('produce-continue')).toHaveCount(0);
    await expect(page.getByTestId('action-confirm')).toHaveCount(0);
  });

  // A refusal is said by the preview of what is typed, a moment after the last key: the form stays, and nothing leads to a write.
  const refused = async (page: Page) => {
    await expect(preview(page)).toBeDisabled();
    await expect(page.getByTestId('produce-continue')).toHaveCount(0);
    await expect(page.getByTestId('action-confirm')).toHaveCount(0);
  };

  test('a header reserved to Koncierge refuses the message that types it, whatever its case', async ({ page }) => {
    const topic = await newTopic(page);
    await openForm(page, topic);
    await fill(page, 0, 'value', 'fine');
    await page.getByTestId('produce-add').click();
    await fill(page, 1, 'value', 'not fine');
    await fill(page, 1, 'headers', 'Koncierge-Produced=act-1');
    await expect(card(page)).toContainText('koncierge-produced est ajouté par Koncierge');
    await expect(msg(page, 1)).toHaveClass(/refused/);
    await expect(msg(page, 0)).not.toHaveClass(/refused/);
    await refused(page);
  });

  test('a message over the limit of the topic is refused with its number and the two sizes', async ({ page }) => {
    const topic = unique('batch-small');
    await make(page, 'atelier', { kind: 'topic.create', topic, partitions: 1, replication: 3, config: { 'max.message.bytes': '2000' } });
    await openForm(page, topic);
    await fill(page, 0, 'value', 'small');
    await page.getByTestId('produce-add').click();
    await fill(page, 1, 'value', 'x'.repeat(5000));
    await expect(msg(page, 1)).toHaveClass(/refused/);
    // The size is the one of the batch on the wire (the value of 5000 bytes, the framing of its record, the header koncierge-produced and the header of the batch), not the 4,9 KiB of the value alone.
    await expect(card(page)).toContainText('5 Kio une fois emballé');
    await expect(card(page)).toContainText('pour 2 Kio au plus');
    await refused(page);
    await page.getByTestId('produce-remove').click();
    await preview(page).click();
    await table(page);
    await expect(page.getByTestId('produce-preview-topic')).toContainText('max.message.bytes 2');
    await expect(page.getByTestId('produce-continue')).toBeEnabled();
  });

  test('a JSON Schema message that does not conform is refused under its field, the others stay conform', async ({ page }) => {
    const topic = await newTopic(page);
    await openForm(page, topic);
    await bySubject(page, 'jsonschema', 'clickstream-value');
    await line(page, 'session').fill('s-1');
    await line(page, 'page').fill('/home');
    await page.getByTestId('produce-add').click();
    // `session` is required.
    await line(page, 'page').fill('/x');
    await expect(cause(page, 'session')).toBeVisible();
    await expect(msg(page, 1)).toHaveClass(/refused/);
    await expect(msg(page, 0)).not.toHaveClass(/refused/);
    await expect(verdict(page)).toContainText('1 message refusé sur 2');
    await refused(page);
    await show(page, 0);
    await expect(cause(page, 'session')).toHaveCount(0);
    await page.screenshot({ path: 'test-results/produce-batch/refused-jsonschema.png' });
  });

  test('an Avro message that conforms says its schema, its id and its encoded size', async ({ page }) => {
    const topic = await newTopic(page);
    await openForm(page, topic);
    await bySubject(page, 'avro', 'orders-value');
    const order = '{"id":"O-1","customer":"C-1","amount":12.5,"currency":"EUR","channel":"web"}';
    await fill(page, 0, 'key', 'C-1');
    for (const [path, v] of Object.entries(JSON.parse(order) as Record<string, unknown>)) await line(page, path).fill(String(v));
    await preview(page).click();
    await table(page);
    const truth = await planned(page, topic, [{ key: 'C-1', value: order }], { value_schema: { subject: 'orders-value', latest: true } });
    const m = truth.after.messages[0];
    await expect(page.getByTestId('produce-preview-schema-0')).toHaveText(`orders-value v${m.value_schema.version} · id ${m.value_schema.id}`);
    await expect(page.getByTestId('produce-preview-conformity-0')).toHaveText('conforme');
    // The bytes are the encoded ones, not the text typed.
    expect(m.bytes).not.toBe(order.length + 3);
    await expect(page.getByTestId('produce-preview-bytes-0')).toHaveAttribute('title', /valeur/);
    await expect(page.getByTestId('produce-preview-value-schema')).toContainText('Avro');
    await expect(page.getByTestId('produce-continue')).toBeEnabled();
  });

  test('a topic that moved between the preview and the write sends back to the preview, and nothing is written', async ({ page }) => {
    const topic = await newTopic(page, 'atelier', 2);
    await openForm(page, topic);
    await fill(page, 0, 'key', 'k-1');
    await fill(page, 0, 'value', 'before the move');
    await preview(page).click();
    await table(page);
    await expect(page.getByTestId('produce-preview-topic')).toContainText('2 partitions');
    await page.getByTestId('produce-continue').click();
    // The topic gets a partition behind the form: where a key goes may change, so the plan is stale.
    await make(page, 'atelier', { kind: 'topic.partitions', topic, partitions: 3 });
    await page.getByTestId('action-confirm').click();
    await expect(page.getByTestId('action-stale')).toContainText('Le cluster a bougé depuis l’aperçu : rien n’a été écrit');
    await expect(page.getByTestId('produce-preview-topic')).toContainText('3 partitions');
    const log = await (await page.request.get(`/api/v1/clusters/atelier/topics/${topic}/log`)).json();
    expect(log.partitions.reduce((n: number, p: { end: number }) => n + p.end, 0)).toBe(0);
    // The preview shown now is the one that can be confirmed.
    await page.getByTestId('produce-continue').click();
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
  await format(page, 'value', 'json');
  await choosePartition(page, 0);
  for (let i = 0; i < 4; i++) {
    if (i) await page.getByTestId('produce-add').click();
    await fill(page, i, 'key', `cus-${i}`);
    await fill(page, i, 'value', `{"n":${i}}`);
  }
  await page.route('**/actions/execute', (route) => route.fulfill({ json: { result: partial, warning: { code: 'partial_write', detail: '2 written, 1 refused, 1 unknown' } } satisfies { result: ProducedOutcome } & Partial<ActionRun> }));
  await preview(page).click();
  await confirm(page);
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
      await fill(page, i, 'key', `key-${i}`);
      await fill(page, i, 'value', v);
    }
    await fill(page, 0, 'headers', 'trace-id=t-0');
    await preview(page).click();
    await table(page);
    const announced = await Promise.all([0, 1, 2].map(async (i) => Number(await page.getByTestId(`produce-preview-row-${i}`).getAttribute('data-partition'))));
    await confirm(page);

    await expect(page.getByTestId('produce-written')).toContainText(`3 messages écrits dans ${topic}`);
    await expect(page.getByTestId('produce-result')).toHaveAttribute('data-status', 'written');
    // Not a partial write: no warning, no error.
    await expect(page.getByTestId('produce-partial')).toHaveCount(0);
    await expect(page.getByTestId('action-error')).toBeHidden();
    // The entry of the journal is the one of this gesture.
    await expect(page.getByTestId('produce-journal')).toHaveAttribute('href', /\/journal\?.*entry=\d+/);
    // The partition announced by the preview is the one written (the simulator places keys as the Java client does).
    const written: { partition: number; offset: number }[] = [];
    for (let i = 0; i < 3; i++) {
      const row = page.getByTestId(`produce-result-row-${i}`);
      await expect(row).toContainText(`key-${i}`);
      const at = /p(\d+), offset ([\d\s]+)/.exec((await row.textContent()) ?? '')!;
      written.push({ partition: Number(at[1]), offset: Number(at[2].replace(/\s/g, '')) });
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
    await expect(page.getByTestId('messages-mode-read')).toHaveAttribute('aria-current', 'page');
    // The reading around an offset holds what its partition got of the three.
    const there = written.filter((w) => w.partition === written[1].partition).length;
    await expect(page.getByTestId('messages-status')).toContainText(there === 1 ? '1 message lu' : `${there} messages lus`);
    await expect(page.getByTestId('messages-screen').getByText('second').locator('visible=true').first()).toBeVisible();
    await page.screenshot({ path: 'test-results/produce-batch/read-back.png' });
  });

  test('a new gesture starts from an empty form that asks for its own preview, the formats kept', async ({ page }) => {
    const topic = await newTopic(page, 'atelier', 1);
    await openForm(page, topic);
    await format(page, 'value', 'json');
    await fill(page, 0, 'value', '{"n":1}');
    await preview(page).click();
    await confirm(page);
    await expect(page.getByTestId('produce-written')).toBeVisible();
    await page.getByTestId('produce-new').click();
    await expect(page.getByTestId('produce-result')).toHaveCount(0);
    await expect(count(page)).toContainText('1 message');
    await expect(page.getByTestId('produce-value')).toHaveValue('');
    await expect(page.getByTestId('messages-say-format')).toContainText('JSON');
    // The same text again: the old preview does not come back, a new one is asked for.
    await fill(page, 0, 'value', '{"n":1}');
    await expect(page.getByTestId('action-confirm')).toHaveCount(0);
    await expect(page.getByTestId('produce-continue')).toHaveCount(0);
    await stepAt(page, 'write');
    await preview(page).click();
    await expect(page.getByTestId('produce-continue')).toBeEnabled();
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
      for (const said of ['2 écrits', '1 refusé', '1 sans réponse']) await expect(verdict(page)).toContainText(said);
      await expect(warning).toContainText('Relancer le geste entier les écrirait une seconde fois');
      await expect(page.getByTestId('produce-partial-unknown')).toContainText('Kafka a peut-être écrit ce message');
      await expect(page.getByTestId('produce-written')).toHaveCount(0);
      await expect(page.getByTestId('action-error')).toBeHidden();
      await expect(page.getByTestId('produce-result')).toHaveAttribute('data-status', 'partial');
      // Each message says its own answer, with the reason of Kafka or its offset.
      await expect(page.getByTestId('produce-result-row-1')).toHaveAttribute('data-state', 'refused');
      await expect(page.getByTestId('produce-result-row-1')).toContainText('cus-1');
      await expect(page.getByTestId('produce-result-error-1')).toContainText('max.message.bytes 1048588');
      await expect(page.getByTestId('produce-result-read-1')).toHaveCount(0);
      await expect(page.getByTestId('produce-result-row-2')).toHaveAttribute('data-state', 'unknown');
      await expect(page.getByTestId('produce-result-maybe-2')).toContainText('peut-être écrit');
      await expect(page.getByTestId('produce-result-row-0')).toContainText('offset 10');
      await expect(page.getByTestId('produce-result-row-3')).toContainText('offset 11');
      await page.screenshot({ path: 'test-results/produce-batch/partial.png' });
    });

    test('« go on with the refused » fills a new input with those messages only, in the same format, and asks for a new preview', async ({ page }) => {
      await writeFour(page);
      await expect(page.getByTestId('produce-retry')).toHaveText('Reprendre le refusé');
      await page.getByTestId('produce-retry').click();
      await expect(page.getByTestId('produce-result')).toHaveCount(0);
      await expect(count(page)).toContainText('1 message');
      await expect(page.getByTestId('produce-key')).toHaveValue('cus-1');
      await expect(page.getByTestId('produce-value')).toHaveValue('{"n":1}');
      // The uncertain message and the written ones are not in it; the format and the partition are the gesture's.
      await expect(page.getByTestId('messages-say-format')).toContainText('JSON');
      await expect(page.getByTestId('messages-say-partition')).toContainText('partition 0');
      await expect(page.getByTestId('action-confirm')).toHaveCount(0);
      await stepAt(page, 'write');
      await expect(preview(page)).toBeEnabled();
    });

    test('the uncertain message has no button to send it again: the result says it may be written and links to the end of its partition', async ({ page }) => {
      const topic = await writeFour(page);
      await expect(page.getByTestId('produce-result')).toBeVisible();
      // What Kafka may have written is never put back in the form by a button; the way out is to read the partition first.
      await expect(page.getByTestId('produce-retry-unknown')).toHaveCount(0);
      await expect(page.getByTestId('produce-retry')).toHaveText('Reprendre le refusé');
      const check = page.getByTestId('produce-result-check-2');
      await expect(check).toHaveText('Lire la fin');
      await expect(check).toHaveAttribute('href', /\/messages\?.*partition=0/);
      await expect(check).toHaveAttribute('href', /around=/);
      await expect(check).toHaveAttribute('href', new RegExp(`topic=${topic}`));
      // The refused message has none: only an uncertain one may have been written.
      await expect(page.getByTestId('produce-result-check-1')).toHaveCount(0);
      await check.click();
      await expect(page.getByTestId('messages-mode-read')).toHaveAttribute('aria-current', 'page');
      await expect(page).toHaveURL(/partition=0/);
    });
  });
});

test.describe('on a cluster that submits the messages to a second operator', () => {
  test('the preview ends on a request, nothing is written, and the request is told', async ({ page }) => {
    await login(page, 'croise');
    const topic = await newTopic(page, 'relais', 2);
    await openForm(page, topic, 'relais');
    await fill(page, 0, 'key', 'k-1');
    await fill(page, 0, 'value', 'waits for a second operator');
    await preview(page).click();
    await page.getByTestId('produce-continue').click();
    await expect(page.getByTestId('approval-note')).toContainText('Sur Relais, les actions de messages demandent l’accord d’un second opérateur');
    await expect(page.getByTestId('action-confirm')).toHaveText('Demander l’approbation');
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
    await expect(page.getByTestId('approval-now').getByTestId('produce-content-whole-0')).toContainText('Valeur cachée en entier');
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

  test('the form, a refusal and the preview do not scroll the page sideways at 390 px', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 800 });
    const topic = await newTopic(page);
    await openForm(page, topic);
    expect(await fits(page), 'the form').toBe(true);
    await bySubject(page, 'jsonschema', 'clickstream-value');
    await fill(page, 0, 'key', 'k'.repeat(120));
    await line(page, 'page').fill('/x');
    await fill(page, 0, 'headers', `trace-id=${'t'.repeat(100)}`);
    await expect(cause(page, 'session')).toBeVisible();
    expect(await fits(page), 'a refusal under long texts').toBe(true);
    await line(page, 'session').fill('s'.repeat(150));
    await preview(page).click();
    await table(page);
    await expect(page.getByTestId('produce-preview-table')).toBeVisible();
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
    await expect(page.getByTestId('approval-now').getByTestId('produce-content-0')).toBeVisible();
    // The page of the approvals itself is wider than a narrow screen already (its list and its detail, which this work did not touch):
    // what is proved here is that the contents stay in their box, the long texts folding or scrolling inside it.
    const box = await page.getByTestId('approval-now').evaluate((el) => ({ inside: el.scrollWidth <= el.clientWidth, right: el.getBoundingClientRect().right }));
    expect(box.inside, 'the preview of now holds its content').toBe(true);
    expect(box.right).toBeLessThanOrEqual(390);
  });

  test('in the dark the words that matter keep a ratio of 4.5: the fault, the refusal, the warning, the ceiling', async ({ page }) => {
    await page.emulateMedia({ colorScheme: 'dark' });
    const topic = await newTopic(page);
    await openForm(page, topic);
    await format(page, 'value', 'json');
    await fill(page, 0, 'value', '{"broken":');
    const seen: Record<string, number> = { fault: await contrast(page, 'produce-cause-value') };
    await format(page, 'value', 'text');
    await fill(page, 0, 'value', 'a'.repeat(1_600_000));
    seen.problem = await contrast(page, 'produce-top-verdict');
    await fill(page, 0, 'value', 'x');
    await page.getByTestId('produce-add').click();
    await fill(page, 1, 'value', 'y');
    await preview(page).click();
    seen.notAtomic = await contrast(page, 'produce-warning-not_atomic');
    await table(page);
    seen.header = await contrast(page, 'produce-preview-header');
    await page.getByTestId('produce-back').click();
    await show(page, 1);
    await page.getByTestId('produce-remove').click();
    await fill(page, 0, 'value', '');
    await bySubject(page, 'jsonschema', 'clickstream-value');
    await line(page, 'page').fill('/x');
    seen.refused = await contrast(page, 'produce-cause-session');
    await page.screenshot({ path: 'test-results/produce-batch/dark-preview.png' });
    for (const [what, ratio] of Object.entries(seen)) expect(ratio, `${what}: ${ratio.toFixed(2)}`).toBeGreaterThanOrEqual(4.5);
  });

  test('in the dark the partial write and the masks of the approver keep the same ratio', async ({ page }) => {
    await page.emulateMedia({ colorScheme: 'dark' });
    await writeFour(page);
    await expect(page.getByTestId('produce-partial')).toBeVisible();
    const seen: Record<string, number> = {
      warning: await contrast(page, 'produce-partial'),
      count: await contrast(page, 'produce-top-verdict'),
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
    await expect(page.getByTestId('approval-now').getByTestId('produce-content-masked-0')).toBeVisible();
    seen.masked = await contrast(page, 'produce-content-masked-0');
    seen.value = await contrast(page, 'produce-content-value-0');
    await page.screenshot({ path: 'test-results/produce-batch/dark-approver.png' });
    for (const [what, ratio] of Object.entries(seen)) expect(ratio, `${what}: ${ratio.toFixed(2)}`).toBeGreaterThanOrEqual(4.5);
  });
});
