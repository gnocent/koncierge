import { test, expect, type Locator, type Page } from '@playwright/test';
import { act, actionCall as post, login } from './helpers';
import { msgSide, topicAct } from './donnees-helpers';
import { showColumns, view } from './frame-helpers';
import { openRemoval } from './conso-helpers';

// Everything here writes, on `atelier`, the one cluster of the server open to
// actions: the other specs read `banc` and `demo`, which stay closed. Topics and
// groups are made for each test, under names used once.
const base = '/c/atelier';
const url = '/api/v1/clusters/atelier';
const stamp = Date.now().toString(36);
let serial = 0;
const unique = (prefix: string) => `${prefix}-${stamp}-${serial++}`;

// What says that a page has come, whichever it is.
// The page has read what it shows: the group opens on its flow (v28 lot 5), the messages of a topic list its readers.
const loaded = 'main table, main [data-testid="log-strip"], main [data-testid="group-positions"], main [data-testid="config-list"], main [data-testid="topic-settings"], main [data-testid="topic-live"], main [data-testid="group-flow-view"], main [data-testid="group-lag-top"], main [data-testid="log-groups"]';

// Since v34 every action button wears .act, the read-only ones too: a link to another screen (data-go), the menu « Autres actions ▾ », Photo and Exporter are not gestures.
// What acts on the cluster: an annotation is written in Koncierge (its locked button says to a reader why), the reading of the keys writes nothing.
const gestures = 'main .act:not([data-go]):not(.more):not(.cam):not(.xbtn):not([data-testid="object-annotate"]):not([data-testid="object-annotate-locked"]):not([data-testid="keys-run"])';
// What a reader may see: the locked button only, an annotation offered to them would be a defect.
const readerGestures = 'main .act:not([data-go]):not(.more):not(.cam):not(.xbtn):not([data-testid="object-annotate-locked"]):not([data-testid="keys-run"])';

const panel = (page: Page) => page.getByTestId('action-panel');
const preview = (page: Page) => page.getByTestId('action-preview');
const confirm = (page: Page) => page.getByTestId('action-confirm');
const done = (page: Page) => page.getByTestId('action-done');

test.beforeEach(async ({ page }) => {
  await login(page);
});

/** A topic of its own. */
async function newTopic(page: Page, partitions = 3, config?: Record<string, string>) {
  const topic = unique('topic');
  await act(page, { kind: 'topic.create', topic, partitions, replication: 3, config });
  return topic;
}

/** A group of its own without members, standing where `analytics` stopped: 167 on the 6 partitions of orders, out of 500. */
async function newGroup(page: Page) {
  const group = unique('groupe');
  await act(page, { kind: 'offsets.align', group, source: 'analytics' });
  return group;
}

const topicSize = async (page: Page, name: string) => {
  const r = await page.request.get(`${url}/topics/${name}`);
  return r.ok() ? (await r.json()).summary.partitions : 0;
};

const offsetsOf = async (page: Page, group: string) => {
  const r = await page.request.get(`${url}/groups/${group}`);
  return ((await r.json()).positions ?? []).map((p: { commit: number }) => p.commit);
};

/** The entries of the journal of a target in its table, the latest first. */
async function journal(page: Page, target: string) {
  await page.goto(`${base}/journal`);
  await view(page, 'audit-view-table');
  await expect(page.getByTestId('audit-table')).toBeVisible();
  return page.locator(`[data-testid="journal-entry"][data-target="${target}"]`);
}

/** What a line of the journal tells: a click on it opens it in the column. */
async function firstTold(page: Page, row: Locator) {
  await row.locator('td').first().click();
  return page.getByTestId('object-detail');
}

test('a topic is created from the list: preview, nothing written, then there and in the journal', async ({ page }) => {
  const topic = unique('cree');
  await page.goto(`${base}/org?tab=topics`);
  await topicAct(page, 'topic-create-action');
  await expect(panel(page)).toContainText('Atelier');
  await expect(page.getByTestId('action-preview-button')).toBeDisabled();
  await page.getByTestId('create-name').fill(topic);
  // Four partitions are not a notch: typed behind the slider. The factor is a block.
  await page.getByTestId('create-partitions-exact-open').click();
  await page.getByTestId('create-partitions-exact').fill('4');
  await page.getByTestId('create-replication-2').click();
  await page.getByTestId('create-config').fill('retention.ms=7200000');
  await page.getByTestId('action-preview-button').click();

  await expect(preview(page)).toContainText('rien n’est encore écrit');
  await expect(page.getByTestId('plan-create')).toContainText('retention.ms');
  await expect(page.getByTestId('action-warning-low_replication')).toContainText('Facteur de réplication de 2');
  expect(await topicSize(page, topic)).toBe(0);

  await confirm(page).click();
  await expect(done(page)).toContainText(`Topic ${topic} créé`);
  await expect(panel(page)).toHaveCount(0);
  expect(await topicSize(page, topic)).toBe(4);
  await done(page).getByRole('link').click();
  await expect(page).toHaveURL(new RegExp(`/t/${topic}`));

  const entry = await journal(page, topic);
  await expect(entry.first()).toHaveAttribute('data-action', 'action.topic.create');
  await expect(entry.first()).toContainText('Création de topic');
  await expect(await firstTold(page, entry.first())).toContainText('admin');
});

test('what the cluster accepts without writing is said after the click, not at the arrival; the policy is not judged on an addition', async ({ page }) => {
  const topic = await newTopic(page);
  await page.goto(`${base}/t/${topic}?tab=placement`);
  await topicAct(page, 'topic-partitions-action');
  await expect(page.getByTestId('plan-validated')).toHaveCount(0);
  await page.getByTestId('action-total-mark-5').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-validated-what')).toHaveAttribute('data-what', 'partitions');
  await expect(page.getByTestId('plan-validated-what')).toContainText('la politique de création du cluster n’est pas jugée à l’ajout');
  // The bubble is the one of a request accepted without writing, not the one of a move.
  const help = page.getByTestId('plan-validated').locator('.info');
  await expect(help).toHaveAttribute('aria-label', /pas une promesse/);
  await expect(help).not.toHaveAttribute('aria-label', /déplacement/);
  expect(await topicSize(page, topic)).toBe(3);
});

// What the cluster accepts without writing is said after a click, not at the arrival: a plan of the assistant opens with its preview, which is asked
// with no_try and says nothing of the kind; the first click asks again without it.
test('arriving by a plan of the assistant, the preview tries nothing (no_try), the click does', async ({ page }) => {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const made = await page.request.post('/api/v1/me/tokens', { data: { name: `no-try ${Date.now()}` }, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
  const bearer = (await made.json()).token;
  const group = await newGroup(page);
  const r = await page.request.post('/mcp', {
    data: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name: 'plan_offsets_reset', arguments: { cluster: 'atelier', group, to: 'earliest' } } },
    headers: { Authorization: `Bearer ${bearer}` },
  });
  const link = new URL(JSON.parse((await r.json()).result.content[0].text).link);
  const asked: Record<string, unknown>[] = [];
  page.on('request', (q) => {
    if (q.method() === 'POST' && q.url().endsWith('/clusters/atelier/actions/plan')) asked.push(q.postDataJSON());
  });
  await page.goto(link.pathname + link.search);
  await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'offsets.reset');
  expect(asked.length).toBeGreaterThan(0);
  expect(asked.every((b) => b.no_try === true)).toBe(true);
  await expect(page.getByTestId('plan-validated')).toHaveCount(0);
  await page.getByTestId('action-preview-button').click();
  await expect.poll(() => asked.length).toBeGreaterThan(1);
  await expect.poll(() => asked.at(-1)?.no_try).toBeUndefined();
});

test('a creation that the policy of the cluster refuses is blocked with its sentence, nothing is written', async ({ page }) => {
  await page.goto(`${base}/org?tab=topics`);
  await topicAct(page, 'topic-create-action');
  await page.getByTestId('create-name').fill('politique.essai');
  await expect(page.getByTestId('plan-validated')).toHaveCount(0);
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-blocker-cluster_would_refuse')).toContainText('Le cluster refuserait cette création');
  await expect(confirm(page)).toBeDisabled();
  expect(await topicSize(page, 'politique.essai')).toBe(0);
});

test('a topic that exists is blocked, a factor past the guardrail warns, the button stays off', async ({ page }) => {
  await page.goto(`${base}/org?tab=topics`);
  await topicAct(page, 'topic-create-action');
  await page.getByTestId('create-name').fill('orders');
  // The factors are blocks, as many as the brokers allow up to six: none goes past them.
  await expect(page.getByTestId('create-replication-7')).toHaveCount(0);
  await page.getByTestId('create-replication-6').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-blocker-topic_exists')).toContainText('existe déjà');
  await expect(page.getByTestId('action-warning-guard_replication')).toContainText('garde-fou');
  await expect(confirm(page)).toBeDisabled();
  // A form that changes takes the preview away.
  await page.getByTestId('create-replication-3').click();
  await expect(preview(page)).toHaveCount(0);
});

test('partitions are added: only upwards, the view follows at once', async ({ page }) => {
  const topic = await newTopic(page);
  await page.goto(`${base}/t/${topic}`);
  await topicAct(page, 'topic-partitions-action');

  // Fewer is greyed on the slider, and refused when typed: Kafka only adds.
  await expect(page.getByTestId('action-total-mark-2')).toHaveClass(/off/);
  await page.getByTestId('action-total-exact-open').click();
  await page.getByTestId('action-total-exact').fill('2');
  await expect(page.getByTestId('action-total-why')).toContainText('plus de 3');
  await expect(page.getByTestId('action-preview-button')).toBeDisabled();

  await page.getByTestId('action-total-mark-5').click();
  await expect(page.getByTestId('action-total-exact')).toHaveValue('5');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-partitions')).toHaveText(/3\s*→\s*5/);
  await expect(page.getByTestId('action-warning-keys_move')).toContainText('déplace les clés');
  expect(await topicSize(page, topic)).toBe(3);

  await confirm(page).click();
  await expect(done(page)).toContainText(`Partitions de ${topic} ajoutées`);
  // Without waiting for the next poll, ten seconds away.
  await expect(page.getByTestId('topic-live')).toContainText('5 partitions', { timeout: 4000 });

  const entry = await journal(page, topic);
  await expect(entry.first()).toHaveAttribute('data-action', 'action.topic.partitions');
  await expect((await firstTold(page, entry.first())).getByTestId('plan-partitions')).toHaveText(/3\s*→\s*5/);
});

test('the configuration changes from its tab, and a setting goes back to its default', async ({ page }) => {
  const topic = await newTopic(page, 3, { 'retention.ms': '86400000' });
  await page.goto(`${base}/t/${topic}?tab=config&form=table&lu=setting:retention.ms`);
  await page.getByTestId('config-pen-retention.ms').click();
  await expect(page.getByTestId('config-value-0')).toHaveValue('86400000');
  await page.getByTestId('config-value-0').fill('3600000');
  await page.getByTestId('action-preview-button').click();

  const line = page.getByTestId('plan-config-retention.ms');
  await expect(line).toContainText('86400000');
  await expect(line).toContainText('3600000');
  await expect(page.getByTestId('action-warning-retention_shorter')).toContainText('retention.ms');
  await expect(page.getByTestId('config-detail-retention.ms')).toContainText('86400000');

  await confirm(page).click();
  await expect(done(page)).toContainText(`Configuration de ${topic} modifiée`);
  await expect(page.getByTestId('config-detail-retention.ms')).toContainText('3600000', { timeout: 4000 });

  await page.getByTestId('config-pen-retention.ms').click();
  await page.getByTestId('config-remove-0').check();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-config-retention.ms')).toContainText('défaut');
  await confirm(page).click();
  await expect(done(page)).toBeVisible();
  await expect(page.getByTestId('config-origin-retention.ms')).not.toHaveText('ce topic');

  const entry = await journal(page, topic);
  await expect(entry.first()).toContainText('Changement de configuration');
  await expect((await firstTold(page, entry.nth(1))).getByTestId('plan-config-retention.ms')).toContainText('3600000');
});

test('nothing to change is said, not attempted', async ({ page }) => {
  const topic = await newTopic(page, 3, { 'retention.ms': '86400000' });
  await page.goto(`${base}/t/${topic}?tab=config&form=table&lu=setting:retention.ms`);
  await page.getByTestId('config-pen-retention.ms').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-blocker-no_change')).toContainText('Rien à changer');
  await expect(confirm(page)).toBeDisabled();
});

test('a topic is deleted by typing its name again, the cluster in view', async ({ page }) => {
  const topic = await newTopic(page);
  await page.goto(`${base}/t/${topic}?tab=placement`);
  await topicAct(page, 'topic-delete-action');
  await expect(page.getByTestId('plan-delete')).toContainText('personne');
  await expect(page.getByTestId('action-cluster')).toHaveText('Atelier');

  // The wrong name leaves the button off.
  await expect(confirm(page)).toBeDisabled();
  await page.getByTestId('action-typed').fill(`${topic}-x`);
  await expect(confirm(page)).toBeDisabled();
  // "Copy the name" and the said gap are for the deletion of a group (v30): this one asks for the name as it always did.
  await expect(page.getByTestId('action-copy-name')).toHaveCount(0);
  await expect(page.getByTestId('action-retype-gap')).toHaveCount(0);
  await page.getByTestId('action-typed').fill(topic.toUpperCase());
  await expect(confirm(page)).toBeDisabled();
  expect(await topicSize(page, topic)).toBe(3);

  // And the API refuses it as well.
  const plan = await (await post(page, 'plan', { kind: 'topic.delete', topic })).json();
  const refused = await post(page, 'execute', { kind: 'topic.delete', topic, fingerprint: plan.fingerprint, confirm: 'wrong' });
  expect(refused.status()).toBe(400);
  expect((await refused.json()).code).toBe('confirm_mismatch');
  expect(await topicSize(page, topic)).toBe(3);

  await page.getByTestId('action-typed').fill(topic);
  await confirm(page).click();
  await expect(page).toHaveURL(/\/org\?tab=topics/);
  await expect(done(page)).toContainText(`Topic ${topic} supprimé`);
  expect(await topicSize(page, topic)).toBe(0);

  const entry = await journal(page, topic);
  await expect(entry.first()).toHaveAttribute('data-action', 'action.topic.delete');
  await expect((await firstTold(page, entry.first())).getByTestId('plan-delete')).toContainText('3');
});

test('the readers of a topic are said before it is deleted', async ({ page }) => {
  await page.goto(`${base}/t/orders?tab=placement`);
  await topicAct(page, 'topic-delete-action');
  await expect(page.getByTestId('action-warning-topic_has_readers')).toContainText('analytics');
  await expect(page.getByTestId('plan-delete')).toContainText('billing');
  await page.getByTestId('action-cancel').click();
  await expect(panel(page)).toHaveCount(0);
  expect(await topicSize(page, 'orders')).toBe(6);
});

test('a message is produced from the tab of the messages, the journal keeps no content', async ({ page }) => {
  const topic = await newTopic(page, 1);
  const secret = `contenu-${unique('secret')}`;
  await page.addInitScript(() => {
    const copied: string[] = [];
    (window as unknown as { __copied: string[] }).__copied = copied;
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: async (text: string) => void copied.push(text) }, configurable: true });
  });
  await page.goto(`${base}/t/${topic}?tab=messages`);
  await msgSide(page, 'produce');
  await page.getByTestId('produce-key').fill('cle-1');
  await page.getByTestId('produce-value').fill(secret);
  await page.getByTestId('produce-headers').fill('trace-id=abc');
  await page.getByTestId('action-preview-button').click();

  // The call to copy hides the content; Copy keeps it whole, and a button shows it.
  await page.getByTestId('action-api-toggle').click();
  await expect(page.getByTestId('action-api-body')).toContainText('masqué');
  await expect(page.getByTestId('action-api-body')).not.toContainText(secret);
  await expect(page.getByTestId('action-api-body')).not.toContainText('cle-1');
  await page.getByTestId('action-api-copy').click();
  expect((await page.evaluate(() => (window as unknown as { __copied: string[] }).__copied))[0]).toContain(secret);
  await page.getByTestId('action-api-reveal').click();
  await expect(page.getByTestId('action-api-body')).toContainText(secret);
  // « Continuer » then « Retour à l'aperçu »: the content is hidden again, showing it is asked for each time.
  await page.getByTestId('produce-continue').click();
  await page.getByTestId('produce-back').click();
  await expect(page.getByTestId('action-api-body')).toContainText('masqué');
  await expect(page.getByTestId('action-api-body')).not.toContainText(secret);
  await page.getByTestId('action-api-toggle').click();

  // The preview draws boxes; its table says the key, the bytes and the digest of each message, never the content.
  await page.getByTestId('produce-table-toggle').click();
  const plan = page.getByTestId('produce-preview-table');
  await expect(plan).toContainText('cle-1');
  const sent = page.getByTestId('produce-preview-bytes-0');
  await expect(sent).toHaveAttribute('title', new RegExp(`${secret.length} o`));
  await expect(sent).toHaveAttribute('title', /[0-9a-f]{64}/);
  await expect(plan).not.toContainText(secret);
  const end = async () => (await (await page.request.get(`${url}/topics/${topic}/log`)).json()).partitions[0].end;
  const before = await end();

  await page.getByTestId('produce-continue').click();
  await confirm(page).click();
  await expect(page.getByTestId('produce-written')).toContainText('message écrit');
  expect(await end()).toBe(before + 1);
  await page.getByTestId('produce-result-row-0').getByRole('link').click();
  await expect(page.getByTestId(`message-row-0-${before}`)).toContainText(secret);

  const entry = await journal(page, topic);
  await expect(entry.first()).toHaveAttribute('data-action', 'action.message.produce');
  const shown = (await firstTold(page, entry.first())).getByTestId('produce-preview-table');
  await expect(shown).toContainText('cle-1');
  await expect(shown.getByTestId('produce-preview-bytes-0')).toHaveAttribute('title', /[0-9a-f]{64}/);
  await expect(page.locator('main')).not.toContainText(secret);
  const raw = await (await page.request.get('/api/v1/audit?cluster=atelier&limit=5')).text();
  expect(raw).not.toContain(secret);
});

test('a reset shows the marker move on the strip, partition by partition, then it is restored', async ({ page }) => {
  const group = await newGroup(page);
  await page.goto(`${base}/g/${group}?view=messages`);
  await page.getByTestId('group-action-reset').click();
  await page.getByTestId('offsets-to-latest').click();
  await page.getByTestId('action-preview-button').click();

  // Where it stands, where it goes, on the strip of the log.
  await expect(page.getByTestId('move-summary')).toContainText('6 partitions');
  await expect(page.getByTestId('move-summary')).toContainText('1 998 messages sautés');
  await expect(page.getByTestId('log-strip')).toBeVisible();
  for (let p = 0; p < 6; p++) {
    await expect(page.getByTestId(`move-old-${p}`)).toHaveAttribute('data-offset', '167');
    await expect(page.getByTestId(`move-new-${p}`)).toHaveAttribute('data-offset', '500');
    await expect(page.getByTestId(`move-figures-${p}`)).toHaveText('167 → 500');
  }
  const box = async (id: string) => (await page.getByTestId(id).boundingBox())?.x ?? 0;
  await expect.poll(async () => (await box('move-new-0')) - (await box('move-old-0'))).toBeGreaterThan(300);
  expect(await offsetsOf(page, group)).toEqual(Array(6).fill(167));

  await confirm(page).click();
  await expect(done(page)).toContainText(`Offsets de ${group} déplacés`);
  await expect.poll(() => offsetsOf(page, group)).toEqual(Array(6).fill(500));
  // The tab of the lag tells it at the next reading: nothing is left to read.
  await expect(page.getByRole('navigation', { name: 'Indicateurs' })).toContainText('0 messages non lus', { timeout: 4000 });

  // Back through the journal, with its own preview.
  await done(page).getByRole('link').click();
  await expect(page).toHaveURL(/\/journal/);
  await view(page, 'audit-view-table');
  const entry = page.locator(`[data-testid="journal-entry"][data-target="${group}"]`).first();
  await expect(entry).toHaveAttribute('data-action', 'action.offsets.reset');
  await expect((await firstTold(page, entry)).getByTestId('plan-changes')).toContainText('167 → 500');
  // A restoration is written against the entry it puts back (`journal:<id>`), not against the group.
  const restoredTarget = `journal:${await entry.getAttribute('data-id')}`;
  await entry.getByRole('button', { name: 'Restaurer' }).click();

  await expect(page.getByTestId('move-summary')).toContainText('1 998 messages relus');
  await expect(page.getByTestId('move-old-0')).toHaveAttribute('data-offset', '500');
  await expect(page.getByTestId('move-new-0')).toHaveAttribute('data-offset', '167');
  expect(await offsetsOf(page, group)).toEqual(Array(6).fill(500));

  await confirm(page).click();
  await expect(done(page)).toContainText('Offsets restaurés');
  await expect.poll(() => offsetsOf(page, group)).toEqual(Array(6).fill(167));
  await expect(page.locator(`[data-testid="journal-entry"][data-target="${restoredTarget}"]`).first()).toHaveAttribute('data-action', 'action.offsets.restore');
});

test('a reset to one partition, to an offset, leaves the others alone', async ({ page }) => {
  const group = await newGroup(page);
  await page.goto(`${base}/g/${group}?view=messages`);
  await page.getByTestId('group-action-reset').click();
  await page.getByTestId('offsets-to-offset').click();
  await page.getByTestId('offsets-offset').fill('300');
  // The partitions of its one topic, in blocks: none picked, nothing to preview.
  await expect(page.getByTestId('offsets-parts-picked')).toHaveText('6 choisies sur 6');
  await page.getByTestId('offsets-parts-none').click();
  await expect(page.getByTestId('action-preview-button')).toBeDisabled();
  await page.getByTestId('offsets-parts-1').click();
  await page.getByTestId('offsets-parts-4').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('move-summary')).toContainText('2 partitions');
  await expect(page.getByTestId('move-new-1')).toHaveAttribute('data-offset', '300');
  await expect(page.getByTestId('move-new-4')).toHaveAttribute('data-offset', '300');
  await expect(page.getByTestId('move-new-0')).toHaveCount(0);
  await confirm(page).click();
  await expect(done(page)).toBeVisible();
  expect(await offsetsOf(page, group)).toEqual([167, 300, 167, 167, 300, 167]);
});

test('a reset to a date goes where the log was at that date', async ({ page }) => {
  const group = await newGroup(page);
  const read = await (await page.request.get(`${url}/topics/orders/messages?partition=0&offset=300&limit=1`)).json();
  const date = new Date(read.items[0].timestamp);
  const local = new Date(date.getTime() - date.getTimezoneOffset() * 60_000).toISOString().slice(0, 16);
  let asked = '';
  page.on('request', (r) => {
    if (r.url().endsWith('/actions/plan')) asked = r.postDataJSON().to;
  });
  await page.goto(`${base}/g/${group}?view=messages`);
  await page.getByTestId('group-action-reset').click();
  await page.getByTestId('offsets-to-date').click();
  await expect(page.getByTestId('action-preview-button')).toBeDisabled();
  await page.getByTestId('offsets-date').fill(local);
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('move-summary')).toContainText('6 partitions');
  expect(asked).toBe(`date:${new Date(local).getTime()}`);
  // To the minute: within sixty messages of offset 300, one a second.
  const offset = Number(await page.getByTestId('move-new-0').getAttribute('data-offset'));
  expect(offset).toBeGreaterThan(235);
  expect(offset).toBeLessThanOrEqual(300);
});

test('the marker does not slide when motion is cut', async ({ page }) => {
  const group = await newGroup(page);
  await page.emulateMedia({ reducedMotion: 'reduce' });
  await page.goto(`${base}/g/${group}?view=messages`);
  await page.getByTestId('group-action-reset').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('move-new-0')).toBeVisible();
  expect(await page.getByTestId('move-new-0').evaluate((e) => getComputedStyle(e).animationName)).toBe('none');
});

test('moving back is refused until it is allowed, in a box that computes the preview again', async ({ page }) => {
  const group = await newGroup(page);
  await act(page, { kind: 'offsets.reset', group, to: 'latest' });
  await page.goto(`${base}/g/${group}?view=messages`);
  await page.getByTestId('group-action-align').click();
  await page.getByTestId('offsets-source').fill('analytics');
  await page.getByTestId('action-preview-button').click();

  await expect(page.getByTestId('action-blocker-offsets_backward')).toContainText('Autoriser le recul');
  await expect(confirm(page)).toBeDisabled();
  await expect(page.getByTestId('move-new-0')).toHaveAttribute('data-offset', '167');

  await page.getByTestId('action-force').check();
  await expect(page.getByTestId('action-warning-offsets_backward')).toContainText('relira');
  await expect(page.getByTestId('action-blocker-offsets_backward')).toHaveCount(0);
  await expect(confirm(page)).toBeEnabled();
  expect(await offsetsOf(page, group)).toEqual(Array(6).fill(500));
  await confirm(page).click();
  await expect(done(page)).toContainText(`Offsets de ${group} alignés`);
  await expect.poll(() => offsetsOf(page, group)).toEqual(Array(6).fill(167));
  const entry = await journal(page, group);
  await expect(entry.first()).toHaveAttribute('data-action', 'action.offsets.align');
});

/** The entries of a target in the table of the journal, the latest first. */
async function secondJournal(page: Page, target: string) {
  await page.goto(`${base}/journal`);
  await view(page, 'audit-view-table');
  await expect(page.getByTestId('audit-table')).toBeVisible();
  return page.locator(`[data-testid="journal-entry"][data-target="${target}"]`);
}

/** Chooses a line of the journal and returns what the column on the right tells of it: its failure, its changes, what was read. */
async function secondSheet(page: Page, row: Locator) {
  await row.locator(':scope > *').first().click();
  await expect(row).toHaveAttribute('aria-selected', 'true');
  return page.getByTestId('audit-sheet-entry');
}

// What says that a page has come: the messages of a topic open on their sentence, or on the refusal of a reader; a group nobody reads opens on its chain.
const secondLoaded = `${loaded}, main [data-testid="messages-say"], main [data-testid="messages-denied"], main [data-testid="group-chain"], main [data-testid="group-members-table"]`;
// « Modifier » of a configuration stays in the header for a reader or a shut cluster, closed, its bubble saying why (0.59): only that closed one is let through.
const shutEdit = ':not([data-testid="config-edit"].closed)';
const secondGestures = `${gestures}${shutEdit}`;
const secondReaderGestures = `${readerGestures}${shutEdit}`;

test('the offsets of a group are deleted by name, and come back from the journal', async ({ page }) => {
  const group = await newGroup(page);
  await page.goto(`${base}/g/${group}?view=messages`);
  await openRemoval(page);
  await page.getByTestId('group-action-delete').click();
  // What changes, and what does not.
  await expect(page.getByTestId('action-help')).toContainText('Efface les positions de ce consumer group');
  await expect(page.getByTestId('action-help')).toContainText('les autres consumer groups ne changent pas');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('move-summary')).toContainText('6 offsets retirés');
  await expect(page.getByTestId('move-figures-0')).toHaveText('167 → aucun');
  await expect(page.getByTestId('move-new-0')).toHaveCount(0);
  await expect(page.getByTestId('action-cluster')).toHaveText('Atelier');
  await page.getByTestId('action-typed').fill('autre-nom');
  await expect(confirm(page)).toBeDisabled();
  await expect(page.getByTestId('action-copy-name')).toHaveCount(0);
  expect(await offsetsOf(page, group)).toEqual(Array(6).fill(167));
  await page.getByTestId('action-typed').fill(group);
  await confirm(page).click();
  await expect(done(page)).toContainText(`Offsets de ${group} supprimés`);
  await expect.poll(() => offsetsOf(page, group)).toEqual([]);

  const entry = await secondJournal(page, group);
  await expect(entry.first()).toHaveAttribute('data-action', 'action.offsets.delete');
  await entry.first().getByRole('button', { name: 'Restaurer' }).click();
  await expect(page.getByTestId('move-figures-0')).toHaveText('aucun → 167');
  await confirm(page).click();
  await expect.poll(() => offsetsOf(page, group)).toEqual(Array(6).fill(167));
});

test('cleaning a topic keeps the group chosen and removes the others', async ({ page }) => {
  const topic = await newTopic(page);
  const [kept, other] = [unique('garde'), unique('retire')];
  await act(page, { kind: 'offsets.reset', group: kept, to: 'earliest', topics: [topic], only: [0, 1, 2], force: true });
  await act(page, { kind: 'offsets.reset', group: other, to: 'earliest', topics: [topic], only: [0, 1, 2], force: true });
  await expect.poll(async () => (await page.request.get(`${url}/groups/${other}`)).status()).toBe(200);

  await page.goto(`${base}/g/${kept}?view=messages`);
  await openRemoval(page);
  await page.getByTestId('group-action-clean').click();
  // The title says what is kept, not that topics go; the help says what does not change.
  await expect(page.getByTestId('action-panel').locator('h2')).toHaveText(`Ne garder qu’un consumer group lecteur par topic (${kept})`);
  await expect(page.getByTestId('action-help')).toContainText('ne garde qu’un consumer group lecteur par topic');
  await expect(page.getByTestId('action-help')).toContainText('aucun topic n’est supprimé');
  await page.getByTestId('action-preview-button').click();
  // The groups that lose their positions are named.
  await expect(page.getByTestId('plan-clean-groups')).toContainText(other);
  await expect(page.getByTestId('plan-clean-groups')).not.toContainText(kept);
  await expect(page.getByTestId(`move-block-${other}-${topic}`)).toBeVisible();
  await expect(page.getByTestId(`move-block-${kept}-${topic}`)).toHaveCount(0);
  await expect(page.getByTestId('move-summary')).toContainText('3 offsets retirés');
  expect(await offsetsOf(page, other)).toHaveLength(3);
  await page.getByTestId('action-typed').fill(topic);
  await confirm(page).click();
  await expect(done(page)).toContainText(topic);
  await expect.poll(() => offsetsOf(page, kept)).toHaveLength(3);
  await expect.poll(async () => (await page.request.get(`${url}/groups/${other}`)).ok() && (await offsetsOf(page, other)).length).toBeFalsy();
  const entry = await secondJournal(page, topic);
  await expect(entry.first()).toHaveAttribute('data-action', 'action.offsets.clean');
  await expect(entry.first()).toContainText('Nettoyage d’offsets');
});

test('an active group is explained in the preview, and refused by the API', async ({ page }) => {
  await page.goto(`${base}/g/billing?view=messages`);
  const before = await offsetsOf(page, 'billing');
  await page.getByTestId('group-action-reset').click();
  await page.getByTestId('offsets-to-earliest').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-blocker-group_active')).toContainText('billing');
  await expect(page.getByTestId('action-blocker-group_active')).toContainText('arrêtez ses consommateurs');
  // Allowing to move back would open nothing here.
  await expect(page.getByTestId('action-blocker-offsets_backward')).toBeVisible();
  await expect(page.getByTestId('action-force')).toHaveCount(0);
  await expect(confirm(page)).toBeDisabled();
  await expect(page.getByTestId('action-hint')).toContainText('Bloqué');

  const body = { kind: 'offsets.reset', group: 'billing', to: 'earliest', force: true };
  const plan = await (await post(page, 'plan', body)).json();
  const refused = await post(page, 'execute', { ...body, fingerprint: plan.fingerprint });
  expect(refused.status()).toBe(409);
  expect((await refused.json()).code).toBe('plan_blocked');
  expect((await offsetsOf(page, 'billing')).length).toBe(before.length);
});

test('a cluster that moved after the preview is said, and the preview is computed again', async ({ page }) => {
  const group = await newGroup(page);
  await page.goto(`${base}/g/${group}?view=messages`);
  await page.getByTestId('group-action-reset').click();
  await page.getByTestId('offsets-to-latest').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('move-old-0')).toHaveAttribute('data-offset', '167');

  // Someone else moves the group meanwhile.
  await act(page, { kind: 'offsets.reset', group, to: '200', force: true });
  await confirm(page).click();
  await expect(page.getByTestId('action-stale')).toContainText('Le cluster a bougé');
  await expect(page.getByTestId('move-old-0')).toHaveAttribute('data-offset', '200');
  await expect(done(page)).toHaveCount(0);
  expect(await offsetsOf(page, group)).toEqual(Array(6).fill(200));

  await confirm(page).click();
  await expect(done(page)).toBeVisible();
  await expect.poll(() => offsetsOf(page, group)).toEqual(Array(6).fill(500));
});

test('a failure of the cluster is said, and stands out in the journal', async ({ page }) => {
  const topic = await newTopic(page);
  await page.goto(`${base}/t/${topic}?tab=config&form=table&lu=setting:retention.ms`);
  await page.getByTestId('config-edit').click();
  await page.getByTestId('config-key-0').fill('min.insync.replicas');
  await page.getByTestId('config-value-0').fill('abc');
  await page.getByTestId('action-preview-button').click();
  await confirm(page).click();
  await expect(page.getByTestId('action-error')).toContainText('Kafka a refusé');
  await expect(done(page)).toHaveCount(0);

  const entry = await secondJournal(page, topic);
  await expect(entry.first()).toHaveAttribute('data-action', 'action.failed.topic.config');
  const sheet = await secondSheet(page, entry.first());
  await expect(sheet.getByTestId('journal-failed')).toHaveText('Échec');
  await expect(sheet.getByTestId('journal-error')).toContainText('abc');
  await expect(entry.first().getByRole('button', { name: 'Restaurer' })).toHaveCount(0);
  await expect(page.getByTestId('audit-picked-restore')).toHaveCount(0);
});

test('the journal goes back by pages, restores what can be, the failed offsets too', async ({ page }) => {
  const entries = (from: number, n: number) => Array.from({ length: n }, (_, i) => ({ id: from - i, ts: Date.now() - i * 1000, actor: 'admin', action: 'action.topic.create', target: `atelier/t-${from - i}`, details: { after: { partitions: 1, replication: 3 } } }));
  const asked: URL[] = [];
  await page.route('**/api/v1/audit*', (route) => {
    const u = new URL(route.request().url());
    asked.push(u);
    if (u.searchParams.get('before')) return route.fulfill({ json: [{ id: 100, ts: Date.now(), actor: 'nora', action: 'messages.read', target: 'atelier/orders/2', details: { from: 10, next: 60, read: 50, scanned: 50, key: '', value: 'paid' } }] });
    const failed = { id: 1000, ts: Date.now(), actor: 'admin', action: 'action.failed.offsets.align', target: 'atelier/g', details: { changes: [{ group: 'g', topic: 'orders', partition: 0, old: 5, new: 9 }], error: 'boom' } };
    const changes = Array.from({ length: 8 }, (_, partition) => ({ group: 'g', topic: 'orders', partition, old: 1, new: 2 }));
    const reset = { id: 999, ts: Date.now(), actor: 'admin', action: 'action.offsets.reset', target: 'atelier/g', details: { changes } };
    const empty = { id: 998, ts: Date.now(), actor: 'admin', action: 'action.offsets.reset', target: 'atelier/h', details: {} };
    return route.fulfill({ json: [failed, reset, empty, ...entries(997, 47)] });
  });
  await page.goto(`${base}/journal`);
  await view(page, 'audit-view-table');
  await expect(page.getByTestId('journal-entry')).toHaveCount(50);
  expect(asked[0].searchParams.get('cluster')).toBe('atelier');

  await expect(page.getByTestId('journal-restore-1000')).toBeVisible();
  await expect(page.getByTestId('journal-restore-999')).toBeVisible();
  await expect(page.getByTestId('journal-restore-998')).toHaveCount(0);
  const line = (id: number) => page.locator(`[data-testid="journal-entry"][data-id="${id}"]`);
  await expect((await secondSheet(page, line(1000))).getByTestId('journal-failed')).toBeVisible();
  await expect((await secondSheet(page, line(999))).getByTestId('plan-changes-more')).toHaveText('Et 2 autres partitions.');

  await page.getByTestId('journal-more').click();
  await expect(page.getByTestId('journal-entry')).toHaveCount(51);
  expect(asked[asked.length - 1].searchParams.get('before')).toBe('951');
  await showColumns(page, 'audit-table', 'actor');
  await expect(line(100)).toContainText('nora');
  await expect(line(100)).toContainText('Lecture de messages');
  const read = await secondSheet(page, line(100));
  await expect(read).toContainText('50 messages, offsets 10 à 60');
  await expect(page.getByTestId('journal-more')).toHaveCount(0);
});

test('many partitions: the strip keeps those that move the most, the figures count them all', async ({ page }) => {
  const partitions = Array.from({ length: 300 }, (_, i) => ({ partition: i, start: 0, end: 1000, groups: [] }));
  const changes = partitions.map((p) => ({ group: 'g', topic: 'orders', partition: p.partition, old: 100, new: 100 + p.partition }));
  await page.route('**/actions/plan', (route) => route.fulfill({ json: { kind: 'offsets.reset', target: 'g', destructive: false, reversible: true, blockers: [], warnings: [], changes, fingerprint: 'f' } }));
  await page.route('**/topics/orders/log*', (route) => route.fulfill({ json: { at: 1, live: true, enabled: true, readable: true, groups_total: 0, partitions } }));
  await page.goto(`${base}/g/analytics?view=messages`);
  await page.getByTestId('group-action-reset').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('move-summary')).toContainText('300 partitions');
  await expect(page.getByTestId('move-summary')).toContainText('44 850 messages sautés');
  await expect(page.locator('[data-testid^="move-new-"]')).toHaveCount(48);
  await expect(page.getByTestId('move-new-299')).toBeVisible();
  await expect(page.getByTestId('move-new-1')).toHaveCount(0);
  await expect(page.getByTestId('move-rest')).toContainText('252 autres partitions');
});

test('a code the interface does not know shows its detail, and breaks nothing', async ({ page }) => {
  await page.route('**/actions/plan', (route) => route.fulfill({ json: { kind: 'topic.delete', target: 'orders', destructive: false, reversible: false, blockers: [{ code: 'tomorrow', detail: 'a raw detail' }], warnings: [{ code: 'later' }], fingerprint: 'f' } }));
  await page.goto(`${base}/t/orders`);
  await topicAct(page, 'topic-delete-action');
  await expect(page.getByTestId('action-blocker-tomorrow')).toHaveText('a raw detail');
  await expect(page.getByTestId('action-warning-later')).toHaveText('later');
  await expect(confirm(page)).toBeDisabled();
});

test('a 403 of the API is said in words', async ({ page }) => {
  await page.route('**/actions/plan', (route) => route.fulfill({ status: 403, json: { code: 'forbidden', error: 'operator role required' } }));
  await page.goto(`${base}/t/orders`);
  await topicAct(page, 'topic-delete-action');
  await expect(page.getByTestId('action-error')).toHaveText('Votre rôle ne permet pas cette action : elle est réservée aux opérateurs.');
  await expect(preview(page)).toHaveCount(0);

  await page.unroute('**/actions/plan');
  await page.route('**/actions/plan', (route) => route.fulfill({ status: 403, json: { code: 'actions_disabled', error: 'this cluster is read-only' } }));
  await page.goto(`${base}/t/orders`);
  await topicAct(page, 'topic-delete-action');
  await expect(page.getByTestId('action-error')).toContainText('lecture seule');
});

test('at a past date nothing is offered: actions apply to the present', async ({ page }) => {
  const at = (await (await page.request.get(`${url}/summary`)).json()).at;
  await page.goto(`${base}/t/orders?at=${at}`);
  await expect(page.getByTestId('actions-past')).toBeVisible();
  // The topic keeps its gestures in place (v34, b18), every one closed with the reason in a bubble.
  await expect(page.locator('main .act:not([data-go]):not(.more):not(.cam):not(.xbtn):not(.closed)')).toHaveCount(0);
  await page.goto(`${base}/g/analytics?at=${at}&view=messages`);
  await expect(page.getByTestId('actions-past')).toBeVisible();
  await expect(page.locator('main .act:not([data-go]):not(.more):not(.cam):not(.xbtn)')).toHaveCount(0);
});

test('a closed cluster says so, offers nothing, and the API refuses', async ({ page }) => {
  // The home screen says it in the column of the cluster chosen (0.59).
  await page.goto('/?cluster=banc');
  await expect(page.getByTestId('fleet-detail-access-banc')).toContainText('lecture seule');
  await page.goto('/?cluster=atelier');
  await expect(page.getByTestId('fleet-detail-atelier')).toBeVisible();
  await expect(page.getByTestId('fleet-detail-access-atelier')).toHaveCount(0);

  for (const path of ['/c/banc/t/orders', '/c/banc/t/orders?tab=messages', '/c/banc/t/orders?tab=config', '/c/banc/g/analytics?view=messages', '/c/banc/org?tab=topics&as=table']) {
    await page.goto(path);
    await expect(page.getByTestId('cluster-readonly')).toHaveText(/Lecture seule/);
    await expect(page.locator(secondLoaded).first()).toBeVisible();
    await expect(page.locator(secondGestures)).toHaveCount(0);
  }

  for (const path of ['plan', 'execute']) {
    const r = await post(page, path, { kind: 'topic.delete', topic: 'orders', fingerprint: 'x', confirm: 'orders' }, 'banc');
    expect(r.status()).toBe(403);
    expect((await r.json()).code).toBe('actions_disabled');
  }

  await page.goto('/c/atelier/t/orders?tab=placement');
  await expect(page.locator(gestures).first()).toBeVisible();
  await expect(page.getByTestId('cluster-readonly')).toHaveCount(0);
});

test('a reader has no button and no journal, the API answers 403', async ({ page }) => {
  await page.locator('header details.user summary').click();
  await page.getByRole('button', { name: 'Se déconnecter' }).click();
  await login(page, 'lecteur');

  for (const path of [`${base}/t/orders`, `${base}/t/orders?tab=messages`, `${base}/t/orders?tab=config`, `${base}/g/analytics?view=messages`, `${base}/org?tab=topics&as=table`]) {
    await page.goto(path);
    await expect(page.locator(secondLoaded).first()).toBeVisible();
    await expect(page.locator(secondReaderGestures)).toHaveCount(0);
  }

  await page.locator('header details.user summary').click();
  await expect(page.getByTestId('menu-journal')).toHaveCount(0);

  for (const path of ['plan', 'execute']) {
    const r = await post(page, path, { kind: 'topic.delete', topic: 'orders', fingerprint: 'x', confirm: 'orders' });
    expect(r.status()).toBe(403);
    expect((await r.json()).code).toBe('forbidden');
  }
  expect((await page.request.get('/api/v1/audit?cluster=atelier')).status()).toBe(403);

  await page.goto(`${base}/journal`);
  await expect(page.getByTestId('journal-denied')).toHaveText('Le journal est réservé aux opérateurs.');
});

test('the journal is one click away in the menu of an operator', async ({ page }) => {
  await page.locator('header details.user summary').click();
  await page.locator('header details.user').getByRole('link', { name: 'Journal de Atelier' }).click();
  await expect(page).toHaveURL(/\/c\/atelier\/journal$/);
  await page.goto(`${base}/t/orders?tab=placement`);
  await page.locator('header details.user summary').click();
  await page.getByTestId('menu-journal').click();
  await expect(page).toHaveURL(/\/c\/atelier\/journal$/);
  await expect(page.getByRole('heading', { level: 1 })).toContainText('Journal');
});

// --- the equivalent API call, under the preview ------------------------------------

/** The call shown under the preview, opened and read back from the page. */
async function shownCall(page: Page) {
  await expect(page.getByTestId('action-api-request')).toBeHidden();
  await page.getByTestId('action-api-toggle').click();
  await expect(page.getByTestId('action-api-request')).toHaveText(`POST ${url}/actions/execute`);
  return JSON.parse((await page.getByTestId('action-api-body').textContent()) ?? '');
}

/** The next execution that leaves the page, as it was sent. */
const executing = (page: Page) => page.waitForRequest((r) => r.url().endsWith('/actions/execute') && r.method() === 'POST');

test('the call shown under the preview of a reset is the one that leaves at the click', async ({ page }) => {
  const group = await newGroup(page);
  await page.goto(`${base}/g/${group}?view=messages`);
  await page.getByTestId('group-action-reset').click();
  // Nothing to show before a preview.
  await expect(page.getByTestId('action-api')).toHaveCount(0);
  await page.getByTestId('offsets-to-latest').click();
  await page.getByTestId('action-preview-button').click();
  await expect(preview(page)).toBeVisible();

  const call = await shownCall(page);
  expect(call).toMatchObject({ kind: 'offsets.reset', group, to: 'latest' });
  expect(call.fingerprint).toMatch(/^[0-9a-f]{64}$/);
  // Not a destructive action, nothing is submitted for approval: neither of these is in the body.
  expect(call).not.toHaveProperty('confirm');
  expect(call).not.toHaveProperty('reason');
  await expect(page.getByTestId('action-api-note')).toHaveText('C’est ce que ce bouton envoie, avec votre session.');

  const sent = executing(page);
  await confirm(page).click();
  expect((await sent).postDataJSON()).toEqual(call);
  await expect(done(page)).toBeVisible();
});

test('the call of a destructive action holds the name to type, and still equals the request once it is typed', async ({ page }) => {
  const topic = await newTopic(page);
  await page.goto(`${base}/t/${topic}`);
  await topicAct(page, 'topic-delete-action');
  await expect(preview(page)).toBeVisible();

  // What the server expects, before it is typed.
  const before = await shownCall(page);
  expect(before).toMatchObject({ kind: 'topic.delete', topic, confirm: topic });
  await expect(confirm(page)).toBeDisabled();

  await page.getByTestId('action-typed').fill(topic);
  await expect(confirm(page)).toBeEnabled();
  expect(JSON.parse((await page.getByTestId('action-api-body').textContent()) ?? '')).toEqual(before);

  const sent = executing(page);
  await confirm(page).click();
  expect((await sent).postDataJSON()).toEqual(before);
  await expect(done(page)).toContainText(`Topic ${topic} supprimé`);
});

test('the password typed for a SCRAM account is in the request and nowhere in the call shown, nor in what is copied', async ({ page }) => {
  // The clipboard is simulated: what the page asks to copy is kept.
  await page.addInitScript(() => {
    const copied: string[] = [];
    (window as unknown as { __copied: string[] }).__copied = copied;
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: async (text: string) => void copied.push(text) }, configurable: true });
  });
  const user = unique('api-scram');
  const secret = `S3cret-${unique('pw')}`;
  await page.goto(`${base}/security?tab=users`);
  await view(page, 'security-view-table');
  await page.getByTestId('user-new').click();
  await page.getByTestId('scram-user').fill(user);
  await page.getByTestId('scram-password-how-typed').click();
  await page.getByTestId('scram-password').fill(secret);
  await page.getByTestId('action-preview-button').click();
  await expect(preview(page)).toBeVisible();

  const call = await shownCall(page);
  expect(call).toMatchObject({ kind: 'scram.upsert', user, password: '<saisi à l’exécution>' });
  // `shownCall` opened the block, which stays open as the preview stays.
  await expect(page.getByTestId('action-api-note')).toContainText('Remplacez le mot de passe avant d’envoyer.');
  await expect(panel(page)).not.toContainText(secret);

  // The password is no part of the preview: typed again, the preview stays and the text goes on.
  await page.getByTestId('scram-password').fill(`${secret}-bis`);
  await expect(preview(page)).toBeVisible();
  await page.getByTestId('scram-password').fill(secret);
  await expect(preview(page)).toBeVisible();
  const text = (await page.getByTestId('action-api-body').textContent()) ?? '';
  expect(text).not.toContain(secret);

  await page.getByTestId('action-api-copy').click();
  await expect(page.getByTestId('action-api-copy')).toHaveText('Copié');
  const copied = await page.evaluate(() => (window as unknown as { __copied: string[] }).__copied);
  expect(copied).toHaveLength(1);
  expect(copied[0]).not.toContain(secret);
  expect(JSON.parse(copied[0])).toEqual(JSON.parse(text));

  // What leaves is the shown call with the password in place of the text.
  const sent = executing(page);
  await confirm(page).click();
  const request = (await sent).postDataJSON();
  expect(request.password).toBe(secret);
  expect(request).toEqual({ ...JSON.parse(text), password: secret });
  await expect(panel(page)).toHaveCount(0);
});

test('the words of the actions come in both languages', async ({ page }) => {
  await page.goto(`${base}/t/orders`);
  await topicAct(page, 'topic-delete-action');
  await expect(page.getByTestId('action-retype')).toContainText('Action destructive sur le cluster');
  // Through the browser, not the button: the button writes in the account, and
  // the captures of the next spec read their theme there.
  await page.evaluate(() => localStorage.setItem('koncierge.lang', 'en'));
  await page.reload();
  await topicAct(page, 'topic-delete-action');
  await expect(page.getByTestId('action-retype')).toContainText('Destructive action on the cluster');
  await expect(preview(page)).toContainText('Preview: nothing is written yet');
  await expect(page.getByTestId('action-warning-topic_has_readers')).toContainText('Consumer groups read this topic');
});

test('the account keeps no preference from this spec', async ({ page }) => {
  expect((await (await page.request.get('/api/v1/me/prefs')).json()).theme ?? '').toBe('');
});
