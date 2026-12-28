import { test, expect, type Page } from '@playwright/test';
import { showColumns } from './frame-helpers';
import { login, scenario } from './helpers';
import { openCompare } from './foot-helpers';
import { BAND_KINDS, BAND_WINDOW_MS, bandAt, bandHours, bandOff } from '../src/lib/usualBand';
import { deviation, FLOOR, nodeFigure, pctSign, THRESHOLD } from '../src/lib/usual';
import { chosen } from './flow-panel';

// The gap to the usual (v25): what a figure says of itself against the median of the same hour over 7 days, judged on the
// two figures the server gives (`value`, the usual; `now`, the mean of the last hour). Pure reasoning: the states with a
// reference are those of the demo of 39 days, the simulator has less than 7 days of history.
test.describe('the gap to the usual, in figures', () => {
  test('the threshold, the floor and the sign', () => {
    expect([THRESHOLD, FLOOR]).toEqual([25, 1]);
    // Over the threshold: the change against the usual, rounded to the percent.
    expect(deviation({ value: 27_100, now: 38_210, days: 7 })).toEqual({ state: 'pct', pct: 41, value: 27_100, now: 38_210, weekly: false });
    expect(deviation({ value: 214, now: 86, days: 7 })).toEqual({ state: 'pct', pct: -60, value: 214, now: 86, weekly: false });
    expect(deviation({ value: 59_000, now: 241_900, days: 7 })).toMatchObject({ state: 'pct', pct: 310 });
    // Which days it was compared to, as the server says it: those of the same kind, or the last 7.
    expect(deviation({ value: 100, now: 200, days: 8, weekly: true })).toMatchObject({ state: 'pct', weekly: true });
    // The threshold itself shows (25 %, rounded), under it nothing does, in both senses.
    expect(deviation({ value: 4_800, now: 6_000, days: 7 })).toMatchObject({ state: 'pct', pct: 25 });
    expect(deviation({ value: 100, now: 75, days: 7 })).toMatchObject({ state: 'pct', pct: -25 });
    expect(deviation({ value: 100, now: 124.6, days: 7 })).toMatchObject({ state: 'pct', pct: 25 });
    expect(deviation({ value: 100, now: 124.4, days: 7 })).toEqual({ state: 'quiet' });
    expect(deviation({ value: 100, now: 76, days: 7 })).toEqual({ state: 'quiet' });
    expect(deviation({ value: 100, now: 117, days: 7 })).toEqual({ state: 'quiet' });
    expect([41, -60, 0, 310].map(pctSign)).toEqual(['+', '−', '', '+']);
  });

  test('under the floor of 1 a second, a small figure says nothing', () => {
    // 0,8 against 0,2 is +300 %, and nothing to read.
    expect(deviation({ value: 0.2, now: 0.8, days: 7 })).toEqual({ state: 'quiet' });
    // One of the two reaching the floor is enough: a topic that fell from 5 to 0,5 is worth saying.
    expect(deviation({ value: 5, now: 0.5, days: 7 })).toMatchObject({ state: 'pct', pct: -90 });
    expect(deviation({ value: 0.5, now: 5, days: 7 })).toMatchObject({ state: 'pct', pct: 900 });
    expect(deviation({ value: 1, now: 1.5, days: 7 })).toMatchObject({ state: 'pct', pct: 50 });
  });

  test('a usual of zero has no percentage: it says so when the figure is over the floor', () => {
    expect(deviation({ value: 0, now: 12, days: 7 })).toEqual({ state: 'zero', now: 12, weekly: false });
    expect(deviation({ value: 0, now: 1, days: 7 })).toEqual({ state: 'zero', now: 1, weekly: false });
    // Zero as usual, or under the floor: nothing.
    expect(deviation({ value: 0, now: 0, days: 7 })).toEqual({ state: 'quiet' });
    expect(deviation({ value: 0, now: 0.4, days: 7 })).toEqual({ state: 'quiet' });
  });

  test('no usual known says how many days there are; no figure at all says nothing', () => {
    expect(deviation({ now: 420, days: 3 })).toEqual({ state: 'unknown', days: 3 });
    expect(deviation({ days: 0 })).toEqual({ state: 'unknown', days: 0 });
    // And why, as the server says it: a series too young (its age), or too few of the 7 days with measures in the hour (their count).
    expect(deviation({ now: 420, days: 3, reason: 'short_history', age_days: 3 })).toEqual({ state: 'unknown', days: 3, reason: 'short_history', ageDays: 3 });
    expect(deviation({ now: 420, days: 4, reason: 'few_days' })).toEqual({ state: 'unknown', days: 4, reason: 'few_days' });
    expect(deviation(undefined)).toBeUndefined();
    // A usual with no last hour (half its slots unread) has nothing to compare.
    expect(deviation({ value: 100, days: 7 })).toEqual({ state: 'quiet' });
  });

  test('the band: the series that have one, and the hours drawn at ±25 % of the usual', () => {
    expect(BAND_KINDS).toEqual(['topic_end', 'group_commit', 'group_lag', 'group_total', 'broker_metric']);
    // A topic, a pair, a group and the bytes in of a broker have one; a partition, a size, a disk, a latency have none.
    expect(BAND_KINDS.map((k) => bandOff(k, '4|bytes_in', 3_600_000))).toEqual([undefined, undefined, undefined, undefined, undefined]);
    expect(['end', 'topic_bytes', 'broker_disk_ratio', 'group_commits', 'group_behind'].map((k) => bandOff(k as 'end', '', 3_600_000))).toEqual(Array(5).fill('kind'));
    expect(bandOff('broker_metric', '4|produce_p99_ms', 3_600_000)).toBe('kind');
    expect(['bytes_out', 'messages_in', 'process_cpu'].map((m) => bandOff('broker_metric', `4|${m}`, 3_600_000))).toEqual([undefined, undefined, undefined]);
    // Over a day it is the curve that shows the days.
    expect([bandOff('topic_end', '', BAND_WINDOW_MS), bandOff('topic_end', '', BAND_WINDOW_MS + 1), bandOff('group_total', '', 7 * 86_400_000)]).toEqual([undefined, 'window', 'window']);
    // The server gives the start of each hour that has a usual (seconds); the hours without one are holes.
    const base = 1_800_000_000;
    const hours = bandHours([
      { t: base, v: 100 },
      { t: base + 3600, v: 200 },
      { t: base + 3 * 3600, v: 0 },
    ]);
    expect(hours).toEqual([
      { from: base, to: base + 3600, v: 100, lo: 75, hi: 125 },
      { from: base + 3600, to: base + 7200, v: 200, lo: 150, hi: 250 },
      { from: base + 3 * 3600, to: base + 4 * 3600, v: 0, lo: 0, hi: 0 },
    ]);
    expect(bandAt(hours, base)?.v).toBe(100);
    expect(bandAt(hours, base + 3599)?.v).toBe(100);
    expect(bandAt(hours, base + 3600)?.v).toBe(200);
    expect(bandAt(hours, base + 2 * 3600 + 5)).toBeUndefined();
    expect(bandAt([], base)).toBeUndefined();
  });

  test('a node of the flow compares what it produces (a topic) or reads (a group), and nothing when it stands for several', () => {
    const [rate, read] = [{ value: 10, now: 20, days: 7 }, { value: 30, now: 15, days: 7 }];
    const usual = { 't:orders': { rate }, 'g:billing': { read, lag: { value: 1, now: 5, days: 7 } } };
    expect(nodeFigure(usual, 't:orders', 'topic')).toBe(rate);
    expect(nodeFigure(usual, 'g:billing', 'group')).toBe(read);
    // A node of the other side, an id that has no entry, no map at all.
    expect(nodeFigure(usual, 'g:billing', 'topic')).toBeUndefined();
    expect(nodeFigure(usual, 't:orders', 'group')).toBeUndefined();
    expect(nodeFigure(usual, 't:other', 'topic')).toBeUndefined();
    expect(nodeFigure(undefined, 't:orders', 'topic')).toBeUndefined();
  });
});

// What the screens say while there is no usual to compare with. The cluster `kafka4-replay` has 72 hours of history (serve.sh), so
// the server gives each figure its last hour and the days it has, but no usual value (it takes 7 days): no pill, and a head that
// says how many days there are. The states with a usual are read in the demo of 39 days.
const REPLAY = 'kafka4-replay';

/** Waits for the usual pass of the cluster: a topic that is written to has its `usual`, and gives the age of its series in days,
 * the figure the head says (`age_days`, not `days`: the days of the 7 with measures in the current hour, which is the same
 * figure or not depending on the hour of the day and on how long the server has run). */
async function usualAge(page: Page, topic: string): Promise<number> {
  let days = -1;
  await expect
    .poll(
      async () => {
        const r = await page.request.get(`/api/v1/clusters/${REPLAY}/topics/${topic}`);
        const f = r.ok() ? (await r.json()).summary?.usual?.rate : undefined;
        days = f?.age_days ?? -1;
        return f !== undefined && f.value === undefined;
      },
      { timeout: 240_000, intervals: [3000] },
    )
    .toBe(true);
  return days;
}

test.describe('the screens without a usual', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('the head of a topic says how many days of history there are, and the list has no pill', async ({ page }) => {
    test.setTimeout(300_000);
    await usualAge(page, 'prod.commandes');
    await page.goto(`/c/${REPLAY}/t/prod.commandes`);
    const words = page.getByTestId('topic-live-produced');
    await expect(words).toHaveAttribute('aria-description', /pas d’habitude connue \(\d+ jours? d’historique, il en faut 7\)/, { timeout: 30_000 });
    // The days it says are those the server counts.
    const said = Number(((await words.getAttribute('aria-description')) ?? '').match(/connue \((\d+)/)?.[1]);
    expect(await usualAge(page, 'prod.commandes')).toBe(said);
    await expect(page.getByTestId('usual-dev')).toHaveCount(0);
    // The list: rows with their rates, and no pill on any.
    await page.goto(`/c/${REPLAY}/org?tab=topics&as=table`);
    await expect(page.locator('td[data-col="produced"]').first()).toContainText('msg/s', { timeout: 30_000 });
    await expect(page.getByTestId('usual-dev')).toHaveCount(0);
  });
});

test.describe('the groups without a usual', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('the head of a group says how many days there are for what it reads and for its lag, and the list has no pill', async ({ page }) => {
    test.setTimeout(300_000);
    // A group of the replay with its usual read: the days it has, and no value.
    let group = '';
    await expect
      .poll(
        async () => {
          const r = await page.request.get(`/api/v1/clusters/${REPLAY}/groups?limit=50`);
          const items: { name: string; members?: number; usual?: { read?: { value?: number; days: number }; lag?: { value?: number } } }[] = r.ok() ? ((await r.json()).items ?? []) : [];
          group = items.find((g) => g.members && g.usual?.read && g.usual.lag && g.usual.read.value === undefined && g.usual.lag.value === undefined)?.name ?? '';
          return group;
        },
        { timeout: 240_000, intervals: [3000] },
      )
      .not.toBe('');
    // The figures of the head (lag, read) are in the Lag pane: each says it in its bubble.
    await page.goto(`/c/${REPLAY}/g/${encodeURIComponent(group)}?view=topics`);
    const sentence = /pas d’habitude connue \(\d+ jours? d’historique, il en faut 7\)/;
    const top = page.getByTestId('group-lag-top');
    await expect(top.locator('a', { has: page.getByTestId('group-lag') })).toHaveAttribute('aria-description', sentence, { timeout: 30_000 });
    await expect(page.getByTestId('group-lag-reads')).toHaveAttribute('aria-description', sentence, { timeout: 30_000 });
    await expect(page.getByTestId('usual-dev')).toHaveCount(0);
    // The list: the read and the lag of every row, and no pill.
    await page.goto(`/c/${REPLAY}/org?tab=groups&as=table`);
    await showColumns(page, 'org-groups', 'trend');
    // The column says what is read of what is produced, in the unit of its header: the row of the group chosen above has its figure, what is read being a dash when it is not measured (nothing is produced in the replay).
    const line = page.locator('tbody tr').filter({ has: page.getByRole('link', { name: group, exact: true }) });
    await expect(line.locator('td[data-col="read"]')).toHaveText(/^\s*(–|\d[\d\s,.]*) \/ \d[\d\s,.]*$/, { timeout: 30_000 });
    await expect(page.locator('td[data-col="lag"]').first()).toBeVisible();
    await expect(page.getByTestId('usual-dev')).toHaveCount(0);
  });
});

test.describe('the flow without a usual', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  // This one cannot be seen red: with no usual to compare with the node says nothing, before the pill as after. It proves the nodes still
  // draw with the figure given (the server gives `usual` for the isolated nodes), the pill itself being proved on the nodes by nodeFigure.
  test('the nodes of a group and of its topic, whose usual is not known, have their rate and no pill', async ({ page }) => {
    test.setTimeout(300_000);
    await expect
      .poll(
        async () => {
          const r = await page.request.get(`/api/v1/clusters/${REPLAY}/flow?group=billing`);
          const u = r.ok() ? (await r.json()).usual : undefined;
          return u?.['g:billing']?.read !== undefined && u['g:billing'].read.value === undefined && u['t:orders']?.rate !== undefined && u['t:orders'].rate.value === undefined;
        },
        { timeout: 240_000, intervals: [3000] },
      )
      .toBe(true);
    // The nodes and their pill are gone: the usual is a row of the detail, left out where it is not known.
    for (const [lu, row] of [['group:billing', 'Lit'], ['topic:orders', 'Produits']]) {
      await page.goto(`/c/${REPLAY}/flow?group=billing&lu=${encodeURIComponent(lu)}`);
      await expect(chosen(page)).toContainText(row, { timeout: 30_000 });
      await expect(chosen(page)).toContainText('msg/s');
      await expect(chosen(page)).not.toContainText('Habitude');
    }
  });
});

// The usual band on a curve (v25). The simulator has less than 7 days of history, so a band is never drawn there: what is proved here is the
// choice itself (in the address, grey with its word where there is no usual to ask for) and a cluster too young for it, which says so once it
// has read. The band drawn, its legend and its reading are those of the demo of 39 days.
test.describe('the usual band of a curve', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('the choice is in the address; a cluster too young says so and draws nothing', async ({ page }) => {
    test.setTimeout(90_000);
    await scenario(page);
    await page.goto('/c/demo/t/clickstream?tab=curves&win=1h');
    const curve = page.getByTestId('curve-topic_end');
    const blocks = page.getByTestId('foot-usual');
    await expect(curve).toBeVisible({ timeout: 30_000 });
    await openCompare(page);
    await expect(blocks).toBeVisible();
    // Blocks, not a list: hidden at first, nothing drawn.
    await expect(blocks.getByRole('button')).toHaveText([/Masqué/, /Bande/]);
    await expect(page.getByTestId('foot-usual-none')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('foot-usual-band')).toBeEnabled();
    await page.getByTestId('foot-usual-band').click();
    await expect(page).toHaveURL(/[?&]usual=band(&|$)/);
    // The cluster has minutes of history: no hour has a usual. The block says it and says why, with nothing drawn.
    await expect(page.getByTestId('foot-usual-band')).toContainText('il faut 7 j', { timeout: 30_000 });
    await expect(page.getByTestId('foot-usual-band')).toBeDisabled();
    await expect(page.getByTestId('foot-usual-band')).toHaveAttribute('aria-pressed', 'true');
    // The reason is no paragraph under the blocks (it pushed the next graph down): it is the bubble of the block switched off,
    // which the pointer reaches through the host of the disabled button.
    await expect(curve.getByTestId('curve-usual-note')).toHaveCount(0);
    await expect(page.getByTestId('foot-usual-note')).toHaveCount(0);
    await expect(page.getByTestId('foot-usual-band')).toHaveAttribute('aria-label', /Il faut 7 jours d’historique/);
    await page.getByTestId('foot-usual-band').locator('..').hover();
    await expect(page.getByRole('tooltip')).toContainText('Il faut 7 jours d’historique');
    // The bubble is over the panel of the foot, not behind it (the panel is in the top layer).
    expect(
      await page.getByRole('tooltip').evaluate((e: HTMLElement) => {
        e.style.pointerEvents = 'auto';
        const r = e.getBoundingClientRect();
        const top = document.elementFromPoint(r.x + r.width / 2, r.y + r.height / 2);
        e.style.pointerEvents = '';
        return top === e;
      }),
    ).toBe(true);
    await page.mouse.move(0, 0);
    // The keyboard reaches the same bubble: the Tab that follows the block before it stops on the host and opens it.
    await page.getByTestId('foot-usual-none').focus();
    await page.keyboard.press('Tab');
    await expect(page.getByTestId('foot-usual-band').locator('..')).toBeFocused();
    await expect(page.getByRole('tooltip')).toContainText('Il faut 7 jours d’historique');
    await expect(page.getByTestId('foot-usual-band').locator('..')).toHaveAttribute('aria-description', /Il faut 7 jours d’historique/);
    await page.keyboard.press('Escape');
    await expect(page.getByRole('tooltip')).toBeHidden();
    await expect(curve.getByTestId('curve-band')).toHaveCount(0);
    await expect(curve.getByTestId('curve-usual-legend')).toHaveCount(0);
    await expect(curve.getByTestId('curve-usual-read')).toHaveCount(0);
    // The line is still there, and the comparison is still offered.
    await expect(curve.locator('path.line')).toHaveAttribute('d', /^M.* L/);
    // Escape has closed the panel with the bubble.
    await openCompare(page);
    await expect(page.getByTestId('foot-compare')).toBeVisible();
    // The address keeps the choice; the other one hides it again.
    await page.reload();
    await openCompare(page);
    await expect(page.getByTestId('foot-usual-band')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('foot-usual-none').click();
    await expect(page).not.toHaveURL(/usual=/);
    await expect(page.getByTestId('foot-usual-none')).toHaveAttribute('aria-pressed', 'true');
  });

  test('a band that cannot be read says so in the words of the project, and leaves the curve as it was', async ({ page }) => {
    test.setTimeout(90_000);
    await scenario(page);
    await page.route('**/api/v1/clusters/demo/usual-band?*', (route) => route.abort());
    await page.goto('/c/demo/t/clickstream?tab=curves&win=1h&usual=band');
    const curve = page.getByTestId('curve-topic_end');
    await expect(curve.getByTestId('curve-usual-error')).toHaveText('Erreur : le serveur ne répond pas', { timeout: 30_000 });
    await expect(curve.getByTestId('curve-band')).toHaveCount(0);
    await expect(curve.locator('path.line')).toHaveAttribute('d', /^M.* L/);
    await openCompare(page);
    await expect(page.getByTestId('foot-usual')).toBeVisible();
  });

  test('a series that has no usual, or a window longer than a day, greys the block with its word', async ({ page }) => {
    await scenario(page);
    // A disk of a broker has none, a partition has none.
    await page.goto('/c/demo/b/1?tab=health&view=curves&win=1h');
    const band = page.getByTestId('foot-usual-band');
    await expect(page.getByTestId('curve-broker_disk_ratio')).toBeVisible({ timeout: 30_000 });
    await openCompare(page);
    await expect(band).toBeDisabled({ timeout: 30_000 });
    await expect(band).toContainText('non conservé');
    await expect(band).toHaveAttribute('aria-label', /ni par partition, ni pour une latence ou un disque/);
    await page.goto('/c/demo/t/clickstream?tab=curves&partition=0&win=1h');
    await expect(page.getByTestId('curve-end')).toBeVisible({ timeout: 30_000 });
    await openCompare(page);
    await expect(band).toBeDisabled({ timeout: 30_000 });
    await expect(band).toContainText('non conservé');
    // The size of a topic neither; its rate does, over a day or less only.
    await page.goto('/c/demo/t/clickstream?tab=curves&win=1h');
    await expect(page.getByTestId('curve-topic_bytes').getByTestId('curve-usual-off')).toContainText('non conservé', { timeout: 30_000 });
    await openCompare(page);
    await expect(band).toBeEnabled();
    await page.goto('/c/demo/t/clickstream?tab=curves&win=7d');
    await expect(page.getByTestId('curve-topic_end')).toBeVisible({ timeout: 30_000 });
    await openCompare(page);
    await expect(band).toBeDisabled({ timeout: 30_000 });
    await expect(band).toContainText('lue sur 24 h');
    // A group has it on its lag.
    await page.goto('/c/demo/g/billing?win=1h&view=activity');
    await expect(page.getByTestId('group-ribbon')).toBeVisible({ timeout: 30_000 });
    await openCompare(page);
    await expect(band).toBeEnabled({ timeout: 30_000 });
  });
});
