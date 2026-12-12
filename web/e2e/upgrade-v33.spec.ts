import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { mixedAt, quorumSubKey, rankClass, segmentsOf, sinceKey, statesDiffer, tally } from '../src/lib/versionsPure';
import type { Versions as VersionsRead } from '../src/lib/api';

// v33, lot F3a: the versions of the brokers, the mix that lasts and the cluster that cannot be read (cluster `upgrade`: the preset upgradepast replayed 25 hours,
// twelve brokers on 3.9, eleven climbed to 4.0 one after the other, the twelfth forgotten).
type Span = { from: number; to: number; line: string };
type Broker = { broker: number; host: string; spans: Span[]; stops: { from: number; to: number }[] };
type Versions = { brokers: Broker[]; groups: { host: string; brokers: number[]; mixed: boolean }[] };

const DAY = 26 * 3600_000;
const read = async (page: Page): Promise<Versions> => (await page.request.get(`/api/v1/clusters/upgrade/versions?from=${Date.now() - DAY}&to=0`)).json();

// The replay of the 25 hours takes about a minute: the history is complete when the eleventh broker has left 3.9.
async function replayed(page: Page): Promise<Versions> {
  await expect.poll(async () => (await read(page)).brokers?.find((b) => b.broker === 11)?.spans.length, { timeout: 150_000, intervals: [2000] }).toBe(2);
  return read(page);
}

test.describe('versions des brokers', () => {
  test.beforeEach(() => test.setTimeout(240_000));

  test('the history says who left 3.9 and when, and that the twelfth stayed', async ({ page }) => {
    await login(page);
    const v = await replayed(page);
    expect(v.brokers).toHaveLength(12);
    for (const b of v.brokers.filter((x) => x.broker < 12)) {
      expect(b.spans.map((s) => s.line)).toEqual(['3.9', '4.0']);
      expect(b.stops).toHaveLength(1);
    }
    const last = v.brokers.find((b) => b.broker === 12)!;
    expect(last.spans.map((s) => s.line)).toEqual(['3.9']);
    // The climb goes in the order of the brokers.
    const left = v.brokers.filter((b) => b.broker < 12).map((b) => b.spans[0].to);
    expect(left).toEqual([...left].sort((a, b) => a - b));
    // A machine whose brokers climbed one after the other was mixed during the climb: all are told, the one still mixed now among them.
    expect(v.groups.filter((g) => g.mixed).map((g) => g.host)).toContain('kafka-c2');
  });

  test('the map colours the brokers by version, and the host that holds both is the one going', async ({ page }) => {
    await login(page);
    await replayed(page);
    await page.goto('/c/upgrade/versions');
    const map = page.getByTestId('versions-map');
    await expect(map.getByTestId('versions-host')).toHaveCount(6);
    await expect(map.getByTestId('versions-broker')).toHaveCount(12);
    await expect(map.getByTestId('versions-headline')).toContainText('3.9');
    await expect(map.getByTestId('versions-headline')).toContainText('4.0');
    await expect(map.locator('[data-testid=versions-broker][data-broker="12"]')).toContainText('3.9');
    await expect(map.locator('[data-testid=versions-broker][data-broker="11"]')).toContainText('4.0');
    await expect(map.locator('[data-testid=versions-host][data-host="kafka-c2"]')).toHaveAttribute('data-state', 'going');
    await expect(map.locator('[data-testid=versions-host][data-host="kafka-a1"]')).toHaveAttribute('data-state', 'done');
    await expect(map.getByTestId('versions-legend')).toContainText('4.0');
    // The machines are told by rack (figure 1a): one title per rack that the cluster gives.
    const racks = new Set((await read(page)).groups.map((g) => (g as { rack?: string }).rack).filter(Boolean));
    await expect(map.getByTestId('versions-rack')).toHaveCount(racks.size);
  });

  test('the timeline has a row per broker, and the machine that holds both is named', async ({ page }) => {
    await login(page);
    await replayed(page);
    await page.goto('/c/upgrade/versions?view=history');
    const tl = page.getByTestId('versions-timeline');
    await expect(tl.getByTestId('versions-row').first()).toBeVisible();
    await expect(tl.getByTestId('versions-seg').first()).toBeVisible();
    await expect(tl.getByTestId('versions-mixed-host').filter({ hasText: 'kafka-c2' })).toHaveCount(1);
    // The legend of the history (figure 1b): the versions, as the map says them.
    await expect(tl.getByTestId('versions-timeline-legend')).toContainText('4.0');
  });

  test('the strip of the upgrade is on the pages of the cluster while two versions run', async ({ page }) => {
    await login(page);
    await replayed(page);
    await page.goto('/c/upgrade/org?tab=topics');
    const strip = page.getByTestId('versions-strip');
    await expect(strip).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId('versions-strip-line')).toContainText('3.9');
    await expect(page.getByTestId('versions-strip-line')).toContainText('4.0');
  });

  test('the page says when it was read, and a failed new reading says that what is shown is older', async ({ page }) => {
    await login(page);
    await replayed(page);
    let calls = 0;
    await page.route('**/clusters/upgrade/versions*', (route) => (++calls > 1 ? route.abort() : route.continue()));
    await page.goto('/c/upgrade/versions');
    await expect(page.getByTestId('versions-read-at')).toContainText('Lu à');
    // The second reading (the poll) fails: the first stays, dated.
    await expect(page.getByTestId('versions-refailed')).toContainText('La relecture a échoué', { timeout: 60_000 });
    await expect(page.getByTestId('versions-map')).toBeVisible();
  });

  test('a cluster that does not answer says so, with the last reading, and does not stay on Loading', async ({ page }) => {
    await login(page);
    await page.goto('/c/perdu/versions');
    const say = page.getByTestId('versions-unreadable');
    await expect(say).toContainText('Lecture impossible', { timeout: 60_000 });
    await expect(say).toContainText('Dernier relevé');
    await expect(page.getByText('Chargement…')).toHaveCount(0);
  });
});

// The mix is the rule of the alert (two lines, or two fixes): « 3.9 » and « 3.9.2 » are one line; its start is the last time the brokers
// did not differ, and « at least » when none was read; four ranks have four colours.
const br = (broker: number, ...spans: [number, number, string, string?][]) => ({
  broker,
  host: 'm',
  spans: spans.map(([from, to, line, patch]) => ({ from, to, line, patch, source: 'agent' })),
  stops: [],
});
const rd = (...brokers: ReturnType<typeof br>[]) => ({ from: 0, to: 0, brokers, groups: [] }) as unknown as VersionsRead;
test.describe('la montée, lue sans serveur', () => {
  test('a line and its fix are not two versions, two fixes are', () => {
    expect(tally(rd(br(1, [1, 0, '3.9']), br(2, [1, 0, '3.9', '3.9.2'])), 1000).mixed).toBe(false);
    expect(tally(rd(br(1, [1, 0, '3.9', '3.9.1']), br(2, [1, 0, '3.9', '3.9.2'])), 1000).mixed).toBe(true);
    expect(mixedAt(rd(br(1, [1, 0, '3.9']), br(2, [1, 0, '4.0'])), 5)).toBe(true);
  });
  test('the start of the mix is the one of the server (stops and rollbacks included), « at least » when no moment without it is known', () => {
    const two = [br(1, [100, 0, '3.9']), br(2, [100, 0, '4.0'])];
    const t0 = tally({ ...rd(...two), mixed_since: 400, mixed_at_least: false }, 1000);
    expect([t0.mixed, t0.since, t0.atLeast]).toEqual([true, 400, false]);
    const first = tally({ ...rd(...two), mixed_since: 100, mixed_at_least: true }, 100 + 2 * 3600_000);
    expect([first.since, first.atLeast]).toEqual([100, true]);
    expect(sinceKey(first, 100 + 2 * 3600_000)).toBe('versions.since.atleast');
    expect(sinceKey(tally({ ...rd(...two), mixed_since: 100, mixed_at_least: true }, 100 + 31 * 3600_000), 100 + 31 * 3600_000)).toBe('versions.since.late.atleast');
    // Nothing is worked out here: without the date of the server the mix dates from now.
    expect(tally(rd(...two), 1000).since).toBe(1000);
  });
  test('one line with a fix read for some and not for others is not a mix, and says how many fixes are unknown', () => {
    const t0 = tally(rd(br(1, [1, 0, '3.9', '3.9.2']), br(2, [1, 0, '3.9', '3.9.2']), br(3, [1, 0, '3.9'])), 1000);
    expect([t0.mixed, t0.line, t0.unknownFix]).toEqual([false, '3.9', 1]);
    expect(tally(rd(br(1, [1, 0, '3.9', '3.9.2']), br(2, [1, 0, '3.9', '3.9.2'])), 1000).unknownFix).toBe(0);
  });
  test('the timeline gives « early » only when every broker is away from a departure not read, and unfolds a machine whose brokers differ', () => {
    const b = (id: number, stops: object[]) => ({ ...br(id, [0, 0, '3.9']), stops }) as unknown as VersionsRead['brokers'] extends (infer B)[] | null ? B : never;
    const lastOf = (...bs: ReturnType<typeof b>[]) => segmentsOf(bs, 0, 1000).at(-1)!;
    const one = lastOf(b(1, [{ from: 500, to: 0, early: true }]), b(2, [{ from: 600, to: 0 }]));
    expect([one.st.kind, one.early]).toEqual(['down', false]);
    const both = lastOf(b(1, [{ from: 500, to: 0, early: true }]), b(2, [{ from: 600, to: 0, early: true }]));
    expect([both.st.kind, both.early]).toEqual(['down', true]);
    // A departure read and one that is not are two stretches, never one that says « early » for both.
    expect(segmentsOf([b(1, [{ from: 500, to: 0, early: true }]), b(2, [{ from: 500, to: 600 }, { from: 600, to: 0, early: true }])], 0, 1000).map((s) => s.early)).toEqual([false, false, true]);
    expect(statesDiffer([b(1, [{ from: 500, to: 0 }]), b(2, [])], 0, 1000)).toBe(true);
    expect(statesDiffer([b(1, [{ from: 500, to: 0 }]), b(2, [{ from: 500, to: 0 }])], 0, 1000)).toBe(false);
    expect(statesDiffer([b(1, [])], 0, 1000)).toBe(false);
  });
  test('during a declared upgrade the mix is expected, whatever its age; the quorum sentence follows the answer', () => {
    const v = { ...rd(br(1, [0, 0, '3.9']), br(2, [0, 0, '4.0'])), mixed_since: 1, mixed_at_least: true };
    const t0 = tally(v, 40 * 3600_000);
    expect(sinceKey(t0, 40 * 3600_000)).toContain('.late');
    expect(sinceKey(t0, 40 * 3600_000, true)).toBe('versions.since.declared.atleast');
    expect([quorumSubKey('kept'), quorumSubKey('not_applicable'), quorumSubKey('lost')]).toEqual(['ready.sub.yes', 'ready.sub.yes.noquorum', 'ready.sub.no_quorum']);
  });
  test('four ranks of versions have four colours', () => {
    expect(new Set([0, 1, 2, 3, 4].map(rankClass)).size).toBe(4);
    expect(rankClass(2)).not.toBe(rankClass(1));
  });
});
