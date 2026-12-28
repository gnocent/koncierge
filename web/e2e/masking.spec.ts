import { test, expect, type Page } from '@playwright/test';
import { act, login } from './helpers';
import { openReading } from './messages-ask';
import { topicAct } from './donnees-helpers';

// The masking of message fields (serve.sh: masking.rules on the topics `masked.*` of any cluster,
// and `dpo` exempted): `admin` reads the masked messages, `dpo` the same ones in the clear. The
// topic is made here, on `atelier` (open to actions), so that no other spec sees it.
const stamp = Date.now().toString(36);
const topic = `masked.${stamp}`;
const api = `/api/v1/clusters/atelier/topics/${topic}/messages?partition=0&offset=0&limit=10`;
const page0 = `/c/atelier/t/${topic}?tab=messages&partition=0&offset=0`;

const PAN = '4242424242424242';
const EMAIL = 'jane.doe@example.com';
const card = (pan: string, email: string) => JSON.stringify({ authId: 'a-1', card: { pan, expiry: '11/28' }, customer: { email, name: 'Jane Doe' }, merchant: { id: 'm-1042' } });

let seeded: Promise<void> | undefined;

async function seed(page: Page) {
  await act(page, { kind: 'topic.create', topic, partitions: 1, replication: 3 });
  const headers = { 'x-user-id': '48214821', 'x-trace-id': '5e1d-0b9c' };
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'auth-7f3c9e21', value: card(PAN, EMAIL), headers });
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'auth-2b90d417', value: card('4111111111111881', 'm.smith@example.org'), headers });
  // Plain text, where no field can be reached: the rules aim inside the value, so all of it is hidden.
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'plain-key', value: `not json: ${EMAIL}` });
}

test.beforeEach(async ({ page }) => {
  await login(page, test.info().title.startsWith('an exempted') ? 'dpo' : 'admin');
  seeded ??= seed(page);
  await seeded;
});

// A line of the list, and the one opened in the column on the right.
const row = (page: Page, offset: number) => page.getByTestId(`message-row-0-${offset}`);
async function open(page: Page, offset: number) {
  await row(page, offset).click();
  await expect(page.getByTestId('message-partition')).toHaveText(new RegExp(`\\b${offset}$`));
}
const detailOf = (page: Page) => page.getByTestId('message-detail');
const rows = (page: Page) => page.locator('[data-testid^="message-row-"]');

// Reads the first messages under the filters of an address.
const filtered = (page: Page, filters: Record<string, string>) => openReading(page, `${page0}&${new URLSearchParams(filters)}`);

// A reading that found nothing says it in the line of figures, with how many were judged.
async function nothingFound(page: Page) {
  const verdict = page.getByRole('group', { name: 'Verdict' });
  await expect(verdict).toContainText('Rien trouvé');
  await expect(verdict).toContainText('3 jugés');
}

// The condition of the sentence, opened: where the masking says what a filter sees.
async function where(page: Page) {
  const piece = page.getByTestId('messages-say-where');
  if ((await piece.getAttribute('aria-expanded')) !== 'true') await piece.click();
  await expect(page.getByTestId('messages-panel-where')).toBeVisible();
}

test('a reader who is not exempted sees the masked fields, marked, and the banner', async ({ page }) => {
  // The API: the clear text is nowhere in the answer, the fields are listed.
  const body = await (await page.request.get(api)).text();
  for (const clear of [PAN, EMAIL, 'auth-7f3c9e21', '48214821']) expect(body, clear).not.toContain(clear);
  const first = JSON.parse(body).items[0];
  expect(first.masked.map((f: { path: string }) => f.path).sort()).toEqual(['headers.x-user-id', 'key', 'value.card.pan', 'value.customer.email']);

  // Wide enough for the columns of the two masked fields: the list keeps only those that the width holds.
  await page.setViewportSize({ width: 1920, height: 900 });
  await page.goto(page0);
  await expect(row(page, 2)).toBeVisible();
  // The five rules of serve.sh that hide something aimed at the topic (the sixth only follows a field), said by the route.
  await expect(page.getByTestId('masking-banner')).toHaveText('5 champs masqués pour votre compte dans ce topic (catégories PCI, PII).');
  await where(page);
  await expect(page.getByTestId('masking-where-note')).toHaveText('Le filtre porte sur les valeurs masquées.');
  await page.getByTestId('messages-say-where').click();

  // On the line: the key and two fields of the value are marked.
  const line = row(page, 0);
  await expect(line.getByTestId('masked-field')).toHaveCount(3);
  await expect(line).not.toContainText(PAN);
  await expect(line).not.toContainText(EMAIL);

  await open(page, 0);
  const detail = detailOf(page);
  const json = detail.getByTestId('message-json');
  await expect(json.getByTestId('masked-field')).toHaveCount(2);
  const sent = JSON.parse(first.value.text) as { card: { pan: string; expiry: string }; customer: { email: string } };
  const field = (name: string) => json.getByRole('listitem').filter({ hasText: name }).locator('b');
  await expect(field('card.expiry')).toHaveText('11/28');
  await expect(json).not.toContainText(PAN);
  // The marks add no character to the text of the server.
  await expect(field('card.pan')).toHaveText(sent.card.pan);
  await expect(field('customer.email')).toHaveText(sent.customer.email);
  // The tooltip names the method, the rule and the category.
  const pan = field('card.pan');
  await pan.hover();
  await expect(page.locator('#tip-bubble')).toHaveText('masqué : last-4, règle pci-card, catégorie PCI');
  await expect(pan).toHaveText(/^\s*•+4242$/);
  // The key and the header too, and the header that no rule aims at is not.
  await expect(detail.locator('dl').getByTestId('masked-field')).toHaveCount(1);
  await expect(detail.getByTestId('message-headers').getByTestId('masked-field')).toHaveCount(1);
  await expect(detail.getByTestId('message-headers')).toContainText('5e1d-0b9c');
  await page.screenshot({ path: 'test-results/masking/masked.png' });
});

test('a value that cannot be decoded under a rule on a sub-field is hidden whole', async ({ page }) => {
  const m = (await (await page.request.get(api)).json()).items[2];
  expect(m.value).toMatchObject({ format: 'text', reason: 'undecodable' });
  expect(m.value.undecoded).toBeUndefined();
  // The server says which fields the rules are after (the method none, which hides nothing, is not one).
  const paths = [...new Set((m.masked.find((f: { path: string }) => f.path === 'value').targets as { path: string }[]).map((x) => x.path))];
  expect(paths).toEqual(expect.arrayContaining(['value.card.pan', 'value.customer.email']));
  const phrase = `valeur masquée : non décodable, une règle vise ${paths.join(', ')}`;

  await page.goto(page0);
  const line = row(page, 2);
  await expect(line).toContainText('valeur masquée en entier');
  await expect(line).not.toContainText('not json');
  await open(page, 2);
  await expect(detailOf(page).getByTestId('message-masked-undecoded')).toHaveText('valeur masquée en entier');
  await expect(detailOf(page).getByTestId('message-masked-why')).toHaveText(phrase);
  // Nothing to copy, no hexadecimal dump, no "Non décodé".
  await page.getByTestId('copy-menu').click();
  await expect(page.getByTestId('copy-value-only')).toBeDisabled();
  await expect(page.getByTestId('raw-download')).toHaveCount(0);
  await expect(detailOf(page)).not.toContainText(EMAIL);
  await expect(page.getByTestId('message-undecoded')).toHaveCount(0);
  await page.screenshot({ path: 'test-results/masking/undecoded.png' });
});

test('the Masking tab lists the rules of the topic and says the account is not exempted', async ({ page }) => {
  await page.goto(`/c/atelier/t/${topic}?tab=masking`);
  // One card per field is the way in; the table of the rules is the last view.
  await expect(page.getByTestId('masking-card').first()).toBeVisible();
  await page.getByTestId('masking-view-table').click();
  // Six rules aim at the topic, five of them hide something: that is the count of the tab.
  await expect(page.getByTestId('masking-rule')).toHaveCount(6);
  await expect(page.getByTestId('topic-tab-masking').getByTestId('masking-count')).toHaveText('5');
  const row = page.getByTestId('masking-rule').filter({ hasText: 'pci-card' });
  await expect(row).toContainText('value.card.pan');
  await expect(row).toContainText('last-4');
  await expect(row).toContainText('PCI');
  await expect(row).toContainText('masked.*');
  // The method none follows a field: listed, and said.
  await expect(page.getByTestId('masking-rule').filter({ hasText: 'pci-watch' })).toContainText('suivi');
  // A long path is cut, whole in the tooltip.
  const long = page.getByTestId('masking-rule').filter({ hasText: 'pii-billing' }).locator('.ti');
  expect(await long.evaluate((e) => e.scrollWidth > e.clientWidth)).toBe(true);
  await long.hover();
  await expect(page.locator('#tip-bubble')).toHaveText('value.payment.instrument.card.holder.billing_address.line1');
  await expect(page.getByTestId('masking-applies')).toContainText('Le masque s’applique à votre compte.');
  await expect(page.getByTestId('masking-applies')).toContainText('admin');
  await expect(page.getByTestId('masking-exempt')).toHaveCount(0);
  await page.screenshot({ path: 'test-results/masking/tab.png' });
});

test('a topic that no rule aims at has the tab, without a table or a count', async ({ page }) => {
  await page.goto('/c/atelier/t/orders?tab=masking');
  await expect(page.getByTestId('masking-empty')).toContainText('Aucune règle de masquage ne vise ce topic.');
  await expect(page.getByTestId('masking-rules')).toHaveCount(0);
  await expect(page.getByTestId('masking-count')).toHaveCount(0);
  // Nor a banner on its messages.
  await page.goto('/c/atelier/t/orders?tab=messages&partition=0&offset=0');
  await expect(rows(page).first()).toBeVisible();
  await expect(page.getByTestId('masking-banner')).toHaveCount(0);
  await expect(page.getByTestId('masking-filter-note')).toHaveCount(0);
  await expect(page.getByTestId('masking-exempt')).toHaveCount(0);
});

test('the banner and the note come with the rules, even on an address that opens on an empty filter', async ({ page }) => {
  await page.goto(`${page0}&value=${encodeURIComponent('nothing-like-this-xyz')}`);
  // The banner and the note do not depend on a reading; « nothing found » comes with « Lire ».
  await expect(page.getByTestId('masking-banner')).toBeVisible();
  await expect(page.getByTestId('masking-filter-note')).toBeVisible();
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('masking-no-match')).toBeVisible();
});

test('the replay form warns that the masking only protects the reading', async ({ page }) => {
  await page.goto(`/c/atelier/t/${topic}`);
  await topicAct(page, 'topic-replay-action');
  const note = page.getByTestId('replay-masking-note');
  await expect(note).toContainText('Le rejeu recopie les messages tels qu’ils sont dans Kafka : le masque ne protège que la lecture dans Koncierge.');
  await expect(note).toContainText('Votre filtre porte sur les valeurs masquées.');
  await page.screenshot({ path: 'test-results/masking/replay.png' });
  // A topic without a rule has no such note.
  await page.goto('/c/atelier/t/orders');
  await topicAct(page, 'topic-replay-action');
  await expect(page.getByTestId('replay-by-offsets')).toBeVisible();
  await expect(page.getByTestId('replay-masking-note')).toHaveCount(0);
});

test('a filter on the clear text of a masked field finds nothing, and says so', async ({ page }) => {
  await filtered(page, { value: EMAIL });
  await expect(page).toHaveURL(/value=/);
  await nothingFound(page);
  await expect(rows(page)).toHaveCount(0);
  await expect(page.getByTestId('masking-no-match')).toContainText('Aucun message ne correspond ; les champs masqués ne se cherchent pas en clair.');
  // The banner and the note stay: the fields are masked, whatever the filter finds.
  await expect(page.getByTestId('masking-banner')).toBeVisible();
  await where(page);
  await expect(page.getByTestId('masking-where-note')).toHaveText('Le filtre porte sur les valeurs masquées.');
  await page.screenshot({ path: 'test-results/masking/no-match.png' });

  // What is visible is searched: the end of the card number.
  await filtered(page, { value: '4242' });
  await expect(page.getByTestId('messages-status')).toContainText('1 trouvé sur 3 parcourus');
  await expect(page.getByTestId('masking-no-match')).toHaveCount(0);
});

test('an exempted account reads the same messages in the clear, with no banner', async ({ page }) => {
  const body = await (await page.request.get(api)).json();
  expect(body.items[0].masked).toBeUndefined();
  expect(body.items[0].key.text).toBe('auth-7f3c9e21');
  expect(body.items[2].value.text).toBe(`not json: ${EMAIL}`);
  expect((await (await page.request.get('/api/v1/session')).json()).unmasked).toBe(true);

  await page.goto(page0);
  await expect(row(page, 2)).toBeVisible();
  await expect(page.getByTestId('masking-banner')).toHaveCount(0);
  await expect(page.getByTestId('masking-filter-note')).toHaveCount(0);
  await expect(page.getByTestId('masked-field')).toHaveCount(0);
  // It says why: the account is exempted, and the readings are traced.
  const clearNote = page.getByTestId('masking-clear');
  await expect(clearNote).toHaveText('Vous voyez ces champs en clair.');
  await clearNote.hover();
  await expect(page.locator('#tip-bubble')).toContainText('dpo : exemption du compte');
  await expect(page.locator('#tip-bubble')).toContainText('Chaque lecture est tracée.');
  await open(page, 0);
  const clear = (name: string) => detailOf(page).getByTestId('message-json').getByRole('listitem').filter({ hasText: name }).locator('b');
  await expect(clear('card.pan')).toHaveText(PAN);
  await expect(clear('customer.email')).toHaveText(EMAIL);
  await open(page, 2);
  await expect(detailOf(page)).toContainText(`not json: ${EMAIL}`);
  await expect(page.getByTestId('message-masked-undecoded')).toHaveCount(0);

  // The filter looks at the clear text.
  await filtered(page, { value: EMAIL });
  await expect(page.getByTestId('messages-status')).toContainText('2 trouvés sur 3 parcourus');
  await expect(page.getByTestId('masking-no-match')).toHaveCount(0);
  await page.screenshot({ path: 'test-results/masking/exempted.png' });

  // The tab lists the same rules, and says it too.
  await page.goto(`/c/atelier/t/${topic}?tab=masking`);
  await page.getByTestId('masking-view-table').click();
  await expect(page.getByTestId('masking-rule')).toHaveCount(6);
  await expect(page.getByTestId('topic-tab-masking').getByTestId('masking-count')).toHaveText('5');
  await expect(page.getByTestId('masking-exempt')).toContainText('Vous voyez ces champs en clair.');
  await expect(page.getByTestId('masking-exempt')).toContainText('dpo : exemption du compte');
  await expect(page.getByTestId('masking-applies')).toHaveCount(0);
  await page.screenshot({ path: 'test-results/masking/tab-exempted.png' });
});

test('a filter on a header or a field sees the masked value, and says so for a field', async ({ page }) => {
  await page.goto(page0);
  await expect(page.getByTestId('masking-banner')).toBeVisible();
  // The note of a field comes with a field that a rule hides only.
  await where(page);
  await expect(page.getByTestId('masking-field-note')).toHaveCount(0);
  const read = (filters: Record<string, string>) => filtered(page, filters);

  // A header that no rule aims at is read in the clear, by its name or with a text.
  await read({ header: 'x-trace-id=5e1d' });
  await expect(page.getByTestId('messages-status')).toContainText('2 trouvés sur 3 parcourus');
  // The note of the masking covers the four filters.
  await page.getByTestId('masking-filter-note').hover();
  await expect(page.locator('#tip-bubble')).toContainText('clé, la valeur, le header et le champ');
  await read({ header: 'x-trace-id' });
  await expect(page.getByTestId('messages-status')).toContainText('2 trouvés sur 3 parcourus');
  // A header that a rule hides: the clear text finds nothing, its visible end does.
  await read({ header: 'x-user-id=48214821' });
  await nothingFound(page);
  await read({ header: 'x-user-id=4821' });
  await expect(page.getByTestId('messages-status')).toContainText('2 trouvés sur 3 parcourus');

  // A field that no rule aims at.
  await read({ field: 'card.expiry=11/28' });
  await expect(page.getByTestId('messages-status')).toContainText('2 trouvés sur 3 parcourus');
  await where(page);
  await expect(page.getByTestId('masking-field-note')).toHaveCount(0);
  // A masked field: the clear text finds nothing, and the note says what the filter sees.
  await read({ field: 'customer.email=jane.doe' });
  await expect(page).toHaveURL(/field=customer\.email/);
  await nothingFound(page);
  await where(page);
  await expect(page.getByTestId('masking-field-note')).toContainText('Ce champ est masqué pour vous : le filtre voit la valeur masquée, pas la valeur d’origine.');
  await expect(page.getByTestId('masking-no-match')).toBeVisible();
  await page.screenshot({ path: 'test-results/masking/field-masked.png' });
  // The visible end of the card number is found.
  await read({ field: 'card.pan=4242' });
  await expect(page.getByTestId('messages-status')).toContainText('1 trouvé sur 3 parcourus');
  await where(page);
  await expect(page.getByTestId('masking-field-note')).toBeVisible();
});

test('an exempted account finds a masked header and a masked field in the clear, with no note of the field', async ({ page }) => {
  await openReading(page, `${page0}&header=${encodeURIComponent('x-user-id=48214821')}`);
  await expect(page.getByTestId('messages-status')).toContainText('2 trouvés sur 3 parcourus');
  await openReading(page, `${page0}&field=${encodeURIComponent('customer.email=jane.doe')}`);
  await expect(page.getByTestId('messages-status')).toContainText('1 trouvé sur 3 parcourus');
  await where(page);
  await expect(page.getByTestId('masking-field-note')).toHaveCount(0);
  await expect(page.getByTestId('masking-where-note')).toHaveCount(0);
  await expect(page.getByTestId('masking-filter-note')).toHaveCount(0);
  await expect(page.getByTestId('masking-clear')).toBeVisible();
});

// Last: it writes a fourth message to the topic, which the counts of the others do not expect.
test('the live tail marks the masked fields too', async ({ page }) => {
  await page.goto(`/c/atelier/t/${topic}?tab=messages&tail=1`);
  // The tail reads from the moment the server opens it, and what is written before is not shown: the button says "Arrêter" at
  // once, the answer of the server is what says it is open.
  const opened = page.waitForResponse((r) => r.url().endsWith('/tail'));
  const go = page.getByTestId('messages-read');
  await go.click();
  await expect(go).toContainText('Arrêter');
  await opened;
  await act(page, { kind: 'message.produce', topic, partition: 0, key: 'tail-key', value: card('5555555555554444', 'tail@example.com') });
  const line = rows(page).first();
  await expect(line).toBeVisible({ timeout: 10_000 });
  // The clear text first: whatever the marks, it is nowhere.
  await expect(line).not.toContainText('5555555555554444');
  await expect(line).not.toContainText('tail@example.com');
  await expect(line.getByTestId('masked-field')).toHaveCount(3);
  await go.click();
});
