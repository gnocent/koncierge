import { test, expect, type Page, type Route } from '@playwright/test';
import { after, behind, issue, login, scenario } from './helpers';
import { prefs } from './frame-helpers';
import { baseURL } from './ports';
import { filterBlock, openReading } from './messages-ask';

const status = (page: Page) => page.getByTestId('messages-status');
const row = (page: Page, offset: number) => page.getByTestId(`message-${offset}`);

/** Unfolds a message. */
const open = (page: Page, offset: number) => row(page, offset).getByRole('button').first().click();

test.beforeEach(async ({ page }) => {
  await login(page);
});

test('orders, partition 2, from offset 100: readable JSON', async ({ page }) => {
  await page.goto('/c/demo/t/orders?tab=messages&partition=2&offset=100');
  await expect(row(page, 100)).toBeVisible();
  await expect(status(page)).toContainText('100 messages, offsets 100 à 199');
  await open(page, 100);
  const json = page.getByTestId('message-json');
  await expect(json).toContainText('"order_id"');
  await expect(json).toContainText('"O100100"');
  // Indented and coloured, without any HTML built from the message.
  expect(await json.textContent()).toContain('\n  "amount"');
  await expect(json.locator('.key').first()).toBeVisible();
  await expect(json.locator('.number').first()).toBeVisible();
  await expect(page.getByTestId('time-strip')).toBeVisible();
});

test('opening the tab reads nothing: every reading is logged', async ({ page }) => {
  const reads: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/messages?')) reads.push(r.url());
  });
  await page.goto('/c/demo/t/orders?tab=messages');
  await expect(page.getByTestId('time-line-0')).toBeVisible();
  await expect(page.getByTestId('messages-hint')).toBeVisible();
  await page.waitForTimeout(500);
  expect(reads).toEqual([]);
});

test('a click anywhere on a line reads at that date', async ({ page }) => {
  await scenario(page);
  await page.goto('/c/demo/t/orders?tab=messages&win=1h');
  const lane = page.getByTestId('time-line-3');
  await expect(lane).toBeVisible();
  // The track shows a few lines and scrolls the others (v34, D4): the line is brought into its window before it is pointed at.
  await lane.scrollIntoViewIfNeeded();
  // The last tenth of the hour holds the data; the pointer waits for the cursor to answer.
  await expect(async () => {
    const box = (await lane.boundingBox())!;
    await page.mouse.move(box.x + box.width * 0.95, box.y + box.height / 2);
    await expect(page.getByTestId('time-cursor-date')).toBeVisible({ timeout: 500 });
  }).toPass();
  const box = (await lane.boundingBox())!;
  await page.mouse.click(box.x + box.width * 0.95, box.y + box.height / 2);
  await expect(page).toHaveURL(/partition=3.*from=\d+|from=\d+.*partition=3/);
  await expect(status(page)).toBeVisible();
});

test('the groups that read the topic are in the list with their state, the most behind first', async ({ page }) => {
  await page.goto('/c/banc/t/orders?tab=messages');
  await expect(page.getByTestId('log-group-analytics')).toHaveAttribute('data-state', 'stopped');
  await expect(page.getByTestId('log-group-billing')).toHaveAttribute('data-state', 'ok');
  await expect(page.getByTestId('log-groups')).toContainText('Lu par');
  // There is no strip of offsets, and no button that reads before the position of a group.
  await expect(page.getByTestId('log-strip')).toHaveCount(0);
  await expect(page.locator('[data-testid^="log-read-"]')).toHaveCount(0);
  // The list chooses the group shown.
  await page.getByTestId('log-group-billing').click();
  await expect(page).toHaveURL(/group=billing/);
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
  await page.goto('/c/banc/g/analytics?view=messages');
  await page.getByTestId('group-stop-orders').click();
  await expect(page).toHaveURL(/\/t\/orders\?tab=messages&group=analytics/);
  await expect(page.getByTestId('message-next')).toBeVisible();
  await expect(page).toHaveURL(/partition=\d+&offset=167/);

  await page.goto('/c/banc');
  await issue(page, 'stopped_with_lag').click();
  await expect(page).toHaveURL(/\/t\/orders\?tab=messages&group=analytics/);
  await expect(page.getByTestId('message-next')).toBeVisible();
});

test('a dated group goes to its position at that date', async ({ page }) => {
  const s = await scenario(page);
  await page.goto(`/c/demo?at=${behind(s)}`);
  await issue(page, 'stopped_with_lag').click();
  await expect(page).toHaveURL(/\/t\/orders\?.*tab=messages/);
  await expect(page.getByTestId('messages-past')).toBeVisible();
  await expect(page.getByTestId('message-next')).toBeVisible();
});

test('a filter says how much was scanned, and the pages go on from next', async ({ page }) => {
  await page.goto('/c/demo/t/orders?tab=messages&partition=2&offset=0');
  await expect(row(page, 0)).toBeVisible();
  await filterBlock(page, 'value', 'paid');
  await page.getByTestId('messages-read').click();
  await expect(page).toHaveURL(/value=paid/);
  await expect(status(page)).toContainText(/\d+ trouvés? sur \d+ parcourus/);
  await expect(status(page)).toHaveAttribute('data-stopped', 'limit');
  const first = await page.getByTestId('messages-next').isVisible();
  expect(first).toBe(true);
  await page.getByTestId('messages-next').click();
  await expect(page).toHaveURL(/value=paid/);
  await expect(page).toHaveURL(/offset=[1-9]/);

  await openReading(page, '/c/demo/t/orders?tab=messages&partition=2&offset=0&value=zzzz');
  await expect(status(page)).toContainText('0 trouvé sur 500 parcourus');
  await expect(page.getByTestId('messages-end')).toContainText('Fin du log');
  await expect(page.getByTestId('messages-next')).toHaveCount(0);
});

test('the end of the log is clearly said', async ({ page }) => {
  await page.goto('/c/demo/t/orders?tab=messages&partition=2&offset=490');
  await expect(status(page)).toHaveAttribute('data-stopped', 'end');
  await expect(page.getByTestId('messages-end')).toContainText('Fin du log à l’offset 500');
  await expect(page.getByTestId('messages-next')).toHaveCount(0);
});

test('a budget used up says so, and goes on from next', async ({ page }) => {
  const asked: string[] = [];
  await page.route('**/topics/orders/messages*', async (route: Route) => {
    asked.push(route.request().url());
    await route.fulfill({ json: { items: [], from: 0, next: 200000, scanned: 200000, stopped: 'scan' } });
  });
  await openReading(page, '/c/demo/t/orders?tab=messages&partition=2&offset=0&value=rare');
  await expect(status(page)).toContainText('0 trouvé sur 200');
  await expect(status(page)).toContainText('limite de messages parcourus');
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
  await expect(status(page)).toHaveAttribute('data-stopped', 'disconnected');
  await expect(status(page)).toContainText('la connexion au cluster s’est coupée');
  await expect(status(page)).not.toContainText('leader lent');
  await expect(page.getByTestId('messages-next')).toBeVisible();
  stopped.current = 'idle';
  await page.getByTestId('messages-next').click();
  await expect(status(page)).toHaveAttribute('data-stopped', 'idle');
  await expect(status(page)).toContainText('leader lent');
  await expect(status(page)).not.toContainText('connexion');
});

// Same remark: a dial that goes on is not produced by the simulator; the Go test proves what the server says of it.
test('a connection not made yet when the reading hands back says which broker, and the next page is offered', async ({ page }) => {
  await page.route('**/topics/orders/messages*', async (route: Route) => {
    await route.fulfill({ json: { items: [], from: 0, next: 0, scanned: 0, stopped: 'connecting', broker: 3 } });
  });
  await page.goto('/c/demo/t/orders?tab=messages&partition=2&offset=0');
  await expect(status(page)).toHaveAttribute('data-stopped', 'connecting');
  await expect(status(page)).toContainText('la connexion au broker 3 n’est pas établie');
  await expect(status(page)).not.toContainText('leader lent');
  await expect(page.getByTestId('messages-next')).toBeVisible();
  await expect(page.getByTestId('messages-error')).toHaveCount(0);
});

test('the whole position is a permalink', async ({ page }) => {
  await openReading(page, '/c/banc/t/orders?tab=messages&group=analytics&partition=4&offset=200&value=paid');
  await expect(status(page)).toContainText('parcourus');
  const url = page.url();
  await page.reload();
  expect(page.url()).toBe(url);
  // Reloaded, the address gives the form back filled; the reading comes with « Lire ».
  await expect(status(page)).toHaveCount(0);
  await expect(page.getByTestId('messages-value')).toHaveValue('paid');
  await page.getByTestId('messages-read').click();
  await expect(status(page)).toContainText('parcourus');
  await expect(page.getByTestId('messages-offset')).toHaveValue('200');
  await expect(page.getByTestId('log-group-analytics')).toHaveAttribute('aria-pressed', 'true');
});

test('a date is typed like an offset', async ({ page }) => {
  await page.goto('/c/demo/t/orders?tab=messages');
  // Nothing chosen is « Toutes » and « Les derniers »; a date is a mode of its own.
  await expect(page.getByTestId('messages-read')).toBeEnabled();
  await expect(page.getByTestId('messages-read')).toContainText('Lire les 100 derniers');
  await page.getByTestId('messages-how-date').click();
  await expect(page.getByTestId('messages-from')).toBeVisible();
  await page.getByTestId('messages-partition-0').click();
  await expect(page).toHaveURL(/partition=0/);
  await page.getByTestId('messages-from').fill('2020-01-01T00:00');
  await page.getByTestId('messages-read').click();
  await expect(page).toHaveURL(/from=\d+/);
  await expect(row(page, 0)).toBeVisible();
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
  await open(page, 7);
  await expect(page.getByTestId('message-binary')).toContainText('Format non décodé');
  await expect(page.getByTestId('message-headers')).toContainText('trace');
  await open(page, 8);
  await expect(page.getByTestId('message-truncated')).toContainText('Tronqué');
  await expect(row(page, 8)).toContainText('<img src=x');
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
  await open(page, 7);
  await expect(page.getByTestId('message-unindented')).toContainText(/non indenté : trop imbriqué/i);
  await expect(page.getByTestId('message-truncated')).toHaveCount(0);
  await expect(row(page, 7)).toContainText('{"a":{"a":');
  await open(page, 8);
  await expect(page.getByTestId('message-truncated')).toContainText('Tronqué pour l’affichage');
  await expect(page.getByTestId('message-unindented')).toHaveCount(0);
});

test('a value is copied', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await page.goto('/c/demo/t/orders?tab=messages&partition=2&offset=100');
  await open(page, 100);
  await page.getByTestId('copy-value').click();
  await expect(page.getByTestId('copy-value')).toContainText('Copié');
  expect(await page.evaluate(() => navigator.clipboard.readText())).toContain('"order_id": "O100100"');
});

test('a message gone by retention is understood', async ({ page }) => {
  await page.route('**/topics/orders/messages*', async (route: Route) => {
    await route.fulfill({
      json: { items: [{ partition: 0, offset: 120, timestamp: Date.now(), key: { text: 'k', format: 'text', size: 1 }, value: { text: 'v', format: 'text', size: 1 } }], from: 100, next: 121, scanned: 1, stopped: 'end' },
    });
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
  await expect(row(page, 100)).toBeVisible();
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
  await expect(page.getByTestId('time-line-0')).toBeVisible();
  await expect(page.getByTestId('messages-denied')).toContainText('rôle opérateur');
  await expect(page.getByTestId('messages-jump-input')).toBeDisabled();
  await expect(page.getByTestId('messages-jump-why')).toContainText('rôle opérateur');
  await expect(page.getByTestId('messages-form')).toHaveCount(0);
  await expect(page.locator('[data-testid^="log-read-"]')).toHaveCount(0);
  await expect(page.getByTestId('time-line-0')).toBeDisabled();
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
  await expect(page.getByTestId('time-line-0')).toBeVisible();
  await expect(page.getByTestId('messages-denied')).toContainText('fermée sur ce cluster');
  await expect(page.getByTestId('messages-form')).toHaveCount(0);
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
  await page.goto('/c/demo/t/orders?tab=config&view=list');
  await expect(page.getByTestId('config-entry-retention.ms')).toContainText('posé sur le topic');
  await expect(page.getByTestId('config-entry-sasl.jaas.config')).toHaveAttribute('data-sensitive', 'true');
  await expect(page.getByTestId('config-entry-sasl.jaas.config')).not.toContainText('secret');
  await expect(page.getByTestId('config-entry-cleanup.policy')).toHaveCount(0);
  await page.getByTestId('config-rest').click();
  await expect(page.getByTestId('config-entry-cleanup.policy')).toContainText('valeur par défaut');
  await expect(page.getByTestId('config-entry-segment.bytes')).toContainText('fichier du broker');
  await page.getByTestId('config-rest').click();
  // A search looks into what is folded.
  await page.getByTestId('config-search').fill('segment');
  await expect(page.getByTestId('config-entry-segment.bytes')).toBeVisible();
  await expect(page.getByTestId('config-entry-retention.ms')).toHaveCount(0);
});

test('with nothing set, the configuration says it; at a past date it says what it knows', async ({ page }) => {
  const s = await scenario(page);
  await page.goto('/c/demo/t/orders?tab=config&view=list');
  await expect(page.getByTestId('config-nothing-set')).toBeVisible();
  await page.goto(`/c/demo/t/orders?tab=config&view=list&at=${after(s)}`);
  await expect(page.getByTestId('config-past')).toContainText('À cette date');
});

test('the partitions tab is a dense table', async ({ page }) => {
  await page.goto('/c/demo/t/orders?tab=partitions&view=table');
  await expect(page.getByTestId('topic-partitions').locator('tbody tr')).toHaveCount(6);
  await expect(page.getByTestId('partition-row-2')).toContainText('500');
});

test('the page of a broker has its whole configuration', async ({ page }) => {
  await page.goto('/c/demo/b/1?tab=config&view=all');
  await expect(page.getByTestId('config-entry-broker.rack')).toContainText('dc-a');
  await expect(page.getByTestId('config-entry-broker.rack')).toContainText('fichier du broker');
  await page.getByTestId('config-search').fill('rack');
  await expect(page.getByTestId('config-entry-log.dirs')).toHaveCount(0);
});

test('the page of a group goes by member, and says the partitions nobody holds', async ({ page }) => {
  await page.goto('/c/banc/g/billing?view=messages');
  // 0.57: view=messages opens the balance of the members: a row per member, its partitions in its sheet.
  await expect(page.getByTestId('balance-member')).toHaveCount(2);
  await expect(page.getByTestId('balance-member').first()).toContainText('billing-');
  await page.getByTestId('balance-member').first().click();
  await expect(page.getByTestId('group-member-sheet-count')).toHaveText('3 partitions');
  await expect(page.getByTestId('group-orphans')).toHaveCount(0);
  await expect(page.getByTestId('group-topics')).toContainText('orders');

  await page.goto('/c/banc/g/analytics?view=messages');
  await expect(page.getByTestId('balance-member')).toHaveCount(0);
  await expect(page.getByTestId('group-orphans')).toContainText('Partitions sans membre');
  await expect(page.getByTestId('group-orphans').getByTestId('group-partition')).toHaveCount(6);
  await expect(page.getByTestId('group-stop-orders')).toContainText('s’est arrêté');
});

test('the words of the messages come in both languages', async ({ page }) => {
  await page.goto('/c/banc/t/orders?tab=messages&group=analytics');
  await expect(page.getByTestId('message-next')).toHaveText('prochain message de analytics');
  await prefs(page).lang('en');
  await expect(page.getByTestId('message-next')).toHaveText('next message of analytics');
  await prefs(page).lang('fr');
  await expect(page.getByTestId('message-next')).toHaveText('prochain message de analytics');
});
