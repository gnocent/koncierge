import { test, expect, type Locator, type Page } from '@playwright/test';
import { showColumns } from './frame-helpers';
import { prefs } from './frame-helpers';
import { closeCompare, openCompare } from './foot-helpers';
import { noTour } from './helpers';

// What the v25 shows with days of history behind it, read on a DEMO SERVER that is already up and keeps a history of weeks: the gap to the
// usual (pill, head sentence), the usual band and the week before on a curve, the catch-up hypothesis at the usual speed, the lag in the
// flow, the grid of 72 hours. The simulator of the suite has 12 to 72 hours of history, so these states cannot be seen there; the other specs
// prove the states WITHOUT a reference.
//
// It is skipped unless KONCIERGE_HISTORY_URL is set (the address of the demo, e.g. http://127.0.0.1:8125), so the ordinary suite never runs
// it. The account is KONCIERGE_HISTORY_USER / KONCIERGE_HISTORY_PASSWORD (a reader of the cluster is enough), the cluster
// KONCIERGE_HISTORY_CLUSTER (`large`). `KONCIERGE_DEMO_SPEC=1 bash recette/demo-v25.sh` starts the demo on the kept set of 39 days, shifted so
// that it ends now, waits for the first pass of the usual, runs this spec with playwright.history.config.ts, and stops everything.
//
// The objects are chosen by the API at the start, from what the server serves (never a name written here), and the screen is compared with
// what the API says about them. A case that finds no such object in the set at that moment is reported as « non applicable » (skipped with
// its reason), not green. The server's figures move (a reading every 15 s), so a figure is compared with the API read again while the
// screen is waited for (expect.poll), and a percentage is allowed one point.
const URL = process.env.KONCIERGE_HISTORY_URL ?? '';
const USER = process.env.KONCIERGE_HISTORY_USER ?? 'ops';
const PASSWORD = process.env.KONCIERGE_HISTORY_PASSWORD ?? '';
const CL = process.env.KONCIERGE_HISTORY_CLUSTER ?? 'large';
const API = `/api/v1/clusters/${CL}`;

test.skip(!URL, 'no demo server: set KONCIERGE_HISTORY_URL (see recette/demo-v25.sh, KONCIERGE_DEMO_SPEC=1)');
test.use({ baseURL: URL || undefined });

// --- what the API serves ---------------------------------------------------------------------------------------------------

interface Fig {
  value?: number;
  now?: number;
  days: number;
}
interface Catch {
  state: string;
  eta_ms?: number;
  read?: number;
  produced?: number;
  hypothesis?: { eta_ms?: number; read_p95: number; produced: number; days: number };
}
interface TopicRow {
  name: string;
  rate?: number;
  usual?: { rate?: Fig };
}
interface GroupRow {
  name: string;
  lag?: number;
  rate?: number;
  topics?: string[];
  topics_by_lag?: { topic: string }[];
  usual?: { read?: Fig; lag?: Fig; read_p95?: Fig };
  catchup?: Catch;
}

async function api<T>(page: Page, path: string): Promise<T> {
  const r = await page.request.get(`${API}${path}`, { headers: { 'X-Requested-With': 'koncierge' } });
  expect(r.ok(), `GET ${API}${path} -> ${r.status()}`).toBe(true);
  return r.json();
}

/** The change of `now` against `value`, in percent, rounded as the screen rounds it (nothing to divide by when value is 0). */
const change = (f: Fig): number | undefined => {
  if (f.value === undefined || f.now === undefined || f.value === 0) return undefined;
  const d = ((f.now - f.value) / f.value) * 100;
  return Math.sign(d) * Math.round(Math.abs(d));
};
/** A figure that is far over the threshold of 25 % (30 here, so that a rounding or a move of the server cannot flip it) and well over the floor. */
const clearlyOff = (f: Fig | undefined): f is Fig => !!f && f.value !== undefined && f.now !== undefined && f.value >= 2 && Math.abs(change(f) ?? 0) >= 30;
/** A figure well inside the threshold (under 20 %) and over the floor: no pill must be on it. */
const clearlyQuiet = (f: Fig | undefined): f is Fig => !!f && f.value !== undefined && f.now !== undefined && f.value >= 2 && Math.abs(change(f) ?? 99) < 20;

interface Picks {
  topicOff?: TopicRow;
  topicQuiet?: TopicRow;
  /** A topic with a usual, the most produced first (for the curve). */
  topicUsual?: TopicRow;
  groupLagOff?: GroupRow;
  groupReadOff?: GroupRow;
  groupHyp?: GroupRow;
  /** A group that is late and reads, with its topic. */
  groupBusy?: GroupRow;
  busyTopic?: string;
  counts: string;
  /** The largest gap of a topic to its usual in the set, in percent: what the cases that find none say. */
  maxTopicGap: number;
}
let picks: Promise<Picks> | undefined;
const pick = (page: Page): Promise<Picks> =>
  (picks ??= (async () => {
    const topics = (await api<{ items: TopicRow[] }>(page, '/topics?sort=bytes_rate&desc=true&limit=10000')).items ?? [];
    const groups = (await api<{ items: GroupRow[] }>(page, '/groups?sort=lag&desc=true&limit=1000')).items ?? [];
    const withTopics = groups.filter((g) => (g.topics_by_lag?.[0]?.topic ?? g.topics?.[0]) !== undefined);
    const busy = groups.find((g) => (g.lag ?? 0) > 0 && (g.rate ?? 0) > 0 && (g.topics_by_lag?.[0]?.topic ?? g.topics?.[0]) !== undefined) ?? withTopics[0];
    const p: Picks = {
      topicOff: topics.find((t) => clearlyOff(t.usual?.rate)),
      topicQuiet: topics.find((t) => clearlyQuiet(t.usual?.rate)),
      topicUsual: topics.find((t) => t.usual?.rate?.value !== undefined),
      groupLagOff: groups.find((g) => clearlyOff(g.usual?.lag)),
      groupReadOff: groups.find((g) => clearlyOff(g.usual?.read)),
      groupHyp: groups.find((g) => g.catchup?.state === 'never' && g.catchup.hypothesis !== undefined),
      groupBusy: busy,
      busyTopic: busy ? (busy.topics_by_lag?.[0]?.topic ?? busy.topics?.[0]) : undefined,
      maxTopicGap: Math.max(0, ...topics.map((t) => Math.abs((t.usual?.rate && change(t.usual.rate)) || 0))),
      counts: `${topics.length} topics (${topics.filter((t) => t.usual?.rate?.value !== undefined).length} with a usual), ${groups.length} groups (${groups.filter((g) => g.usual?.read?.value !== undefined).length} with a usual read)`,
    };
    return p;
  })());

// --- the words of the screen (fr-FR), as the figures of the API are written there ---------------------------------------------
const flat = (s: string | null | undefined) => (s ?? '').replace(/[\s\u00a0\u202f]+/g, ' ').trim();
const nfr = (n: number, o?: Intl.NumberFormatOptions) => flat(n.toLocaleString('fr-FR', o));
/** lib/format.ts `rate`. */
const rate = (n: number) => (n >= 10_000 ? `${nfr(n / 1000, { maximumFractionDigits: 0 })} k` : n >= 1000 ? `${nfr(n / 1000, { maximumFractionDigits: 1 })} k` : nfr(n, { maximumFractionDigits: n < 10 ? 1 : 0 }));
/** lib/format.ts `duration`, in French. */
function duration(ms: number): string {
  const s = Math.max(0, Math.round(ms / 1000));
  if (s < 60) return `${s} s`;
  if (s < 3600) return `${Math.floor(s / 60)} min`;
  const h = Math.floor(s / 3600);
  if (h < 24) return `${h} h ${String(Math.floor((s % 3600) / 60)).padStart(2, '0')}`;
  return `${Math.floor(h / 24)} j ${h % 24} h`;
}
/** A figure as the screen writes it (« 1 234,5 »), as a number. */
const num = (words: string | undefined) => Number((words ?? '').replace(/ /g, '').replace(',', '.'));
/** A line of what a case measured, in the report of the run. */
const say = (line: string) => console.log(`      ${line}`);
const text = async (l: Locator) => flat(await l.textContent());
/** The percentage a pill carries (data-pct), one point from the API's own `now` and `value`. */
const pctOf = async (pill: Locator) => Number(await pill.getAttribute('data-pct'));
const skipNone = (what: string, p: Picks) => {
  say(`non applicable : ${what}; the set has: ${p.counts}; largest gap of a topic to its usual: ${nfr(p.maxTopicGap, { maximumFractionDigits: 3 })} %`);
  test.skip(true, `non applicable : ${what}`);
};

test.beforeEach(async ({ page }) => {
  await noTour(page);
  await page.goto('/');
  await expect(page.getByRole('heading', { name: 'Connexion' })).toBeVisible();
  await page.getByLabel('Utilisateur').fill(USER);
  await page.getByLabel('Mot de passe').fill(PASSWORD);
  await page.getByRole('button', { name: 'Se connecter' }).click();
  await expect(page.getByRole('heading', { name: 'Connexion' })).toHaveCount(0, { timeout: 30_000 });
  await prefs(page).lang('fr');
});

/** The row of a list that holds a name, the list being filtered on it. */
const rowOf = (page: Page, list: string, name: string) =>
  page.getByTestId(list).locator('tbody tr').filter({ has: page.locator('td[data-col="name"] a').getByText(name, { exact: true }) }).first();

test.describe('the history of the demo, on screen', () => {
  test('1a. the list of the topics: a pill where the gap is over 25 %, with the percentage of the API and both values in the tip', async ({ page }) => {
    const p = await pick(page);
    if (!p.topicOff) return skipNone('no topic whose last hour is 30 % or more away from its usual', p);
    const off = p.topicOff;
    await page.goto(`/c/${CL}/org?tab=topics&as=table&q=${encodeURIComponent(off.name)}`);
    // 0.59: the gap has a column of its own, folded at first.
    await showColumns(page, 'org-topics', 'gap');
    const cell = rowOf(page, 'org-topics', off.name).locator('td[data-col="gap"]');
    const pill = cell.getByTestId('usual-dev');
    await expect(pill, `${off.name}: API usual ${JSON.stringify(off.usual?.rate)}`).toBeVisible({ timeout: 30_000 });
    await expect(pill).toHaveAttribute('data-state', 'pct');
    // The percentage on screen is the one the API's `now` and `value` give, one point apart at most (the API read again, a pass may have moved it).
    await expect
      .poll(async () => {
        const f = (await api<{ items: TopicRow[] }>(page, `/topics?q=${encodeURIComponent(off.name)}&limit=100`)).items.find((t) => t.name === off.name)?.usual?.rate;
        const want = f ? change(f) : undefined;
        return want === undefined ? 'no figure' : Math.abs((await pctOf(pill)) - want) <= 1 ? 'ok' : `screen ${await pctOf(pill)} vs API ${want} (${JSON.stringify(f)})`;
      }, { timeout: 20_000 })
      .toBe('ok');
    // The tip carries the usual and the last hour.
    await pill.hover();
    const tip = page.locator('#tip-bubble');
    await expect(tip).toContainText('par rapport à l’habitude');
    const f = off.usual!.rate!;
    expect(flat(await tip.textContent())).toContain(`${rate(f.value!)} msg/s`);
    expect(flat(await tip.textContent())).toContain(`${rate(f.now!)} msg/s`);
  });

  test('1b. the list of the topics: no pill on a topic whose gap is under the threshold, which keeps its rate', async ({ page }) => {
    const p = await pick(page);
    if (!p.topicQuiet) return skipNone('no topic well inside its usual', p);
    const quiet = p.topicQuiet;
    await page.goto(`/c/${CL}/org?tab=topics&as=table&q=${encodeURIComponent(quiet.name)}`);
    const qcell = rowOf(page, 'org-topics', quiet.name).locator('td[data-col="produced"]');
    await expect(qcell, `${quiet.name}: API usual ${JSON.stringify(quiet.usual?.rate)}`).toContainText('msg/s', { timeout: 30_000 });
    await expect(qcell.getByTestId('usual-dev')).toHaveCount(0);
    // And the page as a whole, where the API says no topic of the page is over the threshold: no pill at all.
    await page.goto(`/c/${CL}/org?tab=topics&as=table&sort=bytes_rate&dir=desc`);
    await expect(page.locator('td[data-col="produced"]').first()).toContainText('msg/s', { timeout: 30_000 });
    if (!p.topicOff) await expect(page.getByTestId('usual-dev')).toHaveCount(0);
  });

  test('2a. the head of a topic says its gap and the usual it rests on', async ({ page }) => {
    const p = await pick(page);
    if (!p.topicOff) return skipNone('no topic whose last hour is 30 % or more away from its usual', p);
    const f = p.topicOff.usual!.rate!;
    // 0.59: the first line of the tab Activity says the usual beside what is produced, and its verdict the gap.
    await page.goto(`/c/${CL}/t/${encodeURIComponent(p.topicOff.name)}?tab=live`);
    const head = page.getByTestId('topic-live-top');
    await expect(head, `${p.topicOff.name}: API usual ${JSON.stringify(f)}`).toContainText('d’habitude', { timeout: 30_000 });
    const said = await text(head);
    expect(Math.abs(num(/produits, ([\d ,]+) d’habitude/.exec(said)?.[1]) - f.value!), said).toBeLessThanOrEqual(Math.max(0.1, f.value! * 0.01));
    const pct = /produit, ([+−])(\d+)\s% sur 1 h/.exec(said);
    if (pct) expect(Math.abs((pct[1] === '−' ? -1 : 1) * Number(pct[2]) - change(f)!), said).toBeLessThanOrEqual(1);
    else expect(said).toMatch(/Loin de son habitude|Lu en retard|arrêté/);
  });

  test('2b. the head of a group says the gap of its lag and of what it reads, with the usual of each', async ({ page }) => {
    const p = await pick(page);
    if (!p.groupLagOff && !p.groupReadOff) return skipNone('no group whose lag or reading is 30 % or more away from its usual', p);
    if (p.groupLagOff) {
      const f = p.groupLagOff.usual!.lag!;
      say(`group ${p.groupLagOff.name}: lag ${JSON.stringify(f)}`);
      // 0.59: the tab Lag says the usual beside what is not read, where its first line has the room.
      await page.setViewportSize({ width: 1920, height: 1000 });
      await page.goto(`/c/${CL}/g/${encodeURIComponent(p.groupLagOff.name)}?view=topics`);
      await expect.poll(async () => text(page.getByTestId('group-lag-top')), { message: `API usual lag ${JSON.stringify(f)}`, timeout: 30_000 }).toMatch(new RegExp(`non lus?, ${nfr(Math.round(f.value!))} d’habitude`));
    }
    if (p.groupReadOff) {
      const f = p.groupReadOff.usual!.read!;
      await page.goto(`/c/${CL}/g/${encodeURIComponent(p.groupReadOff.name)}`);
      const read = page.getByTestId('group-activity-usual').getByTestId('usual-dev');
      await expect(read, `${p.groupReadOff.name}: API usual read ${JSON.stringify(f)}`).toBeVisible({ timeout: 30_000 });
      expect(Math.abs((await pctOf(read)) - change(f)!)).toBeLessThanOrEqual(1);
      await read.hover();
      expect(flat(await page.locator('#tip-bubble').textContent())).toContain(`${rate(f.value!)} msg/s`);
    }
    // One of the two only: say so, the case is half done.
    if (!p.groupLagOff || !p.groupReadOff) say(`partial: only the ${p.groupLagOff ? 'lag' : 'reading'} of a group could be checked (the set has no group whose ${p.groupLagOff ? 'reading' : 'lag'} is 30 % or more off its usual)`);
  });

  test('2c. the list of the groups: pills on the rate read and on the lag, the percentages of the API', async ({ page }) => {
    const p = await pick(page);
    if (!p.groupLagOff && !p.groupReadOff) return skipNone('no group whose lag or reading is 30 % or more away from its usual', p);
    for (const [g, col, figure] of [
      [p.groupReadOff, 'read', p.groupReadOff?.usual?.read],
      [p.groupLagOff, 'lag', p.groupLagOff?.usual?.lag],
    ] as const) {
      if (!g || !figure) continue;
      await page.goto(`/c/${CL}/org?tab=groups&as=table&q=${encodeURIComponent(g.name)}`);
      // The gaps of both figures are said in the column of the trend, the lag first.
      await showColumns(page, 'org-groups', 'trend');
      const pills = rowOf(page, 'org-groups', g.name).locator('td[data-col="trend"]').getByTestId('usual-dev');
      const pill = col === 'lag' ? pills.first() : pills.last();
      await expect(pill, `${g.name}: API usual ${col} ${JSON.stringify(figure)}`).toBeVisible({ timeout: 30_000 });
      expect(Math.abs((await pctOf(pill)) - change(figure)!)).toBeLessThanOrEqual(1);
    }
  });

  test('3. the curve of a topic: the usual band with its legend and its reading, the week before as a second series, nothing greyed', async ({ page }) => {
    const p = await pick(page);
    if (!p.topicUsual) return skipNone('no topic with a usual', p);
    const name = p.topicUsual.name;
    say(`topic ${name}`);
    await page.goto(`/c/${CL}/t/${encodeURIComponent(name)}?tab=curves&win=24h&usual=band&cmp=1w`);
    const curve = page.getByTestId('curve-topic_end');
    await expect(curve).toBeVisible({ timeout: 30_000 });
    await openCompare(page);
    await expect(page.getByTestId('foot-usual')).toBeVisible();
    // Not greyed: both blocks can be taken, and none says why not.
    await expect(page.getByTestId('foot-usual-band')).toBeEnabled();
    await expect(page.getByTestId('foot-usual-band')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('foot-compare-1w')).toBeEnabled();
    await expect(page.getByTestId('foot-compare-1w')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('foot-usual')).not.toContainText('Il faut 7 jours');
    await expect(page.getByTestId('foot-compare')).not.toContainText(/passé absent|hors historique|Le cluster n’a pas de relevé/);
    await closeCompare(page);

    // The band: hours drawn, the legend, the reading, which is the usual the API gives for the hour of the last point.
    const bands = curve.getByTestId('curve-band');
    await expect.poll(() => bands.count(), { timeout: 30_000 }).toBeGreaterThanOrEqual(20);
    const bandCount = await bands.count();
    await expect(curve.getByTestId('curve-usual-legend')).toContainText('Habituel');
    const read = curve.getByTestId('curve-usual-read');
    await expect(read).toBeVisible();
    const now = Date.now();
    const band = (await api<{ points: { t: number; v: number }[] }>(page, `/usual-band?kind=topic_end&key=${encodeURIComponent(name)}&from=${now - 86_400_000}&to=${now}`)).points ?? [];
    expect(band.length, 'the band of the API').toBeGreaterThanOrEqual(20);
    const shown = Number(await read.getAttribute('data-value'));
    expect(band.map((b) => b.v), `the reading ${shown} is one of the hours of the band of the API`).toContainEqual(expect.closeTo(shown, 6));
    // The reading is the one of the last hour that has a usual (the hour of the last point of the curve).
    const lastHour = band.filter((b) => b.t * 1000 <= now).at(-1)!;
    expect(shown, `the band's last hour starts at ${new Date(lastHour.t * 1000).toISOString()}`).toBeCloseTo(lastHour.v, 6);

    // The week before: a dashed second series whose points exist, a legend, a reading, and the API has the points of that window.
    const lines = curve.getByTestId('curve-cmp-line');
    // Attached, not visible: a series that is flat all day (the topics of this set) draws a line with no height, which a browser calls hidden.
    await expect(lines.first()).toBeAttached({ timeout: 30_000 });
    const segments = await lines.evaluateAll((els) => els.map((e) => (e.getAttribute('d') ?? '').split(/[ML]/).filter((s) => s.trim()).length));
    expect(Math.max(...segments), `points of the dashed line, by piece: ${segments}`).toBeGreaterThanOrEqual(10);
    await expect(curve.getByTestId('curve-cmp-legend')).toContainText('Semaine d’avant');
    await expect(curve.getByTestId('curve-cmp-read')).toBeVisible();
    const week = (await api<{ points: { t: number; v: number }[] }>(page, `/curve?kind=topic_end&key=${encodeURIComponent(name)}&from=${now - 86_400_000 - 7 * 86_400_000}&to=${now - 7 * 86_400_000}`)).points ?? [];
    say(`${name}: band of ${band.length} hours, week before of ${week.length} points, ${bandCount} band rects, dashed line of ${Math.max(...segments)} points`);
    expect(week.length, 'the week before, by the API').toBeGreaterThanOrEqual(144);
    await expect(page.getByTestId('foot-compare-1w')).toBeEnabled();
  });

  test('4. a group that does not catch up and has a usual speed: the hypothesis and its base are the ones of the API', async ({ page }) => {
    const p = await pick(page);
    if (!p.groupHyp) return skipNone('no group that does not catch up has a usual speed of reading (hypothesis)', p);
    const name = p.groupHyp.name;
    say(`group ${name}: ${JSON.stringify(p.groupHyp.catchup)}`);
    await page.goto(`/c/${CL}/g/${encodeURIComponent(name)}`);
    // 0.59: the reservoir of the tab Activity says it at its right: when it is caught up at that speed, or that even that speed is not enough.
    const tank = page.getByTestId('activity-tank');
    await expect(tank, `${name}: API catchup ${JSON.stringify(p.groupHyp.catchup)}`).toBeVisible({ timeout: 30_000 });
    await expect
      .poll(
        async () => {
          const c = (await api<{ summary: { catchup?: Catch } }>(page, `/groups/${encodeURIComponent(name)}`)).summary.catchup;
          const h = c?.hypothesis;
          if (c?.state !== 'never' || !h) return `the API no longer gives a hypothesis (${JSON.stringify(c)})`;
          const said = await text(page.getByTestId('group-activity'));
          const at = /(rattrapé vers [\d: ]+|ne rattrape pas,|pas rattrapé en 24 h,) ?(s’il lit|même à) ([\d ,]+) msg\/s/.exec(said);
          if (!at) return `screen « ${said.slice(-300)} »`;
          return Math.abs(num(at[3]) - h.read_p95) <= Math.max(0.1, h.read_p95 * 0.01) && at[1].startsWith('ne ') === (h.eta_ms === undefined) ? 'ok' : `screen « ${at[0]} » vs API ${JSON.stringify(h)}`;
        },
        { timeout: 30_000, intervals: [1000] },
      )
      .toBe('ok');
    // The list says it too.
    await page.goto(`/c/${CL}/org?tab=groups&as=table&q=${encodeURIComponent(name)}`);
    await showColumns(page, 'org-groups', 'catchup');
    await expect(rowOf(page, 'org-groups', name).getByTestId('org-group-catchup')).toContainText('hypothèse', { timeout: 30_000 });
  });

  // The curves on the nodes and the three units are gone: the curves of the chosen consumer group are in its detail, and the column
  // writes the messages, the bytes and the oldest unread together.
  test('5. the flow: the detail of a group draws its curves and writes its unread', async ({ page }) => {
    const p = await pick(page);
    if (!p.busyTopic || !p.groupBusy) return skipNone('no group with a topic', p);
    const flow = await api<{ groups?: { id: string; name: string }[]; lag_series?: Record<string, { cells?: unknown[] }> }>(page, `/flow?topic=${encodeURIComponent(p.busyTopic)}&series=1&cols=24`);
    const g = (flow.groups ?? []).find((n) => n.id.startsWith('g:') && flow.lag_series?.[n.id]);
    expect(g, `the API serves lag_series for the group nodes of ${p.busyTopic}`).toBeTruthy();
    await page.goto(`/c/${CL}/flow?topic=${encodeURIComponent(p.busyTopic)}&lu=${encodeURIComponent(`group:${g!.name}`)}`);
    const detail = page.getByTestId('flow-detail');
    await expect(detail.locator('[data-testid^="flow-panel-curve-"]').first()).toBeVisible({ timeout: 30_000 });
    await expect(detail).toContainText('Non lus');
  });

  test('6. the lag of a group by partition: the 96 columns of the route, and its partitions drawn, those behind by name', async ({ page }) => {
    const p = await pick(page);
    if (!p.groupBusy) return skipNone('no group with a topic', p);
    const name = p.groupBusy.name;
    // 0.59: the band Partitions of the tab Activity, on the period of the foot (24 h, 96 columns).
    const asked = page.waitForResponse((r) => /\/lag-grid\?.*cols=96/.test(r.url()), { timeout: 60_000 });
    await page.goto(`/c/${CL}/g/${encodeURIComponent(name)}`);
    const grid = (await (await asked).json()) as { partitions: number; rows: { partition: number; cells: (number | null)[] }[] };
    const cells = grid.rows.flatMap((r) => r.cells);
    const measured = cells.filter((c) => c !== null).length;
    say(`grid of ${name}: ${grid.rows.length} rows of ${grid.partitions}, ${measured} measured cells of ${cells.length}`);
    for (const r of grid.rows) expect(r.cells.length).toBe(96);
    expect(measured, 'measured cells in the API').toBeGreaterThan(0);
    const band = page.getByTestId('activity-partitions');
    await expect(band, name).toBeVisible({ timeout: 60_000 });
    // By partition, or by member when each of them is behind on all it holds.
    await expect(band.getByTestId('activity-pick').first()).toBeAttached();
    await expect(page.getByTestId('group-activity')).toContainText(/non lus?/);
  });
});
