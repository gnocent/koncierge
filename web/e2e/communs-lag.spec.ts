import { test, expect } from '@playwright/test';
import { login } from './helpers';
import type { GroupUsual } from '../src/lib/api';
import { lagSeconds, readRef } from '../src/lib/lagtime';

// The lag in time (v28, lot 1 bis): the one conversion of the frame, tested outside the browser (lagtime.ts imports types only).
// `kafka4-replay` has 72 hours of history (serve.sh), less than the 7 days an usual needs: its groups have none.
const REPLAY = 'kafka4-replay';

test.describe('the lag in time', () => {
  test('lagSeconds divides by the rate, and says nothing without one', () => {
    expect(lagSeconds(600, 10)).toBe(60);
    expect(lagSeconds(0, 10)).toBe(0);
    expect(lagSeconds(5, 0.5)).toBe(10);
    for (const rate of [0, -1, NaN, null, undefined]) expect(lagSeconds(600, rate)).toBeNull();
    expect(lagSeconds(NaN, 10)).toBeNull();
  });

  test('readRef takes the usual of the group when it has one, the mean of the period otherwise', () => {
    const usual = { read: { value: 40, now: 50, days: 7 } };
    expect(readRef({ usual, period: 12 })).toEqual({ rate: 40, source: 'usual' });
    // The usual of a group shared over a topic, in proportion to what the group reads of it.
    expect(readRef({ usual, share: 0.25, period: 12 })).toEqual({ rate: 10, source: 'usual' });
    // No usual (too young a history), or one of zero: the mean of the period.
    expect(readRef({ usual: { read: { days: 3, reason: 'short_history', age_days: 3 } }, period: 12 })).toEqual({ rate: 12, source: 'mean' });
    expect(readRef({ usual: {}, period: 12 })).toEqual({ rate: 12, source: 'mean' });
    expect(readRef({ usual: { read: { value: 0, days: 7 } }, period: 12 })).toEqual({ rate: 12, source: 'mean' });
    expect(readRef({ period: 12 })).toEqual({ rate: 12, source: 'mean' });
    // Nothing to divide by.
    expect(readRef({ usual, share: 0, period: 0 })).toBeNull();
    expect(readRef({ period: null })).toBeNull();
    expect(readRef({})).toBeNull();
  });

  test('on kafka4-replay, a group node in lag gives its lag over the mean it reads at; with a usual added to the real response, over the usual', async ({ page }) => {
    test.setTimeout(180_000);
    await login(page);
    type Node = { id: string; lag?: number; rate: number };
    type Flow = { groups: Node[] | null; usual?: Record<string, GroupUsual> };
    const flowUrl = `/api/v1/clusters/${REPLAY}/flow?level=topics`;
    let flow: Flow = { groups: [] };
    // The groups lag and read once the replay is through; wait for one that does both.
    await expect
      .poll(
        async () => {
          flow = await (await page.request.get(flowUrl)).json();
          return (flow.groups ?? []).filter((n) => (n.lag ?? 0) > 0 && n.rate > 0).length;
        },
        { timeout: 120_000, intervals: [2000] },
      )
      .toBeGreaterThan(0);
    const node = flow.groups!.find((n) => (n.lag ?? 0) > 0 && n.rate > 0)!;
    // The usual is not served for a history of 72 hours: the mean is the reference, and the screen says so.
    const real = readRef({ usual: flow.usual?.[node.id], period: node.rate });
    expect(real).toEqual({ rate: node.rate, source: 'mean' });
    expect(lagSeconds(node.lag!, real!.rate)).toBeCloseTo(node.lag! / node.rate, 9);
    // A group that reads nothing has no time to give.
    expect(lagSeconds(node.lag!, 0)).toBeNull();

    // The same response with a usual added to the node, as a server with 7 days would serve it: the usual wins, and the share scales it.
    const usual = { read: { value: node.rate * 4, now: node.rate, days: 7 } };
    await page.route(/\/flow\?level=topics/, async (route) => {
      const r = await route.fetch();
      const body: Flow = await r.json();
      body.usual = { ...body.usual, [node.id]: usual };
      await route.fulfill({ response: r, json: body });
    });
    await page.goto('/');
    const served: Flow = await page.evaluate(async (u) => (await fetch(u)).json(), flowUrl);
    const withUsual = readRef({ usual: served.usual?.[node.id], period: node.rate });
    expect(withUsual).toEqual({ rate: node.rate * 4, source: 'usual' });
    expect(lagSeconds(node.lag!, withUsual!.rate)).toBeCloseTo(node.lag! / (node.rate * 4), 9);
    expect(readRef({ usual: served.usual?.[node.id], share: 0.5, period: node.rate })).toEqual({ rate: node.rate * 2, source: 'usual' });
  });
});
