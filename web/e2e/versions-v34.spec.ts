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

// A mix as the server answers it: brokers 2 and 3 on 4.0, brokers 1 and 4 still on 3.9, broker 1 next to stop.
const firstClimb = () =>
  posed(
    {
      read_at: NOW,
      mixed_since: NOW - 3_600_000,
      climb: {
        state: 'going',
        from: '3.9',
        to: '4.0',
        since: NOW - 3_600_000,
        unit: 'broker',
        done: [{ broker: 2, version: '4.0' }, { broker: 3, version: '4.0' }],
        left: [{ broker: 1, version: '3.9' }, { broker: 4, version: '3.9' }],
        order: ['1', '4'],
        next: { unit: '1', brokers: [1], ready: { verdict: 'yes', reasons: [], quorum: 'kept', counts: {} } },
      },
    },
    br(1, [1, 0, '3.9']),
    br(2, [1, 0, '4.0']),
    br(3, [1, 0, '4.0']),
    br(4, [1, 0, '3.9']),
  );
const firstSeat = (page: Page, id: number) => page.getByTestId(`versions-broker-${id}`);

test.describe('the page of the versions', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('the address shows the map, the history and the time of the reading; its entry of line 2 is the current one', async ({ page }) => {
    await serve(page, calm());
    await page.goto('/c/banc/versions');
    await expect(page.getByTestId('versions-view-map')).toHaveAttribute('aria-pressed', 'true');
    await expect(firstSeat(page, 1)).toContainText('3.9');
    await expect(page.getByTestId('versions-timeline')).toHaveCount(0);
    await expect(page.getByTestId('state-pill')).toHaveAttribute('title', /Lu à/);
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
    await expect(box.getByTestId('versions-stale')).toContainText('La dernière capture a été prise à');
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
    await expect(firstSeat(page, 1)).toBeVisible();
    await expect(page.locator('[data-testid^="leadership-away"]')).toHaveCount(0);
  });
});

test.describe('the band of the versions', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  const away = (page: Page, body: object) => page.route('**/clusters/banc/leadership-away*', (route) => route.fulfill({ json: body }));
  const idle = { demotions: [], held: 0, left: 0, leaders: {}, at: NOW };

  test('a mix: the answer and its figures; the next broker leads to its restarts, the leaders away are read and lead to the operations', async ({ page }) => {
    await serve(page, firstClimb());
    await away(page, { ...idle, away_leaders: 4 });
    await page.goto('/c/banc/versions');
    const band = page.getByTestId('versions-indicators');
    await expect(band.getByTestId('versions-indicators-verdict')).toContainText('2 sur 4 en 4.0, le broker 1 ensuite');
    await expect(band.getByTestId('versions-figure-left')).toContainText('2 brokers');
    await expect(band.getByTestId('versions-figure-left')).toContainText('encore en 3.9');
    const began = await page.evaluate((ms) => new Date(ms).toLocaleTimeString('fr-FR', { hour: '2-digit', minute: '2-digit' }), NOW - 3_600_000);
    await expect(band.getByTestId('versions-figure-began')).toContainText(began);
    await expect(band.getByTestId('versions-figure-began')).toContainText('premier arrêt');
    const sheet = page.getByTestId('version-sheet');
    await expect(sheet).toHaveAttribute('data-broker', '1');
    expect(await sheet.getByTestId('version-sheet-restarts').getAttribute('href')).toContain('/c/banc/b/1?tab=restarts');
    await expect(band.getByTestId('versions-figure-leaders')).toContainText('4');
    expect(await band.getByTestId('versions-figure-leaders').getAttribute('href')).toContain('/c/banc/operations');
    await page.getByTestId('versions-view-table').click();
    await expect(page.getByTestId('versions-table-row-1')).toContainText('3.9');
  });

  test('one version: no figure of an upgrade, no zero; leaders not judged are not counted', async ({ page }) => {
    await serve(page, calm());
    await away(page, { ...idle, unknown: true });
    await page.goto('/c/banc/versions');
    const band = page.getByTestId('versions-indicators');
    await expect(band.getByTestId('versions-indicators-verdict')).toContainText('Les 2 brokers sont en 3.9');
    await expect(page.getByTestId('versions-before')).toBeVisible();
    await expect(page.locator('[data-testid^="versions-figure-"]')).toHaveCount(0);
    await expect(page.getByTestId('versions-leaders')).toHaveCount(0);
    // During a mix the figure stays, and says that it is not read.
    await serve(page, firstClimb());
    await page.reload();
    await expect(band.getByTestId('versions-figure-leaders')).toContainText('non lue');
    await expect(page.getByTestId('versions-leaders')).toHaveCount(0);
  });

  test('at a past date the leaders away are not asked', async ({ page }) => {
    let asked = 0;
    await serve(page, firstClimb());
    await page.route('**/clusters/banc/leadership-away*', (route) => {
      asked++;
      return route.fulfill({ json: { ...idle, away_leaders: 9 } });
    });
    await page.goto(`/c/banc/versions?at=${NOW - 3_600_000}`);
    await expect(page.getByTestId('versions-figure-final')).toContainText('pas gardée');
    await expect(page.getByTestId('versions-figure-leaders')).toHaveCount(0);
    expect(asked).toBe(0);
  });
});

test.describe('the views of the versions', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('the drawing is the first view; `as=time` shows the history without the drawing; the switch writes the address', async ({ page }) => {
    await serve(page, { ...calm(), groups: [{ host: 'm', rack: '', brokers: [1, 2], mixed: false }] });
    await page.goto('/c/banc/versions');
    await expect(firstSeat(page, 1)).toBeVisible();
    await expect(page.getByTestId('versions-refailed')).toHaveCount(0);
    await expect(page.getByTestId('versions-timeline')).toHaveCount(0);
    await page.getByTestId('versions-view-time').click();
    await expect(page).toHaveURL(/[?&]as=time/);
    await expect(page.getByTestId('versions-timeline').getByTestId('versions-row')).toContainText('3.9');
    await expect(firstSeat(page, 1)).toHaveCount(0);
    await page.getByTestId('versions-view-map').click();
    await expect(page).not.toHaveURL(/[?&](as|view)=/);
    await expect(firstSeat(page, 1)).toBeVisible();
    await page.goto('/c/banc/versions?as=time');
    await expect(page.getByTestId('versions-timeline')).toBeVisible();
    await expect(page.getByTestId('versions-view-time')).toHaveAttribute('aria-pressed', 'true');
    // The former address of the history opens the drawing.
    await page.goto('/c/banc/versions?view=history');
    await expect(firstSeat(page, 1)).toBeVisible();
    await expect(page).not.toHaveURL(/view=/);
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
    await expect(page.locator('[data-testid^="versions-broker-"]')).toHaveCount(0);
    await expect(page.getByTestId('versions-timeline')).toHaveCount(0);
    // A first click sorts the oldest first, a second the newest first.
    const rows = page.getByTestId('versions-table').locator('tbody tr');
    await page.getByTestId('versions-sort-version').click();
    await expect(rows.first()).toHaveAttribute('data-broker', '1');
    await page.getByTestId('versions-sort-version').click();
    await expect(rows.first()).toHaveAttribute('data-broker', '2');
    await expect(rows.last()).toHaveAttribute('data-broker', '1');
    await page.getByTestId('versions-view-map').click();
    await expect(firstSeat(page, 1)).toBeVisible();
  });
});

test.describe('the card of a broker on the versions', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  const mixed = () => posed({ read_at: NOW, mixed_since: NOW - 3_600_000, groups: [{ host: 'm', rack: 'a', brokers: [1, 2, 3], mixed: true }] }, br(1, [1, 0, '3.9']), br(2, [1, 0, '4.0']), br(3, [1, 0, '4.0']));

  test('a click on a broker of the map opens its card, a second opens the page of the broker, Escape closes it; the advice stays under it; `b` survives a reload', async ({ page }) => {
    await serve(page, mixed());
    await page.goto('/c/banc/versions');
    await expect(page.getByTestId('version-sheet')).toHaveCount(0);
    await firstSeat(page, 1).click();
    await expect(page).toHaveURL(/[?&]b=1/);
    const sheet = page.getByTestId('version-sheet');
    await expect(sheet).toHaveAttribute('data-broker', '1');
    await expect(sheet.getByTestId('version-sheet-version')).toHaveText('3.9');
    expect(await page.getByTestId('version-sheet-open').getAttribute('href')).toContain('/c/banc/b/1');
    expect(await sheet.getByTestId('version-sheet-restarts').getAttribute('href')).toContain('tab=restarts');
    expect(await sheet.getByTestId('version-sheet-config').getAttribute('href')).toContain('tab=config');
    await expect(firstSeat(page, 1)).toHaveAttribute('aria-pressed', 'true');
    const box = await todo(page);
    await expect(box.getByTestId('phys-versions-mixed')).toBeVisible();
    await page.reload();
    await expect(page.getByTestId('version-sheet')).toHaveAttribute('data-broker', '1');
    await firstSeat(page, 1).click();
    await expect(page).toHaveURL(/\/c\/banc\/b\/1/);
    await page.goBack();
    await expect(page.getByTestId('version-sheet')).toHaveAttribute('data-broker', '1');
    await page.keyboard.press('Escape');
    await expect(page.getByTestId('version-sheet')).toHaveCount(0);
    await expect(page).not.toHaveURL(/[?&]b=/);
  });

  test('the card holds its ways as plain links, no menu to open', async ({ page }) => {
    await serve(page, mixed());
    await page.goto('/c/banc/versions?b=1');
    const sheet = page.getByTestId('version-sheet');
    await expect(sheet).toBeVisible();
    await expect(sheet.locator('[role="menu"]')).toHaveCount(0);
    await expect(page.getByTestId('version-sheet-open')).toBeVisible();
    await expect(sheet.getByTestId('version-sheet-restarts')).toBeVisible();
    await expect(sheet.getByTestId('version-sheet-config')).toBeVisible();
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
    await expect(page.getByTestId('versions-indicators-verdict')).toContainText('Les 2 brokers sont en 3.9');
    // No climb: no figure of a climb, and the time is its own view.
    await expect(page.locator('[data-testid^="versions-figure-"]')).toHaveCount(0);
    await expect(page.getByTestId('versions-view-time')).toBeVisible();
    await expect(page.getByTestId('version-sheet')).toHaveCount(0);
  });

  test('the first reading fails: `versions-failed`, no map, no loading left', async ({ page }) => {
    await page.route('**/clusters/banc/versions*', (route) => route.fulfill({ status: 500, json: { error: 'boom' } }));
    await page.goto('/c/banc/versions');
    await expect(page.getByTestId('versions-failed')).toBeVisible({ timeout: 60_000 });
    await expect(page.locator('[data-testid^="versions-broker-"]')).toHaveCount(0);
    await expect(page.getByTestId('versions-loading')).toHaveCount(0);
  });

  test('a new reading fails: the map stays, `versions-refailed` says the reading is older', async ({ page }) => {
    let calls = 0;
    await page.route('**/clusters/banc/versions*', (route) => (++calls > 1 ? route.abort() : route.fulfill({ json: calm() })));
    await page.goto('/c/banc/versions');
    await expect(page.getByTestId('versions-refailed')).toBeVisible({ timeout: 60_000 });
    for (const id of [1, 2]) await expect(page.getByTestId(`versions-broker-${id}`)).toBeVisible();
  });

  test('no broker at all: `versions-empty`, no table row, no history block', async ({ page }) => {
    await serve(page, posed({ read_at: NOW }));
    await page.goto('/c/banc/versions');
    await expect(page.getByTestId('versions-empty')).toBeVisible();
    await page.goto('/c/banc/versions?view=table');
    await expect(page.getByTestId('versions-table').locator('tbody tr')).toHaveCount(0);
  });

  test('a past date: the history follows the period, the leaders away are not said', async ({ page }) => {
    const asked: string[] = [];
    await page.route('**/clusters/banc/versions*', (route) => {
      asked.push(route.request().url());
      return route.fulfill({ json: calm() });
    });
    await page.route('**/clusters/banc/leadership-away*', (route) => route.fulfill({ json: { demotions: [], held: 0, away_leaders: 3, left: 0, leaders: {}, at: NOW } }));
    await page.goto(`/c/banc/versions?as=time&at=${NOW - 3_600_000}`);
    await expect(page.getByTestId('versions-timeline')).toBeVisible();
    await expect(page.getByTestId('versions-leaders')).toHaveCount(0);
    await expect(page.getByTestId('versions-figure-leaders')).toHaveCount(0);
    expect(asked.some((u) => u.includes(String(NOW - 3_600_000)))).toBe(true);
  });

  test('a machine named with 60 characters is cut in the middle, whole in the bubble; the card keeps inside its column', async ({ page }) => {
    const host = 'kafka-broker-' + 'x'.repeat(33) + '-dc2-rack-b-07';
    expect(host.length).toBe(60);
    await serve(page, posed({ read_at: NOW, groups: [{ host, rack: 'a', brokers: [1] }] }, { ...br(1, [1, 0, '3.9']), host }));
    await page.goto('/c/banc/versions');
    const name = page.getByTestId('versions-block').locator('svg.draw text.b').filter({ hasText: 'kafka-broker' });
    await expect(name).toContainText('…');
    await expect(name).not.toHaveText(host);
    await name.hover();
    await expect(page.getByRole('tooltip')).toHaveText(host);
    await page.getByTestId('versions-broker-1').click();
    const sheet = page.getByTestId('version-sheet');
    const where = sheet.getByTestId('version-sheet-where');
    await expect(where).toContainText('…');
    await expect(where).toHaveAttribute('title', host);
    const [sw, cw] = await sheet.evaluate((el) => [el.scrollWidth, el.clientWidth]);
    expect(sw).toBe(cw);
  });

  test('48 brokers on three racks: all on the map, the card opens', async ({ page }) => {
    const ids = Array.from({ length: 48 }, (_, i) => i + 1);
    const host = (i: number) => `h${Math.floor((i - 1) / 4)}`;
    const rack = (i: number) => ['a', 'b', 'c'][Math.floor((i - 1) / 16)]!;
    await serve(page, posed({ read_at: NOW }, ...ids.map((i) => ({ ...br(i, [1, 0, i % 2 ? '3.9' : '4.0']), host: host(i), rack: rack(i) }))));
    await page.goto('/c/banc/versions');
    // A crowd is a line a machine, a square a broker, by rack.
    const seats = page.locator('[data-testid^="versions-broker-"]');
    await expect(seats).toHaveCount(48);
    for (const name of ['a', 'b', 'c']) await expect(page.getByTestId('versions-block').locator('svg.draw text.b').filter({ hasText: new RegExp(`^${name}$`) })).toHaveCount(1);
    await page.getByTestId('versions-broker-48').click();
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
    await expect(page.getByTestId('versions-broker-1')).toBeVisible();
    for (const id of ['versions-indicators', 'versions-view-table', 'versions-block']) {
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
    // The last figure keeps a margin from the column of the right, and the drawing fills its card.
    const gap = await page.evaluate(() => {
      const last = document.querySelector('[data-testid="versions-indicators"]')!.lastElementChild!.getBoundingClientRect().right;
      return document.querySelector('[data-testid="side-panel"]')!.getBoundingClientRect().left - last;
    });
    expect(gap, 'room between the last figure and the column').toBeGreaterThanOrEqual(8);
    const fill = await page.getByTestId('versions-block').evaluate((card) => card.getBoundingClientRect().right - card.querySelector('svg.draw')!.getBoundingClientRect().right);
    expect(fill, 'empty width at the right of the drawing').toBeLessThanOrEqual(2);
  });

  test('the card says one stop in the singular; the note of the history has one sentence per line, whole above the foot', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 800 });
    const v = mixed();
    await serve(page, { ...v, brokers: v.brokers.map((b) => ({ ...b, stops: b.broker === 1 ? [{ from: NOW - 7_200_000, to: NOW - 7_100_000 }] : [] })) });
    await page.goto('/c/banc/versions?b=1');
    await expect(page.getByTestId('version-sheet-stops').locator('li:not(.muted)')).toHaveCount(1);
    const stops = await page.getByTestId('version-sheet').innerText();
    expect(stops).not.toMatch(/\b1 arrêts/);
    // The time is a view of its own outside a climb.
    await serve(page, calm());
    await page.goto('/c/banc/versions?as=time');
    const note = page.getByTestId('versions-timeline-note');
    await note.scrollIntoViewIfNeeded();
    expect(await note.locator('p').count()).toBeGreaterThanOrEqual(2);
    const [bottom, foot] = await page.evaluate(() => [
      document.querySelector('[data-testid="versions-timeline-note"]')!.getBoundingClientRect().bottom,
      document.querySelector('footer.foot')!.getBoundingClientRect().top,
    ]);
    expect(bottom, 'the note ends above the foot').toBeLessThanOrEqual(foot);
  });

  test('the features are behind the lock of the drawing: levels of a Kafka 4.4 in the column, feature by feature under the table', async ({ page }) => {
    await page.goto('/c/kafka4/versions');
    await expect(page.getByTestId('versions-gate')).toContainText('Cluster finalisé en 4.4');
    await expect(page.getByTestId('versions-levels')).toHaveCount(0);
    await page.getByTestId('versions-features').click();
    await expect(page).toHaveURL(/[?&]lock=1/);
    const panel = page.getByTestId('versions-levels');
    await expect(panel.locator('dt', { hasText: 'metadata.version' }).locator('+ dd')).toContainText('33');
    await expect(panel.locator('dt', { hasText: 'share.version' })).toContainText('share groups actifs');
    await expect(page.getByTestId('versions-features-table')).toHaveCount(0);
    await page.getByTestId('versions-view-table').click();
    await expect(page).toHaveURL(/[?&]as=table/);
    const levels = page.getByTestId('versions-features-table');
    await expect(levels.getByTestId('feature-transaction.version').locator('b')).toHaveText('2');
    await page.getByTestId('versions-view-map').click();
    await expect(page).not.toHaveURL(/as=|features=/);
    await expect(levels).toHaveCount(0);
  });

  test('a cluster whose features were not read says so on the versions, and invents none', async ({ page }) => {
    await page.goto('/c/banc/versions');
    await expect(page.getByTestId('versions-gate')).toContainText('niveau finalisé non lu');
    await page.getByTestId('versions-features').click();
    await expect(page.getByTestId('versions-levels')).toContainText('Aucun broker n’a répondu à la demande de features.');
    await page.getByTestId('versions-view-table').click();
    await expect(page.getByTestId('versions-features-table')).toContainText('Niveaux des fonctions non lus');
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

  test('1440 x 900 with the features: the page is 1 350 px high at most, 35 commands at most, one row per feature in the column and under the table', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto('/c/kafka4/versions?lock=1');
    const panel = page.getByTestId('versions-levels');
    await expect(panel.locator('dt').first()).toBeVisible();
    const height = await page.evaluate(() => document.documentElement.scrollHeight);
    expect(height, 'height of the page').toBeLessThanOrEqual(1350);
    const n = await page
      .getByTestId('screen')
      .locator('button:visible, a:visible, input:visible, select:visible')
      .evaluateAll((els) => els.filter((e) => !e.closest('section.zone')).length);
    expect(n, 'visible commands').toBeLessThanOrEqual(35);
    // The name of a feature is the first text of its row, what it enables the second.
    const inColumn = await panel.locator('dt').evaluateAll((els) => els.map((e) => e.firstChild!.textContent!.trim()));
    expect(new Set(inColumn).size, 'one row per feature').toBe(inColumn.length);
    await page.getByTestId('versions-view-table').click();
    const rows = page.getByTestId('versions-features-table').locator('li > span');
    await expect(rows.first()).toBeVisible();
    const under = await rows.allInnerTexts();
    expect(new Set(under).size, 'one row per feature under the table').toBe(under.length);
    // The column adds the quorum when the brokers do not tell it.
    expect(inColumn.filter((f) => f !== 'kraft.version' || under.includes(f)).sort()).toEqual([...under].sort());
  });

  test('1280 px: the link to the operations heads the screen, the export sits with the photo on one line at the foot of the column', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await serve(page, mixed());
    await page.goto('/c/banc/versions');
    const [declare, photo, out] = await Promise.all(['versions-declare', 'versions-photo-toggle', 'export-button'].map(async (id) => (await page.getByTestId(id).boundingBox())!));
    expect(Math.abs(photo.y + photo.height / 2 - (out.y + out.height / 2)), 'same line').toBeLessThanOrEqual(8);
    expect(declare.y + declare.height, 'the declaration is above the foot').toBeLessThan(out.y);
    await expect(page.getByTestId('side-panel').getByTestId('export-button')).toBeVisible();
  });

  // A climb as the server answers it (`GET …/versions`, `climb`): two brokers on 4.0 after their stop, four left, the third next.
  const secondClimb = () => {
    const at = (min: number) => NOW - min * 60_000;
    const brokers = [1, 2, 3, 4, 5, 6].map((id) => ({
      ...(id < 3 ? br(id, [at(1440), at(70 - id * 20), '3.9'], [at(68 - id * 20), 0, '4.0']) : br(id, [at(1440), 0, '3.9'])),
      host: `kafka-${Math.ceil(id / 2)}`,
      rack: ['a', 'b', 'c'][Math.ceil(id / 2) - 1],
      stops: id < 3 ? [{ from: at(70 - id * 20), to: at(68 - id * 20) }] : [],
    }));
    const on = (version: string) => (broker: number) => ({ broker, version });
    return {
      ...posed({ read_at: NOW, mixed_since: at(50), finalized: { line: '3.9', level_name: '3.9-IV0' } }),
      brokers,
      climb: {
        state: 'going', from: '3.9', to: '4.0', since: at(50), unit: 'broker',
        done: [1, 2].map(on('4.0')), left: [3, 4, 5, 6].map(on('3.9')), order: ['3', '4', '5', '6'], every_ms: 1_200_000, end: NOW + 4_800_000,
        next: { unit: '3', brokers: [3], ready: { verdict: 'yes', reasons: [], quorum: 'kept', counts: { partitions: 48, leaders: 16 } }, others: [1, 2, 4].map((broker) => ({ broker, copies: 16, late: 0 })) },
      },
    };
  };

  for (const width of [1440, 1280]) {
    test(`${width} x 900 during a climb: the figures, a line per broker and the next one fit the first screen side by side`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 });
      await serve(page, secondClimb());
      await page.goto('/c/banc/versions');
      await expect(page.getByTestId('versions-figure-left')).toContainText('4 brokers');
      await expect(page.getByTestId('versions-next-unit')).toBeVisible();
      await expect(page.locator('[data-testid^="versions-broker-"]')).toHaveCount(6);
      await expect(page.getByTestId('version-sheet')).toHaveAttribute('data-broker', '3');
      const m = await page.evaluate(() => {
        const box = (sel: string) => document.querySelector(sel)!.getBoundingClientRect();
        const lanes = [...document.querySelectorAll('[data-testid^="versions-broker-"]')].map((e) => e.getBoundingClientRect());
        const card = box('[data-testid="versions-block"]');
        const draw = box('[data-testid="versions-block"] svg.draw');
        const next = box('[data-testid="versions-next-unit"]');
        const sheet = document.querySelector('[data-testid="version-sheet"]')!;
        const overlaps = lanes.filter((l, i) => lanes.some((o, j) => j > i && l.top < o.bottom - 1 && o.top < l.bottom - 1)).length;
        return {
          figures: box('[data-testid="versions-indicators"]').right,
          panel: box('[data-testid="side-panel"]').left,
          empty: card.right - draw.right,
          lanesRight: Math.max(...lanes.map((l) => l.right)),
          lanesBottom: Math.max(...lanes.map((l) => l.bottom)),
          overlaps,
          nextLeft: next.left,
          nextRight: next.right,
          drawRight: draw.right,
          gate: box('[data-testid="versions-gate"]').top,
          gateBottom: box('[data-testid="versions-gate"]').bottom,
          sheet: sheet.scrollWidth - sheet.clientWidth,
          page: document.documentElement.scrollWidth - document.documentElement.clientWidth,
        };
      });
      expect(m.panel - m.figures, 'room between the figures and the column').toBeGreaterThanOrEqual(8);
      expect(m.empty, 'empty width at the right of the drawing').toBeLessThanOrEqual(2);
      expect(m.overlaps, 'lines of brokers over one another').toBe(0);
      expect(m.lanesRight, 'the lines end before the next one').toBeLessThanOrEqual(m.nextLeft);
      expect(m.nextRight, 'the next one is inside the drawing').toBeLessThanOrEqual(m.drawRight);
      expect(m.lanesBottom, 'the lines end above the gate').toBeLessThanOrEqual(m.gate);
      expect(m.gateBottom, 'the gate is in the first screen').toBeLessThanOrEqual(900);
      expect(m.sheet, 'the card inside its column').toBe(0);
      expect(m.page, 'no sideways scroll').toBe(0);
    });
  }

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
