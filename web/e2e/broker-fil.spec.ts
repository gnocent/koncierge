import { test, expect } from '@playwright/test';
import { login } from './helpers';

// The thread of a broker (0.40), the Activity pane of the fiche (`?tab=summary`; the fiche opens on Description since 0.41). `demo`: broker 1.
test.beforeEach(async ({ page }) => {
  await login(page);
});

test('the thread is the Activity pane of the broker, at ?tab=summary; the arrival is Description', async ({ page }) => {
  await page.goto('/c/demo/b/1?tab=summary');
  await expect(page.getByTestId('broker-fil')).toBeVisible();
  await expect(page.getByTestId('broker-indicators')).toBeVisible();
  await page.goto('/c/demo/b/1');
  await expect(page.getByTestId('broker-indicators')).toBeVisible();
  await expect(page.getByTestId('broker-fil')).toHaveCount(0);
  await expect(page.getByTestId('broker-tab-description')).toHaveAttribute('aria-current', /.+/);
});

test('the thread does not overflow horizontally at 1280 px', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto('/c/demo/b/1?tab=summary');
  await expect(page.getByTestId('broker-fil')).toBeVisible();
  const over = await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
  expect(over).toBe(false);
});

test.describe('the Flux lane', () => {
  test('without agent: the estimate and the mean named with its count', async ({ page }) => {
    await page.goto('/c/demo/b/1?tab=summary');
    const lane = page.getByTestId('broker-fil-flux');
    await expect(lane).toBeVisible();
    await expect(lane.locator('..').getByText(/\/s/).first()).toBeVisible();
    await expect(page.getByTestId('broker-fil-flux-written').first()).toBeVisible();
    // The estimate of the demo may hold one column: a line of one point has no extent, it is attached, not visible.
    await expect(page.getByTestId('broker-fil-flux-mean')).toBeAttached();
    await expect(page.getByTestId('broker-fil').getByText(/\d+ (brokers)/).first()).toBeVisible();
  });

  test('without agent: the read falls back to messages per second, said in the legend, nothing "not measured"', async ({ page }) => {
    await page.goto('/c/demo/b/1?tab=summary');
    await expect(page.getByTestId('broker-fil-flux')).toBeVisible();
    await expect(page.getByTestId('broker-fil').getByText(/messages par seconde|messages per second/)).toBeVisible();
    await expect(page.getByTestId('broker-fil-flux-unmeasured')).toHaveCount(0);
  });

  test('with agents: written and read measured, none unmeasured', async ({ page }) => {
    await page.goto('/c/agents/b/1?tab=summary');
    await expect(page.getByTestId('broker-fil-flux')).toBeVisible();
    await expect(page.getByTestId('broker-fil-flux-written').first()).toBeVisible();
    await expect(page.getByTestId('broker-fil-flux-read').first()).toBeVisible();
    await expect(page.getByTestId('broker-fil-flux-unmeasured')).toHaveCount(0);
  });

  test('with agents, a broker of the mute machine falls back to the estimate: its flux, its rack and its tile are drawn', async ({ page }) => {
    const map = await (await page.request.get('/api/v1/clusters/agents/map')).json() as { racks: { machines: { name: string; brokers: { id: number }[] }[] }[] };
    const id = map.racks.flatMap((r) => r.machines).find((m) => m.name === 'kafka-c')?.brokers[0]?.id;
    expect(id).toBeDefined();
    await page.goto(`/c/agents/b/${id}?tab=summary`);
    await expect(page.getByTestId('broker-fil-flux')).toBeVisible();
    await expect(page.getByTestId('broker-fil-flux-empty')).toHaveCount(0);
    await expect(page.getByTestId('broker-fil-flux-written').first()).toBeVisible();
    await expect(page.getByTestId('broker-fil-rack')).toBeVisible();
    await expect(page.getByTestId('broker-band-flow')).toContainText(/\d/);
    await expect(page.getByTestId('broker-fil').getByText(/estim/i).first()).toBeAttached();
  });

  test('the cursor reads the lane, and 1280 px does not overflow', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto('/c/agents/b/1?tab=summary');
    const lane = page.getByTestId('broker-fil-flux');
    await expect(lane).toBeVisible();
    const box = (await lane.boundingBox())!;
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
    await expect(page.getByTestId('broker-fil').getByText(/\d+ brokers/).first()).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth)).toBe(false);
  });
});

test.describe('the Son rack lane', () => {
  test('lists the brokers of the rack of the broker, its own marked, in bytes per second', async ({ page }) => {
    await page.goto('/c/demo/b/1?tab=summary');
    const lane = page.getByTestId('broker-fil-rack');
    await expect(lane).toBeVisible();
    const own = page.getByTestId('broker-fil-rack-row-1');
    await expect(own).toBeVisible();
    await expect(own).toHaveAttribute('aria-current', 'true');
    await expect(own).toHaveAttribute('href', /\/c\/demo\/b\/1/);
    expect(await own.getAttribute('href')).not.toContain('fil=1');
    await expect(page.locator('[data-testid^="broker-fil-rack-row-"]').first()).toContainText(/(B|KiB|MiB|GiB)\/s/);
    expect(await page.locator('[data-testid^="broker-fil-rack-row-"]').count()).toBeGreaterThan(1);
  });
});

test.describe('the Ressources lane', () => {
  test('with an agent: six named lines with their units', async ({ page }) => {
    await page.goto('/c/agents/b/1?tab=summary');
    await expect(page.getByTestId('broker-fil-resources')).toBeVisible();
    for (const id of ['cpu', 'ram', 'net_in', 'net_out', 'requests', 'queue']) await expect(page.getByTestId(`broker-fil-resources-row-${id}`)).toBeAttached();
    await expect(page.getByTestId('broker-fil-resources-label')).toHaveText(['CPU', 'RAM', /entrant|in$/, /sortant|out$/, /Requ|Requests/, /File|Queue/]);
    await expect(page.getByTestId('broker-fil-resources-now-cpu')).toContainText('%');
    await expect(page.getByTestId('broker-fil-resources-now-net_in')).toContainText(/(B|KiB|MiB|GiB)\/s/);
    await expect(page.getByTestId('broker-fil-resources-now-requests')).toContainText('/s');
    await expect(page.getByTestId('broker-fil-resources-noagent')).toHaveCount(0);
  });

  test('without agent: said, nothing drawn', async ({ page }) => {
    await page.goto('/c/demo/b/1?tab=summary');
    await expect(page.getByTestId('broker-fil-resources-noagent')).toContainText(/pas d'agent|No agent/i);
    await expect(page.getByTestId('broker-fil-resources-row-cpu')).toHaveCount(0);
  });

  test('1280 px does not overflow with the lane', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto('/c/agents/b/1?tab=summary');
    await expect(page.getByTestId('broker-fil-resources-row-cpu')).toBeAttached();
    expect(await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth)).toBe(false);
  });
});

test.describe('the Réservoir lane', () => {
  /**
   * A cluster and a broker that the server says are filling (a projection) and whose disk series the thread's window holds: found by the
   * API. `saturation` has its ratio seeded but its bytes only from the captures of the server (the window ends before the current column).
   */
  async function filling(page: import('@playwright/test').Page, only?: string): Promise<{ cluster: string; id: string }> {
    let found: { cluster: string; id: string } | null = null;
    await expect.poll(async () => {
      const list = await page.request.get('/api/v1/clusters', { timeout: 5_000 });
      const ids = ((await list.json()).items as { id: string }[]).map((c) => c.id).filter((c) => !only || c === only);
      for (const cluster of ids) {
        const r = await page.request.get(`/api/v1/clusters/${cluster}/saturation`, { timeout: 5_000 });
        if (!r.ok()) continue;
        const items = (((await r.json()).items ?? []) as { scope: string; name: string; status: string }[]).filter((i) => i.scope === 'broker' && i.status === 'full_in');
        for (const it of items) {
          const end = Math.floor(Date.now() / 1000 / 900) * 900;
          const g = await page.request.get(`/api/v1/clusters/${cluster}/grid?kind=broker_disk&key=${it.name}&from=${(end - 96 * 900) * 1000}&to=${end * 1000}&cols=96`, { timeout: 5_000 });
          const rows = g.ok() ? (((await g.json()).rows ?? []) as { cells: (number | null)[] }[]) : [];
          if (rows.some((x) => x.cells.some((v) => v !== null))) { found = { cluster, id: it.name }; return true; }
        }
      }
      return false;
    }, { timeout: 30_000, intervals: [1000] }).toBe(true);
    return found!;
  }

  test('a broker that fills: the threshold, the projection and its days', async ({ page }) => {
    const { cluster, id } = await filling(page);
    await page.goto(`/c/${cluster}/b/${id}?tab=summary`);
    await expect(page.getByTestId('broker-fil-disk')).toBeVisible();
    await expect(page.getByTestId('broker-fil-disk-threshold')).toBeVisible();
    await expect(page.getByTestId('broker-fil-disk-projection')).toBeVisible();
    await expect(page.getByTestId('broker-fil-disk-projection')).toContainText(/\d+ (j|d)\b/);
    await expect(page.getByTestId('broker-fil-disk-state')).toHaveAttribute('data-state', 'ok');
  });

  async function fillingBroker(page: import('@playwright/test').Page): Promise<string> {
    let id = '';
    await expect.poll(async () => {
      const r = await page.request.get('/api/v1/clusters/saturation/saturation', { timeout: 5_000 });
      const items = r.ok() ? (((await r.json()).items ?? []) as { scope: string; name: string; status: string }[]) : [];
      id = items.find((i) => i.scope === 'broker' && i.status === 'full_in')?.name ?? '';
      return id;
    }, { timeout: 30_000, intervals: [1000] }).not.toBe('');
    return id;
  }

  test('a past date: no projection, the phrase says so', async ({ page }) => {
    const id = await fillingBroker(page);
    let from = -1;
    await expect.poll(async () => {
      const r = await page.request.get('/api/v1/clusters');
      from = ((await r.json()).items as { id: string; history_from: number }[]).find((c) => c.id === 'saturation')?.history_from ?? -1;
      return from;
    }, { timeout: 30_000, intervals: [1000] }).toBeGreaterThan(0);
    await page.goto(`/c/saturation/b/${id}?tab=summary&at=${from + 20_000}`);
    await expect(page.getByTestId('broker-fil-disk')).toBeVisible();
    await expect(page.getByTestId('broker-fil-disk-projection')).toHaveCount(0);
    await expect(page.getByTestId('broker-fil-disk-state')).toHaveAttribute('data-state', 'past');
    await expect(page.getByTestId('broker-fil-disk-state')).toContainText(/Date passée|Past date/);
  });

  test('demo: the four lanes are there and 1280 px does not overflow', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto('/c/demo/b/1?tab=summary');
    for (const lane of ['broker-fil-flux', 'broker-fil-rack', 'broker-fil-resources', 'broker-fil-disk']) await expect(page.getByTestId(lane)).toBeAttached();
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)).toBe(true);
  });

  test('demo: the broker asks for the leaders and the out-of-ISR replicas of the band', async ({ page }) => {
    const asked = (kind: string) => page.waitForRequest((r) => r.url().includes('/grid') && new URL(r.url()).searchParams.get('kind') === kind);
    const [leaders, outOfIsr] = [asked('broker_leaders'), asked('broker_out_of_isr')];
    await page.goto('/c/demo/b/1?tab=summary');
    await Promise.all([leaders, outOfIsr]);
  });

  test('demo: the identity and the band of five tiles replace the old band, the figures keep their testid once', async ({ page }) => {
    await page.goto('/c/demo/b/1?tab=summary');
    await expect(page.getByTestId('broker-fil-identity')).toBeVisible();
    const strip = page.getByTestId('broker-indicators');
    for (const k of ['load', 'flow', 'lag', 'size', 'balance']) await expect(strip.getByTestId(`broker-band-${k}`)).toBeVisible();
    for (const id of ['broker-produced', 'broker-read', 'broker-leaders', 'broker-disk', 'broker-out-of-isr']) await expect(page.getByTestId(id)).toHaveCount(1);
    // The lag of the leaders left the summary: it heads the Health pane.
    await expect(page.getByTestId('broker-led-lag')).toHaveCount(0);
    await page.goto('/c/demo/b/1?tab=health');
    await expect(page.getByTestId('broker-led-lag')).toHaveCount(1);
  });

  test('agents: the load tile carries the CPU and the memory', async ({ page }) => {
    await page.goto('/c/agents/b/1?tab=summary');
    await expect(page.getByTestId('broker-load-cpu')).toBeVisible();
    await expect(page.getByTestId('broker-load-ram')).toBeVisible();
  });

  test('demo: the five tiles of the band are there', async ({ page }) => {
    await page.goto('/c/demo/b/1?tab=summary');
    await expect(page.getByTestId('broker-indicators')).toBeVisible();
    for (const k of ['load', 'flow', 'lag', 'size', 'balance']) await expect(page.getByTestId(`broker-band-${k}`)).toBeVisible();
  });
});

test.describe('the out-of-ISR row and the restart marks', () => {
  /** A broker of `demo` that had replicas out of the ISR in the window of the thread, found by the API (the replay stops and returns a machine). */
  async function withOutOfIsr(page: import('@playwright/test').Page): Promise<number> {
    let found = 0;
    await expect.poll(async () => {
      const { cols, step } = { cols: 96, step: 900 };
      const end = Math.floor(Date.now() / 1000 / step) * step;
      for (let id = 1; id <= 12; id++) {
        const g = await page.request.get(`/api/v1/clusters/demo/grid?kind=broker_out_of_isr&key=${id}&from=${(end - cols * step) * 1000}&to=${end * 1000}&cols=${cols}`, { timeout: 5_000 });
        const rows = g.ok() ? (((await g.json()).rows ?? []) as { cells: (number | null)[] }[]) : [];
        if (rows.some((r) => r.cells.some((v) => v !== null && v > 0))) { found = id; return id; }
      }
      return 0;
    }, { timeout: 45_000, intervals: [1000] }).toBeGreaterThan(0);
    return found;
  }

  test('demo: a broker with replicas out of the ISR shows the row with a mark', async ({ page }) => {
    const id = await withOutOfIsr(page);
    await page.goto(`/c/demo/b/${id}?tab=summary`);
    await expect(page.getByTestId('broker-fil-flux-axisrow')).toBeAttached();
    await expect(page.getByTestId('broker-fil-flux-axisrow').locator('circle').first()).toBeAttached();
  });

  test('demo: a broker that left is marked by a named pin when the log of restarts says so', async ({ page }) => {
    let id = 0;
    await expect.poll(async () => {
      for (let b = 1; b <= 12 && !id; b++) {
        const r = await page.request.get(`/api/v1/clusters/demo/brokers/${b}/runs`, { timeout: 5_000 });
        const items = r.ok() ? (((await r.json()).items ?? []) as { left_at?: number; back_at?: number }[]) : [];
        if (items.some((l) => l.left_at !== undefined || l.back_at !== undefined)) id = b;
      }
      return id;
    }, { timeout: 45_000, intervals: [1000] }).toBeGreaterThan(0);
    await page.goto(`/c/demo/b/${id}?tab=summary`);
    await expect(page.getByTestId('broker-fil')).toBeVisible();
    await expect(page.getByTestId('fil-pin').first()).toBeAttached();
  });
});

test.describe('the graduations and the replication layer of the Flux lane', () => {
  test('demo: the graduation labels of the Flux do not overlap', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto('/c/demo/b/1?tab=summary');
    await expect(page.getByTestId('broker-fil-flux-tick').first()).toBeVisible();
    const boxes = await page.getByTestId('broker-fil-flux-tick').evaluateAll((els) => els.map((e) => { const r = e.getBoundingClientRect(); return { x: r.x, y: r.y, w: r.width, h: r.height }; }));
    expect(boxes.length).toBeGreaterThan(1);
    for (let i = 0; i < boxes.length; i++) for (let j = i + 1; j < boxes.length; j++) {
      const a = boxes[i], b = boxes[j];
      const apart = a.x + a.w <= b.x || b.x + b.w <= a.x || a.y + a.h <= b.y || b.y + b.h <= a.y;
      expect(apart, `labels ${i} and ${j} overlap`).toBe(true);
    }
  });

  test('demo: a broker with followers shows the replication layer and its key', async ({ page }) => {
    let id = 0;
    await expect.poll(async () => {
      const [cols, step] = [96, 900];
      const end = Math.floor(Date.now() / 1000 / step) * step;
      for (let b = 1; b <= 12 && !id; b++) {
        const g = await page.request.get(`/api/v1/clusters/demo/grid?kind=broker_est&key=${b}|bytes_replicated&from=${(end - cols * step) * 1000}&to=${end * 1000}&cols=${cols}`, { timeout: 5_000 });
        const rows = g.ok() ? (((await g.json()).rows ?? []) as { cells: (number | null)[] }[]) : [];
        if (rows.some((r) => r.cells.some((v) => v !== null && v > 0))) id = b;
      }
      return id;
    }, { timeout: 45_000, intervals: [1000] }).toBeGreaterThan(0);
    await page.goto(`/c/demo/b/${id}?tab=summary`);
    await expect(page.getByTestId('broker-fil-flux-extra-key')).toBeVisible();
    await expect(page.getByTestId('broker-fil-flux-extra').locator('path').first()).toBeAttached();
  });
});

test.describe('the ribbon written opened on the topics of the broker', () => {
  test('demo: at most five branches and the others, named topics of the broker, no overlap, a click opens the topic', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    // A broker that leads topics that are written, found by the api.
    let id = 0;
    let known: string[] = [];
    await expect.poll(async () => {
      for (let b = 1; b <= 12 && !id; b++) {
        const r = await page.request.get(`/api/v1/clusters/demo/brokers/${b}/inside?measure=bytes`, { timeout: 5_000 });
        const topics = r.ok() ? (((await r.json()).topics ?? []) as { topic: string; rate: number }[]) : [];
        if (topics.some((x) => x.rate > 0)) { id = b; known = topics.map((x) => x.topic); }
      }
      return id;
    }, { timeout: 45_000, intervals: [1000] }).toBeGreaterThan(0);
    await page.goto(`/c/demo/b/${id}?tab=summary`);
    const branches = page.getByTestId('broker-fil-flux-topic');
    await expect(branches.first()).toBeVisible();
    const n = await branches.count();
    expect(n).toBeGreaterThan(0);
    expect(n).toBeLessThanOrEqual(5);
    const rest = page.getByTestId('broker-fil-flux-topics-rest');
    expect(await rest.count()).toBeLessThanOrEqual(1);
    const names = await branches.evaluateAll((els) => els.map((e) => e.getAttribute('data-topic') ?? ''));
    for (const topic of names) expect(known, `${topic} is a topic of the broker`).toContain(topic);
    const boxes = [...await branches.evaluateAll((els) => els.map((e) => { const r = e.getBoundingClientRect(); return { x: r.x, y: r.y, w: r.width, h: r.height }; }))];
    if (await rest.count()) boxes.push(await rest.first().evaluate((e) => { const r = e.getBoundingClientRect(); return { x: r.x, y: r.y, w: r.width, h: r.height }; }));
    const now = page.getByTestId('broker-fil-flux-now');
    for (const sel of ['.w', '.r']) {
      const el = now.locator(sel);
      if (await el.count()) boxes.push(await el.first().evaluate((e) => { const r = e.getBoundingClientRect(); return { x: r.x, y: r.y, w: r.width, h: r.height }; }));
    }
    for (let i = 0; i < boxes.length; i++) for (let j = i + 1; j < boxes.length; j++) {
      const a = boxes[i], b = boxes[j];
      const apart = a.x + a.w <= b.x || b.x + b.w <= a.x || a.y + a.h <= b.y || b.y + b.h <= a.y;
      expect(apart, `boxes ${i} and ${j} overlap`).toBe(true);
    }
    const first = names[0];
    await branches.first().click();
    await expect(page).toHaveURL(new RegExp(`tab=replicas`));
    expect(decodeURIComponent(new URL(page.url()).searchParams.get('rep') ?? '')).toBe(first);
  });
});

test.describe('the band of five tiles keeps the size of its content', () => {
  for (const cluster of ['demo', 'agents']) {
    test(`${cluster}: the band is short, the old figures are discreet lines, the thread starts high`, async ({ page }) => {
      await page.setViewportSize({ width: 1440, height: 900 });
      await page.goto(`/c/${cluster}/b/1?tab=summary`);
      await expect(page.getByTestId('broker-band-load')).toBeVisible();
      const band = await page.getByTestId('broker-indicators').boundingBox();
      expect(band!.height).toBeLessThan(170);
      // The figures of the old band are lines of the tiles, their text a link to Replicas or Health: the links of the tiles.
      const inds = page.getByTestId('broker-indicators').locator('a.go');
      const n = await inds.count();
      expect(n).toBeGreaterThan(0);
      // Each figure is a few short lines inside its tile: never a tall strip, never wider than the tile that carries it.
      for (let i = 0; i < n; i++) {
        const ind = inds.nth(i);
        const b = await ind.boundingBox();
        const tile = await ind.locator('xpath=ancestor::*[contains(@class, "tile")][1]').boundingBox();
        expect(b!.height, `figure ${i}`).toBeLessThanOrEqual(64);
        expect(b!.width, `figure ${i}`).toBeGreaterThan(b!.height / 4);
        expect(b!.x + b!.width, `figure ${i} inside its tile`).toBeLessThanOrEqual(tile!.x + tile!.width + 0.5);
      }
      await expect(page.getByTestId('broker-fil')).toBeVisible();
      const fil = await page.getByTestId('broker-fil').boundingBox();
      const top = await page.evaluate(() => window.scrollY);
      expect(fil!.y + top).toBeLessThan(460);
      // The lag of the leaders is now in the Health pane: still a discreet line there.
      await page.goto(`/c/${cluster}/b/1?tab=health`);
      const lag = page.getByTestId('broker-led-lag');
      if ((await lag.count()) > 0) expect((await lag.boundingBox())!.height).toBeLessThan(80);
    });
  }
});
