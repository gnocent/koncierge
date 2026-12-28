import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { choosePartitions, closePiece, filterBlock, openPiece, openReading } from './messages-ask';

// The corrections that the independent review of C1a asked for: the result follows the reading
// that was made and not the address, a filter on a field says that nothing is JSON through `where` too, a new topic leaves `where` and `tail`,
// the filters read before are the account's and stay in the tab, a link with `last` reads nothing on opening, the cost says its brokers,
// the state « aucun message trouvé » offers its two ways out, and « exporter pour traiter à froid » goes to the Export button.
// `atelier` is `small`: its topic `clickstream` has 12 partitions, some hundreds of thousands of messages on each.
test.beforeEach(async ({ page }) => {
  await login(page);
});

// `atelier` is `small` too; the reads are made there, not on `banc`, whose audit trail messages-open-v29.spec.ts counts while this file runs.
const OPEN = '/c/atelier/t/clickstream?tab=messages';
const search = (page: Page) => new URL(page.url()).searchParams;
// A line of the list is named by its partition and offset; only those in sight are drawn, the newest first.
const rows = (page: Page, partition?: number) => page.locator(`[data-testid^="message-row-${partition === undefined ? '' : `${partition}-`}"]`);
const row = (page: Page, partition: number, offset: number) => page.getByTestId(`message-row-${partition}-${offset}`);
const status = (page: Page) => page.getByTestId('messages-status');
const part = (page: Page) => page.getByTestId('messages-say-partitions');
/** Every line drawn is of this partition. */
async function onlyOf(page: Page, partition: number) {
  await expect(rows(page, partition).first()).toBeVisible();
  await expect.poll(async () => (await rows(page).count()) - (await rows(page, partition).count())).toBe(0);
}

/** The requests that read messages (not the estimate, not the progress). */
function readsOf(page: Page) {
  const asked: string[] = [];
  page.on('request', (r) => r.url().includes('/api/') && /\/messages\?/.test(r.url()) && asked.push(r.url()));
  return asked;
}

test('a partition chosen after a reading changes nothing of the result, and « Suivant » goes on with the partition that was read', async ({ page }) => {
  const asked = readsOf(page);
  await page.goto(`${OPEN}&partition=3&offset=500`);
  await expect(status(page)).toContainText('100 messages lus');
  await expect(row(page, 3, 599)).toBeVisible();
  await onlyOf(page, 3);
  const before = asked.length;

  await choosePartitions(page, 5);
  await expect(page).toHaveURL(/partition=5/);
  // Nothing is read, nothing of the result moves: its lines are still those of the partition 3.
  await page.waitForTimeout(400);
  expect(asked.length).toBe(before);
  await expect(row(page, 3, 599)).toBeVisible();
  await onlyOf(page, 3);

  // « Suivant » goes on with the reading that was made: the partition 3 from the offset after its page.
  await page.getByTestId('messages-next').click();
  await expect(page).toHaveURL(/partition=3/);
  expect(search(page).get('offset')).toBe('600');
  await expect(row(page, 3, 699)).toBeVisible();
  await onlyOf(page, 3);
  expect(asked.length).toBe(before + 1);
  expect(asked.at(-1)).toContain('partition=3');
  expect(asked.at(-1)).toContain('offset=600');

  // « Précédent » is the same: it goes back on the partition 3, not on the one chosen since.
  await choosePartitions(page, 7);
  await page.waitForTimeout(300);
  await page.getByTestId('messages-prev').click();
  await expect(row(page, 3, 599)).toBeVisible();
  expect(search(page).get('partition')).toBe('3');
  expect(search(page).get('offset')).toBe('500');
});

test('« Toutes » read, then a partition chosen: the result is still the one of every partition, with its column and its « Continuer »', async ({ page }) => {
  const asked = readsOf(page);
  const several = () =>
    expect.poll(async () => new Set(await rows(page).evaluateAll((l) => l.map((e) => e.getAttribute('data-testid')!.split('-')[2]))).size).toBeGreaterThan(1);
  await page.goto(OPEN);
  await (await openPiece(page, 'what')).getByTestId('messages-count-50').click();
  await closePiece(page, 'what');
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('50 messages lus');
  await several();
  await expect(part(page)).toContainText('toutes');
  const before = asked.length;

  await choosePartitions(page, 3);
  await expect(page).toHaveURL(/partition=3/);
  await page.waitForTimeout(400);
  expect(asked.length).toBe(before);
  await expect(status(page)).toContainText('50 messages lus');
  // Each line still says its partition, and they are of several.
  await several();
  // No « Précédent » of a partition is made up for it.
  await expect(page.getByTestId('messages-prev')).toHaveCount(0);
});

test('one partition read, then « Toutes » chosen: the result is still the one of the partition, and « Suivant » goes on with it', async ({ page }) => {
  const asked = readsOf(page);
  await page.goto(`${OPEN}&partition=3&offset=500`);
  await expect(row(page, 3, 599)).toBeVisible();
  const before = asked.length;

  await choosePartitions(page, 'all');
  await expect(part(page)).toContainText('toutes');
  await page.waitForTimeout(400);
  expect(asked.length).toBe(before);
  await expect(status(page)).toContainText('100 messages lus');
  await onlyOf(page, 3);

  await page.getByTestId('messages-next').click();
  await expect(row(page, 3, 699)).toBeVisible();
  expect(search(page).get('partition')).toBe('3');
  expect(asked.at(-1)).toContain('partition=3');
  expect(asked.at(-1)).not.toContain('partition=all');
});

test('a filter on a field through `where` says that nothing there is JSON, for every operator and in the group OU', async ({ page }) => {
  const url = (where: unknown) => `/c/atelier/t/legacy-events?tab=messages&partition=0&offset=0&where=${encodeURIComponent(JSON.stringify(where))}`;
  for (const where of [
    { and: [{ on: 'field', name: 'customer.country', op: 'eq', value: 'FR' }] },
    { and: [{ on: 'field', name: 'amount', op: 'gt', value: '10' }] },
    { and: [{ on: 'field', name: 'customer.country', op: 'absent' }] },
    { and: [{ on: 'value', op: 'fields_contain', value: 'FR' }] },
    { or: [{ on: 'field', name: 'a', op: 'eq', value: '1' }, { on: 'field', name: 'b', op: 'present' }] },
  ]) {
    await openReading(page, url(where));
    await expect(page.getByTestId('messages-not-json'), JSON.stringify(where)).toContainText('n’était pas du JSON');
    // « Que faire ? » says why a field finds nothing there.
    await expect(page.getByTestId('side-panel'), JSON.stringify(where)).toContainText('Les valeurs ne sont pas du JSON : chercher un texte dans la valeur plutôt qu’un champ.');
    await expect(rows(page)).toHaveCount(0);
  }
  // A filter that does not look into the fields has nothing to say of JSON.
  await openReading(page, url({ and: [{ on: 'key', op: 'null' }] }));
  await expect(status(page)).toBeVisible();
  await expect(page.getByTestId('messages-not-json')).toHaveCount(0);
});

test('another topic leaves `where` and `tail` of the first', async ({ page }) => {
  const where = encodeURIComponent(JSON.stringify({ and: [{ on: 'message', op: 'tombstone' }] }));
  await page.goto(`/c/atelier/messages?topic=clickstream&partition=0&where=${where}&tail=1&key=k-1`);
  await expect(page.getByTestId('messages-say-topic')).toContainText('clickstream');
  expect(search(page).get('where')).not.toBeNull();
  expect(search(page).get('tail')).toBe('1');
  const topics = await openPiece(page, 'topic');
  await topics.getByTestId('messages-topic-search').fill('orders');
  await topics.getByTestId('messages-topic-orders').click();
  await expect(page).toHaveURL(/topic=orders/);
  for (const k of ['where', 'tail', 'key', 'partition']) expect(search(page).get(k), k).toBeNull();
});

test('the filters read before are the account\'s, on this topic of this cluster, stay in the tab, and go at the logout', async ({ page }) => {
  const keyOf = (page: Page) => page.evaluate(() => Object.keys(sessionStorage).filter((k) => k.startsWith('koncierge.messages.filters')));
  await page.goto(OPEN);
  await filterBlock(page, 'key', 'k-17');
  await (await openPiece(page, 'where')).getByTestId('messages-where-value').press('Control+Enter');
  await expect.poll(() => keyOf(page).then((k) => k.length)).toBe(1);

  // In this tab, under the account, the cluster and the topic: nothing in the storage of the browser.
  const keys = await keyOf(page);
  expect(keys).toHaveLength(1);
  expect(keys[0]).toContain('admin');
  expect(keys[0]).toContain('atelier');
  expect(keys[0]).toContain('clickstream');
  expect(await page.evaluate(() => localStorage.getItem('koncierge.messages.filters'))).toBeNull();

  // The up arrow recalls it on the same topic...
  const arrow = async (url: string) => {
    await page.goto(url);
    const value = (await openPiece(page, 'where')).getByTestId('messages-where-value');
    await value.focus();
    await value.press('ArrowUp');
    return value;
  };
  await expect(await arrow(OPEN)).toHaveValue('k-17');
  // ... and not on another topic, nor on another cluster.
  for (const other of ['/c/atelier/t/orders?tab=messages', '/c/banc/t/clickstream?tab=messages']) await expect(await arrow(other), other).toHaveValue('');

  // The logout forgets them: another account in the same tab recalls nothing.
  await page.locator('header details.user summary').click();
  await page.getByRole('button', { name: 'Se déconnecter' }).click();
  await expect(page.getByRole('heading', { name: 'Connexion' })).toBeVisible();
  expect(await keyOf(page)).toEqual([]);
  await login(page, 'dpo');
  await expect(await arrow(OPEN)).toHaveValue('');
});

test('a browser that keeps nothing does not stop the form: reading and recalling go on without a history', async ({ page }) => {
  await page.addInitScript(() => {
    const refuse = () => {
      throw new DOMException('blocked', 'SecurityError');
    };
    Object.defineProperty(window, 'sessionStorage', { get: refuse });
  });
  const errors: string[] = [];
  page.on('pageerror', (e) => errors.push(e.message));
  await page.goto(OPEN);
  await filterBlock(page, 'key', 'k-17');
  const read = page.waitForResponse((r) => r.url().includes('/messages?') && r.ok());
  await (await openPiece(page, 'where')).getByTestId('messages-where-value').press('Control+Enter');
  await read;
  await expect(page.getByTestId('messages-top-verdict')).not.toContainText('Rien n’est lu');
  expect(search(page).get('key')).toBe('k-17');
  // The arrow has nothing to recall, and says nothing: the field is as it was.
  const again = (await openPiece(page, 'where')).getByTestId('messages-where-value');
  await again.press('ArrowUp');
  await expect(again).toHaveValue('k-17');
  expect(errors).toEqual([]);
});

test('a link that carries the last N and an offset fills the form and reads nothing', async ({ page }) => {
  const asked = readsOf(page);
  await page.goto(`${OPEN}&partition=3&offset=500&last=50`);
  await expect(page.getByTestId('messages-say-what')).toContainText('les 50 derniers');
  await expect(page.getByTestId('messages-read')).toBeEnabled();
  await page.waitForTimeout(700);
  expect(asked).toEqual([]);
  await expect(page.getByTestId('messages-top-verdict')).toContainText('Rien n’est lu');
  // The same address without `last` is a partition and an offset: it reads.
  await page.goto(`${OPEN}&partition=3&offset=500&view=table`);
  await expect(row(page, 3, 599)).toBeVisible();
  await expect(status(page)).toContainText('100 messages lus');
  expect(asked.length).toBe(1);
});

test('the cost says how many brokers the partitions are led by, from what the collection knows', async ({ page }) => {
  const est = page.waitForResponse((r) => r.url().includes('/messages/estimate?') && r.status() === 200);
  await page.goto(OPEN);
  // Asked again: the body of the answer that the page took goes with a page that is opened anew.
  const { brokers, partitions } = await (await page.request.get((await est).url())).json();
  expect(partitions).toBe(12);
  expect(brokers).toBeGreaterThan(0);
  await expect(part(page)).toContainText(new RegExp(`12 partitions, sur ${brokers} brokers?`));
});

// A reading that proves little (the simulator reaches no budget: the page is the real one, told as stopped on its page of 500).
const nothing = (page: Page) =>
  page.route(/\/topics\/orders\/messages\?/, (route) => route.fulfill({ json: { items: [], from: 0, next: 500, scanned: 500, stopped: 'limit' } }));
const WHERE = JSON.stringify({ and: [{ on: 'message', op: 'size_ge', value: String(16 * 1024) }] });

test('a filter that finds nothing offers to remove its conditions, a block can go alone, and nothing is read by itself', async ({ page }) => {
  await nothing(page);
  const asked = readsOf(page);
  await openReading(page, `/c/demo/t/orders?tab=messages&partition=2&offset=0&key=C0&where=${encodeURIComponent(WHERE)}`);
  await expect(page.getByTestId('messages-top-verdict')).toContainText('Rien trouvé');
  await expect(page.getByTestId('messages-empty')).toBeVisible();
  const before = asked.length;

  // The last block goes alone from the panel of the conditions; the others stay. Nothing is read: « Lire » does.
  const panel = await openPiece(page, 'where');
  await panel.getByTestId('messages-where-line').getByRole('listitem').filter({ hasText: '16 Kio' }).getByRole('button').last().click();
  await expect(page).not.toHaveURL(/where=/);
  expect(search(page).get('key')).toBe('C0');
  expect(search(page).get('partition')).toBe('2');
  await expect(panel.getByTestId('messages-where-value')).toHaveValue('C0');
  await closePiece(page, 'where');
  await page.waitForTimeout(300);
  expect(asked.length).toBe(before);

  // The way out of the empty reading takes every condition off, and reads nothing either.
  await page.getByTestId('messages-none-clear').click();
  await expect(page).not.toHaveURL(/key=/);
  expect(search(page).get('partition')).toBe('2');
  await page.waitForTimeout(300);
  expect(asked.length).toBe(before);
});

test('« Exporter » can be used on a partition read, and says why it is off and how to turn it on when not', async ({ page }) => {
  // Nothing read: nothing to export.
  await page.goto(OPEN);
  await expect(page.getByTestId('messages-read')).toBeEnabled();
  await expect(page.getByTestId('export-button')).toHaveCount(0);
  // On « Toutes » the export is off: it says why, and what to do.
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('100 messages lus');
  await expect(page.getByTestId('export-button')).toBeDisabled();
  await expect(page.getByTestId('export-button')).toHaveAttribute('title', /choisissez-en une, puis exportez/);

  // On a partition read, the button is active.
  await page.goto(`${OPEN}&partition=3&offset=0`);
  await expect(rows(page).first()).toBeVisible();
  await expect(page.getByTestId('export-button')).toBeEnabled();
});
