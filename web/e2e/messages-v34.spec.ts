import { test, expect, type Page } from '@playwright/test';
import { baseURL } from './ports';
import { act, login } from './helpers';
import { closePiece, openPiece } from './messages-ask';

// The awkward states of the screen Messages and of the pane Messages of a topic (v34, lot D4, step e11): no topic chosen, bytes that
// nothing decodes, a reading refused, a past date. Each one says what happens and why, and reads nothing it should not.
// The topics a test needs are written once on `atelier` (open to actions), under a name of their own.
const stamp = Date.now().toString(36);
const LOST = `v34lost.${stamp}`;
const MIXED = `v34mixed.${stamp}`;
const rows = (page: Page) => page.locator('[data-testid^="message-row-"]');

let seeded: Promise<void> | undefined;
async function seed(page: Page) {
  // The header of the registry, then an identifier the registry does not have: nothing there can be decoded.
  await act(page, { kind: 'topic.create', topic: LOST, partitions: 1, replication: 3 });
  for (const k of ['u1', 'u2']) await act(page, { kind: 'message.produce', topic: LOST, partition: 0, key: k, value: '\u0000\u0000\u0000\u0000czebra' });
  // A message that reads, then one that begins like JSON and is not.
  await act(page, { kind: 'topic.create', topic: MIXED, partitions: 1, replication: 3 });
  await act(page, { kind: 'message.produce', topic: MIXED, partition: 0, key: 'ok', value: JSON.stringify({ order: 'o-1', amount: 12 }) });
  await act(page, { kind: 'message.produce', topic: MIXED, partition: 0, key: 'bad', value: '{"order": ' });
}

test('no topic chosen: one word says what to do, the actions of the bar are shut, and nothing is read', async ({ page }) => {
  await login(page);
  const reads: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/api/') && r.url().includes('/messages?')) reads.push(r.url());
  });
  await page.goto('/c/atelier/messages');
  await expect(page.getByTestId('messages-pick')).toContainText('topics sur ce cluster');
  await expect(page.getByTestId('messages-say-topic')).toContainText('un topic');
  // « Lire » is shut and says what to do; what needs a reading is not offered at all.
  await expect(page.getByTestId('messages-read')).toBeDisabled();
  await expect(page.getByTestId('messages-read')).toHaveAttribute('title', 'Choisissez d’abord un topic.');
  await expect(page.getByTestId('messages-save-action')).toHaveCount(0);
  await expect(page.getByRole('button', { name: /^Exporter/ })).toHaveCount(0);
  await page.waitForTimeout(500);
  expect(reads).toEqual([]);
});

test.describe('bytes that nothing decodes', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
    seeded ??= seed(page);
    await seeded;
  });

  test('all of them: one banner says so, with the reason in French', async ({ page }) => {
    await page.goto(`/c/atelier/messages?topic=${LOST}&partition=0&offset=0`);
    // The banner is the verdict of the reading; the reason is on the line of each message.
    await expect(page.getByTestId('messages-top')).toContainText('2 messages lus');
    await expect(page.getByTestId('messages-top')).toContainText('aucun n’est lisible');
    for (const offset of [0, 1]) await expect(page.getByTestId(`message-row-0-${offset}`)).toContainText('le message et son schéma ne vont pas ensemble');
  });

  test('one among others: the line of the message is marked, the others are not', async ({ page }) => {
    await page.goto(`/c/atelier/messages?topic=${MIXED}&partition=0&offset=0`);
    await expect(rows(page)).toHaveCount(2);
    await expect(page.getByTestId('messages-top')).not.toContainText('aucun n’est lisible');
    await expect(page.getByTestId('messages-top')).toContainText('1 JSON cassé');
    await expect(page.getByTestId('message-row-0-1')).toHaveClass(/\bwarn\b/);
    await expect(page.getByTestId('message-row-0-0')).not.toHaveClass(/\b(warn|bad)\b/);
    await page.getByTestId('message-row-0-1').click();
    await expect(page.getByTestId('message-row-0-1')).toContainText('JSON invalide à la ligne 1');
    await expect(page.getByTestId('message-row-0-0')).not.toContainText('JSON invalide');
  });
});

test('a reading refused: an account that only reads sees the reason, the writing is shut with its own, and no message is asked', async ({ browser }) => {
  const context = await browser.newContext({ baseURL, locale: 'fr-FR' });
  const page = await context.newPage();
  const reads: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/api/') && r.url().includes('/messages?')) reads.push(r.url());
  });
  await login(page, 'supa');
  await page.goto('/c/atelier/messages?topic=orders&partition=0');
  await expect(page.getByTestId('messages-denied')).toContainText('Votre rôle : lecteur');
  await expect(page.getByTestId('messages-denied')).toContainText('il faut opérateur');
  await expect(page.getByTestId('messages-read')).toBeDisabled();
  await expect(page.getByTestId('messages-produce-closed')).toBeVisible();
  await expect(page.getByTestId('messages-save-action')).toHaveCount(0);
  expect(reads).toEqual([]);
  await context.close();
});

test('a past date: the strip is of that date, the messages are the current log, and the live follow is shut with its reason', async ({ page }) => {
  await login(page);
  // A date the server gives (the moment of the last collection of the cluster), not the clock of the test.
  const { at } = await (await page.request.get('/api/v1/clusters/banc/summary')).json();
  await page.goto(`/c/banc/t/clickstream?tab=messages&at=${at}`);
  await expect(page.getByTestId('messages-past')).toContainText('log actuel');
  // The follow is shut at its choice, which says why; an address that asks for it anyway finds the reading shut with the same reason.
  const panel = await openPiece(page, 'what');
  await expect(panel.getByTestId('messages-how-tail')).toBeDisabled();
  await expect(panel.getByTestId('messages-how-tail-why')).toContainText('rien à suivre');
  await page.goto(`/c/banc/t/clickstream?tab=messages&at=${at}&tail=1`);
  await expect(page.getByTestId('messages-read')).toBeDisabled();
  await expect(page.getByTestId('messages-read')).toHaveAttribute('title', /rien à suivre/);
});

// The criteria of the screen Messages and of the pane Messages of a topic in the browser (v34, lot D4, step e14): the first screen, the
// commands, and the same content in the two hosts. The topic `orders` of the cluster `banc` is read in both.
const HOSTS = [
  ['the screen Messages', '/c/banc/messages?topic=orders&partition=0'],
  ['the pane of the topic', '/c/banc/t/orders?tab=messages&partition=0'],
] as const;
// What a row, a table body, the strip, the frame or a side panel repeats is not counted: the commands of the work zone only.
// One chip and one button per partition of the topic: repeated by the data, like rows.
// The panes of an object are frame navigation: line 2 (menu-band) until L1a, the object line (object-tabs) since.
const REPEATED = 'tbody, li.message, [data-testid="time-rows"], [data-testid="menu-band"], [data-testid="object-tabs"], [data-testid="side-panel"], [data-testid^="messages-filter-part-"], [data-testid^="messages-partition-"], [data-testid^="message-row-"], [data-testid^="message-pick-"]';
// The cost of the reading is asked asynchronously: said, or a dash.
const costDrawn = (page: Page) => expect(page.getByTestId('messages-cost').locator('b')).not.toBeEmpty();

for (const [host, address] of HOSTS) {
  test.describe(host, () => {
    test.beforeEach(async ({ page }) => {
      await login(page);
      await page.setViewportSize({ width: 1440, height: 900 });
      await page.goto(address);
      await expect(page.getByTestId('messages-say')).toBeVisible();
    });

    test('the form of the reading and its button are in the first screen of 1440 x 900', async ({ page }) => {
      for (const id of ['messages-say', 'messages-read']) {
        const box = await page.getByTestId(id).boundingBox();
        expect(box, id).not.toBeNull();
        expect(box!.y + box!.height, `bottom of ${id}`).toBeLessThanOrEqual(900);
      }
    });

    test('35 commands at most in the first screen, the rows aside', async ({ page }) => {
      const n = await page
        .getByTestId('screen')
        .locator('button:visible, a:visible, input:visible, select:visible')
        .evaluateAll((els, repeated) => els.filter((e) => !e.closest(repeated) && e.getBoundingClientRect().top < 900).length, REPEATED);
      expect(n, 'visible commands').toBeGreaterThan(0);
      expect(n, 'visible commands').toBeLessThanOrEqual(35);
    });
  });
}

test('the two hosts hold the same blocks: the form of the reading has the same identifiers, and the folds are in both', async ({ page }) => {
  await login(page);
  await page.setViewportSize({ width: 1440, height: 900 });
  const seen: string[][] = [];
  for (const [, address] of HOSTS) {
    await page.goto(address);
    await expect(page.getByTestId('messages-say')).toBeVisible();
    await costDrawn(page);
    await openPiece(page, 'what');
    await expect(page.locator('[data-testid="messages-day-curve"], [data-testid="messages-day-unknown"]').first()).toBeVisible();
    // The topic is a piece of the screen only, who reads it a piece of the topic only; the pictograms follow the width.
    const ids = await page.locator('[data-testid="messages-say"], [data-testid="messages-panel-what"]').evaluateAll((els) =>
      els.flatMap((f) => [f, ...f.querySelectorAll('[data-testid]')].map((e) => e.getAttribute('data-testid')!)),
    );
    seen.push(ids.filter((id) => !['messages-say-topic', 'messages-say-readers', 'messages-say-icon'].includes(id)).sort());
    await closePiece(page, 'what');
    // The saved readings and the analysis of the keys are panes, the same in both.
    for (const [pane, block] of [['keys', 'keys-ask'], ['saved', 'saved-reads']]) {
      await page.getByTestId(`messages-mode-${pane}`).click();
      await expect(page.getByTestId(block)).toBeVisible();
    }
  }
  expect(seen[0].length, 'the form has parts').toBeGreaterThan(5);
  expect(seen[0]).toEqual(seen[1]);
});
