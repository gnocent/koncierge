import { test, expect, type Page, type Route } from '@playwright/test';
import { login } from './helpers';

// The awkward states of the thread of a broker (0.40, step 2l), behind `?tab=summary`: a series in error, no history, the active controller,
// names too long, a rack of one broker, the dark theme at 1280 px. The nominal cases are in broker-fil.spec.ts.
test.beforeEach(async ({ page }) => {
  await login(page);
});

const overflows = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
const kindOf = (route: Route) => new URL(route.request().url()).searchParams.get('kind');
const keysOf = (route: Route) => new URL(route.request().url()).searchParams.getAll('key');
const boom = (route: Route) => route.fulfill({ status: 500, json: { error: 'boom' } });

type MapBroker = { id: number; voter: boolean; quorum_leader: boolean };
type MapJson = { racks: { name: string; machines: { name: string; brokers: MapBroker[] }[] }[] };
const mapOf = async (page: Page, cluster: string): Promise<MapJson | null> => {
  const r = await page.request.get(`/api/v1/clusters/${cluster}/map`, { timeout: 5_000 });
  return r.ok() ? ((await r.json()) as MapJson) : null;
};

test.describe('a series in error: its lane says so and offers to try again, the others stay drawn', () => {
  test('the Flux (broker_est): error and retry, the disk and the resources stay, the band says no zero', async ({ page }) => {
    await page.route('**/api/v1/clusters/demo/grid*', (route) => (kindOf(route) === 'broker_est' && keysOf(route).some((k) => k.endsWith('|bytes_in')) ? boom(route) : route.continue()));
    await page.goto('/c/demo/b/1?tab=summary');
    const err = page.getByTestId('broker-fil-flux-error');
    await expect(err).toBeVisible();
    await expect(err.getByRole('button')).toHaveText(/Réessayer|Retry/);
    await expect(page.getByTestId('broker-fil-flux')).toHaveCount(0);
    await expect(page.getByTestId('broker-fil-disk')).toBeVisible();
    await expect(page.getByTestId('broker-fil-resources-noagent')).toBeVisible();
    // Without the flow, the band is not drawn from a zero: no tile of flow at zero bytes.
    await expect(page.getByTestId('broker-indicators')).toBeVisible();
    await expect(page.getByTestId('broker-band-flow')).toHaveCount(0);
    await expect(page.getByTestId('broker-indicators')).not.toContainText(/(^|\s)0\s*(B|o|Kio|KiB)\/s/);
    // The retry reads again, and the lane comes back.
    await page.unroute('**/api/v1/clusters/demo/grid*');
    await err.getByRole('button').click();
    await expect(page.getByTestId('broker-fil-flux')).toBeVisible();
    await expect(page.getByTestId('broker-fil-flux-error')).toHaveCount(0);
  });

  test('the disk (broker_disk): error and retry, the Flux and the resources stay, the size is not a zero', async ({ page }) => {
    await page.route('**/api/v1/clusters/agents/grid*', (route) => (kindOf(route) === 'broker_disk' ? boom(route) : route.continue()));
    await page.goto('/c/agents/b/1?tab=summary');
    await expect(page.getByTestId('broker-fil-disk-error')).toBeVisible();
    await expect(page.getByTestId('broker-fil-disk-retry')).toBeVisible();
    await expect(page.getByTestId('broker-fil-flux')).toBeVisible();
    await expect(page.getByTestId('broker-fil-resources-row-cpu')).toBeAttached();
    await expect(page.getByTestId('broker-band-size')).toBeVisible();
    // Without its series, the tile keeps the level of the moment read in the detail of the broker (its share of the capacity), without a
    // projection and without a curve: never a zero.
    await expect(page.getByTestId('broker-disk')).toContainText(/\d ?%/);
    await expect(page.getByTestId('broker-band-size')).not.toContainText(/plein dans|full in/i);
    await expect(page.getByTestId('broker-band-size-spark')).toHaveCount(0);
    await expect(page.getByTestId('broker-band-size')).not.toContainText(/(^|\s)0\s*(B|o|Kio|KiB)\b/);
    await page.unroute('**/api/v1/clusters/agents/grid*');
    await page.getByTestId('broker-fil-disk-retry').click();
    await expect(page.getByTestId('broker-fil-disk-error')).toHaveCount(0);
  });

  test('the resources (agents, broker_metric of the requests): error and retry, the Flux and the disk stay, the load is not a zero', async ({ page }) => {
    await page.route('**/api/v1/clusters/agents/grid*', (route) => (kindOf(route) === 'broker_metric' && keysOf(route).some((k) => k.endsWith('|produce_requests')) ? boom(route) : route.continue()));
    await page.goto('/c/agents/b/1?tab=summary');
    await expect(page.getByTestId('broker-fil-resources-error')).toBeVisible();
    await expect(page.getByTestId('broker-fil-resources-retry')).toBeVisible();
    await expect(page.getByTestId('broker-fil-flux')).toBeVisible();
    await expect(page.getByTestId('broker-fil-disk')).toBeVisible();
    await expect(page.getByTestId('broker-band-load')).toBeVisible();
    await expect(page.getByTestId('broker-band-load')).not.toContainText(/CPU\s*0\s*%|RAM\s*0\s*%/);
    await page.unroute('**/api/v1/clusters/agents/grid*');
    await page.getByTestId('broker-fil-resources-retry').click();
    await expect(page.getByTestId('broker-fil-resources-error')).toHaveCount(0);
    await expect(page.getByTestId('broker-fil-resources-row-cpu')).toBeAttached();
  });
});

test('no history: a window longer than the replay has holes, never zeros, and the values of the moment stay', async ({ page }) => {
  // `6h` is 72 columns of 5 minutes; the replay of `demo` covers 15 minutes, so that the first columns hold nothing.
  const [cols, step] = [72, 5 * 60];
  const end = Math.floor(Date.now() / 1000 / step) * step;
  let cells: (number | null)[] = [];
  await expect.poll(async () => {
    const r = await page.request.get(`/api/v1/clusters/demo/grid?kind=broker_est&key=1|bytes_in&from=${(end - cols * step) * 1000}&to=${end * 1000}&cols=${cols}`, { timeout: 5_000 });
    cells = r.ok() ? (((await r.json()).rows ?? [])[0]?.cells ?? []) : [];
    return cells.some((v) => v !== null);
  }, { timeout: 30_000, intervals: [1000] }).toBe(true);
  expect(cells.filter((v) => v === null).length).toBeGreaterThan(cols / 2);
  await page.goto('/c/demo/b/1?tab=summary&win=6h');
  await expect(page.getByTestId('broker-fil-flux')).toBeVisible();
  // The columns without data are drawn as hatched gaps, not as a ribbon at zero.
  expect(await page.getByTestId('broker-fil-flux-gap').count()).toBeGreaterThan(0);
  await expect(page.getByTestId('broker-fil-flux-now')).toContainText(/\d/);
  await expect(page.getByTestId('broker-band-flow')).toBeVisible();
  await expect(page.getByTestId('broker-band-flow')).toContainText(/\d/);
});

test.describe('the controller on the identity line', () => {
  /** A cluster of the e2e sets whose map says which broker leads the quorum and which one only votes; null if none reads a quorum. */
  async function quorum(page: Page): Promise<{ cluster: string; leader: number; voter: number } | null> {
    for (const cluster of ['agents', 'demo', 'banc', 'offsets', 'atelier']) {
      const m = await mapOf(page, cluster);
      const brokers = (m?.racks ?? []).flatMap((r) => r.machines.flatMap((x) => x.brokers));
      const leader = brokers.find((b) => b.quorum_leader)?.id;
      const voter = brokers.find((b) => b.voter && !b.quorum_leader)?.id;
      if (leader !== undefined && voter !== undefined) return { cluster, leader, voter };
    }
    return null;
  }

  test('the leader of the quorum says "active controller", a voter says "voter of the quorum"', async ({ page }) => {
    const q = await quorum(page);
    // No set of the e2e reads a quorum with a leader and a voter: forced on `demo` by the map and the sheets of brokers 1 (leader) and 2 (voter).
    const cluster = q?.cluster ?? 'demo';
    const [leader, voter] = q ? [q.leader, q.voter] : [1, 2];
    if (!q) {
      await page.route(`**/api/v1/clusters/demo/map*`, async (route) => {
        const json = (await (await route.fetch()).json()) as MapJson;
        for (const b of json.racks.flatMap((r) => r.machines.flatMap((x) => x.brokers))) { b.quorum_leader = b.id === 1; b.voter = b.id === 1 || b.id === 2; }
        await route.fulfill({ json });
      });
      await page.route(/\/api\/v1\/clusters\/demo\/brokers\/[12]$/, async (route) => {
        const json = await (await route.fetch()).json();
        const id = Number(new URL(route.request().url()).pathname.split('/').pop());
        json.quorum_leader = id === 1; json.voter = true;
        await route.fulfill({ json });
      });
    }
    await page.goto(`/c/${cluster}/b/${leader}?tab=summary`);
    await expect(page.getByTestId('broker-fil-identity-controller')).toHaveText(/contrôleur actif|active controller/i);
    await page.goto(`/c/${cluster}/b/${voter}?tab=summary`);
    await expect(page.getByTestId('broker-fil-identity-controller')).toHaveText(/votant du quorum|quorum voter|voter/i);
    await expect(page.getByTestId('broker-fil-identity-controller')).not.toHaveText(/actif|active/i);
  });
});

async function longNames(page: Page): Promise<{ longRack: string }> {
  await page.setViewportSize({ width: 1280, height: 900 });
  const longRack = `rack-${'r'.repeat(55)}`;
  expect(longRack).toHaveLength(60);
  // One long name per machine, that contains the real one: the requests that name it are sent back to the real one.
  const longOf = (real: string) => `mach-${real}-${'m'.repeat(60)}`.slice(0, 60);
  const real: string[] = [];
  const base = '**/api/v1/clusters/agents/**';
  await page.route(base, async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname.endsWith('/map')) {
      const json = (await (await route.fetch()).json()) as MapJson;
      for (const r of json.racks) for (const m of r.machines) { real.push(m.name); m.name = longOf(m.name); }
      for (const r of json.racks) if (r.name) r.name = longRack;
      return route.fulfill({ json });
    }
    if (/\/brokers\/1$/.test(url.pathname)) {
      const json = await (await route.fetch()).json();
      json.rack = longRack;
      return route.fulfill({ json });
    }
    // Whatever the encoding of the name in the path or in a key, the decoded address is read, the real name put back, and the address sent again.
    const asked = decodeURI(route.request().url());
    let target = asked;
    for (const name of real) target = target.split(longOf(name)).join(name);
    return target === asked ? route.fallback() : route.continue({ url: encodeURI(target).replace(/\|/g, '%7C') });
  });
  await page.goto('/c/agents/b/1?tab=summary');
  return { longRack };
}

test('long names: the identity stays on one line, cut in the middle with the whole name in a bubble, nothing overflows at 1280 px', async ({ page }) => {
  const { longRack } = await longNames(page);
  const identity = page.getByTestId('broker-fil-identity');
  await expect(identity).toBeVisible();
  const rack = page.getByTestId('broker-fil-identity-rack');
  const machine = page.getByTestId('broker-fil-identity-machine');
  await expect(rack).toBeVisible();
  await expect(machine).toBeVisible();
  await expect(rack).toHaveAttribute('title', new RegExp(longRack));
  await expect(machine).toHaveAttribute('title', /mach-.*m{10}/);
  await expect(rack).toContainText('…');
  await expect(machine).toContainText('…');
  // One line: every fact has the same vertical position, and none leaves the line.
  const boxes = await identity.locator('.fact').evaluateAll((els) => els.map((e) => { const r = e.getBoundingClientRect(); return { top: Math.round(r.top), right: r.right }; }));
  expect(boxes.length).toBeGreaterThan(3);
  expect(new Set(boxes.map((b) => b.top)).size).toBe(1);
  expect(await overflows(page)).toBe(false);
});

test('a rack of one broker: the lane says so and the thread stays whole', async ({ page }) => {
  let found: { cluster: string; id: number } | null = null;
  const list = await page.request.get('/api/v1/clusters');
  const ids = ((await list.json()).items as { id: string }[]).map((c) => c.id);
  for (const cluster of ids) {
    if (found) break;
    const m = await mapOf(page, cluster);
    for (const r of m?.racks ?? []) {
      const brokers = r.machines.flatMap((x) => x.brokers);
      if (r.name && brokers.length === 1) { found = { cluster, id: brokers[0].id }; break; }
    }
  }
  test.skip(found === null, 'no cluster of the e2e sets has a broker alone in its rack (the model has a unit test); nothing forced');
  const { cluster, id } = found!;
  await page.goto(`/c/${cluster}/b/${id}?tab=summary`);
  await expect(page.getByTestId('broker-fil-rack-alone')).toBeVisible();
  await expect(page.getByTestId('broker-fil-rack-alone')).toHaveText(/Seul broker de son rack|only broker of its rack|alone/i);
  await expect(page.getByTestId('broker-fil-flux')).toBeVisible();
  await expect(page.getByTestId('broker-fil-resources')).toBeAttached();
  await expect(page.getByTestId('broker-fil-disk')).toBeAttached();
  await expect(page.getByTestId('broker-fil-rack-row-' + id)).toHaveCount(0);
});

test.describe('the dark theme at 1280 px', () => {
  for (const cluster of ['demo', 'agents']) {
    test(`${cluster}: the thread is drawn, nothing overflows, the titles of the lanes read on the background`, async ({ page }) => {
      await page.emulateMedia({ colorScheme: 'dark' });
      await page.setViewportSize({ width: 1280, height: 900 });
      await page.goto(`/c/${cluster}/b/1?tab=summary`);
      for (const lane of ['broker-fil-flux', 'broker-fil-rack', 'broker-fil-resources', 'broker-fil-disk']) await expect(page.getByTestId(lane)).toBeAttached();
      await expect(page.getByTestId('broker-fil-flux')).toBeVisible();
      expect(await overflows(page)).toBe(false);
      const ratios = await page.locator('.thread .head .title').evaluateAll((els) => {
        const rgb = (c: string): [number, number, number, number] | null => {
          const m = c.match(/^rgba?\(([^)]+)\)$/) ?? null;
          if (m) { const p = m[1].split(/[ ,/]+/).filter(Boolean).map(Number); return [p[0], p[1], p[2], p[3] ?? 1]; }
          const s = c.match(/^color\(srgb ([^)]+)\)$/);
          if (s) { const p = s[1].split(/[ /]+/).filter(Boolean).map(Number); return [p[0] * 255, p[1] * 255, p[2] * 255, p[3] ?? 1]; }
          return null;
        };
        const lum = ([r, g, b]: number[]) => { const f = (v: number) => { const x = v / 255; return x <= 0.03928 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4; }; return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b); };
        const backOf = (el: Element) => { for (let e: Element | null = el; e; e = e.parentElement) { const c = rgb(getComputedStyle(e).backgroundColor); if (c && c[3] > 0.5) return c; } return [0, 0, 0, 1] as [number, number, number, number]; };
        return els.map((el) => {
          const fg = rgb(getComputedStyle(el).color) ?? [255, 255, 255, 1];
          const bg = backOf(el);
          const [a, b] = [lum(fg), lum(bg)];
          return { text: el.textContent ?? '', same: getComputedStyle(el).color === getComputedStyle(el).backgroundColor, ratio: (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05), bgLum: b };
        });
      });
      expect(ratios.length).toBeGreaterThanOrEqual(3);
      for (const r of ratios) {
        expect(r.bgLum, `the page is dark behind "${r.text}"`).toBeLessThan(0.3);
        expect(r.ratio, `the title "${r.text}" reads on its background`).toBeGreaterThanOrEqual(3);
      }
    });
  }
});
