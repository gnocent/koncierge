import { test, expect, type Locator, type Page } from '@playwright/test';
import { login } from './helpers';
import { base, put, empty, cells, openNarrow, sizesOf, sweep } from './dashboard-fit';

// The form `cumulative` of the dashboard: what a group had to read and what it read, on `lente`, where eta-predictor-consumer reads half
// as fast on one machine for its last 3 hours. The screen is compared with the answer the page itself has received, so the bench may move on.
const cluster = 'lente';
const GROUP = 'eta-predictor-consumer';
const BEHIND = 'audit-archiver-consumer'; // reads next to nothing for 6 days: its gap fills the drawing at any hour
const CAUGHT_UP = 'inventory-sync-consumer';
const of = (name: string) => ({ form: 'cumulative', object: 'group', selection: { mode: 'names', names: [name] }, window: '24h', clusters: [cluster] });
const path = `/c/${cluster}/dashboard`;
const ARROW_SHARE = 0.08; // a gap under this share of the height of the curves has no arrows

type Served = {
  cumulative?: {
    from: number;
    step: number;
    state: string;
    written: (number | null)[];
    read: (number | null)[];
    worst?: { t: number; lag: number; behind: number | null; own: number | null };
    rates?: { written: number; read: number };
    marks: { kind: string }[];
  };
};

test.beforeEach(async ({ page }) => {
  await login(page);
  await empty(page, cluster);
});
test.afterEach(async ({ page }) => {
  await empty(page, cluster);
});

const columns = (s: Served) => (s.cumulative?.written ?? []).flatMap((w, i) => (w === null || s.cumulative!.read[i] === null ? [] : [{ i, w, r: s.cumulative!.read[i]! }]));
const lagIsSmall = (s: Served) => {
  const worst = s.cumulative?.worst;
  if (!worst) return false;
  if (worst.lag <= 0) return true;
  const stopped = s.cumulative!.marks.some((m) => m.kind === 'stopped');
  return worst.lag < 0.001 * Math.max(...columns(s).map((c) => c.w)) && (worst.behind ?? 0) <= 300 && !stopped;
};

/** The replay of `lente` takes minutes: the lag is there once it has caught up with the present. */
async function replayed(page: Page) {
  await expect
    .poll(async () => (await (await page.request.get(`/api/v1/clusters/${cluster}/groups/${GROUP}`)).json()).summary?.lag ?? 0, { timeout: 600_000, intervals: [5_000] })
    .toBeGreaterThan(5000);
}

/** Waits until the route of the block serves two curves and a worst lag (`lag`: a lag that is not zero). */
async function served(page: Page, id: string, lag = true) {
  await replayed(page);
  await expect
    .poll(async () => {
      const s = (await (await page.request.get(`${base(cluster)}/blocks/${id}/data`)).json()) as Served;
      return s.cumulative?.state === 'ok' && (!lag || (s.cumulative.worst?.lag ?? 0) > 0);
    }, { timeout: 120_000, intervals: [2000] })
    .toBe(true);
}

/** The last answer of the block that the page has received. */
function received(page: Page, id: string) {
  const last: { data: Served } = { data: {} };
  page.on('response', async (r) => {
    if (!r.url().includes(`/blocks/${id}/data`) || !r.ok()) return;
    try {
      last.data = (await r.json()) as Served;
    } catch {
      // The page left before the body was read: the next answer replaces it.
    }
  });
  return last;
}

/** The screen says what the answer says: the last point, the worst lag and its arrows, the speeds at the biggest size. */
async function sameAsAnswer(cell: Locator, last: { data: Served }, size: { mini: boolean; maxi: boolean }) {
  await expect(async () => {
    const data = last.data;
    const flow = data.cumulative!;
    const frame = cell.getByTestId('dashboard-cumulative');
    const soon = { timeout: 1000 };
    const drawn = columns(data);
    const end = drawn.at(-1)!;
    await expect(frame).toHaveAttribute('data-state', flow.state, soon);
    await expect(frame).toHaveAttribute('data-flat', '0', soon);
    await expect(frame).toHaveAttribute('data-last', `${end.w}|${end.r}`, soon);
    const worst = flow.worst!;
    // The worst lag is the gap between the two curves at its column.
    const at = Math.floor((worst.t - flow.from) / flow.step);
    expect(flow.written[at]! - flow.read[at]!).toBe(worst.lag);
    // The arrows are there when the gap takes enough of the height, which runs from zero (or the lowest read) to the highest write.
    const low = Math.min(0, ...drawn.map((c) => c.r));
    const share = worst.lag / ((Math.max(...drawn.map((c) => c.w)) - low) * 1.05);
    const arrows = !size.mini && share >= ARROW_SHARE ? 1 : 0;
    await expect(cell.getByTestId('cumulative-worst')).toHaveCount(arrows, soon);
    await expect(cell.getByTestId('cumulative-delay')).toHaveCount(arrows, soon);
    if (arrows) {
      await expect(cell.getByTestId('cumulative-worst')).toHaveAttribute('data-t', String(worst.t), soon);
      await expect(cell.getByTestId('cumulative-worst')).toHaveAttribute('data-lag', String(worst.lag), soon);
      const behind = await cell.getByTestId('cumulative-delay').getAttribute('data-behind', soon);
      expect(behind).toBe(worst.behind === null ? null : String(worst.behind));
      const own = await cell.getByTestId('cumulative-delay').getAttribute('data-own', soon);
      expect(own).toBe(worst.own === null ? null : String(worst.own));
    }
    await expect(cell.getByTestId('cumulative-rates')).toHaveCount(size.maxi && flow.rates ? 1 : 0, soon);
    if (size.maxi && flow.rates) {
      await expect(cell.getByTestId('cumulative-rates')).toHaveAttribute('data-written', String(flow.rates.written), soon);
      await expect(cell.getByTestId('cumulative-rates')).toHaveAttribute('data-read', String(flow.rates.read), soon);
    }
  }).toPass({ timeout: 30_000 });
}

test('the two curves of a group at their three sizes are those of the answer', async ({ page }) => {
  test.setTimeout(720_000);
  const last = received(page, 'cu-eta');
  await sweep(page, 'cumulative', cluster, 'cu-eta', of(GROUP), path, {
    ready: () => served(page, 'cu-eta'),
    each: async (cell, i, size) => {
      await sameAsAnswer(cell, last, { mini: i === 0, maxi: i === 2 });
      await expect(cell.getByTestId('cumulative-written'), size).toHaveCount(1);
      await expect(cell.getByTestId('cumulative-read'), size).toHaveCount(1);
      await expect(cell.getByTestId('cumulative-gap'), size).toHaveCount(1);
      await expect(cell.getByTestId('cumulative-band'), size).toHaveCount(i === 0 ? 0 : 1);
    },
  });
});

test('the worst moment of a lag that fills the drawing carries its two arrows', async ({ page }) => {
  test.setTimeout(720_000);
  const [, , max] = await sizesOf(page, 'cumulative');
  expect((await put(page, cluster, 'cu-worst', { ...of(BEHIND), ...max })).ok()).toBe(true);
  await served(page, 'cu-worst');
  const last = received(page, 'cu-worst');
  await openNarrow(page, path);
  const cell = cells(page).first();
  await sameAsAnswer(cell, last, { mini: false, maxi: true });
  await expect(cell.getByTestId('cumulative-worst'), `${BEHIND} no longer has a gap tall enough for arrows`).toHaveCount(1);
  await expect(cell.getByTestId('cumulative-delay')).toHaveCount(1);
  await expect(cell.getByTestId('cumulative-figure')).toBeVisible();
});

test('the hover reads a column and a click leads to the page of the group', async ({ page }) => {
  test.setTimeout(720_000);
  const [, def] = await sizesOf(page, 'cumulative');
  expect((await put(page, cluster, 'cu-hover', { ...of(GROUP), ...def })).ok()).toBe(true);
  await served(page, 'cu-hover');
  const last = received(page, 'cu-hover');
  await openNarrow(page, path);
  const cell = cells(page).first();
  await sameAsAnswer(cell, last, { mini: false, maxi: false });
  const drawing = cell.getByTestId('cumulative-link').locator('rect.catch').first();
  const tip = page.getByTestId('readout');
  await expect(async () => {
    await page.mouse.move(0, 0);
    await drawing.hover();
    await expect(tip).toBeVisible({ timeout: 1000 });
    await expect(tip).toHaveText(/(écrits|written).*\d.*(lus|read).*\d.*(retard|lag).*\d/, { timeout: 1000 });
    const cursor = cell.getByTestId('cumulative-cursor');
    const n = async (a: string) => Number(await cursor.getAttribute(a, { timeout: 1000 }));
    const [t, written, read] = [await n('data-t'), await n('data-written'), await n('data-read')];
    const flow = last.data.cumulative!;
    // The column of the worst lag is dated by its sample, the others by their start.
    const i = t === flow.worst!.t ? Math.floor((t - flow.from) / flow.step) : (t - flow.from) / flow.step;
    expect([written, read]).toEqual([flow.written[i], flow.read[i]]);
  }).toPass({ timeout: 30_000 });
  const href = `/c/${cluster}/g/${GROUP}`;
  await expect(cell.getByTestId('cumulative-link')).toHaveAttribute('href', href);
  await drawing.click();
  await expect(page).toHaveURL(new RegExp(href));
});

test('a group that is caught up has no arrows and says so', async ({ page }) => {
  test.setTimeout(720_000);
  const [, def] = await sizesOf(page, 'cumulative');
  expect((await put(page, cluster, 'cu-flat', { ...of(CAUGHT_UP), ...def })).ok()).toBe(true);
  await served(page, 'cu-flat', false);
  const last = received(page, 'cu-flat');
  await openNarrow(page, path);
  const cell = cells(page).first();
  await expect(async () => {
    expect(lagIsSmall(last.data), `${CAUGHT_UP} is no longer caught up: its worst lag is ${last.data.cumulative?.worst?.lag}`).toBe(true);
    await expect(cell.getByTestId('dashboard-cumulative')).toHaveAttribute('data-flat', '1', { timeout: 1000 });
  }).toPass({ timeout: 30_000 });
  await expect(cell.getByTestId('cumulative-worst')).toHaveCount(0);
  await expect(cell.getByTestId('cumulative-delay')).toHaveCount(0);
  await expect(cell.getByTestId('cumulative-band')).toContainText(/à jour|caught up/);
  await expect(cell.getByTestId('cumulative-link')).toHaveAttribute('aria-label', /(à jour, au plus .* de retard|caught up, .* of lag at most)/);
});

test('the two curves in the light and the dark theme', async ({ page }) => {
  test.setTimeout(720_000);
  const [, def] = await sizesOf(page, 'cumulative');
  expect((await put(page, cluster, 'cu-theme', { ...of(GROUP), ...def })).ok()).toBe(true);
  await served(page, 'cu-theme');
  for (const [theme, name] of [['light', 'clair'], ['dark', 'sombre']]) {
    await page.addInitScript((th) => localStorage.setItem('koncierge.theme', th), theme);
    await openNarrow(page, path);
    const cell = cells(page).first();
    await expect(cell.getByTestId('cumulative-written')).toBeVisible({ timeout: 60_000 });
    await cell.screenshot({ path: `../captures/v059-rendus/cumulative-${name}.png` });
  }
});
