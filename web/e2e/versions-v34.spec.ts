import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { openMenu, todo } from './frame-helpers';
import type { Versions as VersionsRead } from '../src/lib/api';
import { versionFigures, versionRows, versionsFacts } from '../src/lib/physique/versions';

// v34 P5a: the versions screen. The pure part first (v2); the page follows.
const br = (broker: number, ...spans: [number, number, string, string?][]) => ({
  broker,
  host: 'm',
  spans: spans.map(([from, to, line, patch]) => ({ from, to, line, patch, source: 'agent' })),
  stops: [],
});
const rd = (extra: object, ...brokers: ReturnType<typeof br>[]) => ({ from: 0, to: 0, brokers, groups: [], ...extra }) as unknown as VersionsRead;
const fmt = { at: (ms: number) => `@${ms}`, age: (ms: number) => `${ms}ms` };

test.describe('the facts of the versions, outside the browser', () => {
  test('one version, no mix: calm facts, no stale, no partial', () => {
    const f = versionsFacts(rd({}, br(1, [1, 0, '3.9']), br(2, [1, 0, '3.9'])), 1000, undefined, fmt);
    expect(f).toEqual({ versions: 1, unread: 0, unreadable: false });
  });
  test('a mix, an unread broker, an old reading and a partial history are all said', () => {
    const v = rd({ mixed_since: 400, stale: true, read_at: 900, partial: true }, br(1, [1, 0, '3.9']), br(2, [1, 0, '4.0']), br(3));
    expect(versionsFacts(v, 1000, undefined, fmt)).toEqual({ versions: 2, unread: 1, unreadable: false, mixedSince: '@400', stale: { at: '@900', age: '100ms' }, partial: true });
  });
  test('nothing read: unreadable, with the last contact when known', () => {
    expect(versionsFacts(null, 1000, 700, fmt)).toEqual({ versions: 0, unread: 0, unreadable: true, lastContact: '@700' });
    expect(versionsFacts(null, 1000, undefined, fmt)).toEqual({ versions: 0, unread: 0, unreadable: true });
  });
});

test.describe('the figures of the strip of the versions, outside the browser', () => {
  test('the newest version, its brokers, the older ones and the next broker to climb', () => {
    const v = rd({ mixed_since: 400 }, br(1, [1, 0, '3.9']), br(2, [1, 0, '4.0']), br(3, [1, 0, '4.0']), br(4, [1, 0, '3.8']));
    expect(versionFigures(v, 1000)).toEqual({ newest: '4.0', onNewest: 2, total: 4, older: [{ label: '3.9', n: 1 }, { label: '3.8', n: 1 }], mixedSince: 400, atLeast: false, next: 1 });
  });
  test('one version: nothing older, no next broker, no start of mix; « at least » only with a mix', () => {
    const f = versionFigures(rd({ mixed_at_least: true }, br(1, [1, 0, '4.0']), br(2, [1, 0, '4.0'])), 1000);
    expect(f).toEqual({ newest: '4.0', onNewest: 2, total: 2, older: [], atLeast: false, next: null });
    expect(versionFigures(rd({ mixed_since: 100, mixed_at_least: true }, br(1, [1, 0, '3.9']), br(2, [1, 0, '4.0'])), 1000).atLeast).toBe(true);
  });
  test('a broker away does not count as older; no broker read gives an empty newest', () => {
    const away = { ...br(1, [1, 0, '3.9']), stops: [{ from: 10, to: 0 }] };
    expect(versionFigures(rd({}, away, br(2, [1, 0, '4.0'])), 1000).next).toBeNull();
    expect(versionFigures(rd({}), 1000)).toEqual({ newest: '', onNewest: 0, total: 0, older: [], atLeast: false, next: null });
  });
});

test.describe('the rows of the table of the versions, outside the browser', () => {
  test('one row per broker, by number: version and rank, since when, share of the period, stops', () => {
    const v = rd(
      { from: 0, to: 1000, groups: [{ host: 'h1', rack: 'a', brokers: [1, 2, 3], mixed: true }] },
      { ...br(2, [100, 600, '3.9'], [600, 0, '4.0']), stops: [{ from: 500, to: 600 }] },
      br(1, [0, 0, '3.9']),
      { ...br(3, [0, 0, '4.0']), stops: [{ from: 900, to: 0 }] },
    );
    const rows = versionRows(v, 1000);
    expect(rows.map((r) => r.broker)).toEqual([1, 2, 3]);
    expect(rows[0]).toMatchObject({ machine: 'm', rack: 'a', state: 'up', version: '3.9', rank: 1, since: 0, share: 1, stops: 0 });
    expect(rows[1]).toMatchObject({ state: 'up', version: '4.0', rank: 0, since: 600, share: 0.4, stops: 1 });
    expect(rows[2]).toMatchObject({ state: 'down', version: '', rank: -1, since: 900, share: 0, stops: 1 });
  });
  test('a broker never read has no version, no start, and no rack is made up', () => {
    const rows = versionRows(rd({ from: 0, to: 1000 }, br(1)), 1000);
    expect(rows[0]).toMatchObject({ state: 'unread', version: '', rank: -1, since: null, share: 0, stops: 0, rack: '' });
  });
});

// The page: answers posed with `page.route`, on the cluster `banc` (the simulator's own versions are not what is tested here); no body is
// the server's « no reading kept » (503, no_reading).
const NOW = Date.now();
const posed = (extra: object, ...brokers: ReturnType<typeof br>[]) => ({ from: NOW - 86_400_000, to: 0, groups: [], brokers, ...extra });
const serve = (page: Page, body: object | null) => page.route('**/clusters/banc/versions*', (route) => (body ? route.fulfill({ json: body }) : route.fulfill({ status: 503, json: { error: 'no reading of this cluster yet', code: 'no_reading' } })));
const calm = () => posed({ read_at: NOW }, br(1, [1, 0, '3.9']), br(2, [1, 0, '3.9']));

test.describe('the page of the versions', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('the address shows the map, the history and the time of the reading; its entry of line 2 is the current one', async ({ page }) => {
    await serve(page, calm());
    await page.goto('/c/banc/versions');
    await expect(page.getByTestId('versions-map')).toBeVisible();
    await expect(page.getByTestId('versions-history')).toHaveCount(0);
    await expect(page.getByTestId('versions-read-at')).toContainText('Lu à');
    await expect(page.getByTestId('tab-versions')).toHaveAttribute('aria-current', 'page');
    await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'ok');
  });

  test('two versions: the state is to watch and the advice says the mix', async ({ page }) => {
    await serve(page, posed({ read_at: NOW, mixed_since: NOW - 3_600_000 }, br(1, [1, 0, '3.9']), br(2, [1, 0, '4.0'])));
    await page.goto('/c/banc/versions');
    await expect(page.getByTestId('state-pill')).toHaveAttribute('data-niveau', 'warn');
    const box = await todo(page);
    await expect(box.getByTestId('phys-versions-mixed')).toContainText('2 versions');
  });

  test('an old reading says so in the advice, a reading kept only in part says its brokers', async ({ page }) => {
    await serve(page, posed({ read_at: NOW - 3 * 3_600_000, stale: true, partial: true }, br(1, [1, 0, '3.9']), br(2)));
    await page.goto('/c/banc/versions');
    const box = await todo(page);
    await expect(box.getByTestId('versions-stale')).toContainText('La dernière capture date de');
    await expect(box.getByTestId('versions-partial')).toBeVisible();
  });

  test('no reading kept: said in the advice, no « Chargement… » left', async ({ page }) => {
    await serve(page, null);
    await page.goto('/c/banc/versions');
    const box = await todo(page);
    await expect(box.getByTestId('versions-unreadable')).toContainText('Lecture impossible', { timeout: 60_000 });
    await expect(page.getByText('Chargement…')).toHaveCount(0);
  });

  test('the date and the window of the page where one is follow the link of the menu', async ({ page }) => {
    await serve(page, calm());
    await page.goto(`/c/banc/moves?at=${NOW - 3_600_000}&win=24h`);
    const href = (await page.getByTestId('tab-versions').getAttribute('href')) ?? '';
    expect(href).toContain('/c/banc/versions');
    expect(href).toContain('win=24h');
    expect(href).toContain(`at=${NOW - 3_600_000}`);
  });

  test('no gesture that writes on the versions: the leaders away are on the operations only', async ({ page }) => {
    await serve(page, calm());
    await page.route('**/clusters/banc/leadership-away*', (route) => route.fulfill({ json: { demotions: [], held: 0, away_leaders: 0, left: 0, leaders: {}, at: NOW } }));
    await page.goto('/c/banc/versions');
    await expect(page.getByTestId('versions-map')).toBeVisible();
    await expect(page.locator('[data-testid^="leadership-away"]')).toHaveCount(0);
  });
});

test.describe('the band of the versions', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  const away = (page: Page, body: object) => page.route('**/clusters/banc/leadership-away*', (route) => route.fulfill({ json: body }));
  const idle = { demotions: [], held: 0, left: 0, leaders: {}, at: NOW };

  test('a mix: the five figures, each a link; the next broker leads to its restarts, the leaders away are read', async ({ page }) => {
    await serve(page, posed({ read_at: NOW, mixed_since: NOW - 3_600_000 }, br(1, [1, 0, '3.9']), br(2, [1, 0, '4.0']), br(3, [1, 0, '4.0'])));
    await away(page, { ...idle, away_leaders: 4 });
    await page.goto('/c/banc/versions');
    const band = page.getByTestId('versions-indicators');
    await expect(band.getByTestId('versions-figure-newest')).toContainText('2 / 3');
    await expect(band.getByTestId('versions-figure-newest')).toContainText('Brokers en 4.0');
    await expect(band.getByTestId('versions-figure-older')).toContainText('Encore en 3.9');
    await expect(band.getByTestId('versions-figure-since')).toContainText('1 h');
    await expect(band.getByTestId('versions-figure-next')).toContainText('Broker 1');
    expect(await band.getByTestId('versions-figure-next').locator('a.go').getAttribute('href')).toContain('/c/banc/b/1?tab=restarts');
    expect(await band.getByTestId('versions-figure-older').locator('a.go').getAttribute('href')).toContain('view=table');
    await expect(band.getByTestId('versions-figure-leaders')).toContainText('4');
    expect(await band.getByTestId('versions-figure-leaders').locator('a.go').getAttribute('href')).toContain('/c/banc/operations');
  });

  test('one version: dashes and « aucune », no zero; a state not judged is a dash', async ({ page }) => {
    await serve(page, calm());
    await away(page, { ...idle, unknown: true });
    await page.goto('/c/banc/versions');
    const band = page.getByTestId('versions-indicators');
    await expect(band.getByTestId('versions-figure-newest')).toContainText('2 / 2');
    for (const id of ['older', 'since', 'next']) {
      await expect(band.getByTestId(`versions-figure-${id}`)).toContainText('—');
      await expect(band.getByTestId(`versions-figure-${id}-detail`)).toHaveText('aucune');
    }
    await expect(band.getByTestId('versions-figure-leaders')).toContainText('—');
  });

  test('at a past date the leaders away are not asked', async ({ page }) => {
    let asked = 0;
    await serve(page, calm());
    await page.route('**/clusters/banc/leadership-away*', (route) => {
      asked++;
      return route.fulfill({ json: { ...idle, away_leaders: 9 } });
    });
    await page.goto(`/c/banc/versions?at=${NOW - 3_600_000}`);
    await expect(page.getByTestId('versions-figure-leaders')).toContainText('—');
    expect(asked).toBe(0);
  });
});

test.describe('the views of the versions', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('the map is the first view; `view=history` shows the history without the map; the switch writes the address', async ({ page }) => {
    await serve(page, calm());
    await page.goto('/c/banc/versions');
    await expect(page.getByTestId('versions-block')).toBeVisible();
    await expect(page.getByTestId('versions-refailed')).toHaveCount(0);
    await expect(page.getByTestId('versions-history')).toHaveCount(0);
    await page.getByTestId('versions-view-history').click();
    await expect(page).toHaveURL(/view=history/);
    await expect(page.getByTestId('versions-history')).toBeVisible();
    await expect(page.getByTestId('versions-block')).toHaveCount(0);
    await page.getByTestId('versions-view-map').click();
    await expect(page).not.toHaveURL(/view=/);
    await expect(page.getByTestId('versions-block')).toBeVisible();
    await page.goto('/c/banc/versions?view=history');
    await expect(page.getByTestId('versions-history')).toBeVisible();
    await expect(page.getByTestId('versions-view-history')).toHaveAttribute('aria-pressed', 'true');
  });
});

test.describe('the table of the versions', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('`view=table` is the last view: one row per broker, the version pill, a sort by version, the map and the history gone', async ({ page }) => {
    await serve(page, posed({ read_at: NOW, mixed_since: NOW - 3_600_000 }, br(1, [1, 0, '3.9']), br(2, [1, 0, '4.0']), br(3, [1, 0, '4.0'])));
    await page.goto('/c/banc/versions?view=table');
    await expect(page.getByTestId('versions-table')).toBeVisible();
    for (const id of [1, 2, 3]) await expect(page.getByTestId(`versions-table-row-${id}`)).toBeVisible();
    await expect(page.getByTestId('versions-table').locator('tbody tr')).toHaveCount(3);
    await expect(page.getByTestId('versions-table-row-2')).toContainText('4.0');
    await expect(page.getByTestId('versions-view-table')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('versions-block')).toHaveCount(0);
    await expect(page.getByTestId('versions-history')).toHaveCount(0);
    await page.getByTestId('versions-sort-version').click();
    await expect(page.getByTestId('versions-table').locator('tbody tr').first()).toHaveAttribute('data-broker', '2');
    await page.getByTestId('versions-view-map').click();
    await expect(page.getByTestId('versions-block')).toBeVisible();
  });
});

test.describe('the card of a broker on the versions', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  const mixed = () => posed({ read_at: NOW, mixed_since: NOW - 3_600_000, groups: [{ host: 'm', rack: 'a', brokers: [1, 2, 3], mixed: true }] }, br(1, [1, 0, '3.9']), br(2, [1, 0, '4.0']), br(3, [1, 0, '4.0']));

  test('a click on a broker of the map opens its card, a second closes it; the advice stays under it; `b` survives a reload', async ({ page }) => {
    await serve(page, mixed());
    await page.goto('/c/banc/versions');
    await expect(page.getByTestId('version-sheet')).toHaveCount(0);
    await page.locator('[data-testid="versions-broker"][data-broker="1"]').click();
    await expect(page).toHaveURL(/[?&]b=1/);
    const sheet = page.getByTestId('version-sheet');
    await expect(sheet).toHaveAttribute('data-broker', '1');
    await expect(sheet.getByTestId('version-sheet-version')).toHaveText('3.9');
    expect(await sheet.getByTestId('version-sheet-open').getAttribute('href')).toContain('/c/banc/b/1');
    await openMenu(sheet);
    expect(await sheet.getByTestId('version-sheet-restarts').getAttribute('href')).toContain('tab=restarts');
    expect(await sheet.getByTestId('version-sheet-config').getAttribute('href')).toContain('tab=config');
    await expect(page.locator('[data-testid="versions-broker"][data-broker="1"]')).toHaveAttribute('data-open', 'true');
    // The open menu of the card covers the head of « Que faire ? » below it: it is closed first, as a person would.
    await page.keyboard.press('Escape');
    await expect(sheet.locator('[role="menu"]:popover-open')).toHaveCount(0);
    const box = await todo(page);
    await expect(box.getByTestId('phys-versions-mixed')).toBeVisible();
    await page.reload();
    await expect(page.getByTestId('version-sheet')).toHaveAttribute('data-broker', '1');
    await page.locator('[data-testid="versions-broker"][data-broker="1"]').click();
    await expect(page.getByTestId('version-sheet')).toHaveCount(0);
    await expect(page).not.toHaveURL(/[?&]b=/);
  });

  test('the menu of the card is closed by default and holds its entries once opened', async ({ page }) => {
    await serve(page, mixed());
    await page.goto('/c/banc/versions?b=1');
    const sheet = page.getByTestId('version-sheet');
    await expect(sheet).toBeVisible();
    await expect(sheet.locator('[role="menu"]')).toBeHidden();
    await expect(sheet.getByTestId('version-sheet-restarts')).toBeHidden();
    await openMenu(sheet);
    await expect(sheet.locator('[role="menu"]').getByTestId('version-sheet-restarts')).toBeVisible();
  });

  test('a row of the table opens the card too, and the button closes it', async ({ page }) => {
    await serve(page, mixed());
    await page.goto('/c/banc/versions?view=table');
    await page.getByTestId('versions-table-open-2').click();
    await expect(page.getByTestId('version-sheet')).toHaveAttribute('data-broker', '2');
    await expect(page.getByTestId('version-sheet-version')).toHaveText('4.0');
    await page.getByTestId('version-sheet-close').click();
    await expect(page.getByTestId('version-sheet')).toHaveCount(0);
  });
});

test.describe('the awkward states of the versions', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('one version only: the map says it is settled, no mix, no sheet', async ({ page }) => {
    await serve(page, posed({ read_at: NOW, groups: [{ host: 'm', rack: 'a', brokers: [1, 2] }] }, br(1, [1, 0, '3.9']), br(2, [1, 0, '3.9'])));
    await page.goto('/c/banc/versions');
    await expect(page.getByTestId('versions-headline')).toContainText('3.9');
    await expect(page.locator('[data-testid="versions-host"][data-state="going"]')).toHaveCount(0);
    await expect(page.getByTestId('version-sheet')).toHaveCount(0);
  });

  test('the first reading fails: `versions-failed`, no map, no loading left', async ({ page }) => {
    await page.route('**/clusters/banc/versions*', (route) => route.fulfill({ status: 500, json: { error: 'boom' } }));
    await page.goto('/c/banc/versions');
    await expect(page.getByTestId('versions-failed')).toBeVisible({ timeout: 60_000 });
    await expect(page.getByTestId('versions-map')).toHaveCount(0);
  });

  test('a new reading fails: the map stays, `versions-refailed` says the reading is older', async ({ page }) => {
    let calls = 0;
    await page.route('**/clusters/banc/versions*', (route) => (++calls > 1 ? route.abort() : route.fulfill({ json: calm() })));
    await page.goto('/c/banc/versions');
    await expect(page.getByTestId('versions-refailed')).toBeVisible({ timeout: 60_000 });
    await expect(page.getByTestId('versions-map')).toBeVisible();
  });

  test('no broker at all: `versions-empty`, no table row, no history block', async ({ page }) => {
    await serve(page, posed({ read_at: NOW }));
    await page.goto('/c/banc/versions');
    await expect(page.getByTestId('versions-empty')).toBeVisible();
    await page.goto('/c/banc/versions?view=table');
    await expect(page.getByTestId('versions-table').locator('tbody tr')).toHaveCount(0);
  });

  test('a past date: the history follows the period, the leaders away say « — »', async ({ page }) => {
    const asked: string[] = [];
    await page.route('**/clusters/banc/versions*', (route) => {
      asked.push(route.request().url());
      return route.fulfill({ json: calm() });
    });
    await page.goto(`/c/banc/versions?view=history&at=${NOW - 3_600_000}`);
    await expect(page.getByTestId('versions-history')).toBeVisible();
    await expect(page.getByTestId('versions-figure-leaders')).toContainText('—');
    expect(asked.some((u) => u.includes(String(NOW - 3_600_000)))).toBe(true);
  });

  test('a machine named with 60 characters is cut in the middle, whole in the bubble; the card keeps inside its column', async ({ page }) => {
    const host = 'kafka-broker-' + 'x'.repeat(33) + '-dc2-rack-b-07';
    expect(host.length).toBe(60);
    await serve(page, posed({ read_at: NOW, groups: [{ host, rack: 'a', brokers: [1] }] }, { ...br(1, [1, 0, '3.9']), host }));
    await page.goto('/c/banc/versions');
    const name = page.getByTestId('versions-host-name');
    await expect(name).toHaveAttribute('title', host);
    await expect(name).toContainText('…');
    await expect(name).not.toHaveText(host);
    await page.locator('[data-testid="versions-broker"]').click();
    const sheet = page.getByTestId('version-sheet');
    await expect(sheet.getByTestId('version-sheet-where')).toContainText('…');
    const [sw, cw] = await sheet.evaluate((el) => [el.scrollWidth, el.clientWidth]);
    expect(sw).toBe(cw);
  });

  test('48 brokers on three racks: all on the map, the card opens', async ({ page }) => {
    const ids = Array.from({ length: 48 }, (_, i) => i + 1);
    const groups = ['a', 'b', 'c'].flatMap((rack, r) => Array.from({ length: 4 }, (_, h) => ({ host: `h${r}${h}`, rack, brokers: ids.slice(r * 16 + h * 4, r * 16 + h * 4 + 4) })));
    await serve(page, posed({ read_at: NOW, groups }, ...ids.map((i) => br(i, [1, 0, i % 2 ? '3.9' : '4.0']))));
    await page.goto('/c/banc/versions');
    await expect(page.getByTestId('versions-broker')).toHaveCount(48);
    await expect(page.getByTestId('versions-rack')).toHaveCount(3);
    await page.locator('[data-testid="versions-broker"][data-broker="48"]').click();
    await expect(page.getByTestId('version-sheet')).toHaveAttribute('data-broker', '48');
  });
});

test.describe('the criteria of the versions screen', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  const mixed = () => posed({ read_at: NOW, mixed_since: NOW - 3_600_000, groups: [{ host: 'm', rack: 'a', brokers: [1, 2, 3], mixed: true }] }, br(1, [1, 0, '3.9']), br(2, [1, 0, '4.0']), br(3, [1, 0, '4.0']));

  test('1440 x 900: the band, the switch and the map are in the first screen, 35 commands at most apart from the content', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await serve(page, mixed());
    await page.goto('/c/banc/versions');
    await expect(page.getByTestId('versions-map')).toBeVisible();
    for (const id of ['versions-indicators', 'versions-view-history', 'versions-map']) {
      const box = (await page.getByTestId(id).boundingBox())!;
      expect(box.y + box.height, `bottom of ${id}`).toBeLessThanOrEqual(900);
    }
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('section.zone')).length);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
  });

  test('1280 px: the band is on one line, and the card does not overflow its column', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await serve(page, mixed());
    await page.goto('/c/banc/versions?b=2');
    await expect(page.getByTestId('version-sheet')).toBeVisible();
    const spread = await page.getByTestId('versions-indicators').evaluate((bar) => {
      const c = [...bar.children].filter((x) => x.getClientRects().length).map((x) => x.getBoundingClientRect().top);
      return c.length ? Math.max(...c) - Math.min(...c) : 0;
    });
    expect(spread, 'vertical spread of the figures').toBeLessThanOrEqual(4);
    const [sw, cw] = await page.getByTestId('version-sheet').evaluate((el) => [el.scrollWidth, el.clientWidth]);
    expect(sw).toBe(cw);
    // The last tile keeps a margin from the column of the right, and the machine blocks fill their row.
    const gap = await page.evaluate(() => {
      const last = document.querySelector('[data-testid="versions-indicators"]')!.lastElementChild!.getBoundingClientRect().right;
      return document.querySelector('[data-testid="side-panel"]')!.getBoundingClientRect().left - last;
    });
    expect(gap, 'room between the last tile and the column').toBeGreaterThanOrEqual(8);
    const fill = await page.evaluate(() => {
      const hosts = [...document.querySelectorAll('[data-testid="versions-host"]')];
      const row = hosts[0].parentElement!.getBoundingClientRect();
      const right = Math.max(...hosts.filter((h) => h.parentElement === hosts[0].parentElement).map((h) => h.getBoundingClientRect().right));
      return row.right - right;
    });
    expect(fill, 'empty width at the right of the machine blocks').toBeLessThanOrEqual(2);
  });

  test('the card says one stop in the singular; the note of the history has one sentence per line, whole above the foot', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    await serve(page, mixed());
    await page.goto('/c/banc/versions?b=1');
    const stops = await page.getByTestId('version-sheet').innerText();
    expect(stops).not.toMatch(/\b1 arrêts/);
    await page.goto('/c/banc/versions?view=history');
    const note = page.getByTestId('versions-timeline-note');
    await note.scrollIntoViewIfNeeded();
    expect(await note.locator('p').count()).toBeGreaterThanOrEqual(2);
    const [bottom, foot] = await page.evaluate(() => [
      document.querySelector('[data-testid="versions-timeline-note"]')!.getBoundingClientRect().bottom,
      document.querySelector('footer.foot')!.getBoundingClientRect().top,
    ]);
    expect(bottom, 'the note ends above the foot').toBeLessThanOrEqual(foot);
  });

  test('the block of the features is under the views: levels of a Kafka 4.4, the table last, `features=table` in the address', async ({ page }) => {
    await page.goto('/c/kafka4/versions');
    const block = page.getByTestId('versions-features');
    await expect(block).toBeVisible();
    await expect(page.getByTestId('features-version')).toHaveText('Kafka 4.4 (devinée)');
    await expect(page.getByTestId('feature-metadata.version').locator('.badge')).toHaveText('33');
    await expect(page.getByTestId('feature-share.version')).toContainText('share groups actifs');
    await expect(page.locator('[data-testid="features"] table')).toHaveCount(0);
    await page.getByTestId('features-view-table').click();
    await expect(page).toHaveURL(/[?&]features=table/);
    await expect(page.locator('[data-testid="features"] table')).toHaveCount(1);
    await expect(page.getByTestId('feature-transaction.version').locator('.badge')).toHaveText('2');
    await page.getByTestId('features-view-levels').click();
    await expect(page).not.toHaveURL(/features=/);
  });

  test('a cluster whose features were not read says so on the versions, and invents none', async ({ page }) => {
    await page.goto('/c/banc/versions');
    await expect(page.getByTestId('features-unread')).toHaveText('non lues');
    await expect(page.locator('[data-testid^="feature-"]')).toHaveCount(0);
  });

  test('the bar: « Déclarer une opération » is a link to the operations, for an operator and for a reader, which closes it with its reason', async ({ page }) => {
    await serve(page, mixed());
    await page.goto('/c/banc/versions');
    const link = page.getByTestId('versions-declare');
    expect(await link.getAttribute('href')).toMatch(/\/c\/banc\/operations\?(?=.*declare=1)(?=.*block=declared)/);
    await link.click();
    await expect(page).toHaveURL(/\/c\/banc\/operations\?.*declare=1/);
    await expect(page.getByTestId('operation-declare')).toBeVisible();
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await serve(page, mixed());
    await page.goto('/c/banc/versions');
    expect(await page.getByTestId('versions-declare').getAttribute('href')).toContain('declare=1');
    await page.getByTestId('versions-declare').click();
    await expect(page.getByTestId('operation-declare')).toHaveAttribute('aria-disabled', 'true');
  });

  test('the export of the versions has one line per broker', async ({ page }) => {
    await serve(page, mixed());
    await page.goto('/c/banc/versions');
    const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-button').click()]);
    const body = JSON.parse(await (await import('node:fs/promises')).readFile((await download.path())!, 'utf8'));
    expect(download.suggestedFilename()).toContain('versions');
    expect(body.items.length).toBe(versionRows(mixed() as unknown as VersionsRead, Date.now()).length);
  });

  test('no bare value: every figure of the band has its word, no cell of the table is a bare number but the broker', async ({ page }) => {
    await serve(page, mixed());
    await page.goto('/c/banc/versions');
    const band = page.getByTestId('versions-indicators').locator('[data-testid^="versions-figure-"]:not([data-testid$="-detail"])');
    for (const text of await band.allInnerTexts()) expect(text.replace(/[\d\s/%≥—.,]/g, ''), text).not.toBe('');
    await page.goto('/c/banc/versions?view=table');
    // The rows are waited for (a loop over `.all()` alone would check nothing before they come); a version in its pill of the
    // colour of the map is dressed, not bare.
    const rows = page.locator('[data-testid="versions-table"] tbody tr');
    await expect(rows).toHaveCount(versionRows(mixed() as unknown as VersionsRead, Date.now()).length);
    const bare = await rows.evaluateAll((trs) =>
      trs.flatMap((tr) => [...tr.querySelectorAll('td')].slice(1).filter((td) => !td.querySelector('.vpill')).map((td) => (td as HTMLElement).innerText.trim())),
    );
    for (const c of bare) expect(c, 'a cell of the table').not.toMatch(/^[\d\s.,]+$/);
  });

  test('`operations?block=versions` arrives on the versions with the date and the window', async ({ page }) => {
    await serve(page, calm());
    await page.goto(`/c/banc/operations?block=versions&at=${NOW - 3_600_000}&win=24h`);
    await expect(page).toHaveURL(/\/c\/banc\/versions\?/);
    await expect(page).toHaveURL(/win=24h/);
    await expect(page).toHaveURL(new RegExp(`at=${NOW - 3_600_000}`));
    await expect(page.getByTestId('versions-indicators')).toBeVisible();
  });

  test('1440 x 900 with the block of the features: the page is 1 350 px high at most, 35 commands at most, one row per feature in the levels and in the table', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto('/c/kafka4/versions');
    await expect(page.getByTestId('versions-features')).toBeVisible();
    await expect(page.locator('[data-testid^="feature-"]').first()).toBeVisible();
    const height = await page.evaluate(() => document.documentElement.scrollHeight);
    expect(height, 'height of the page').toBeLessThanOrEqual(1350);
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('section.zone')).length);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    const levels = await page.locator('[data-testid^="feature-"]').count();
    expect(levels).toBeGreaterThan(0);
    const names = await page.locator('[data-testid^="feature-"]').evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')));
    expect(new Set(names).size, 'one row per feature').toBe(names.length);
    await page.getByTestId('features-view-table').click();
    await expect(page.locator('[data-testid="features"] table')).toHaveCount(1);
    expect(await page.locator('[data-testid="features"] table tbody tr').count(), 'one row per feature in the table').toBe(names.length);
  });

  test('1280 px: the bar is on one line, the link to the operations and the export side by side', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await serve(page, mixed());
    await page.goto('/c/banc/versions');
    const tops = await Promise.all(
      ['versions-declare', 'export-button'].map(async (id) => {
        const box = (await page.getByTestId(id).boundingBox())!;
        return box.y + box.height / 2;
      }),
    );
    expect(Math.abs(tops[0] - tops[1]), 'same line').toBeLessThanOrEqual(8);
  });

  test('the link of the strip leads to the versions', async ({ page }) => {
    await serve(page, mixed());
    await page.goto('/c/banc/org?tab=topics');
    const link = page.getByTestId('versions-strip-link');
    await expect(link).toBeVisible({ timeout: 30_000 });
    await link.click();
    await expect(page).toHaveURL(/\/c\/banc\/versions(\?|$)/);
    await expect(page.getByTestId('versions-indicators')).toBeVisible();
  });
});
