import { test, expect, type Locator, type Page } from '@playwright/test';
import { act, login } from './helpers';

// The unfolded message: copy, metadata, the whole bytes,
// the link, the search in the value. What needs a message of its own is written on a topic made here, on `atelier`, under a dated name.
const stamp = Date.now().toString(36);
const plain = `c1bd${stamp}`; // a key, a JSON value, two headers
const mask = `masked.c1bd${stamp}`; // the rules of serve.sh hide the e-mail of the value and the key for `admin`, not for `dpo`
const LONG = 'client-004812|panier|7f3a91c2-5d0b-4e1a-9c7e-0b2f6d83a4c1|2026-11-26T14:02:11.482+01:00|canal=web|session=ae09c1d4-77b2-4f3e-8a15-3c9d02e6b7f0|relance=2|origine=campagne-black-friday-2026|agent=web-fr-0471|variante=B';

let seeded: Promise<void> | undefined;
async function seed(page: Page) {
  await act(page, { kind: 'topic.create', topic: plain, partitions: 1, replication: 3 });
  await act(page, { kind: 'message.produce', topic: plain, partition: 0, key: 'client-1', value: '{"order_id":"o-1","qty":3}', headers: { 'trace-id': '7f3a91c2', source: 'checkout-web' } });
  await act(page, { kind: 'message.produce', topic: plain, partition: 0, key: LONG, value: '{"a":1}' });
  // 2: JSON that stops being JSON on the second comma of its second line. 3: an identifier of schema (99) that the registry does not have.
  await act(page, { kind: 'message.produce', topic: plain, partition: 0, key: 'bad', value: '{"order_id":"o-1",\n"x": 1,,\n}' });
  await act(page, { kind: 'message.produce', topic: plain, partition: 0, key: 'unknown', value: '\u0000\u0000\u0000\u0000czebra' });
  // 4: a header that is not text. 5: the same text three times. 6: a value over the 64 KiB that the screen shows.
  await act(page, { kind: 'message.produce', topic: plain, partition: 0, key: 'hash', value: '{"a":1}', headers: { 'content-hash': '\u0001\u00a3\u0002' } });
  await act(page, { kind: 'message.produce', topic: plain, partition: 0, key: 'sku', value: '{"lines":[{"sku":"SKU-4471"},{"sku":"X"},{"sku":"SKU-4471"},{"sku":"SKU-4471"}]}' });
  await act(page, { kind: 'message.produce', topic: plain, partition: 0, key: 'big', value: `{"pad":"${'x'.repeat(70_000)}"}` });
  await act(page, { kind: 'topic.create', topic: mask, partitions: 1, replication: 3 });
  await act(page, { kind: 'message.produce', topic: mask, partition: 0, key: 'k-0', value: '{"id":"A1","customer":{"email":"jane.doe@example.com"}}' });
  await act(page, { kind: 'message.produce', topic: mask, partition: 0, key: 'k-1', value: '{"customer":{"email":"jane.doe@example.com"},}' });
}

test.beforeEach(async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await login(page, test.info().title.startsWith('an exempted') ? 'dpo' : 'admin');
  seeded ??= seed(page);
  await seeded;
});

const clip = (page: Page) => page.evaluate(() => navigator.clipboard.readText());
const unfold = async (page: Page, topic: string, offset: number) => {
  await page.goto(`/c/atelier/t/${topic}?tab=messages&partition=0&offset=0`);
  await row(page, offset).click();
  return chosen(page, offset);
};
/** The line of a message in the list, and the column at the right that says the chosen one. */
const row = (page: Page, offset: number, partition = 0) => page.getByTestId(`message-row-${partition}-${offset}`);
const chosen = async (page: Page, offset: number) => {
  const detail = page.getByTestId('message-detail');
  await expect(detail.getByTestId('message-partition')).toHaveText(`offset ${offset}`);
  return detail;
};
/** « Copier le message » is behind « Copier ▾ »; the raw bytes are behind « Octets ». */
const copyAll = async (m: Locator) => {
  await m.getByTestId('copy-menu').click();
  await m.getByTestId('copy-message').click();
};
const rawBytes = (m: Locator) => m.getByRole('button', { name: 'Octets', exact: true });

test('« Copier le message » copies where it is, its headers, its key and its value; « Copier la valeur seule » the value', async ({ page }) => {
  const m = await unfold(page, plain, 0);
  await copyAll(m);
  // Three headers: the two typed, and the one that Koncierge adds to what it writes.
  await expect(m.getByTestId('copied-message')).toContainText('Copié : cluster, topic, partition, offset, 3 en-têtes, clé, valeur');
  const copied = JSON.parse(await clip(page));
  expect(copied).toMatchObject({ cluster: 'atelier', topic: plain, partition: 0, offset: 0, key: 'client-1', value: { order_id: 'o-1', qty: 3 } });
  expect(copied.headers).toMatchObject({ 'trace-id': '7f3a91c2', source: 'checkout-web' });
  expect(new Date(copied.timestamp).getTime()).toBeGreaterThan(0);
  await m.getByTestId('copy-value-only').click();
  expect(JSON.parse(await clip(page))).toEqual({ order_id: 'o-1', qty: 3 });
});

test('the metadata say where the message is, its sizes, its schema, its producer and how its batch was written', async ({ page }) => {
  // The list is newest first and draws only the lines in sight: the address names the message.
  await page.goto('/c/atelier/t/orders?tab=messages&partition=2&offset=100&m=2-100');
  const meta = page.getByTestId('message-detail');
  await expect(meta.getByTestId('message-partition')).toHaveText('offset 100');
  // The cluster and the topic are said by the head of the screen, the partition and the offset by the head of the column.
  await expect(page.getByTestId('cluster-toggle')).toContainText(/atelier/i);
  await expect(page.getByRole('heading', { level: 1 })).toHaveText('orders');
  await expect(meta.locator('h4')).toHaveText('p2 offset 100');
  await expect(meta.getByTestId('meta-sizes')).toContainText('lot compressé en zstd');
  await expect(meta.getByTestId('meta-sizes')).toContainText('clé');
  await expect(meta.getByTestId('message-schema')).toContainText('orders-value');
  await expect(meta.getByTestId('meta-producer')).toHaveText(/^\d[\d\s]*, époque \d$/);
  await expect(meta.getByTestId('meta-leader')).toHaveText('2');
  await expect(meta.getByTestId('meta-sizes')).toContainText('heure du producteur');
});

test('the whole key is given, with its length', async ({ page }) => {
  const m = await unfold(page, plain, 1);
  await expect(m.getByTestId('key-chars')).toContainText('216 caractères, 216 octets');
  // The column cuts it at its width: the whole of it is in the bubble.
  await expect(m.locator(`dd[title="${LONG}"]`)).toHaveText(LONG);
});

test('the raw bytes are downloaded whole, as Kafka gave them', async ({ page }) => {
  const m = await unfold(page, plain, 0);
  await rawBytes(m).click();
  const [download] = await Promise.all([page.waitForEvent('download'), m.getByTestId('raw-download').click()]);
  expect(download.suggestedFilename()).toBe(`${plain}-0-0-value.bin`);
  const path = await download.path();
  expect((await import('node:fs')).readFileSync(path!, 'utf8')).toBe('{"order_id":"o-1","qty":3}');
});

test('the bytes of the key and of a header go by the same route, with part=key and part=header', async ({ page }) => {
  const m = await unfold(page, plain, 0);
  await rawBytes(m).click();
  await expect(m.getByTestId('raw-download-key')).toHaveAttribute('href', /part=key/);
  await expect(m.getByTestId('raw-download-header-trace-id')).toHaveAttribute('href', /part=header&name=trace-id/);
  const fs = await import('node:fs');
  const [key] = await Promise.all([page.waitForEvent('download'), m.getByTestId('raw-download-key').click()]);
  expect(key.suggestedFilename()).toBe(`${plain}-0-0-key.bin`);
  expect(fs.readFileSync((await key.path())!, 'utf8')).toBe('client-1');
  const [head] = await Promise.all([page.waitForEvent('download'), m.getByTestId('raw-download-header-trace-id').click()]);
  expect(head.suggestedFilename()).toBe(`${plain}-0-0-header-trace-id.bin`);
  expect(fs.readFileSync((await head.path())!, 'utf8')).toBe('7f3a91c2');
});

test('where a rule hides the topic the copy carries the masked text and the raw bytes are off', async ({ page }) => {
  const m = await unfold(page, mask, 0);
  // « Octets » is off, so no link to any bytes is in the column.
  await expect(rawBytes(m)).toBeDisabled();
  await expect(m.locator('[data-testid^="raw-download"]')).toHaveCount(0);
  await expect(m.locator('a[href*="/messages/raw"]')).toHaveCount(0);
  await copyAll(m);
  const text = await clip(page);
  expect(text).toContain('j•••@example.com');
  expect(text).not.toContain('jane.doe');
  expect(text).not.toContain('"key": "k-0"');
  // The server refuses the bytes too.
  expect((await page.request.get(`/api/v1/clusters/atelier/topics/${mask}/messages/raw?partition=0&offset=0&part=value`)).status()).toBe(403);
});

test('an exempted account copies the clear message and downloads its bytes', async ({ page }) => {
  const m = await unfold(page, mask, 0);
  await rawBytes(m).click();
  await expect(m.getByTestId('raw-download')).toBeVisible();
  await copyAll(m);
  expect(await clip(page)).toContain('jane.doe@example.com');
});

test('« Lien vers ce message » is the address that reads around its offset, with nothing of the message in it', async ({ page }) => {
  const m = await unfold(page, mask, 0);
  await m.getByTestId('copy-link').click();
  const link = await clip(page);
  expect(link).toBe(`${new URL(page.url()).origin}/c/atelier/t/${encodeURIComponent(mask)}?tab=messages&partition=0&around=0`);
  for (const secret of ['k-0', 'jane', 'example.com', 'A1', 'where=', 'key=', 'value=']) expect(link).not.toContain(secret);
  // It reads on opening, and the message is the one it is about.
  await page.goto(link);
  await expect(row(page, 0)).toHaveAttribute('aria-pressed', 'true');
  await chosen(page, 0);
});

test('with no account the link is off, and says why and what to use instead (state 6h)', async ({ page }) => {
  await page.route('**/api/v1/session', async (route) => {
    const r = await route.fetch();
    await route.fulfill({ response: r, json: { ...(await r.json()), mode: 'none' } });
  });
  const m = await unfold(page, plain, 0);
  await expect(m.getByTestId('copy-link')).toBeDisabled();
  await expect(m.getByTestId('link-off')).toContainText('ce lien ne s’ouvre que pour une personne connectée à Koncierge');
  await expect(m.getByTestId('link-off')).toContainText('« Copier le message »');
  // The copy of the message is still there.
  await m.getByTestId('copy-menu').click();
  await expect(m.getByTestId('copy-message')).toBeEnabled();
});

test('JSON that is not JSON says where it stops, with the lines around; the character is said unless the masking hides the value (state 6c)', async ({ page }) => {
  const m = await unfold(page, plain, 2);
  const box = m.getByTestId('message-invalid-json');
  await expect(box).toContainText('JSON invalide à la ligne 2, colonne 8 (caractère « , »)');
  await expect(box).toContainText('"x": 1,,');
  await expect(box).toContainText('Partition 0, offset 2');
  // The list marks its line, and counts it at its foot.
  await expect(row(page, 2)).toHaveClass(/\bwarn\b/);
  await expect(page.getByRole('group', { name: 'Messages lus' }).getByText(/JSON cassé\s*1/)).toBeVisible();
});

test('on a masked value 6c gives the line and the column, and no character, no excerpt', async ({ page }) => {
  const m = await unfold(page, mask, 1);
  const box = m.getByTestId('message-invalid-json');
  await expect(box).toContainText(/JSON invalide à la ligne 1, colonne \d+/);
  await expect(box).not.toContainText('caractère');
  await expect(box).not.toContainText('jane');
  await expect(box.locator('pre')).toHaveCount(0);
  const body = await (await page.request.get(`/api/v1/clusters/atelier/topics/${mask}/messages?partition=0&offset=1&limit=1`)).text();
  expect(body).toContain('"invalid_json":{"line":1,"column"');
  expect(body).not.toContain('"char"');
});

test('an exempted account has the character of the masked one too', async ({ page }) => {
  const m = await unfold(page, mask, 1);
  await expect(m.getByTestId('message-invalid-json')).toContainText('(caractère « } »)');
});

test('an identifier of schema that the registry does not know is said with its number (state 6d)', async ({ page }) => {
  const m = await unfold(page, plain, 3);
  await expect(m.getByTestId('message-unknown-schema')).toContainText('Identifiant de schéma 99 inconnu du registre');
  await expect(m.getByTestId('message-undecoded')).toBeVisible();
});

test('a header that is not text is shown in hexadecimal, and can be read as text or base64', async ({ page }) => {
  const m = await unfold(page, plain, 4);
  const h = m.getByTestId('header-bytes-content-hash');
  await expect(h).toContainText('01 c2 a3 02');
  await expect(h).toContainText('pas du texte');
  await m.getByTestId('header-content-hash-base64').click();
  await expect(h).toContainText('AcKjAg==');
  await m.getByTestId('header-content-hash-text').click();
  await expect(h).toContainText('£');
  // A header that is text is shown as it is.
  const t = await unfold(page, plain, 0);
  await expect(t.getByTestId('message-headers')).toContainText('checkout-web');
  await expect(t.getByTestId('header-bytes-source')).toHaveCount(0);
});

test('the search in the value counts the occurrences, says their lines, and jumps from one to the next', async ({ page }) => {
  const m = await unfold(page, plain, 5);
  await m.getByTestId('value-search').fill('sku-4471');
  await expect(m.getByTestId('value-search-count')).toHaveText('1 sur 3');
  await expect(m.getByTestId('value-search-lines')).toContainText('Lignes');
  await expect(m.locator('mark.cur')).toHaveCount(1);
  await m.getByTestId('value-search-next').click();
  await expect(m.getByTestId('value-search-count')).toHaveText('2 sur 3');
  await m.getByTestId('value-search').press('Enter');
  await expect(m.getByTestId('value-search-count')).toHaveText('3 sur 3');
  await m.getByTestId('value-search-next').click();
  await expect(m.getByTestId('value-search-count')).toHaveText('1 sur 3');
  await m.getByTestId('value-search').fill('absent-text');
  await expect(m.getByTestId('value-search-count')).toHaveText('Aucune occurrence');
  await m.getByTestId('value-search-clear').click();
  await expect(m.getByTestId('value-search-count')).toHaveCount(0);
});

test('a value cut at 64 KiB is searched as far as it is shown, and says so', async ({ page }) => {
  const m = await unfold(page, plain, 6);
  await expect(m.getByTestId('value-search-cut')).toContainText('64 premiers Kio');
  await m.getByTestId('value-search').fill('pad');
  await expect(m.getByTestId('value-search-count')).toHaveText('1 sur 1');
});

test('the search in a masked value looks in the masked text', async ({ page }) => {
  const m = await unfold(page, mask, 0);
  await m.getByTestId('value-search').fill('j•••@example.com');
  await expect(m.getByTestId('value-search-count')).toHaveText('1 sur 1');
  await m.getByTestId('value-search').fill('jane.doe');
  await expect(m.getByTestId('value-search-count')).toHaveText('Aucune occurrence');
});

test('when the registry does not answer, the reading can be made again without it, in the format chosen (state 6e)', async ({ page }) => {
  // The simulated registry always answers: its silence is played by changing what the server said of the first messages of the page.
  await page.route(/\/messages\?.*offset=0.*/, async (route) => {
    if (/value_as=/.test(route.request().url())) return route.continue();
    const r = await route.fetch();
    const body = await r.json();
    for (const it of body.items ?? []) {
      it.value = { ...it.value, format: 'binary', undecoded: 'the Schema Registry did not answer', undecoded_why: 'registry' };
      it.schema_id = 412;
    }
    await route.fulfill({ response: r, json: body });
  });
  await page.goto(`/c/atelier/t/${plain}?tab=messages&partition=0&offset=0`);
  const box = page.getByTestId('messages-registry-silent');
  await expect(box).toContainText('Le registre de schémas ne répond pas');
  await expect(box).toContainText('#412');
  const asked: string[] = [];
  page.on('request', (r) => /\/messages\?/.test(r.url()) && asked.push(r.url()));
  await page.getByTestId('messages-valueas-text').click();
  await page.getByTestId('messages-force').click();
  await expect(page.getByTestId('messages-forced')).toContainText('Valeurs lues sans le registre, en Texte');
  expect(asked.at(-1)).toContain('value_as=text');
  expect(new URL(page.url()).searchParams.get('value_as')).toBe('text');
  await page.getByTestId('messages-forced-back').click();
  await expect(page.getByTestId('messages-forced')).toHaveCount(0);
  expect(asked.at(-1)).not.toContain('value_as');
});

test('where a rule hides the value the forced decoding is off and the server refuses it', async ({ page }) => {
  await page.route(/\/messages\?.*offset=0.*/, async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    for (const it of body.items ?? []) it.value = { ...it.value, undecoded: 'the Schema Registry did not answer', undecoded_why: 'registry' };
    await route.fulfill({ response: r, json: body });
  });
  await page.goto(`/c/atelier/t/${mask}?tab=messages&partition=0&offset=0`);
  await expect(page.getByTestId('messages-force')).toBeDisabled();
  await expect(page.getByTestId('messages-valueas-json')).toBeDisabled();
  const r = await page.request.get(`/api/v1/clusters/atelier/topics/${mask}/messages?partition=0&offset=0&value_as=text`);
  expect(r.status()).toBe(403);
  expect(await r.text()).toContain('value_as_masked');
});

test('a forced decoding that the server refuses is said in French, with a way to read without it', async ({ page }) => {
  await page.goto(`/c/atelier/t/${mask}?tab=messages&partition=0&offset=0&value_as=text`);
  const refused = page.getByTestId('messages-valueas-refused');
  await expect(refused).toContainText('Le décodage forcé est refusé');
  // Nothing of the server's English: no raw error, no code.
  await expect(page.getByTestId('messages-error')).toHaveCount(0);
  const said = await refused.innerText();
  expect(said).not.toMatch(/masking rule|cannot be forced|value_as_masked/);
  await page.getByTestId('messages-valueas-clear').click();
  await expect(row(page, 0)).toBeVisible();
  await expect(refused).toHaveCount(0);
  expect(new URL(page.url()).searchParams.has('value_as')).toBe(false);
});
