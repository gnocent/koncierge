import { test, expect, type Page, type Route } from '@playwright/test';
import { act, login } from './helpers';
import { filterBlock, openReading } from './messages-ask';

// The screen Messages (v28, lot 6 bis, C43, T11.27, G166), on `atelier`, the cluster open to actions, with topics of its own: the reason
// that a value cannot be decoded in words, the export that waits for the reading of the address, and the note of the masking that comes
// only where the filter looks into what a rule hides. `masked.*` is hidden by the rules of serve.sh (the email and the card).
const stamp = Date.now().toString(36);
const LOST = `lost28.${stamp}`;
const OPEN = `open28.${stamp}`;
const MASKED = `masked.v28.${stamp}`;
const on = (topic: string, query = 'partition=0&offset=0') => `/c/atelier/messages?topic=${topic}&${query}`;

let seeded: Promise<void> | undefined;
async function seed(page: Page) {
  // The header of the registry, then an identifier it does not have: nothing there can be decoded, and no waiting changes that.
  await act(page, { kind: 'topic.create', topic: LOST, partitions: 1, replication: 3 });
  for (const k of ['u1', 'u2']) await act(page, { kind: 'message.produce', topic: LOST, partition: 0, key: k, value: '\u0000\u0000\u0000\u0000czebra' });
  await act(page, { kind: 'topic.create', topic: OPEN, partitions: 1, replication: 3 });
  for (let n = 1; n <= 3; n++) await act(page, { kind: 'message.produce', topic: OPEN, partition: 0, key: `k-${n}`, value: JSON.stringify({ id: n, status: n % 2 ? 'PAID' : 'NEW' }) });
  await act(page, { kind: 'topic.create', topic: MASKED, partitions: 1, replication: 3 });
  for (let n = 1; n <= 3; n++) await act(page, { kind: 'message.produce', topic: MASKED, partition: 0, key: `auth-${n}`, value: JSON.stringify({ customer: { email: `jane${n}@example.com`, name: 'Jane' }, amount: n }) });
}

test.beforeEach(async ({ page }) => {
  await login(page);
  seeded ??= seed(page);
  await seeded;
});

test('bytes that the message and its schema do not fit are said in French, the sentence of the server in the bubble', async ({ page }) => {
  await openReading(page, on(LOST));
  await expect(page.getByTestId('messages-top-verdict')).toContainText('2 messages lus');
  await expect(page.getByTestId('messages-top-verdict')).toContainText('aucun n’est lisible');
  // The list says it on each line, the detail of a message too.
  for (const offset of [0, 1]) {
    const line = page.getByTestId(`message-row-0-${offset}`);
    await expect(line).toContainText('le message et son schéma ne vont pas ensemble');
    await expect(line).not.toContainText('Schema Registry');
  }
  await page.getByTestId('message-row-0-0').click();
  const why = page.getByTestId('message-undecoded');
  await expect(why).toContainText('illisible : le message et son schéma ne vont pas ensemble');
  await why.hover();
  await expect(page.getByRole('tooltip')).toContainText('is not in the Schema Registry');
});

test('a registry that did not answer is not the message to blame, and the server says which', async ({ page }) => {
  // The registry of the simulator always answers: the answer is forced, as the server gives it for a registry out of reach.
  const answer = (route: Route) =>
    route.fetch().then(async (res) => {
      const body = await res.json();
      for (const m of body.items ?? []) m.value = { ...m.value, undecoded: 'schema 7 cannot be had: the Schema Registry did not answer', undecoded_why: 'registry' };
      await route.fulfill({ response: res, json: body });
    });
  await page.route(/\/api\/v1\/clusters\/atelier\/topics\/[^/]+\/messages\?/, answer);
  await openReading(page, on(LOST));
  const line = page.getByTestId('message-row-0-0');
  await expect(line).toContainText('le Schema Registry n’a pas répondu, ou pas à temps');
  await expect(line).not.toContainText('ne vont pas ensemble');
});

test('the server says whose the failure is, from the registry or from the message', async ({ page }) => {
  const body = await (await page.request.get(`/api/v1/clusters/atelier/topics/${LOST}/messages?partition=0&offset=0`)).json();
  expect(body.items[0].value).toMatchObject({ format: 'binary', undecoded_why: 'message' });
  expect(body.items[0].value.undecoded).toContain('is not in the Schema Registry');
});

test('the export is the one of the reading that was made: a field typed since changes nothing until « Lire »', async ({ page }) => {
  await openReading(page, on(OPEN, 'partition=0&offset=0&value=PAID'));
  await expect(page.getByTestId('messages-status')).toContainText('2 trouvés sur 3 parcourus');
  /** What the export of the page asks of the server. */
  const exported = async () => {
    await page.getByTestId('messages-export').locator('summary').click();
    await page.getByTestId('export-button').click();
    const [asked] = await Promise.all([page.waitForRequest((r) => r.url().includes('/messages/export')), page.getByTestId('export-go').click()]);
    await page.getByTestId('messages-export').locator('summary').click();
    return new URL(asked.url()).searchParams;
  };
  // A filter typed is not the reading made: the export keeps to what is shown.
  await filterBlock(page, 'value', 'NEW');
  await filterBlock(page, 'key', 'k-1');
  let q = await exported();
  expect(q.get('value')).toBe('PAID');
  expect(q.get('key')).toBeNull();
  // Read: the export reads the new fields.
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('messages-empty')).toBeVisible();
  await filterBlock(page, 'key', '');
  await filterBlock(page, 'value', 'PAID');
  await page.getByTestId('messages-read').click();
  await expect(page.getByTestId('messages-status')).toContainText('2 trouvés sur 3 parcourus');
  q = await exported();
  expect(q.get('value')).toBe('PAID');
  expect(q.get('key')).toBeNull();
});

test('the note on masked fields comes only when the filter looks into what a rule hides', async ({ page }) => {
  const nothing = page.getByTestId('masking-no-match');
  // The email is hidden: a text that is nowhere finds nothing, and the note says why.
  await openReading(page, on(MASKED, 'partition=0&offset=0&field=customer.email=zzz-nobody'));
  const none = page.getByTestId('messages-top-verdict');
  await expect(none).toContainText('Rien trouvé');
  await expect(none).toContainText('3 jugés');
  await expect(nothing).toBeVisible();
  await openReading(page, on(MASKED, 'partition=0&offset=0&value=zzz-nobody'));
  await expect(nothing).toBeVisible();
  // The name and the amount are not: the note would mislead, the plain empty reading is told.
  await openReading(page, on(MASKED, 'partition=0&offset=0&field=customer.name=zzz-nobody'));
  await expect(none).toContainText('Rien trouvé');
  await expect(nothing).toHaveCount(0);
  await expect(page.getByTestId('messages-empty')).toBeVisible();
  await openReading(page, on(MASKED, 'partition=0&offset=0&field=amount=999'));
  await expect(nothing).toHaveCount(0);
  await expect(page.getByTestId('messages-empty')).toBeVisible();
  // The key and a header that no rule of `masked.*` hides... the key is: auth-n is hidden by the rule on the key.
  await openReading(page, on(MASKED, 'partition=0&offset=0&key=zzz-nobody'));
  await expect(nothing).toBeVisible();
  await openReading(page, on(MASKED, 'partition=0&offset=0&header=x-trace-id=zzz-nobody'));
  await expect(nothing).toHaveCount(0);
});
