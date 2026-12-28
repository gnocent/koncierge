import { readFileSync } from 'node:fs';
import { test, expect, type Locator, type Page } from '@playwright/test';
import { after, login, scenario } from './helpers';
import { prefs, securityView, view } from './frame-helpers';
import { eventsList } from './exploitation-helpers';

// The export of a list (criterion 5 of the v10 framing): the whole list at the filters of the screen,
// read again page by page, comes out as JSON and CSV equal to what the API returns at the same filters.
// The oracle reads the API itself, with its own page size, through page.request, which the routes
// below do not touch. The export asks 500 lines at a time: a route lowers that to a few so that a
// short list takes several pages, and can fail one of them.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const API = '/api/v1/clusters';

/** The export of a list asks for 500 lines at a time (EXPORT_PAGE); the others, the screen's, ask for fewer. */
function shorten(page: Page, size: number, failAt?: number) {
  const offsets: number[] = [];
  // The date each page was asked at: none for a page read live.
  const ats: (string | null)[] = [];
  let failed = false;
  const ready = page.route(
    // The column of the security screen reads the ACLs of one account 500 at a time too: never the export's.
    (u) => u.pathname.startsWith(`${API}/`) && u.searchParams.get('limit') === '500' && !u.searchParams.has('account'),
    async (route) => {
      const u = new URL(route.request().url());
      u.searchParams.set('limit', String(size));
      const offset = Number(u.searchParams.get('offset') ?? 0);
      offsets.push(offset);
      ats.push(u.searchParams.get('at'));
      if (failAt !== undefined && !failed && offset === failAt) {
        failed = true;
        await route.fulfill({ status: 503, contentType: 'application/json', body: JSON.stringify({ code: 'unavailable', error: 'cache du cluster en rafraîchissement' }) });
        return;
      }
      await route.continue({ url: u.toString() });
    },
  );
  return { offsets, ats, ready };
}

/** Every line of a list of the API, read by pages of 7. */
async function allItems(page: Page, path: string, params: Record<string, string>) {
  const out: Record<string, unknown>[] = [];
  for (let offset = 0; ; ) {
    const r = await page.request.get(`${API}/${path}?${new URLSearchParams({ ...params, limit: '7', offset: String(offset) })}`);
    expect(r.ok()).toBe(true);
    const b = await r.json();
    out.push(...(b.items ?? []));
    offset += (b.items ?? []).length;
    if (!(b.items ?? []).length || offset >= b.total) return out;
  }
}

/** The groups of the journal of a window, by the date to read back from. */
async function allEvents(page: Page, cluster: string, from: number, to: number, params: Record<string, string>) {
  const out: Record<string, unknown>[] = [];
  for (let cursor = to; cursor; ) {
    const r = await page.request.get(`${API}/${cluster}/events/groups?${new URLSearchParams({ ...params, from: String(from), to: String(cursor) })}`);
    expect(r.ok()).toBe(true);
    const b = await r.json();
    out.push(...(b.items ?? []));
    cursor = b.next ?? 0;
  }
  return out;
}

async function exportAs(page: Page, format: 'csv' | 'json') {
  await page.getByTestId('export-button').click();
  await page.getByTestId(`export-format-${format}`).click();
  const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
  return { name: download.suggestedFilename(), text: readFileSync(await download.path(), 'utf8') };
}

interface Envelope {
  cluster: string;
  view: string;
  at: number;
  filters: Record<string, unknown>;
  items: Record<string, unknown>[];
}

/** RFC 4180: quoted cells, doubled quotes, commas and line breaks in a quoted cell. */
function parseCSV(text: string): string[][] {
  const rows: string[][] = [];
  let row: string[] = [];
  let cell = '';
  let quoted = false;
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (quoted) {
      if (c !== '"') cell += c;
      else if (text[i + 1] === '"') (cell += '"'), i++;
      else quoted = false;
    } else if (c === '"') quoted = true;
    else if (c === ',') (row.push(cell), (cell = ''));
    else if (c === '\n') (row.push(cell), rows.push(row), (row = []), (cell = ''));
    else if (c !== '\r') cell += c;
  }
  return rows;
}

// A text that a spreadsheet would read as a formula is written with a `'` in front (lib/export.ts).
const cellOf = (v: unknown) => (v === undefined || v === null ? '' : typeof v === 'object' ? JSON.stringify(v) : typeof v === 'string' && /^[=+\-@\t\r]/.test(v) ? `'${v}` : String(v));

/** What the CSV of these lines must say: the comments, the keys in their order of appearance, a line each. */
function checkCSV(text: string, at: number, filters: Record<string, unknown>, items: Record<string, unknown>[]) {
  const lines = text.split('\r\n');
  expect(lines[0]).toBe(`# at=${new Date(at).toISOString()}`);
  expect(lines[1]).toBe(`# filters=${JSON.stringify(filters)}`);
  expect(text.endsWith('\r\n')).toBe(true);
  const keys = [...new Set(items.flatMap((i) => Object.keys(i)))];
  const rows = parseCSV(lines.slice(2).join('\r\n'));
  expect(rows[0]).toEqual(keys);
  expect(rows.length - 1).toBe(items.length);
  expect(rows.slice(1)).toEqual(items.map((i) => keys.map((k) => cellOf(i[k]))));
}

const day = (at: number) => new Date(at).toISOString().slice(0, 10);

for (const format of ['json', 'csv'] as const) {
  test(`topics at a date, filtered, over several pages: the ${format} equals the API`, async ({ page }) => {
    test.setTimeout(90_000);
    const s = await scenario(page);
    const at = after(s);
    const read = shorten(page, 3);
    await read.ready;
    await page.goto(`/c/demo/org?tab=topics&as=table&q=e&at=${at}`);
    await expect(page.getByTestId('org-topics')).toBeVisible();
    // The screen holds the page, the file the whole list: the button says how many.
    await page.getByTestId('export-button').click();
    const want = await allItems(page, 'demo/topics', { q: 'e', sort: 'name', at: String(at) });
    expect(want.length).toBeGreaterThan(3);
    await expect(page.getByTestId('export-lines')).toContainText(`${want.length} lignes`);
    await expect(page.getByTestId('export-filters')).toContainText('q=e');
    await page.getByTestId(`export-format-${format}`).click();
    await expect(page.getByTestId('export-file')).toHaveText(`koncierge-demo-topics-${day(at)}.${format}`);
    await page.getByTestId('export-close').click();

    const file = await exportAs(page, format);
    expect(file.name).toBe(`koncierge-demo-topics-${day(at)}.${format}`);
    // Several pages were read, from the first line to the end.
    expect(read.offsets).toEqual(Array.from({ length: Math.ceil(want.length / 3) }, (_, i) => i * 3));
    const filters = { q: 'e', sort: 'name' };
    if (format === 'json') {
      const got = JSON.parse(file.text) as Envelope;
      expect([got.cluster, got.view, got.at, got.filters]).toEqual(['demo', 'topics', at, filters]);
      expect(got.items).toEqual(want);
    } else checkCSV(file.text, at, filters, want);
    await expect(page.getByTestId('export-done')).toContainText(`koncierge-demo-topics-${day(at)}.${format}`);
    await expect(page.getByTestId('export-done')).toContainText(`${want.length} lignes`);
  });
}

for (const format of ['json', 'csv'] as const) {
  test(`ACLs at the filters of the screen: the ${format} equals the API, dated at the reading`, async ({ page }) => {
    test.setTimeout(60_000);
    await page.goto('/c/banc/security?type=topic&permission=allow');
    await view(page, 'security-view-table');
    await expect(page.getByTestId('security-acls')).toBeVisible();
    // The table itself asks 500 ACLs: the route is laid once it has them, so it cuts and counts the export alone.
    const read = shorten(page, 5);
    await read.ready;
    const want = await allItems(page, 'banc/security/acls', { type: 'topic', permission: 'allow' });
    expect(want.length).toBeGreaterThan(10);
    const before = Date.now();
    const file = await exportAs(page, format);
    const filters = { type: 'topic', permission: 'allow' };
    expect(file.name).toMatch(/^koncierge-banc-acls-\d{4}-\d\d-\d\d\.(csv|json)$/);
    expect(read.offsets.length).toBe(Math.ceil(want.length / 5));
    if (format === 'json') {
      const got = JSON.parse(file.text) as Envelope;
      expect([got.cluster, got.view, got.filters]).toEqual(['banc', 'acls', filters]);
      expect(got.at).toBeGreaterThanOrEqual(before);
      expect(got.at).toBeLessThanOrEqual(Date.now());
      expect(got.items).toEqual(want);
    } else {
      const at = Date.parse(file.text.split('\r\n')[0].slice('# at='.length));
      expect(at).toBeGreaterThanOrEqual(before - 1000);
      checkCSV(file.text, at, filters, want);
    }
  });
}

// The lines of a list as the API could give them, here made up: the export asks them by 500, which the route answers.
const hostile = [
  { name: '=1+1', plus: '+3', minus: '-2', at: '@sum', tab: '\tx', cr: '\rx', ok: 'a=b', delta: -1, ratio: -0.5, none: null },
  { name: 'safe', plus: '', minus: '- 1', at: 'x@y', tab: 'x\t', cr: 'x', ok: '"=q"', delta: 0, ratio: 1 },
];

for (const format of ['json', 'csv'] as const) {
  test(`a text that begins like a formula: the ${format} is as the API says, with a quote in front in the csv`, async ({ page }) => {
    await page.route(
      (u) => u.pathname === `${API}/demo/topics` && u.searchParams.get('limit') === '500',
      (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ items: hostile, total: hostile.length, at: Date.now() }) }),
    );
    await page.goto('/c/demo/org?tab=topics&as=table');
    await expect(page.getByTestId('org-topics')).toBeVisible();
    const file = await exportAs(page, format);
    if (format === 'json') {
      expect((JSON.parse(file.text) as Envelope).items).toEqual(hostile);
      return;
    }
    const rows = parseCSV(file.text.split('\r\n').slice(2).join('\r\n'));
    const col = (k: string) => rows[0].indexOf(k);
    expect(rows.slice(1).map((r) => r[col('name')])).toEqual(["'=1+1", 'safe']);
    expect(rows[1].slice(0, 8)).toEqual(["'=1+1", "'+3", "'-2", "'@sum", "'\tx", "'\rx", 'a=b', '-1']);
    expect(rows[1].slice(8)).toEqual(['-0.5', '']);
    expect(rows[2].slice(0, 8)).toEqual(['safe', '', "'- 1", 'x@y', 'x\t', 'x', '"=q"', '0']);
  });
}

test('security: the export is in the bar of the four views, and gives the part shown', async ({ page }) => {
  test.setTimeout(60_000);
  await page.goto('/c/banc/security');
  for (const [id, name] of [['flow', 'acls'], ['accounts', 'users'], ['quotas', 'quotas'], ['table', 'quotas']] as const) {
    await securityView(page, id);
    await expect(page.getByTestId('export-button')).toHaveCount(1);
    const file = await exportAs(page, 'json');
    expect((JSON.parse(file.text) as Envelope).view).toBe(name);
  }
});

test('quotas: the nested fields are JSON in their cell, and the accounts have their own export', async ({ page }) => {
  test.setTimeout(60_000);
  await page.goto('/c/banc/security?tab=quotas');
  await expect(page.getByTestId('security-quotas')).toBeVisible();
  const quotas = await allItems(page, 'banc/security/quotas', {});
  expect(quotas.length).toBeGreaterThan(0);
  const file = await exportAs(page, 'csv');
  expect(file.name).toMatch(/^koncierge-banc-quotas-/);
  const at = Date.parse(file.text.split('\r\n')[0].slice('# at='.length));
  checkCSV(file.text, at, {}, quotas);
  // An entity is an array of objects, the limits an object: both are read back from their cell.
  const rows = parseCSV(file.text.split('\r\n').slice(2).join('\r\n'));
  expect(JSON.parse(rows[1][rows[0].indexOf('entity')])).toEqual(quotas[0].entity);

  await page.getByTestId('security-tab-users').click();
  await view(page, 'security-view-table');
  await expect(page.getByTestId('security-users')).toBeVisible();
  const users = await allItems(page, 'banc/security/users', {});
  const json = JSON.parse((await exportAs(page, 'json')).text) as Envelope;
  expect([json.view, json.items]).toEqual(['users', users]);
});

for (const format of ['json', 'csv'] as const) {
  test(`events over several pages, at the filters of the journal: the ${format} equals the API`, async ({ page }) => {
    test.setTimeout(90_000);
    const s = await scenario(page);
    const at = after(s);
    // The journal of the simulator holds far fewer captures than a page: the server is made to
    // cut its answer after one date, as it does after 200, with the date to read back from.
    let calls = 0;
    await page.route(
      (u) => u.pathname === `${API}/demo/events/groups`,
      async (route) => {
        const res = await route.fetch();
        const body = await res.json();
        const dates = [...new Set((body.items ?? []).map((g: { ts_hi: number }) => g.ts_hi))] as number[];
        if (dates.length > 1) {
          body.items = body.items.filter((g: { ts_hi: number }) => dates.slice(0, 1).includes(g.ts_hi));
          body.next = dates[0] - 1;
        }
        calls++;
        await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
      },
    );
    await page.goto(`/c/demo/events?at=${at}&win=1h&kind=partitions`);
    await eventsList(page);
    await expect(page.getByTestId('events')).toBeVisible();
    const screenCalls = calls;
    const file = await exportAs(page, format);
    expect(calls - screenCalls).toBeGreaterThanOrEqual(2);
    expect(file.name).toBe(`koncierge-demo-events-${day(at)}.${format}`);

    // The window and the filters are those the file says: the oracle reads them as written.
    const filters = format === 'json' ? (JSON.parse(file.text) as Envelope).filters : (JSON.parse(file.text.split('\r\n')[1].slice('# filters='.length)) as Record<string, unknown>);
    expect(filters).toMatchObject({ from: at - 3_600_000, to: at });
    expect(String(filters.types)).toContain('isr_shrunk');
    const want = await allEvents(page, 'demo', filters.from as number, filters.to as number, { types: String(filters.types) });
    expect(want.length).toBeGreaterThan(1);
    if (format === 'json') {
      const got = JSON.parse(file.text) as Envelope;
      expect([got.view, got.at]).toEqual(['events', at]);
      expect(got.items).toEqual(want);
    } else checkCSV(file.text, at, filters, want);
  });
}

test('a page that fails stops the export without a file, and "Resume" goes on from that page', async ({ page }) => {
  test.setTimeout(90_000);
  const s = await scenario(page);
  const at = after(s);
  const read = shorten(page, 3, 3);
  await read.ready;
  const downloads: string[] = [];
  page.on('download', (d) => downloads.push(d.suggestedFilename()));
  await page.goto(`/c/demo/org?tab=topics&as=table&q=e&at=${at}`);
  await expect(page.getByTestId('org-topics')).toBeVisible();
  const want = await allItems(page, 'demo/topics', { q: 'e', sort: 'name', at: String(at) });

  await page.getByTestId('export-button').click();
  await page.getByTestId('export-format-json').click();
  await page.getByTestId('export-go').click();
  // The second page fails: the reading stops there, says where and why, and writes nothing.
  await expect(page.getByTestId('export-failed')).toBeVisible();
  await expect(page.getByTestId('export-error')).toContainText(`page 2 sur ${Math.ceil(want.length / 3)}`);
  await expect(page.getByTestId('export-error')).toContainText('503');
  await expect(page.getByTestId('export-failed')).toContainText('Aucun fichier n’a été écrit');
  await expect(page.getByTestId('export-resume')).toHaveText('Reprendre à la page 2');
  await page.screenshot({ path: 'test-results/export/failed.png' });
  expect(downloads).toEqual([]);

  const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-resume').click()]);
  const got = JSON.parse(readFileSync(await download.path(), 'utf8')) as Envelope;
  expect(got.items).toEqual(want);
  // The first page was not read again: 0, 3 (failed), 3 again, then the others.
  expect(read.offsets).toEqual([0, 3, 3, ...Array.from({ length: Math.ceil(want.length / 3) - 2 }, (_, i) => 6 + i * 3)]);
  expect(downloads).toHaveLength(1);
});

test('the box of the export, in both themes', async ({ page }) => {
  const s = await scenario(page);
  const at = after(s);
  await page.goto(`/c/demo/org?tab=topics&as=table&q=e&at=${at}`);
  await expect(page.getByTestId('org-topics')).toBeVisible();
  for (const scheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme: scheme });
    await page.getByTestId('export-button').click();
    await expect(page.getByTestId('export-pop')).toBeVisible();
    await expect(page.getByTestId('export-lines')).toContainText('lignes');
    await page.screenshot({ path: `test-results/export/choose-${scheme}.png` });
    await page.getByTestId('export-close').click();
  }
  // In English too.
  await page.goto(`/c/demo/org?tab=topics&as=table&q=e&at=${at}`);
  await prefs(page).lang('en');
  await page.getByTestId('export-button').click();
  await expect(page.getByTestId('export-pop')).toContainText('Export the filtered list');
  await expect(page.getByTestId('export-go')).toHaveText('Export as CSV');
  await prefs(page).lang('fr');
});

// --- curves, the map and the flow ----------------------------------------------------------------------
// The oracle of a curve is the route of the curve, read at the span the file says; the one of the map and
// the flow is their own route, at the date and the zoom of the screen.

/** A file made by the export button inside `scope` (a format of its box, or none for the button with one format), as bytes. */
async function download(page: Page, scope: Locator, format: string | null) {
  const button = scope.getByTestId('export-button');
  if (format) {
    await button.click();
    await page.getByTestId(`export-format-${format}`).click();
  }
  // A view with one format makes the file at the click of the button itself.
  const [file] = await Promise.all([page.waitForEvent('download'), format ? page.getByTestId('export-go').click() : button.click()]);
  return { name: file.suggestedFilename(), bytes: readFileSync(await file.path()) };
}

interface CurveFile {
  cluster: string;
  view: string;
  at: number;
  filters: { kind: string; key: string; from: number; to: number };
  items: { t: number; v: number }[];
}

async function curveAPI(page: Page, f: CurveFile['filters']) {
  const r = await page.request.get(`${API}/demo/curve?${new URLSearchParams({ kind: f.kind, key: f.key, from: String(f.from), to: String(f.to) })}`);
  expect(r.ok()).toBe(true);
  return ((await r.json()).points ?? []) as { t: number; v: number }[];
}

async function openCurve(page: Page, at: number) {
  await page.goto(`/c/demo/t/clickstream?tab=curves&win=1h&at=${at}`);
  const curve = page.getByTestId('curve-topic_end');
  await expect(curve).toBeVisible();
  await expect.poll(async () => Number(await curve.getAttribute('data-points')), { timeout: 15_000 }).toBeGreaterThan(1);
  return curve;
}

test('a curve: the JSON and the CSV are its series, as many lines as points, with the date and the span of the view', async ({ page }) => {
  test.setTimeout(90_000);
  await scenario(page);
  // A fixed date whose last slice of the curve is closed. The curve has a point per slice of 5 minutes, written
  // by the collection (every 15 s) with the last reading of the slice: the slice that holds "now" is still being
  // written, and so are the ones that the replay of `demo` (15 minutes in 30 s, from the start of the server) has
  // not reached yet. A point that still moves after the file is made is what the reading of the API a few seconds
  // later would find different. So the test waits until the current slice has its first point (the replay is over
  // and the slices before are final), then takes the last second of the slice before it, which leaves at least
  // three slices of the replay in the span.
  const slice = 300_000;
  const current = () => Math.floor(Date.now() / slice) * slice;
  await expect
    .poll(
      async () => {
        const now = Date.now();
        const points = await curveAPI(page, { kind: 'topic_end', key: 'clickstream', from: now - 3_600_000, to: now });
        return points.length > 0 && points[points.length - 1].t * 1000 >= current();
      },
      { timeout: 60_000, intervals: [1000] },
    )
    .toBe(true);
  const at = current() - 1000;
  const curve = await openCurve(page, at);
  const shown = Number(await curve.getAttribute('data-points'));

  // The box says what is in the file, and offers the four formats.
  await curve.getByTestId('export-button').click();
  await expect(page.getByTestId('export-lines')).toContainText(`${shown} points`);
  for (const f of ['csv', 'json', 'svg', 'png']) await expect(page.getByTestId(`export-format-${f}`)).toBeVisible();
  await expect(page.getByTestId('export-pop')).toContainText('fond clair');
  await page.getByTestId('export-close').click();

  const json = await download(page, curve, 'json');
  const got = JSON.parse(json.bytes.toString('utf8')) as CurveFile;
  expect([got.cluster, got.at, got.filters.kind, got.filters.key]).toEqual(['demo', at, 'topic_end', 'clickstream']);
  expect(got.view).toBe('curve-topic_end-clickstream');
  expect(got.filters.to).toBe(at);
  expect(got.filters.to - got.filters.from).toBe(3_600_000);
  expect(json.name).toBe(`koncierge-demo-curve-topic_end-clickstream-${day(at)}.json`);
  const want = await curveAPI(page, got.filters);
  expect(want.length).toBe(shown);
  expect(got.items).toEqual(want);

  const csv = await download(page, curve, 'csv');
  expect(csv.name).toBe(`koncierge-demo-curve-topic_end-clickstream-${day(at)}.csv`);
  const text = csv.bytes.toString('utf8');
  checkCSV(text, at, got.filters, want);
  // One line for the headers, then one per point.
  expect(parseCSV(text.split('\r\n').slice(2).join('\r\n'))).toHaveLength(want.length + 1);
});

/** Parses an SVG file in the page, which is where the browser's own parser is. */
const parseSVG = (page: Page, text: string) =>
  page.evaluate((src) => {
    const doc = new DOMParser().parseFromString(src, 'image/svg+xml');
    const paths = [...doc.querySelectorAll('path')];
    return {
      error: doc.querySelector('parsererror')?.textContent ?? null,
      root: doc.documentElement.tagName,
      paths: paths.length,
      drawn: paths.filter((p) => /^M[^L]*L/.test(p.getAttribute('d') ?? '')).length,
      dashed: [...doc.querySelectorAll('line')].filter((l) => /stroke-dasharray:\s*6px/.test(l.getAttribute('style') ?? '')).length,
      texts: [...doc.querySelectorAll('text')].map((x) => x.textContent ?? ''),
      ground: doc.documentElement.firstElementChild?.getAttribute('fill'),
    };
  }, text);

test('a curve: the SVG parses, holds the path of the series, no CSS variable, a light ground in both themes', async ({ page }) => {
  test.setTimeout(90_000);
  await scenario(page);
  const curve = await openCurve(page, Date.now());
  const light = (await download(page, curve, 'svg')).bytes.toString('utf8');
  const seen = await parseSVG(page, light);
  expect(seen.error).toBeNull();
  expect(seen.root).toBe('svg');
  expect(seen.drawn).toBeGreaterThanOrEqual(1);
  expect(light).not.toContain('var(--');
  expect(seen.ground).toBe('#ffffff');
  // The title and the date of the view are in the image.
  expect(seen.texts.some((x) => x.includes('demo') && x.includes('→'))).toBe(true);
  expect(seen.texts.length).toBeGreaterThanOrEqual(4);

  // Taken in the dark theme, it is the same image: the light theme is read for it, and the page keeps its own.
  await page.evaluate(() => document.documentElement.setAttribute('data-theme', 'dark'));
  const dark = (await download(page, curve, 'svg')).bytes.toString('utf8');
  expect(dark).toBe(light);
  expect(await page.evaluate(() => document.documentElement.getAttribute('data-theme'))).toBe('dark');
});

test('a curve with thresholds and rules: both are in the image, dashed and solid', async ({ page }) => {
  test.setTimeout(240_000);
  // Broker 4 of `thresholds`: its CPU is under the rule cpu-hot (solid, severe).
  const loaded = page.waitForResponse((r) => r.url().endsWith('/api/v1/clusters/thresholds/rules'));
  await page.goto('/c/thresholds/b/4?tab=health&win=1h&view=sat');
  await loaded;
  const cpu = page.getByTestId('curve-broker_metric-process_cpu');
  await expect(cpu).toBeVisible();
  await expect.poll(async () => Number(await cpu.getAttribute('data-points')), { timeout: 120_000, intervals: [1000] }).toBeGreaterThan(1);
  await expect(cpu.getByTestId('curve-rule-cpu-hot')).toHaveCount(1);
  const text = (await download(page, cpu, 'svg')).bytes.toString('utf8');
  const seen = await parseSVG(page, text);
  expect(seen.error).toBeNull();
  expect(seen.texts.some((x) => x.includes('cpu-hot > 40'))).toBe(true);
  // The rule is a solid line, in the colour of its severity (the --bad of the light theme, #d43b3b).
  expect(text).toContain('stroke:rgb(212, 59, 59)');
  expect(text).not.toContain('var(--');

  // The disk of a broker carries the thresholds of the server, dashed.
  await page.goto('/c/demo/b/1?tab=health&win=1h&view=curves');
  const disk = page.getByTestId('curve-broker_disk_ratio');
  await expect(disk).toBeVisible();
  await expect.poll(async () => Number(await disk.getAttribute('data-points')), { timeout: 15_000 }).toBeGreaterThan(1);
  await expect(disk.locator('line.limit').first()).toBeAttached();
  expect((await parseSVG(page, (await download(page, disk, 'svg')).bytes.toString('utf8'))).dashed).toBeGreaterThan(0);
});

test('a curve: the PNG has the signature, a size, dimensions, and a drawn line', async ({ page }) => {
  test.setTimeout(90_000);
  await scenario(page);
  const curve = await openCurve(page, Date.now());
  await curve.getByTestId('export-button').click();
  await expect(page.getByTestId('export-format-png')).toContainText(/1\s?800 × \d/);
  await page.getByTestId('export-close').click();
  const file = await download(page, curve, 'png');
  expect(file.name).toMatch(/\.png$/);
  expect(file.bytes.subarray(0, 8).toString('hex')).toBe('89504e470d0a1a0a');
  expect(file.bytes.length).toBeGreaterThan(5_000);
  const [width, height] = [file.bytes.readUInt32BE(16), file.bytes.readUInt32BE(20)];
  expect(width).toBe(1800);
  expect(height).toBeGreaterThan(400);
  // Decoded, it is not a blank page: a white ground, grey text and the line in colour.
  const pixels = await page.evaluate(async (b64) => {
    const img = new Image();
    img.src = `data:image/png;base64,${b64}`;
    await img.decode();
    const c = document.createElement('canvas');
    c.width = img.width;
    c.height = img.height;
    const ctx = c.getContext('2d')!;
    ctx.drawImage(img, 0, 0);
    const d = ctx.getImageData(0, 0, c.width, c.height).data;
    let white = 0;
    let coloured = 0;
    for (let i = 0; i < d.length; i += 4) {
      if (d[i] === 255 && d[i + 1] === 255 && d[i + 2] === 255) white++;
      else if (Math.max(d[i], d[i + 1], d[i + 2]) - Math.min(d[i], d[i + 1], d[i + 2]) > 60) coloured++;
    }
    const at = (x: number, y: number) => Array.from(d.slice((y * c.width + x) * 4, (y * c.width + x) * 4 + 4));
    return { total: d.length / 4, white, coloured, corners: [at(0, 0), at(c.width - 1, 0), at(0, c.height - 1), at(c.width - 1, c.height - 1)] };
  }, file.bytes.toString('base64'));
  // A white ground to its four corners; the area under the line is a pale gradient (0.59) that takes as much
  // of the plot as the data does, so only the room outside the plot is sure to stay white, and strong colour is the line.
  expect(pixels.corners).toEqual(Array(4).fill([255, 255, 255, 255]));
  expect(pixels.white / pixels.total).toBeGreaterThan(0.2);
  expect(pixels.coloured).toBeGreaterThan(500);
  expect(pixels.coloured / pixels.total).toBeLessThan(0.1);
});

test('the map and the flow: one format, one click, items equal to the API at the date and the zoom of the screen', async ({ page }) => {
  test.setTimeout(90_000);
  const s = await scenario(page);
  const at = after(s);
  const body = page.locator('body');

  await page.goto(`/c/demo?at=${at}`);
  // The button of the home is a pictogram (a6): its text is its accessible name.
  await expect(page.getByTestId('export-button')).toHaveAttribute('aria-label', 'Exporter en JSON');
  const map = await download(page, body, null);
  expect(map.name).toBe(`koncierge-demo-map-${day(at)}.json`);
  const gotMap = JSON.parse(map.bytes.toString('utf8')) as { cluster: string; view: string; at: number; filters: object; items: { racks: unknown[] } };
  expect([gotMap.cluster, gotMap.view, gotMap.at, gotMap.filters]).toEqual(['demo', 'map', at, {}]);
  const wantMap = await (await page.request.get(`${API}/demo/map?at=${at}`)).json();
  expect(gotMap.items.racks.length).toBeGreaterThan(0);
  expect(gotMap.items).toEqual(wantMap);

  await page.goto(`/c/demo/flow?at=${at}&level=topics&view=physical`);
  await expect(page.getByTestId('flow-by-broker')).toHaveAttribute('aria-pressed', 'true');
  const flow = await download(page, body, null);
  expect(flow.name).toBe(`koncierge-demo-flow-${day(at)}.json`);
  const gotFlow = JSON.parse(flow.bytes.toString('utf8')) as { view: string; at: number; filters: object; items: { topics: unknown[] } };
  expect([gotFlow.view, gotFlow.at, gotFlow.filters]).toEqual(['flow', at, { view: 'physical' }]);
  const wantFlow = await (await page.request.get(`${API}/demo/flow?at=${at}&view=physical&groups=auto&middle=racks`)).json();
  expect(gotFlow.items.topics.length).toBeGreaterThan(0);
  expect(gotFlow.items).toEqual(wantFlow);

  // Zoomed on a topic, the zoom is in the filters, and the file is the answer of the zoom.
  await page.goto(`/c/demo/flow?at=${at}&topic=clickstream`);
  await expect(page.getByTestId('flow-by-topic')).toHaveAttribute('aria-pressed', 'true');
  const zoom = JSON.parse((await download(page, body, null)).bytes.toString('utf8')) as { filters: object; items: unknown };
  expect(zoom.filters).toEqual({ topic: 'clickstream' });
  expect(zoom.items).toEqual(await (await page.request.get(`${API}/demo/flow?at=${at}&topic=clickstream&groups=auto&middle=none`)).json());
});

// --- a list is one list: the date of a live reading, the state of a part that was not read ----------------------

/** The pages of the topics of `banc` as the export asks them (500 lines, cut to 3), live, each patched by `patch(call, body)`. */
async function livePages(page: Page, patch: (call: number, body: { at: number }) => void = () => {}) {
  const seen = { offsets: [] as number[], ats: [] as (string | null)[], calls: 0 };
  await page.route(
    (u) => u.pathname === `${API}/banc/topics` && u.searchParams.get('limit') === '500',
    async (route) => {
      const u = new URL(route.request().url());
      u.searchParams.set('limit', '3');
      seen.offsets.push(Number(u.searchParams.get('offset') ?? 0));
      seen.ats.push(u.searchParams.get('at'));
      const res = await route.fetch({ url: u.toString() });
      const body = await res.json();
      patch(++seen.calls, body);
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
    },
  );
  return seen;
}

test('a live list is read live, as the screen shows it, and its file carries the date of the reading and the fields of the screen', async ({ page }) => {
  test.setTimeout(120_000);
  const seen = await livePages(page);
  await page.goto('/c/banc/org?tab=topics&as=table&q=e');
  await expect(page.getByTestId('org-topics')).toBeVisible();
  // A collection landing between the export and the oracle makes the two readings differ: the reading is then taken again.
  let got: Envelope | undefined;
  let want: Record<string, unknown>[] = [];
  for (let attempt = 0; attempt < 5 && !got; attempt++) {
    seen.offsets.length = 0;
    seen.ats.length = 0;
    const file = JSON.parse((await exportAs(page, 'json')).text) as Envelope;
    want = await allItems(page, 'banc/topics', { q: 'e', sort: 'name' });
    const live = await (await page.request.get(`${API}/banc/topics?limit=1`)).json();
    if (live.at === file.at) got = file;
  }
  expect(got, 'the reading changed under each of the five exports').toBeDefined();
  expect(want.length).toBeGreaterThan(3);
  // Every page was read live, and the date of the file is the one of that reading.
  expect(seen.offsets.length).toBe(Math.ceil(want.length / 3));
  expect(seen.ats).toEqual(seen.offsets.map(() => null));
  expect(got!.at).toBeLessThanOrEqual(Date.now());
  // The lines of the screen: the same names, and the same fields, the sizes among them.
  expect(got!.items.map((i) => i.name)).toEqual(want.map((i) => i.name));
  expect(got!.items.map((i) => Object.keys(i).sort())).toEqual(want.map((i) => Object.keys(i).sort()));
  expect(got!.items.map((i) => i.bytes)).toEqual(want.map((i) => i.bytes));
  expect(got!.items.some((i) => Number(i.bytes) > 0)).toBe(true);
  expect(got!.items.some((i) => 'end' in i)).toBe(true);
});

test('a collection that lands between two pages of a live list: the list is read again from its first page, and the file is whole', async ({ page }) => {
  test.setTimeout(120_000);
  // The date of the reading changes on the second page of the first reading only.
  const seen = await livePages(page, (call, body) => {
    if (call === 2) body.at += 1;
  });
  await page.goto('/c/banc/org?tab=topics&as=table&q=e');
  await expect(page.getByTestId('org-topics')).toBeVisible();
  const file = JSON.parse((await exportAs(page, 'json')).text) as Envelope;
  const n = file.items.length;
  // Read from the first page twice, and not a line twice in the file.
  expect(seen.offsets.filter((o) => o === 0)).toHaveLength(2);
  expect(seen.offsets.length).toBe(2 + Math.ceil(n / 3));
  expect(new Set(file.items.map((i) => i.name)).size).toBe(n);
});

test('a live list that changes under each of its readings stops the export, with no file', async ({ page }) => {
  test.setTimeout(120_000);
  const downloads: string[] = [];
  page.on('download', (d) => downloads.push(d.suggestedFilename()));
  // Each page says another date than the one before.
  const seen = await livePages(page, (call, body) => {
    body.at += call;
  });
  await page.goto('/c/banc/org?tab=topics&as=table&q=e');
  await expect(page.getByTestId('org-topics')).toBeVisible();
  await page.getByTestId('export-button').click();
  await page.getByTestId('export-format-json').click();
  await page.getByTestId('export-go').click();
  await expect(page.getByTestId('export-failed')).toBeVisible();
  await expect(page.getByTestId('export-error')).toContainText('La liste a changé pendant l’export');
  await expect(page.getByTestId('export-resume')).toHaveText('Reprendre à la page 1');
  // The first reading and two more, each stopped at its second page.
  expect(seen.offsets).toEqual([0, 3, 0, 3, 0, 3]);
  expect(downloads).toEqual([]);
});

test('a total that changes between two pages of a list with no date stops the export, and "Resume" starts again from the first page', async ({ page }) => {
  test.setTimeout(90_000);
  const downloads: string[] = [];
  page.on('download', (d) => downloads.push(d.suggestedFilename()));
  let calls = 0;
  await page.goto('/c/banc/security?type=topic&permission=allow');
  await view(page, 'security-view-table');
  await expect(page.getByTestId('security-acls')).toBeVisible();
  // Laid once the screen has its own ACLs (it asks 500 too): the pages counted are the export's.
  await page.route(
    (u) => u.pathname === `${API}/banc/security/acls` && u.searchParams.get('limit') === '500' && !u.searchParams.has('account'),
    async (route) => {
      const u = new URL(route.request().url());
      u.searchParams.set('limit', '5');
      const res = await route.fetch({ url: u.toString() });
      const body = await res.json();
      // An ACL is created between the first and the second page.
      if (++calls === 2) body.total += 1;
      await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify(body) });
    },
  );
  const want = await allItems(page, 'banc/security/acls', { type: 'topic', permission: 'allow' });
  expect(want.length).toBeGreaterThan(10);

  await page.getByTestId('export-button').click();
  await page.getByTestId('export-format-json').click();
  await page.getByTestId('export-go').click();
  await expect(page.getByTestId('export-failed')).toBeVisible();
  await expect(page.getByTestId('export-error')).toContainText('La liste a changé pendant l’export');
  await expect(page.getByTestId('export-failed')).toContainText('Aucun fichier n’a été écrit');
  await expect(page.getByTestId('export-resume')).toHaveText('Reprendre à la page 1');
  expect(downloads).toEqual([]);

  const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-resume').click()]);
  const file = JSON.parse(readFileSync(await download.path(), 'utf8')) as Envelope;
  expect(file.items).toEqual(want);
});

test('ACLs that cannot be read stop the export, with no file: an empty one would pass for "no ACL"', async ({ page }) => {
  test.setTimeout(60_000);
  const downloads: string[] = [];
  page.on('download', (d) => downloads.push(d.suggestedFilename()));
  // What the API answers when the cluster refuses to describe its ACLs: 200, a state, a total of 0.
  await page.route(
    (u) => u.pathname === `${API}/banc/security/acls` && u.searchParams.get('limit') === '500',
    (route) => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ state: 'error', message: 'describe acls: broker unreachable', at: Date.now(), total: 0, offset: 0, items: [] }) }),
  );
  await page.goto('/c/banc/security');
  await view(page, 'security-view-table');
  await expect(page.getByTestId('security-acls')).toBeVisible();
  await page.getByTestId('export-button').click();
  await page.getByTestId('export-format-csv').click();
  await page.getByTestId('export-go').click();
  await expect(page.getByTestId('export-failed')).toBeVisible();
  await expect(page.getByTestId('export-error')).toContainText('La liste n’a pas pu être lue');
  await expect(page.getByTestId('export-error')).toContainText('broker unreachable');
  await expect(page.getByTestId('export-failed')).toContainText('Aucun fichier n’a été écrit');
  expect(downloads).toEqual([]);
});

test('a file made at once says nothing of a reading: no header of a list, no duration', async ({ page }) => {
  test.setTimeout(60_000);
  await scenario(page);
  const curve = await openCurve(page, Date.now());
  // The box of a reading, if it appears even for an instant.
  await page.evaluate(() => {
    const w = window as unknown as { __reading: boolean };
    w.__reading = false;
    new MutationObserver(() => {
      if (document.querySelector('[data-testid=export-running]')) w.__reading = true;
    }).observe(document.body, { subtree: true, childList: true });
  });
  await curve.getByTestId('export-button').click();
  await page.getByTestId('export-format-csv').click();
  const [file] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
  expect(file.suggestedFilename()).toMatch(/\.csv$/);
  await expect(page.getByTestId('export-done')).toContainText('enregistré');
  await expect(page.getByTestId('export-done')).not.toContainText('lu en');
  expect(await page.evaluate(() => (window as unknown as { __reading: boolean }).__reading)).toBe(false);
  // The map has one format and no choice: the same.
  await page.goto('/c/demo');
  await page.getByTestId('export-button').click();
  await expect(page.getByTestId('export-done')).toContainText('enregistré');
  await expect(page.getByTestId('export-done')).not.toContainText('lu en');
  await expect(page.getByText('Relecture de la liste')).toHaveCount(0);
});

test('the box of a reading comes only when the reading lasts: a list of one page does not flash it', async ({ page }) => {
  test.setTimeout(60_000);
  await page.goto('/c/banc/security?type=topic&permission=allow');
  await view(page, 'security-view-table');
  await expect(page.getByTestId('security-acls')).toBeVisible();
  await page.evaluate(() => {
    const w = window as unknown as { __reading: boolean };
    w.__reading = false;
    new MutationObserver(() => {
      if (document.querySelector('[data-testid=export-running]')) w.__reading = true;
    }).observe(document.body, { subtree: true, childList: true });
  });
  await page.getByTestId('export-button').click();
  await page.getByTestId('export-format-json').click();
  const [file] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
  expect(file.suggestedFilename()).toMatch(/\.json$/);
  await expect(page.getByTestId('export-done')).toContainText('enregistré');
  expect(await page.evaluate(() => (window as unknown as { __reading: boolean }).__reading)).toBe(false);

  // A page that takes its time: the box is there, with its progress, until the file is made.
  await page.getByTestId('export-done-close').click();
  await page.route(
    (u) => u.pathname === `${API}/banc/security/acls` && u.searchParams.get('limit') === '500',
    async (route) => {
      await new Promise((r) => setTimeout(r, 1500));
      await route.continue();
    },
  );
  await page.getByTestId('export-button').click();
  await page.getByTestId('export-format-json').click();
  const [slow] = await Promise.all([page.waitForEvent('download'), page.getByTestId('export-go').click()]);
  expect(slow.suggestedFilename()).toMatch(/\.json$/);
  expect(await page.evaluate(() => (window as unknown as { __reading: boolean }).__reading)).toBe(true);
});

// v59 L0.12: at the foot of the column, the box opens upward and the column does not cut it.
test('opened from a button near the bottom, the box of the export is whole in the window', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto('/_briques');
  await page.getByTestId('side-foot').getByTestId('export-button').click();
  const pop = page.getByTestId('export-pop');
  await expect(pop).toBeVisible();
  // Inside the window, and what stands at its four corners is the box itself: nothing cuts it.
  const seen = await pop.evaluate((el) => {
    const r = el.getBoundingClientRect();
    const at = [[r.left + 4, r.top + 4], [r.right - 4, r.top + 4], [r.left + 4, r.bottom - 4], [r.right - 4, r.bottom - 4]];
    return {
      inside: r.left >= 0 && r.top >= 0 && r.right <= window.innerWidth && r.bottom <= window.innerHeight,
      uncut: at.every(([x, y]) => el.contains(document.elementFromPoint(x, y))),
    };
  });
  expect(seen).toEqual({ inside: true, uncut: true });
});
