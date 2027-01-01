import { test, expect, type Page, type Route } from '@playwright/test';
import { after, behind, issue, login, scenario } from './helpers';
import { prefs } from './frame-helpers';
import { piece } from './messages-say';
import { problems } from './physique-helpers';
import { baseURL } from './ports';
import { chooseHow, choosePartitions, filterBlock, openPiece, openReading } from './messages-ask';

const status = (page: Page) => page.getByTestId('messages-status');
const row = (page: Page, offset: number) => page.getByTestId(`message-${offset}`);

/** Unfolds a message. */
const open = (page: Page, offset: number) => row(page, offset).getByRole('button').first().click();

test.beforeEach(async ({ page }) => {
  await login(page);
});

const firstRow = (page: Page, offset: number) => page.getByTestId(`message-row-2-${offset}`);
/** The newest first: the message the group reads next is at the foot of the page, one button away. */
async function firstNextOf(page: Page) {
  await page.getByTestId('messages-next-of-group').click();
  await expect(page.getByTestId('message-next')).toBeVisible();
}
/** What the reading says of itself, and why it stopped: the verdict above the list. */
const firstVerdict = (page: Page) => page.getByTestId('messages-top');
/** The problems of the home of a cluster: the consumer groups that stopped, and the way to the messages where each did. */
async function firstStopped(page: Page, group: string) {
  await problems(page, 'stopped_with_lag');
  await issue(page, 'stopped_with_lag').click();
  await page.locator('.objects li', { hasText: group }).getByTestId('issue-stopped-messages').click();
}

test('orders, partition 2, from offset 100: readable JSON', async ({ page }) => {
  await page.goto('/c/demo/t/orders?tab=messages&partition=2&offset=100');
  // The newest first: the page starts at 199 and goes back to 100.
  await expect(firstRow(page, 199)).toBeVisible();
  await expect(firstRow(page, 200)).toHaveCount(0);
  await expect(status(page)).toContainText('100 messages lus');
  await page.getByTestId('messages-find').fill('O100100');
  await page.getByTestId('messages-find').press('Enter');
  await firstRow(page, 100).click();
  const json = page.getByTestId('message-json');
  // One line per field, its name apart from its value, without any HTML built from the message.
  const field = (name: string) => json.getByRole('listitem').filter({ has: page.locator('.name', { hasText: new RegExp(`^${name}$`) }) });
  await expect(field('order_id').locator('b')).toHaveText('O100100');
  await expect(field('amount').locator('b')).toHaveText(/\d/);
  // Where the page stands in time.
  await expect(page.getByTestId('messages-top-covered')).toBeVisible();
});

test('opening the tab reads nothing: every reading is logged', async ({ page }) => {
  const reads: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/messages?')) reads.push(r.url());
  });
  await page.goto('/c/demo/t/orders?tab=messages');
  await expect(page.getByTestId('messages-before-day')).toBeVisible();
  await expect(page.getByTestId('messages-before')).toContainText('Rien n’est lu avant « Lire ».');
  await page.waitForTimeout(500);
  expect(reads).toEqual([]);
});

test('a click anywhere on the day chooses the date, and « Lire » reads at it', async ({ page }) => {
  await scenario(page);
  const reads: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/messages?')) reads.push(r.url());
  });
  await page.goto('/c/demo/t/orders?tab=messages&partition=3');
  const day = page.getByTestId('messages-before-day');
  await expect(day).toBeVisible();
  const box = (await day.boundingBox())!;
  // Its right end, the quarter hour under way: what was not collected cannot be chosen.
  await day.click({ position: { x: box.width - 2, y: box.height / 2 } });
  await expect(page).toHaveURL(/partition=3.*from=\d+|from=\d+.*partition=3/);
  expect(reads).toEqual([]);
  await page.getByTestId('messages-read').click();
  await expect.poll(() => reads.some((u) => u.includes('partition=3') && u.includes('from='))).toBe(true);
  await expect(firstVerdict(page)).not.toContainText('Rien n’est lu');
});

test('the groups that read the topic are in the list with where they stand, the most behind first', async ({ page }) => {
  await page.goto('/c/banc/t/orders?tab=messages');
  const before = page.getByTestId('messages-before');
  await expect(before).toContainText('Qui le lit, et où il en est');
  const reader = (name: string) => before.locator('.reader').filter({ has: page.locator('b', { hasText: name }) });
  await expect(reader('analytics')).toContainText(/messages? devant lui/);
  await expect(reader('billing')).toContainText('à jour');
  const names = await before.locator('.reader b').allTextContents();
  expect(names.indexOf('analytics')).toBeLessThan(names.indexOf('billing'));
  // There is no strip of offsets, and no button that reads before the position of a group.
  await expect(page.getByTestId('log-strip')).toHaveCount(0);
  await expect(page.locator('[data-testid^="log-read-"]')).toHaveCount(0);
  // Once read, a group that is behind leads to where it stands.
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('lus');
  await piece(page, 'readers').click();
  await page.getByTestId('messages-readers-group').filter({ hasText: 'analytics' }).getByRole('button').click();
  await expect(page).toHaveURL(/partition=\d+.*offset=\d+|offset=\d+.*partition=\d+/);
});

test('a group box before « Lire » is chosen, then starts the sentence at its position without reading', async ({ page }) => {
  const reads: string[] = [];
  page.on('request', (r) => /\/api\/.*\/messages\?/.test(r.url()) && reads.push(r.url()));
  await page.goto('/c/banc/t/orders?tab=messages');
  await page.getByTestId('messages-before-reader-analytics').click();
  await expect(page.getByTestId('messages-pick-group')).toContainText('analytics');
  await page.getByTestId('messages-before-reader-analytics').click();
  await expect(page).toHaveURL(/offset=\d+/);
  expect(reads).toHaveLength(0);
});

test('a group chosen without a partition opens the one where it is most behind, and says so', async ({ page }) => {
  await page.goto('/c/banc/t/orders?tab=messages&group=analytics');
  await expect(page).toHaveURL(/partition=\d+/);
  const p = Number(new URL(page.url()).searchParams.get('partition'));
  await expect(page.getByTestId('messages-why')).toHaveText(`Partition ${p} : celle où analytics est le plus en retard.`);
  await expect(page.locator('nav.crumbs')).toContainText(`partition ${p}`);
  // A partition chosen in the address is in the path, with nothing to explain.
  const q = p === 0 ? 1 : 0;
  await page.goto(`/c/banc/t/orders?tab=messages&group=analytics&partition=${q}`);
  await expect(page).toHaveURL(new RegExp(`partition=${q}`));
  await expect(page.locator('nav.crumbs')).toContainText(`partition ${q}`);
  await expect(page.getByTestId('messages-why')).toHaveCount(0);
});

test('the page of a group and "what is wrong" lead there directly', async ({ page }) => {
  await page.goto('/c/banc/g/analytics?lu=topic:orders');
  await page.getByTestId('group-stop-orders').click();
  await expect(page).toHaveURL(/\/t\/orders\?tab=messages&group=analytics/);
  await firstNextOf(page);
  await expect(page).toHaveURL(/partition=\d+&(offset|around)=167/);

  await page.goto('/c/banc');
  await firstStopped(page, 'analytics');
  await expect(page).toHaveURL(/\/t\/orders\?tab=messages&group=analytics/);
  await firstNextOf(page);
});

test('a dated group goes to its position at that date', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${behind(s)}`);
  await problems(page, 'stopped_with_lag');
  await issue(page, 'stopped_with_lag').click();
  await page.getByTestId('issue-stopped-messages').first().click();
  await expect(page).toHaveURL(/\/t\/orders\?.*tab=messages/);
  await expect(page.getByTestId('messages-past')).toBeVisible();
  await firstNextOf(page);
});

test('a filter says how much was scanned, and the pages go on from next', async ({ page }) => {
  await page.goto('/c/demo/t/orders?tab=messages&partition=2&offset=0');
  await expect(firstRow(page, 99)).toBeVisible();
  await filterBlock(page, 'value', 'paid');
  await page.getByTestId('messages-read').click();
  await expect(page).toHaveURL(/value=paid/);
  // A hundred found: the limit was reached, and the rest is offered.
  await expect(status(page)).toContainText(/^100 trouvés sur [\d\s]+ parcourus/);
  await page.getByTestId('messages-next').click();
  await expect(page).toHaveURL(/value=paid/);
  await expect(page).toHaveURL(/offset=[1-9]/);

  await openReading(page, '/c/demo/t/orders?tab=messages&partition=2&offset=0&value=zzzz');
  await expect(firstVerdict(page)).toContainText('Rien trouvé');
  await expect(firstVerdict(page)).toContainText(/500 jugés/);
  await expect(page.getByTestId('messages-next')).toHaveCount(0);
  await expect(page.getByTestId('messages-end')).toContainText('Fin du log');
});

test('the end of the log is clearly said', async ({ page }) => {
  await page.goto('/c/demo/t/orders?tab=messages&partition=2&offset=490');
  await expect(status(page)).toContainText('10 messages lus');
  await expect(page.getByTestId('messages-next')).toHaveCount(0);
  await expect(page.getByTestId('messages-end')).toContainText('Fin du log à l’offset 500');
});

test('a budget used up says so, and goes on from next', async ({ page }) => {
  const asked: string[] = [];
  await page.route('**/topics/orders/messages*', async (route: Route) => {
    asked.push(route.request().url());
    await route.fulfill({ json: { items: [], from: 0, next: 200000, scanned: 200000, stopped: 'scan' } });
  });
  await openReading(page, '/c/demo/t/orders?tab=messages&partition=2&offset=0&value=rare');
  await expect(firstVerdict(page)).toContainText('Rien trouvé, lecture incomplète');
  await expect(firstVerdict(page)).toContainText(/200\s000 jugés/);
  await expect(firstVerdict(page)).toContainText('limite de messages parcourus');
  await page.getByTestId('messages-next').click();
  await expect(page).toHaveURL(/offset=200000/);
  await expect.poll(() => asked.some((u) => u.includes('offset=200000') && u.includes('value=rare'))).toBe(true);
});

// The simulator never loses a connection: the page is written here, as for the budget above (a reading that
// the real server gives is proven in Go, internal/clusters/messages_unreachable_test.go).
test('a connection lost during a reading says so, apart from the silence of a topic, and goes on from next', async ({ page }) => {
  const stopped = { current: 'disconnected' };
  await page.route('**/topics/orders/messages*', async (route: Route) => {
    await route.fulfill({ json: { items: [], from: 0, next: 12, scanned: 12, stopped: stopped.current } });
  });
  await page.goto('/c/demo/t/orders?tab=messages&partition=2&offset=0');
  await expect(firstVerdict(page)).toContainText('connexion au cluster coupée');
  await expect(firstVerdict(page)).not.toContainText('plus rien n’est venu');
  await expect(page.getByTestId('messages-next')).toBeVisible();
  stopped.current = 'idle';
  await page.getByTestId('messages-next').click();
  await expect(firstVerdict(page)).toContainText('plus rien n’est venu avant la fin du log');
  await expect(firstVerdict(page)).not.toContainText('connexion');
});

// Same remark: a dial that goes on is not produced by the simulator; the Go test proves what the server says of it.
test('a connection not made yet when the reading hands back says which broker, and the next page is offered', async ({ page }) => {
  await page.route('**/topics/orders/messages*', async (route: Route) => {
    await route.fulfill({ json: { items: [], from: 0, next: 0, scanned: 0, stopped: 'connecting', broker: 3 } });
  });
  await page.goto('/c/demo/t/orders?tab=messages&partition=2&offset=0');
  await expect(firstVerdict(page)).toContainText('connexion à un broker non établie');
  await expect(firstVerdict(page)).not.toContainText('plus rien n’est venu');
  await expect(page.getByTestId('messages-error')).toHaveCount(0);
  await expect(page.getByTestId('messages-next')).toBeVisible();
  await expect(firstVerdict(page)).toContainText('broker 3');
});

const secondRow = (page: Page, offset: number, partition: number) => page.getByTestId(`message-row-${partition}-${offset}`);
const secondDetail = (page: Page) => page.getByTestId('message-detail');

test('the whole position is a permalink', async ({ page }) => {
  await openReading(page, '/c/banc/t/orders?tab=messages&group=analytics&partition=4&offset=200&value=paid');
  await expect(status(page)).toContainText('parcourus');
  const url = page.url();
  await page.reload();
  expect(page.url()).toBe(url);
  // Reloaded, the address gives the sentence back filled; the reading comes with « Lire ».
  await expect(status(page)).toHaveCount(0);
  await expect(piece(page, 'where')).toContainText('paid');
  await expect(piece(page, 'partitions')).toContainText('p4');
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('parcourus');
  await expect((await openPiece(page, 'what')).getByTestId('messages-offset')).toHaveValue('200');
});

test('a date is typed like an offset', async ({ page }) => {
  await page.goto('/c/demo/t/orders?tab=messages');
  // Nothing chosen is « Toutes » and « Les derniers »; a date is a mode of its own.
  await expect(page.getByTestId('messages-read')).toBeEnabled();
  await expect(piece(page, 'what')).toContainText('les 100 derniers');
  await expect(piece(page, 'partitions')).toContainText('toutes');
  await chooseHow(page, 'date');
  await expect(page.getByTestId('messages-from')).toBeVisible();
  await choosePartitions(page, 0);
  await expect(page).toHaveURL(/partition=0/);
  await chooseHow(page, 'date');
  await page.getByTestId('messages-from').fill('2020-01-01T00:00');
  await page.getByTestId('messages-from').press('Tab');
  await expect(page).toHaveURL(/from=\d+/);
  await page.getByTestId('messages-read').click();
  // The list draws only the lines in view, the newest first: the top one of the reading from the first offset.
  await expect(secondRow(page, 99, 0)).toBeVisible();
});

test('a value is shown for what it is: binary, cut, with headers, and only as text', async ({ page }) => {
  const value = '<img src=x onerror="document.title=1">';
  await page.route('**/topics/orders/messages*', async (route: Route) => {
    await route.fulfill({
      json: {
        items: [
          { partition: 0, offset: 7, timestamp: Date.now(), key: { text: '', size: 0 }, value: { text: '00000000  00 01 02  |...|', format: 'binary', size: 3 }, headers: { trace: 'abc' } },
          { partition: 0, offset: 8, timestamp: Date.now(), key: { text: 'k', format: 'text', size: 1 }, value: { text: value, format: 'text', size: 900000, truncated: true } },
        ],
        from: 7,
        next: 9,
        scanned: 2,
        stopped: 'end',
      },
    });
  });
  await page.goto('/c/demo/t/orders?tab=messages&partition=0&offset=7');
  await secondRow(page, 7, 0).click();
  await expect(page.getByTestId('message-binary')).toContainText('Format non décodé');
  await expect(page.getByTestId('message-headers')).toContainText('trace');
  await secondRow(page, 8, 0).click();
  await expect(page.getByTestId('message-truncated')).toContainText('Valeur coupée');
  await expect(secondDetail(page)).toContainText('<img src=x');
  await expect(page.locator('main img')).toHaveCount(0);
});

// No message of the simulator nests 32 levels: the answer here is written after the contract (ShownValue of openapi.yaml), as the test
// above does for a value that is cut. A JSON nested deeper than 32 levels is shown compact, as written and as text, and nothing of it is cut:
// the screen says that it is not indented, and says "cut" only when `truncated` is true.
test('a JSON nested too deeply is said not indented, and is said cut only when something is cut', async ({ page }) => {
  const deep = '{"a":'.repeat(40) + '1' + '}'.repeat(40);
  await page.route('**/topics/orders/messages*', async (route: Route) => {
    await route.fulfill({
      json: {
        items: [
          { partition: 0, offset: 7, timestamp: Date.now(), key: { text: 'k', format: 'text', size: 1 }, value: { text: deep, format: 'text', size: deep.length, unindented: true } },
          { partition: 0, offset: 8, timestamp: Date.now(), key: { text: 'k', format: 'text', size: 1 }, value: { text: 'x'.repeat(50), format: 'text', size: 900000, truncated: true } },
        ],
        from: 7,
        next: 9,
        scanned: 2,
        stopped: 'end',
      },
    });
  });
  await page.goto('/c/demo/t/orders?tab=messages&partition=0&offset=7');
  await secondRow(page, 7, 0).click();
  await expect(page.getByTestId('message-unindented')).toContainText(/non indenté\s: trop imbriqué/i);
  await expect(page.getByTestId('message-truncated')).toHaveCount(0);
  await expect(secondDetail(page)).toContainText('{"a":{"a":');
  await secondRow(page, 8, 0).click();
  await expect(page.getByTestId('message-truncated')).toContainText('Valeur coupée');
  await expect(page.getByTestId('message-unindented')).toHaveCount(0);
});

test('a value is copied', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await page.goto('/c/demo/t/orders?tab=messages&partition=2&offset=100');
  await secondRow(page, 199, 2).click();
  await page.getByTestId('copy-menu').click();
  await page.getByTestId('copy-value-only').click();
  await expect(secondDetail(page).getByRole('status')).toContainText('Copié');
  expect(await page.evaluate(() => navigator.clipboard.readText())).toContain('"order_id": "O100199"');
});

test('a message gone by retention is understood', async ({ page }) => {
  await page.route('**/topics/orders/messages*', async (route: Route) => {
    await route.fulfill({
      json: { items: [{ partition: 0, offset: 120, timestamp: Date.now(), key: { text: 'k', format: 'text', size: 1 }, value: { text: 'v', format: 'text', size: 1 } }], from: 100, next: 121, scanned: 1, stopped: 'end' },
    });
  });
  // The log of the partition begins past the offset asked for: retention took it. Above its start, a hole would be compaction.
  await page.route('**/topics/orders/log*', async (route: Route) => {
    const r = await route.fetch();
    const log = await r.json();
    for (const p of log.partitions) if (p.partition === 0) p.start = 120;
    await route.fulfill({ response: r, json: log });
  });
  await page.goto('/c/demo/t/orders?tab=messages&partition=0&offset=100');
  await expect(page.getByTestId('messages-gone')).toContainText('rétention');
  await expect(page.getByTestId('messages-gone')).toContainText('120');
});

test('at a past date the strip follows, the messages stay the current ones, and it says so', async ({ page }) => {
  const s = await scenario(page);
  const logs: string[] = [];
  const reads: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/orders/log')) logs.push(r.url());
    if (r.url().includes('/orders/messages')) reads.push(r.url());
  });
  await page.goto(`/c/demo/t/orders?tab=messages&at=${after(s)}&partition=2&offset=100`);
  await expect(page.getByTestId('messages-past')).toContainText('log actuel');
  await expect(secondRow(page, 199, 2)).toBeVisible();
  expect(logs.some((u) => u.includes(`at=${after(s)}`))).toBe(true);
  expect(reads.every((u) => !u.includes('at='))).toBe(true);
});

test('a reader sees the strip and a clear word, never a message', async ({ browser }) => {
  const context = await browser.newContext({ baseURL, locale: 'fr-FR' });
  const page = await context.newPage();
  const reads: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/messages?')) reads.push(r.url());
  });
  await login(page, 'lecteur');
  await page.goto('/c/demo/t/orders?tab=messages&partition=2&offset=100');
  await expect(page.getByTestId('messages-denied').getByRole('img')).toBeVisible();
  await expect(page.getByTestId('messages-check-role')).toContainText('il faut opérateur');
  await expect(page.getByTestId('messages-check-role')).toHaveAttribute('data-ok', 'false');
  await expect(page.getByTestId('messages-read')).toBeDisabled();
  await expect(page.getByTestId('messages-read')).toHaveAttribute('title', /rôle opérateur/);
  await expect(page.locator('[data-testid^="message-row-"]')).toHaveCount(0);
  expect(reads).toEqual([]);
  expect((await page.request.get('/api/v1/clusters/demo/topics/orders/messages?partition=0')).status()).toBe(403);
  await context.close();
});

test('where the cluster closes the messages, the strip alone and a word', async ({ page }) => {
  await page.route('**/topics/orders/log*', async (route: Route) => {
    const res = await route.fetch();
    await route.fulfill({ response: res, json: { ...(await res.json()), readable: false, enabled: false } });
  });
  await page.goto('/c/demo/t/orders?tab=messages');
  await expect(page.getByTestId('messages-denied').getByRole('img')).toBeVisible();
  await expect(page.getByTestId('messages-check-contents')).toHaveAttribute('data-ok', 'false');
  await expect(page.getByTestId('messages-read')).toBeDisabled();
  await expect(page.getByTestId('messages-read')).toHaveAttribute('title', /fermée sur ce cluster/);
  await expect(page.locator('[data-testid^="message-row-"]')).toHaveCount(0);
});

test('the configuration: what is set first, the rest folded, the sensitive hidden', async ({ page }) => {
  await page.route('**/topics/orders/config*', async (route: Route) => {
    await route.fulfill({
      json: {
        items: [
          { key: 'retention.ms', value: '3600000', source: 'DYNAMIC_TOPIC_CONFIG' },
          { key: 'sasl.jaas.config', value: 'secret', source: 'DYNAMIC_TOPIC_CONFIG', sensitive: true },
          { key: 'cleanup.policy', value: 'delete', source: 'DEFAULT_CONFIG' },
          { key: 'segment.bytes', value: '1073741824', source: 'STATIC_BROKER_CONFIG' },
        ],
      },
    });
  });
  await page.goto('/c/demo/t/orders?tab=config&form=table');
  await expect(page.getByTestId('config-origin-retention.ms')).toHaveText('ce topic');
  await expect(page.getByTestId('config-readable-sasl.jaas.config')).toHaveText('••••••••');
  await expect(page.getByTestId('config-entry-sasl.jaas.config')).not.toContainText('secret');
  await expect(page.getByTestId('config-origin-cleanup.policy')).toHaveText('défaut de Kafka');
  await expect(page.getByTestId('config-origin-segment.bytes')).toHaveText('les brokers');
  await page.getByTestId('config-search').fill('segment');
  await expect(page.getByTestId('config-entry-segment.bytes')).toBeVisible();
  await expect(page.getByTestId('config-entry-retention.ms')).toHaveCount(0);
});

test('with nothing set, the configuration says it; at a past date it says what it knows', async ({ page }) => {
  const s = await scenario(page);
  await page.goto('/c/demo/t/orders?tab=config');
  await expect(page.getByTestId('topic-settings-set')).toContainText('aucun');
  await page.goto(`/c/demo/t/orders?tab=config&at=${after(s)}`);
  await expect(page.getByTestId('topic-settings-top-verdict')).toBeVisible();
  await expect(page.getByTestId('config-edit')).toBeDisabled();
});

test('the partitions tab is a dense table', async ({ page }) => {
  await page.goto('/c/demo/t/orders?tab=partitions&form=table');
  await expect(page.getByTestId('topic-parts-table').locator('tbody tr')).toHaveCount(6);
  await expect(page.getByTestId('partition-row-2')).toContainText('500');
});

test('the page of a broker has its whole configuration', async ({ page }) => {
  await page.goto('/c/demo/b/1?tab=config&view=all');
  // One family is open at a time; the search goes through all of them.
  await expect(page.getByTestId('broker-setting-num.replica.alter.log.dirs.threads')).toBeVisible();
  await page.getByTestId('broker-settings-search').fill('rack');
  await expect(page.getByTestId('broker-setting-broker.rack')).toContainText('dc-a');
  await expect(page.getByTestId('broker-setting-broker.rack')).toContainText('fichier du broker');
  await expect(page.getByTestId('broker-setting-num.replica.alter.log.dirs.threads')).toHaveCount(0);
});

test('the page of a group goes by member, and says the partitions nobody holds', async ({ page }) => {
  await page.goto('/c/banc/g/billing?view=messages');
  // 0.57: view=messages opens the balance of the members: a row per member, its partitions in its sheet.
  await expect(page.getByTestId('balance-member')).toHaveCount(2);
  await expect(page.getByTestId('balance-member').first()).toContainText('billing-');
  await page.getByTestId('balance-member').first().click();
  // The sheet names the partitions of the member instead of counting them: three of them.
  await expect(page.getByTestId('group-member-sheet-count')).toHaveText(/^p\d+,\s*p\d+\s+et\s+p\d+$/);
  await expect(page.getByTestId('group-orphans')).toHaveCount(0);
  // The topic the group reads is named with its partitions, on its lag.
  await page.goto('/c/banc/g/billing?view=topics');
  await expect(page.getByRole('button', { name: 'orders · p0', exact: true })).toBeVisible();

  await page.goto('/c/banc/g/analytics?view=messages');
  await expect(page.getByTestId('balance-member')).toHaveCount(0);
  const orphans = page.getByRole('group', { name: 'Les partitions que personne ne lit et ce qu’il leur reste à lire' });
  await expect(orphans).toContainText('Personne ne lit ces 6 partitions');
  await expect(orphans.getByRole('button', { name: /^Choisir la partition \d de orders$/ })).toHaveCount(6);
  // Where it stopped is a link of the topic, chosen on the first tab of the group.
  await page.goto('/c/banc/g/analytics?lu=topic%3Aorders');
  await expect(page.getByTestId('group-stop-orders')).toContainText('s’est arrêté');
});

test('the words of the messages come in both languages', async ({ page }) => {
  // The mark is on the message the group reads next: the reading starts on it.
  const log = await (await page.request.get('/api/v1/clusters/banc/topics/orders/log?partition=4')).json();
  const next = log.partitions[0].groups.find((g: { group: string }) => g.group === 'analytics').offset;
  await page.goto(`/c/banc/t/orders?tab=messages&group=analytics&partition=4&offset=${next}`);
  const mark = page.getByTestId('message-next');
  const button = page.getByTestId('messages-next-of-group');
  await expect(button).toContainText('prochain message de analytics');
  await button.click();
  await expect(mark).toHaveText('suivant');
  await expect(mark).toHaveAttribute('aria-description', 'prochain message de analytics');
  await prefs(page).lang('en');
  await expect(mark).toHaveText('next');
  await expect(mark).toHaveAttribute('aria-description', 'next message of analytics');
  await expect(button).toContainText('next message of analytics');
  await prefs(page).lang('fr');
  await expect(button).toContainText('prochain message de analytics');
});
