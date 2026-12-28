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

  test('the drawing gives each broker its versions, and the machine that holds both shows one of each', async ({ page }) => {
    await login(page);
    await replayed(page);
    await page.goto('/c/upgrade/versions');
    const draw = page.getByTestId('versions-block').locator('svg.draw');
    const v = (await read(page)) as Versions & { groups: { host: string; rack?: string }[] };
    await expect(draw.locator('[data-testid^="versions-broker-"]')).toHaveCount(12);
    expect(v.groups).toHaveLength(6);
    for (const g of v.groups) await expect(draw.locator('text.b').filter({ hasText: new RegExp(`^${g.host}$`) })).toHaveCount(1);
    await expect(page.getByTestId('versions-indicators-verdict')).toContainText('4.0');
    await expect(page.getByTestId('versions-figure-left')).toContainText('1 broker');
    await expect(page.getByTestId('versions-figure-left')).toContainText('encore en 3.9');
    const lane = (id: number) => page.getByTestId(`versions-broker-${id}`).locator('title');
    await expect(lane(12).filter({ hasText: 'broker 12 : 4.0' })).toHaveCount(0);
    await expect(lane(12).filter({ hasText: 'broker 12 : 3.9' })).toHaveCount(1);
    await expect(lane(11).filter({ hasText: 'broker 11 : 4.0' })).toHaveCount(1);
    // kafka-c2 holds the forgotten broker and one that climbed.
    const c2 = v.groups.find((g) => g.host === 'kafka-c2')!;
    expect(c2.brokers).toContain(12);
    for (const id of c2.brokers.filter((b) => b !== 12)) await expect(lane(id).filter({ hasText: `broker ${id} : 4.0` })).toHaveCount(1);
    // The legend: the version left and the target.
    for (const line of ['3.9', '4.0']) await expect(draw.locator('g > text').filter({ hasText: new RegExp(`^${line.replace('.', '\\.')}$`) })).toHaveCount(1);
    // The machines are told by rack: each rack the cluster gives is written on its machines.
    const racks = [...new Set(v.groups.map((g) => g.rack).filter((r): r is string => !!r))];
    expect(racks.length).toBeGreaterThan(0);
    for (const rack of racks) await expect(draw.locator('text.m').filter({ hasText: new RegExp(`^${rack}$`) }).first()).toBeVisible();
  });

  test('the climb is drawn in time, a line per broker with its stop, and the former history address opens it', async ({ page }) => {
    await login(page);
    await replayed(page);
    await page.goto('/c/upgrade/versions?view=history');
    await expect(page).not.toHaveURL(/view=/);
    for (let id = 1; id <= 12; id++) {
      const titles = page.getByTestId(`versions-broker-${id}`).locator('title');
      await expect(titles.filter({ hasText: `broker ${id} : 3.9` })).toHaveCount(1);
      await expect(titles.filter({ hasText: `broker ${id} : 4.0` })).toHaveCount(id < 12 ? 1 : 0);
      await expect(titles.filter({ hasText: /arrêté (de|du|le \d\d\/\d\d de) / })).toHaveCount(id < 12 ? 1 : 0);
    }
    await expect(page.getByTestId('versions-block').locator('svg.draw > text.b').filter({ hasText: 'maintenant' })).toBeVisible();
  });

  test('the strip of the upgrade is on the pages of the cluster while two versions run', async ({ page }) => {
    await login(page);
    await replayed(page);
    await page.goto('/c/upgrade/org?tab=topics');
    // The sentence of the strip: its pill gives way to the state of a screen that has one.
    await expect(page.getByTestId('versions-strip-line')).toContainText('3.9', { timeout: 30_000 });
    await expect(page.getByTestId('versions-strip-line')).toContainText('4.0');
  });

  test('the page says when it was read, and a failed new reading says that what is shown is older', async ({ page }) => {
    await login(page);
    await replayed(page);
    let calls = 0;
    await page.route('**/clusters/upgrade/versions*', (route) => (++calls > 1 ? route.abort() : route.continue()));
    await page.goto('/c/upgrade/versions');
    await expect(page.getByTestId('state-pill')).toHaveAttribute('title', /Lu à \d{2}:\d{2}/);
    // The second reading (the poll) fails: the first stays, dated.
    await expect(page.getByTestId('versions-refailed')).toContainText('La relecture a échoué', { timeout: 60_000 });
    await expect(page.locator('[data-testid^="versions-broker-"]')).toHaveCount(12);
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
