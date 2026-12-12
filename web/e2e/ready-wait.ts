// The wait of globalSetup (ready.ts) for the first reading of clusters, with the clock and the pause passed in, so a spec
// can run it without a server and without waiting.

export interface Waited {
  name: string;
  within: number; // ms after the start of the wait, at least five seconds more than the time already spent
  required: boolean; // a required cluster that does not answer is an error; the others are only said
}

export interface WaitDeps {
  now: () => number;
  sleep: (ms: number) => Promise<void>;
  // true when the cluster has a first reading
  read: (cluster: string) => Promise<boolean>;
  log: (line: string) => void;
}

async function firstReading(d: WaitDeps, cluster: string, until: number): Promise<boolean> {
  while (d.now() < until) {
    if (await d.read(cluster)) return true;
    await d.sleep(500);
  }
  return false;
}

// Waits for each cluster in turn; gives which of them answered. A cluster that is not required and does not answer is
// said through log and the wait goes on.
export async function waitForReadings(d: WaitDeps, clusters: Waited[]): Promise<Record<string, boolean>> {
  const t0 = d.now();
  const answered: Record<string, boolean> = {};
  for (const c of clusters) {
    const until = c.required ? t0 + c.within : Math.max(t0 + c.within, d.now() + 5_000);
    answered[c.name] = await firstReading(d, c.name, until);
    if (answered[c.name]) continue;
    if (c.required) throw new Error(`e2e ready: the cluster ${c.name} has no topic after ${Math.round(c.within / 1000)} s`);
    d.log(`e2e ready: the cluster ${c.name} has not answered`);
  }
  return answered;
}
