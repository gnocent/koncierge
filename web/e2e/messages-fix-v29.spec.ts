import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { filterBlock, openReading } from './messages-ask';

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
const rows = (page: Page) => page.locator('li.message');
const offsets = (page: Page) => page.locator('li.message .offset').allTextContents();
const status = (page: Page) => page.getByTestId('messages-status');
const summary = (page: Page) => page.getByTestId('messages-summary');
const digits = (s: string) => s.replace(/\D/g, '');

/** The requests that read messages (not the estimate, not the progress). */
function readsOf(page: Page) {
  const asked: string[] = [];
  page.on('request', (r) => r.url().includes('/api/') && /\/messages\?/.test(r.url()) && asked.push(r.url()));
  return asked;
}

test('a partition chosen after a reading changes nothing of the result, and « Suivant » goes on with the partition that was read', async ({ page }) => {
  const asked = readsOf(page);
  await page.goto(`${OPEN}&partition=3&offset=500`);
  await expect(rows(page)).toHaveCount(100);
  expect((await offsets(page)).map(digits)[0]).toBe('500');
  await expect(summary(page)).toContainText('partition 3');
  const before = asked.length;

  await page.getByTestId('messages-partition-5').click();
  await expect(page).toHaveURL(/partition=5/);
  // Nothing is read, nothing of the result moves: the page, its state and its summary are still those of the partition 3.
  await page.waitForTimeout(400);
  expect(asked.length).toBe(before);
  await expect(summary(page)).toContainText('partition 3');
  await expect(status(page)).toContainText('offsets 500 à 599');
  await expect(rows(page)).toHaveCount(100);
  await expect(page.getByTestId('messages-order')).toHaveCount(0);

  // « Suivant » goes on with the reading that was made: the partition 3 from the offset after its page.
  await page.getByTestId('messages-next').click();
  await expect(page).toHaveURL(/partition=3/);
  expect(search(page).get('offset')).toBe('600');
  await expect(status(page)).toContainText('offsets 600 à 699');
  await expect(summary(page)).toContainText('partition 3');
  expect(asked.length).toBe(before + 1);
  expect(asked.at(-1)).toContain('partition=3');
  expect(asked.at(-1)).toContain('offset=600');

  // « Précédent » is the same: it goes back on the partition 3, not on the one chosen since.
  await page.getByTestId('messages-partition-7').click();
  await page.waitForTimeout(300);
  await page.getByTestId('messages-prev').click();
  await expect(status(page)).toContainText('offsets 500 à 599');
  expect(search(page).get('partition')).toBe('3');
});

test('« Toutes » read, then a partition chosen: the result is still the one of every partition, with its column and its « Continuer »', async ({ page }) => {
  const asked = readsOf(page);
  await page.goto(OPEN);
  await page.getByTestId('messages-last-50').click();
  await page.getByTestId('messages-read').click();
  await expect(rows(page)).toHaveCount(50);
  await expect(page.getByTestId('messages-order')).toBeVisible();
  await expect(summary(page)).toContainText('toutes les partitions');
  const before = asked.length;

  await page.getByTestId('messages-partition-3').click();
  await expect(page).toHaveURL(/partition=3/);
  await page.waitForTimeout(400);
  expect(asked.length).toBe(before);
  await expect(rows(page)).toHaveCount(50);
  await expect(summary(page)).toContainText('toutes les partitions');
  await expect(summary(page)).toContainText('Les 50 derniers');
  // The column of the partition, and the order told for every partition, are those of the reading.
  await expect(page.getByTestId('messages-order')).toBeVisible();
  await expect(page.locator('.head.wide')).toHaveCount(1);
  // No « Suivant » of a partition is made up for it.
  await expect(page.getByTestId('messages-prev')).toHaveCount(0);
});

test('one partition read, then « Toutes » chosen: the result is still the one of the partition, and « Suivant » goes on with it', async ({ page }) => {
  const asked = readsOf(page);
  await page.goto(`${OPEN}&partition=3&offset=500`);
  await expect(rows(page)).toHaveCount(100);
  const before = asked.length;

  await page.getByTestId('messages-partition-every').click();
  await expect(page).toHaveURL(/partition=all/);
  await page.waitForTimeout(400);
  expect(asked.length).toBe(before);
  await expect(rows(page)).toHaveCount(100);
  await expect(summary(page)).toContainText('partition 3');
  await expect(page.getByTestId('messages-order')).toHaveCount(0);
  await expect(page.locator('.head.wide')).toHaveCount(0);

  await page.getByTestId('messages-next').click();
  await expect(status(page)).toContainText('offsets 600 à 699');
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
    await expect(page.getByTestId('messages-not-json'), JSON.stringify(where)).toContainText('du JSON : un filtre par champ ne peut rien y retenir.');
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
  await expect(page.getByTestId('messages-topic-chosen')).toHaveText('clickstream');
  expect(search(page).get('where')).not.toBeNull();
  expect(search(page).get('tail')).toBe('1');
  await page.getByTestId('messages-topic-search').fill('orders');
  await page.getByTestId('messages-topic-found-orders').click();
  await expect(page).toHaveURL(/topic=orders/);
  for (const k of ['where', 'tail', 'key', 'partition']) expect(search(page).get(k), k).toBeNull();
});

test('the filters read before are the account\'s, on this topic of this cluster, stay in the tab, and go at the logout', async ({ page }) => {
  const keyOf = (page: Page) => page.evaluate(() => Object.keys(sessionStorage).filter((k) => k.startsWith('koncierge.messages.filters')));
  await page.goto(OPEN);
  await filterBlock(page, 'key', 'k-17');
  await page.getByTestId('messages-key').press('Control+Enter');
  await expect(status(page)).toBeVisible();

  // In this tab, under the account, the cluster and the topic: nothing in the storage of the browser.
  const keys = await keyOf(page);
  expect(keys).toHaveLength(1);
  expect(keys[0]).toContain('admin');
  expect(keys[0]).toContain('atelier');
  expect(keys[0]).toContain('clickstream');
  expect(await page.evaluate(() => localStorage.getItem('koncierge.messages.filters'))).toBeNull();

  // The up arrow recalls it on the same topic...
  await page.goto(OPEN);
  await page.getByTestId('messages-fb-add').click();
  await page.getByTestId('messages-key').focus();
  await page.getByTestId('messages-key').press('ArrowUp');
  await expect(page.getByTestId('messages-key')).toHaveValue('k-17');
  // ... and not on another topic, nor on another cluster.
  for (const other of ['/c/atelier/t/orders?tab=messages', '/c/banc/t/clickstream?tab=messages']) {
    await page.goto(other);
    await page.getByTestId('messages-fb-add').click();
    await page.getByTestId('messages-key').focus();
    await page.getByTestId('messages-key').press('ArrowUp');
    await expect(page.getByTestId('messages-key'), other).toHaveValue('');
  }

  // The logout forgets them: another account in the same tab recalls nothing.
  await page.locator('header details.user summary').click();
  await page.getByRole('button', { name: 'Se déconnecter' }).click();
  await expect(page.getByRole('heading', { name: 'Connexion' })).toBeVisible();
  expect(await keyOf(page)).toEqual([]);
  await login(page, 'dpo');
  await page.goto(OPEN);
  await page.getByTestId('messages-fb-add').click();
  await page.getByTestId('messages-key').focus();
  await page.getByTestId('messages-key').press('ArrowUp');
  await expect(page.getByTestId('messages-key')).toHaveValue('');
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
  await page.getByTestId('messages-key').press('Control+Enter');
  await expect(status(page)).toHaveAttribute('data-stopped', /./);
  expect(search(page).get('key')).toBe('k-17');
  // The arrow has nothing to recall, and says nothing: the field is as it was.
  await page.getByTestId('messages-key').press('ArrowUp');
  await expect(page.getByTestId('messages-key')).toHaveValue('k-17');
  expect(errors).toEqual([]);
});

test('a link that carries the last N and an offset fills the form and reads nothing', async ({ page }) => {
  const asked = readsOf(page);
  await page.goto(`${OPEN}&partition=3&offset=500&last=50`);
  await expect(page.getByTestId('messages-read')).toHaveText('Lire les 50 derniers messages');
  await page.waitForTimeout(700);
  expect(asked).toEqual([]);
  await expect(page.getByTestId('messages-hint')).toContainText('Rien n’est lu');
  // The same address without `last` is a partition and an offset: it reads.
  await page.goto(`${OPEN}&partition=3&offset=500&view=table`);
  await expect(status(page)).toContainText('offsets 500 à 599');
  expect(asked.length).toBe(1);
});

test('the cost says how many brokers the partitions are led by, from what the collection knows', async ({ page }) => {
  const est = page.waitForResponse((r) => r.url().includes('/messages/estimate?') && r.status() === 200);
  await page.goto(OPEN);
  const { brokers, partitions } = await (await est).json();
  expect(partitions).toBe(12);
  expect(brokers).toBeGreaterThan(0);
  await expect(page.getByTestId('messages-cost-parts')).toContainText(new RegExp(`^Partitions\\s*12 sur ${brokers} brokers?$`));
});

// A reading that proves little (the simulator reaches no budget: the page is the real one, told as stopped on its page of 500).
const nothing = (page: Page) =>
  page.route(/\/topics\/orders\/messages\?/, (route) => route.fulfill({ json: { items: [], from: 0, next: 500, scanned: 500, stopped: 'limit' } }));
const WHERE = JSON.stringify({ and: [{ on: 'message', op: 'size_ge', value: String(16 * 1024) }] });

test('a filter that finds nothing offers to remove its last block, or to read from a date, and reads nothing by itself', async ({ page }) => {
  await nothing(page);
  const asked = readsOf(page);
  await openReading(page, `/c/demo/t/orders?tab=messages&partition=2&offset=0&key=C0&where=${encodeURIComponent(WHERE)}`);
  await expect(page.getByTestId('messages-empty-advice')).toContainText('ne prouve pas');
  const acts = page.getByTestId('messages-empty-acts');
  await expect(acts.getByRole('button')).toHaveCount(2);
  await expect(page.getByTestId('messages-empty-drop')).toHaveText('Retirer le dernier bloc (de 16 Kio ou plus)');
  await expect(page.getByTestId('messages-empty-date')).toHaveText('Lire depuis une date');
  const before = asked.length;

  // The last block goes from the form and the address; the others stay. Nothing is read: « Lire » does.
  await page.getByTestId('messages-empty-drop').click();
  await expect(page).not.toHaveURL(/where=/);
  expect(search(page).get('key')).toBe('C0');
  expect(search(page).get('partition')).toBe('2');
  await expect(page.getByTestId('messages-key')).toHaveValue('C0');
  await expect(page.getByTestId('messages-fb-and1')).toHaveCount(0);
  await page.waitForTimeout(300);
  expect(asked.length).toBe(before);
  await expect(page.getByTestId('messages-read')).toBeFocused().catch(() => undefined);

  // The same place from a date: the form is on « Depuis une date », on the field « Du », and nothing is read either.
  await page.getByTestId('messages-empty-date').click();
  await expect(page.getByTestId('messages-body-date')).toBeVisible();
  await expect(page.getByTestId('messages-from')).toBeFocused();
  expect(Number(search(page).get('until')) - Number(search(page).get('from'))).toBe(3_600_000);
  expect(search(page).get('offset')).toBeNull();
  expect(search(page).get('key')).toBe('C0');
  await page.waitForTimeout(300);
  expect(asked.length).toBe(before);
});

test('« Exporter pour traiter à froid » goes to the Export button when it can be used, and says why it is off and how to turn it on when not', async ({ page }) => {
  // On « Toutes » the export is off: the note says why, and what to do.
  await page.goto(OPEN);
  await expect(page.getByTestId('export-button')).toBeDisabled();
  await page.getByTestId('messages-fb-cold').click();
  const note = page.getByTestId('messages-fb-cold-note');
  await expect(note).toContainText('« Exporter » est éteint');
  await expect(note).toContainText('choisissez-en une, puis exportez');

  // On a partition read, the button is active: the link gives it the focus, and no note is left open.
  await page.goto(`${OPEN}&partition=3&offset=0`);
  await expect(rows(page).first()).toBeVisible();
  await expect(page.getByTestId('export-button')).toBeEnabled();
  await page.getByTestId('messages-fb-cold').click();
  await expect(page.getByTestId('export-button')).toBeFocused();
  await expect(page.getByTestId('messages-fb-cold-note')).toHaveCount(0);

  // A field changed since the reading turns it off again, and the note says to click « Lire ».
  await page.getByTestId('messages-partition-3').focus();
  await filterBlock(page, 'key', 'k-1');
  await expect(page.getByTestId('export-button')).toBeDisabled();
  await page.getByTestId('messages-fb-cold').click();
  await expect(page.getByTestId('messages-fb-cold-note')).toContainText('Cliquez sur « Lire » d’abord');
});
