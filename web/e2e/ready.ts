import { baseURL } from './ports';
import { waitForReadings } from './ready-wait';

// globalSetup: the server answers /healthz long before the clusters `large` and `wide` have had their first reading, and the
// specs that sort the topics of `large` (flux-v28 "beyond 30 partitions", scale) then read an empty list. Wait for that first
// reading here, once, instead of in each spec. `large` is required (200 and one topic at least); `wide` and `streams33` (the replay of 72 hours, over 30 s on a cold start, which the specs streams-v33-* and streams-drawing would otherwise wait for one by one) are only waited for.
// Not in the young mode (KONCIERGE_E2E_YOUNG=only): those specs suppose a server that is young, and the wait would age it.

async function hasTopic(cookie: string, cluster: string): Promise<boolean> {
  try {
    const r = await fetch(`${baseURL}/api/v1/clusters/${cluster}/topics?limit=1`, { headers: { cookie }, signal: AbortSignal.timeout(10_000) });
    if (r.status !== 200) return false;
    const body = (await r.json()) as { items?: unknown[] } | null;
    return (body?.items?.length ?? 0) > 0;
  } catch {
    return false; // the server is not listening yet: try again
  }
}

export default async function ready(): Promise<void> {
  if (process.env.KONCIERGE_E2E_YOUNG === 'only') return;
  const login = await fetch(`${baseURL}/api/v1/login`, {
    method: 'POST',
    headers: { 'content-type': 'application/json', 'x-requested-with': 'koncierge' },
    body: JSON.stringify({ name: 'admin', password: process.env.KONCIERGE_BOOTSTRAP_PASSWORD ?? '' }),
    signal: AbortSignal.timeout(10_000),
  });
  if (!login.ok) throw new Error(`e2e ready: the login of admin answers ${login.status}`);
  const cookie = login.headers.getSetCookie().map((c) => c.split(';')[0]).join('; ');
  const t0 = Date.now();
  const got = await waitForReadings(
    { now: Date.now, sleep: (ms) => new Promise((ok) => setTimeout(ok, ms)), read: (c) => hasTopic(cookie, c), log: console.log },
    [
      { name: 'large', within: 240_000, required: true },
      { name: 'wide', within: 30_000, required: false },
      { name: 'streams33', within: 180_000, required: false },
    ],
  );
  console.log(`e2e ready: ${got.wide ? 'large and wide' : 'large (wide has not answered)'}, ${got.streams33 ? 'streams33' : 'streams33 has not answered'} read ${Math.round((Date.now() - t0) / 100) / 10} s after the server answered`);
}
