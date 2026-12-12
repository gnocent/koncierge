import { test, expect } from '@playwright/test';
import { waitForReadings, type Waited } from './ready-wait';

// The wait of globalSetup for the first reading of the clusters, outside the browser, on a clock that the test moves itself.
function world(answers: Record<string, number | null>) {
  // answers: the time (ms of the fake clock) from which a cluster has a first reading; null, never
  let t = 0;
  const log: string[] = [];
  return {
    log,
    deps: {
      now: () => t,
      sleep: async (ms: number) => {
        t += ms;
      },
      read: async (c: string) => answers[c] !== null && answers[c] !== undefined && t >= answers[c]!,
      log: (l: string) => log.push(l),
    },
  };
}
const plan: Waited[] = [
  { name: 'large', within: 240_000, required: true },
  { name: 'wide', within: 30_000, required: false },
];

test.describe('the wait for the first reading of the clusters', () => {
  test('every cluster that answers before its deadline is given as answered', async () => {
    const w = world({ large: 12_000, wide: 20_000 });
    expect(await waitForReadings(w.deps, plan)).toEqual({ large: true, wide: true });
    expect(w.log).toEqual([]);
  });

  test('a wide that stays mute is said in the log and the wait goes on', async () => {
    const w = world({ large: 1_000, wide: null });
    expect(await waitForReadings(w.deps, plan)).toEqual({ large: true, wide: false });
    expect(w.log).toEqual(['e2e ready: the cluster wide has not answered']);
  });

  test('a large that stays mute is an error', async () => {
    const w = world({ large: null, wide: 0 });
    await expect(waitForReadings(w.deps, plan)).rejects.toThrow('the cluster large has no topic after 240 s');
  });

  test('a wide that answers after its deadline is not waited for beyond it', async () => {
    const w = world({ large: 0, wide: 60_000 });
    expect((await waitForReadings(w.deps, plan)).wide).toBe(false);
  });
});
