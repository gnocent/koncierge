import { test, expect, type Locator, type Page } from '@playwright/test';
import { prefs } from './frame-helpers';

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
    const cell = rowOf(page, 'org-topics', off.name).locator('td[data-col="produced"]');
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
    await expect(tip).toContainText('par rapport à d’habitude');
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
    await page.goto(`/c/${CL}/t/${encodeURIComponent(p.topicOff.name)}?tab=placement`);
    const head = page.getByTestId('topic-produced');
    await expect(head.getByTestId('usual-dev'), `${p.topicOff.name}: API usual ${JSON.stringify(f)}`).toBeVisible({ timeout: 30_000 });
    await expect(head.getByTestId('usual-words')).toHaveText(new RegExp(`^par rapport à d’habitude \\(${rate(f.value!).replace(/ /g, '\\s')} msg/s\\)$`));
    expect(Math.abs((await pctOf(head.getByTestId('usual-dev'))) - change(f)!)).toBeLessThanOrEqual(1);
  });

  test('2b. the head of a group says the gap of its lag and of what it reads, with the usual of each', async ({ page }) => {
    const p = await pick(page);
    if (!p.groupLagOff && !p.groupReadOff) return skipNone('no group whose lag or reading is 30 % or more away from its usual', p);
    if (p.groupLagOff) {
      const f = p.groupLagOff.usual!.lag!;
      say(`group ${p.groupLagOff.name}: lag ${JSON.stringify(f)}`);
      await page.goto(`/c/${CL}/g/${encodeURIComponent(p.groupLagOff.name)}`);
      const head = page.getByTestId('group-lag');
      await expect(head.getByTestId('usual-dev'), `${p.groupLagOff.name}: API usual lag ${JSON.stringify(f)}`).toBeVisible({ timeout: 30_000 });
      expect(await text(head.getByTestId('usual-words'))).toContain(`par rapport à d’habitude (${nfr(Math.round(f.value!))} message`);
      expect(Math.abs((await pctOf(head.getByTestId('usual-dev'))) - change(f)!)).toBeLessThanOrEqual(1);
    }
    if (p.groupReadOff) {
      const f = p.groupReadOff.usual!.read!;
      await page.goto(`/c/${CL}/g/${encodeURIComponent(p.groupReadOff.name)}`);
      const head = page.getByTestId('group-read');
      await expect(head.getByTestId('usual-dev'), `${p.groupReadOff.name}: API usual read ${JSON.stringify(f)}`).toBeVisible({ timeout: 30_000 });
      expect(await text(head.getByTestId('usual-words'))).toContain(`par rapport à d’habitude (${rate(f.value!)} msg/s)`);
      expect(Math.abs((await pctOf(head.getByTestId('usual-dev'))) - change(f)!)).toBeLessThanOrEqual(1);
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
      const pill = rowOf(page, 'org-groups', g.name).locator(`td[data-col="${col}"]`).getByTestId('usual-dev');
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
    await expect(curve.getByTestId('curve-usual')).toBeVisible({ timeout: 30_000 });
    // Not greyed: both blocks can be taken, and none says why not.
    await expect(curve.getByTestId('curve-usual-band')).toBeEnabled();
    await expect(curve.getByTestId('curve-usual-band')).toHaveAttribute('aria-pressed', 'true');
    await expect(curve.getByTestId('curve-compare-1w')).toBeEnabled();
    await expect(curve.getByTestId('curve-compare-1w')).toHaveAttribute('aria-pressed', 'true');
    await expect(curve.getByTestId('curve-usual')).not.toContainText('Il faut 7 jours');
    await expect(curve.getByTestId('curve-compare')).not.toContainText(/passé absent|hors historique|Le cluster n’a pas de relevé/);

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
    await expect(curve.getByTestId('curve-compare-1w')).toBeEnabled();
  });

  test('4. a group that does not catch up and has a usual speed: the hypothesis and its base are the ones of the API', async ({ page }) => {
    const p = await pick(page);
    if (!p.groupHyp) return skipNone('no group that does not catch up has a usual speed of reading (hypothesis)', p);
    const name = p.groupHyp.name;
    say(`group ${name}: ${JSON.stringify(p.groupHyp.catchup)}`);
    await page.goto(`/c/${CL}/g/${encodeURIComponent(name)}`);
    const figure = page.getByTestId('group-catchup');
    await expect(figure, `${name}: API catchup ${JSON.stringify(p.groupHyp.catchup)}`).toBeVisible({ timeout: 30_000 });
    const hyp = page.getByTestId('group-catchup-hypothesis');
    await expect(hyp).toBeVisible();
    await expect(hyp).toContainText('hypothèse');
    expect(await hyp.evaluate((e) => getComputedStyle(e).borderTopStyle)).toBe('dashed');
    // The words are those of what the route of the group serves now (read again until the screen has it).
    await expect
      .poll(
        async () => {
          const c = (await api<{ summary: { catchup?: Catch } }>(page, `/groups/${encodeURIComponent(name)}`)).summary.catchup;
          const h = c?.hypothesis;
          if (c?.state !== 'never' || !h) return `the API no longer gives a hypothesis (${JSON.stringify(c)})`;
          const line = h.eta_ms ? `à sa vitesse habituelle (p95 sur 7 j) : environ ${duration(h.eta_ms)}` : `même à sa vitesse habituelle (p95 sur 7 j : ${rate(h.read_p95)} msg/s lus), il ne rattrape pas`;
          const base = `base : ${rate(h.read_p95)} msg/s lus (p95 sur 7 j), ${rate(h.produced)} msg/s produits`;
          const [l, b] = [await text(page.getByTestId('group-catchup-hypothesis-line')), await text(hyp)];
          return l === line && b.includes(base) ? 'ok' : `screen « ${l} » / « ${b} » vs API « ${line} » / « ${base} »`;
        },
        { timeout: 30_000, intervals: [1000] },
      )
      .toBe('ok');
    // The list says it too.
    await page.goto(`/c/${CL}/org?tab=groups&as=table&q=${encodeURIComponent(name)}`);
    await expect(rowOf(page, 'org-groups', name).getByTestId('org-group-catchup')).toContainText('hypothèse', { timeout: 30_000 });
  });

  test('5. the flow: the group nodes draw a curve of their lag, the three units switch', async ({ page }) => {
    const p = await pick(page);
    if (!p.busyTopic || !p.groupBusy) return skipNone('no group with a topic', p);
    const flow = await api<{ groups?: { id: string }[]; lag_series?: Record<string, { v: unknown[] }> }>(page, `/flow?topic=${encodeURIComponent(p.busyTopic)}`);
    const withSeries = (flow.groups ?? []).map((g) => g.id).filter((id) => id.startsWith('g:') && flow.lag_series?.[id]);
    expect(withSeries.length, `the API serves lag_series for the group nodes of ${p.busyTopic}`).toBeGreaterThan(0);
    await page.goto(`/c/${CL}/flow?topic=${encodeURIComponent(p.busyTopic)}`);
    for (const id of withSeries) {
      const curveEl = page.getByTestId(`flow-lag-curve-${id}`);
      await expect(curveEl, `node ${id}`).toBeVisible({ timeout: 30_000 });
      await expect(page.getByTestId(`flow-lag-${id}`)).toHaveAttribute('data-kind', 'curve');
      expect(Number(await curveEl.getAttribute('data-points')), `points of ${id}`).toBeGreaterThanOrEqual(2);
      await expect(curveEl.locator('path.ln')).toHaveAttribute('d', /^M[\d.]+ [\d.]+L[\d.]+ [\d.]+/);
    }
    const id = withSeries[0];
    say(`flow of ${p.busyTopic}: ${withSeries.length} group node(s) with a curve`);
    const value = page.getByTestId(`flow-lag-value-${id}`);
    await expect(page.getByTestId('flow-lag-unit-msg')).toHaveAttribute('aria-pressed', 'true');
    for (const unit of ['vol', 'time', 'msg']) {
      await page.getByTestId(`flow-lag-unit-${unit}`).click();
      await expect(page.getByTestId(`flow-lag-unit-${unit}`)).toHaveAttribute('aria-pressed', 'true');
      await expect(value).toHaveAttribute('data-unit', unit);
      if (unit === 'msg') await expect(page).not.toHaveURL(/lag=/);
      else await expect(page).toHaveURL(new RegExp(`lag=${unit}`));
      await expect(page.getByTestId(`flow-lag-curve-${id}`)).toBeVisible();
    }
  });

  test('6. the grid of the lag of a group by partition and hour: measured cells, those of the API', async ({ page }) => {
    const p = await pick(page);
    if (!p.groupBusy) return skipNone('no group with a topic', p);
    const name = p.groupBusy.name;
    // The page asks for the period of its band (24 h, 96 columns): the answer it draws is the one compared here.
    const asked = page.waitForResponse((r) => r.url().includes('/lag-grid'), { timeout: 60_000 });
    await page.goto(`/c/${CL}/g/${encodeURIComponent(name)}?view=history`);
    const heat = page.getByTestId('group-heat');
    await expect(heat, `${name}`).toBeVisible({ timeout: 60_000 });
    // The topic the page took (the most behind one): its block is pressed.
    const pressed = heat.locator('[data-testid^="heat-topic-"][aria-pressed="true"]').first();
    await expect(pressed).toBeVisible();
    const topic = ((await pressed.getAttribute('data-testid')) ?? '').replace('heat-topic-', '');
    const grid = (await (await asked).json()) as { hours: number; partitions: number; measured?: number; rows: { partition: number; cells: (number | null)[] }[] };
    const cells = grid.rows.flatMap((r) => r.cells);
    const measured = cells.filter((c) => c !== null).length;
    const hoursWithData = Array.from({ length: grid.hours }, (_, i) => grid.rows.some((r) => r.cells[i] != null)).filter(Boolean).length;
    say(`grid of ${name} on ${topic}: ${grid.rows.length} rows, ${measured} measured cells of ${cells.length}, ${hoursWithData} hours of ${grid.hours} with a measure`);
    expect(grid.hours).toBe(96);
    expect(measured, 'measured cells in the API').toBeGreaterThan(0);
    await expect(heat.getByTestId('heat-row')).toHaveCount(grid.rows.length);
    // The cells drawn are the measured ones of the route (a hole is hatched, never drawn as a zero).
    await expect.poll(() => heat.getByTestId('heat-cell').count(), { timeout: 30_000 }).toBe(measured);
    // The first row, cell by cell: the value of each drawn cell is the one of the route.
    const first = heat.getByTestId('heat-row').first();
    const key = Number((await first.getAttribute('data-key'))?.replace('p', ''));
    const row = grid.rows.find((r) => r.partition === key);
    if (row) {
      const drawn = await first.getByTestId('heat-cell').evaluateAll((els) => els.map((e) => [Number(e.getAttribute('data-i')), Number(e.getAttribute('data-v'))]));
      expect(drawn.length).toBe(row.cells.filter((c) => c !== null).length);
      for (const [i, v] of drawn) expect(v, `hour ${i} of partition ${key}`).toBe(row.cells[i]);
    }
  });
});
