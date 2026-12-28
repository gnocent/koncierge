import { test, expect, type Locator, type Page } from '@playwright/test';
import { login } from './helpers';
import { prefs } from './frame-helpers';

// Every curve carries before its title a small pictogram in colours (a hard disk, a processor, a
// stopwatch...: the object it measures), and the ones whose threshold the server knows draw it: the
// idle time of the request threads, the occupation of a file system, the disk of a broker. The
// cluster `agents` (see serve.sh) has the threads of broker 4 saturated and the first file system
// of kafka-b, which is the log directory of broker 5, at 92 %.

test.beforeEach(async ({ page }) => {
  await login(page);
});

/** Waits until the replay of the cluster has given its agents a few minutes of readings. */
async function ready(page: Page) {
  await expect
    .poll(
      async () => {
        const r = await page.request.get('/api/v1/clusters/agents/brokers/1/metrics');
        if (!r.ok()) return 0;
        const rows = ((await r.json()).items ?? []) as { metric: string; value: number | null; trend?: string }[];
        return rows.filter((m) => m.value !== null && m.trend).length;
      },
      { timeout: 90_000, intervals: [1000] },
    )
    .toBeGreaterThan(10);
}

async function drawn(page: Page, id: string): Promise<Locator> {
  const curve = page.getByTestId(id);
  await curve.scrollIntoViewIfNeeded();
  await expect(curve).toBeVisible();
  await expect.poll(async () => Number(await curve.getAttribute('data-points')), { timeout: 20_000 }).toBeGreaterThan(1);
  return curve;
}

/** The colour that a CSS value takes, as the browser computes it. */
const colour = (page: Page, value: string) =>
  page.evaluate((v) => {
    const probe = document.createElement('span');
    probe.style.color = v;
    document.body.append(probe);
    const c = getComputedStyle(probe).color;
    probe.remove();
    return c;
  }, value);

/** What a pictogram looks like once drawn: its name, its flat colours, its outline, its size. */
interface Look {
  name: string;
  svgs: number;
  width: number;
  height: number;
  fills: string[];
  stroked: number;
  outline: string;
  markup: string;
}

async function look(curve: Locator): Promise<Look> {
  return lookAt(curve.getByTestId('curve-icon'));
}

/** The same, of the pictogram itself: that of a curve, or that of a band of a drawing. */
async function lookAt(mark: Locator): Promise<Look> {
  await expect(mark).toHaveCount(1);
  return mark.evaluate((el) => {
    const shapes = [...el.querySelectorAll('path, rect, circle, ellipse, polygon, polyline, line')];
    const fills = new Set<string>();
    let stroked = 0;
    let outline = '';
    for (const s of shapes) {
      const cs = getComputedStyle(s);
      if (cs.fill !== 'none') fills.add(cs.fill);
      if (cs.stroke !== 'none') {
        stroked++;
        outline ||= cs.stroke;
      }
    }
    const svg = el.matches('svg') ? el : el.querySelector('svg');
    // An <svg> inside a drawing is measured by the box it takes there, not by what is painted in it.
    const inner = svg instanceof SVGSVGElement && svg.ownerSVGElement ? svg : null;
    const scale = inner ? (inner.parentNode as SVGGraphicsElement).getScreenCTM()!.a : 0;
    const box = inner ? { width: inner.width.baseVal.value * scale, height: inner.height.baseVal.value * scale } : svg?.getBoundingClientRect();
    return {
      name: el.getAttribute('data-icon') ?? '',
      svgs: el.matches('svg') ? 1 : el.querySelectorAll('svg').length,
      width: box?.width ?? 0,
      height: box?.height ?? 0,
      fills: [...fills],
      stroked,
      outline,
      markup: svg?.innerHTML ?? '',
    };
  });
}

/** [hue in degrees, saturation, lightness] of a computed colour, rgb(r, g, b) or rgba(r, g, b, a). */
function hsl(css: string): [number, number, number] {
  const [r, g, b] = (css.match(/[\d.]+/g) ?? []).slice(0, 3).map((n) => Number(n) / 255);
  const [hi, lo] = [Math.max(r, g, b), Math.min(r, g, b)];
  const l = (hi + lo) / 2;
  if (hi === lo) return [0, 0, l];
  const d = hi - lo;
  const s = d / (1 - Math.abs(2 * l - 1));
  const h = hi === r ? ((g - b) / d) % 6 : hi === g ? (b - r) / d + 2 : (r - g) / d + 4;
  return [(h * 60 + 360) % 360, s, l];
}

/** WCAG contrast of two computed colours. */
function contrast(a: string, b: string): number {
  const lum = (css: string) => {
    const [r, g, bl] = (css.match(/[\d.]+/g) ?? []).slice(0, 3).map((n) => {
      const c = Number(n) / 255;
      return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
    });
    return 0.2126 * r + 0.7152 * g + 0.0722 * bl;
  };
  const [x, y] = [lum(a), lum(b)];
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

/** A pictogram is a drawing in two to four flat colours with an outline, none of them a colour of a state. */
function sound(l: Look, id: string) {
  expect(l.svgs, id).toBe(1);
  // Readable at about 18-20 px.
  expect(l.width, id).toBeGreaterThanOrEqual(16);
  expect(l.width, id).toBeLessThanOrEqual(24);
  expect(l.height, id).toBeGreaterThanOrEqual(16);
  expect(l.height, id).toBeLessThanOrEqual(24);
  expect(l.fills.length, `${id} ${l.fills.join(' ')}`).toBeGreaterThanOrEqual(2);
  expect(l.fills.length, `${id} ${l.fills.join(' ')}`).toBeLessThanOrEqual(4);
  expect(l.stroked, id).toBeGreaterThan(0);
  // The red, orange, amber and green of the states are for the thresholds: a coloured fill is between cyan and magenta.
  for (const f of l.fills) {
    const [h, s, light] = hsl(f);
    if (s < 0.2 || light < 0.12 || light > 0.92) continue; // a grey, a white, an ink
    expect(h, `${id} ${f}`).toBeGreaterThanOrEqual(185);
    expect(h, `${id} ${f}`).toBeLessThanOrEqual(335);
  }
}

// One pictogram per sort of measure; the broker and the machine share theirs where they measure the same thing.
const BROKER_ICONS = ['disk', 'copies', 'crown', 'flow', 'stopwatch', 'gauge', 'queue', 'cpu', 'memory', 'disk-read', 'disk-write', 'net-in', 'net-out'];

test('every curve of a broker and of a machine has a pictogram of the object it measures, drawn in colours', async ({ page }) => {
  test.setTimeout(120_000); // twenty-four curves, each read and checked
  await ready(page);
  const marks: Record<string, string> = {};
  const markup: Record<string, string> = {};
  const read = async (ids: string[]) => {
    for (const id of ids) {
      const curve = await drawn(page, id);
      const l = await look(curve);
      sound(l, id);
      marks[id] = l.name;
      markup[l.name] = l.markup;
    }
  };

  // The curves of a broker are one view of its Santé: its three, then the eight of its agent.
  await page.goto('/c/agents/b/1?tab=health&win=1h&view=curves');
  await read(['curve-broker_disk_ratio', 'curve-broker_replicas', 'curve-broker_leaders']);
  await read(['bytes_in', 'bytes_out', 'produce_p99_ms', 'fetch_consumer_p99_ms', 'request_handler_idle', 'request_queue_size', 'process_cpu', 'heap_used_bytes'].map((m) => `curve-broker_metric-${m}`));
  expect(await page.getByTestId('agent-curves').getByTestId('curve-icon').count()).toBe(8);

  await page.goto('/c/agents/m/kafka-b?win=1h&pane=health&view=curves');
  const host = ['cpu_busy', 'memory_used_ratio', 'fs_used_ratio@/', 'fs_used_ratio@/data/broker-5', 'disk_read_bytes@nvme0n1', 'disk_written_bytes@nvme0n1', 'net_receive_bytes@eth0', 'net_transmit_bytes@eth0'].map(
    (m) => `curve-host_metric-${m}`,
  );
  await read(host);

  // The object each one draws.
  const is = (id: string, name: string) => expect(marks[id], id).toBe(name);
  is('curve-broker_disk_ratio', 'disk');
  is('curve-broker_replicas', 'copies');
  is('curve-broker_leaders', 'crown');
  is('curve-broker_metric-bytes_in', 'flow');
  is('curve-broker_metric-bytes_out', 'flow');
  is('curve-broker_metric-produce_p99_ms', 'stopwatch');
  is('curve-broker_metric-fetch_consumer_p99_ms', 'stopwatch');
  is('curve-broker_metric-request_handler_idle', 'gauge');
  is('curve-broker_metric-request_queue_size', 'queue');
  is('curve-broker_metric-process_cpu', 'cpu');
  is('curve-host_metric-cpu_busy', 'cpu');
  is('curve-broker_metric-heap_used_bytes', 'memory');
  is('curve-host_metric-memory_used_ratio', 'memory');
  is('curve-host_metric-fs_used_ratio@/', 'disk');
  is('curve-host_metric-fs_used_ratio@/data/broker-5', 'disk');
  is('curve-host_metric-disk_read_bytes@nvme0n1', 'disk-read');
  is('curve-host_metric-disk_written_bytes@nvme0n1', 'disk-write');
  is('curve-host_metric-net_receive_bytes@eth0', 'net-in');
  is('curve-host_metric-net_transmit_bytes@eth0', 'net-out');
  // Thirteen sorts of measure, thirteen drawings that nobody takes for another.
  expect([...new Set(Object.values(marks))].sort()).toEqual([...BROKER_ICONS].sort());
  expect(new Set(Object.values(markup)).size).toBe(BROKER_ICONS.length);
});

test('the curves of a group, of a topic and of one of its partitions have their pictogram too, apart from those of the machines', async ({ page }) => {
  test.setTimeout(90_000);
  const names: Record<string, string> = {};
  const markup: Record<string, string> = {};
  const read = async (id: string) => {
    const curve = page.getByTestId(id);
    await curve.scrollIntoViewIfNeeded();
    await expect(curve).toBeVisible();
    const l = await look(curve);
    sound(l, id);
    names[id] = l.name;
    markup[l.name] = l.markup;
  };
  // The history of a group is one drawing: each of its bands has the pictogram of what it shows. The commits are read
  // in the stream of __consumer_offsets, which `offsets` plays.
  await page.goto('/c/offsets/g/billing?win=1h&view=activity');
  for (const name of ['stamp', 'people']) {
    const mark = page.getByTestId('group-ribbon').locator(`[data-testid="curve-icon"][data-icon="${name}"]`);
    await mark.scrollIntoViewIfNeeded();
    const l = await lookAt(mark);
    sound(l, `group ${name}`);
    names[`group ${name}`] = l.name;
    markup[l.name] = l.markup;
  }
  await page.getByTestId('history-commit-slice').last().click();
  await expect(page.getByTestId('group-commits')).toHaveAttribute('data-source', 'stream');
  // What a topic receives, its size, and one of its partitions.
  await page.goto('/c/demo/t/clickstream?tab=activity&view=curves&win=1h');
  await read('curve-topic_end');
  await read('curve-topic_bytes');
  // The heatmap of the partitions, which is drawn apart from the curve, has the one of what it compares.
  await read('partition-heat');
  await page.goto('/c/demo/t/clickstream?tab=activity&view=curves&partition=3&win=1h');
  await read('curve-end');

  expect(names).toEqual({
    'group stamp': 'stamp',
    'group people': 'people',
    'curve-topic_end': 'messages',
    'curve-topic_bytes': 'cylinder',
    'partition-heat': 'messages',
    'curve-end': 'messages',
  });
  // Four drawings of their own, none of the thirteen of the brokers and the machines.
  expect(Object.keys(markup).sort()).toEqual(['cylinder', 'messages', 'people', 'stamp']);
  expect(new Set(Object.values(markup)).size).toBe(4);
  for (const n of Object.keys(markup)) expect(BROKER_ICONS, n).not.toContain(n);
});

test('the pictograms keep out of the colours of the states, and their outline reads on both themes', async ({ page }) => {
  test.setTimeout(90_000);
  await ready(page);
  const outlines: Record<string, string> = {};
  // The three curves of the broker and the eight of its agent, on one view.
  await page.goto('/c/agents/b/1?tab=health&win=1h&view=curves');
  await drawn(page, 'curve-broker_disk_ratio');
  await drawn(page, 'curve-broker_metric-bytes_in');
  const icons = page.locator('figure').getByTestId('curve-icon');
  const count = 11;
  await expect.poll(() => icons.count()).toBe(count);
  for (const theme of ['light', 'dark']) {
   await page.evaluate((th) => document.documentElement.setAttribute('data-theme', th), theme);
   for (let i = 0; i < count; i++) {
     const mark = icons.nth(i);
     const l = await look(mark.locator('xpath=ancestor::figure[1]'));
     sound(l, `${theme} ${l.name}`);
     // The outline is told from the surface it lies on.
     const surface = await mark.evaluate((el) => {
       for (let e: Element | null = el; e; e = e.parentElement) {
         const c = getComputedStyle(e).backgroundColor;
         if (c !== 'rgba(0, 0, 0, 0)' && c !== 'transparent') return c;
       }
       return 'rgb(255, 255, 255)';
     });
     expect(contrast(l.outline, surface), `${theme} ${l.name} outline ${l.outline} on ${surface}`).toBeGreaterThanOrEqual(3);
     outlines[theme] = l.outline;
   }
  }
  // The dark theme has its own outline.
  expect(outlines.dark).not.toBe(outlines.light);
  await page.evaluate(() => document.documentElement.setAttribute('data-theme', 'light'));
});

test('the disk of a broker is a share of its fullest disk, with its thresholds and a scale in percent', async ({ page }) => {
  await ready(page);
  // Broker 5 sits on the file system of kafka-b that is at 92 %.
  await page.goto('/c/agents/b/5?tab=health&win=1h&view=curves');
  const disk = await drawn(page, 'curve-broker_disk_ratio');
  await expect(disk.getByTestId('curve-value')).toHaveText('92 %');
  await expect(disk.getByTestId('curve-value')).toHaveAttribute('data-level', 'warn');
  await expect(disk.getByTestId('curve-limit-warn')).toHaveText('85 %');
  await expect(disk.getByTestId('curve-limit-bad')).toHaveText('95 %');
  await expect(disk.getByTestId('curve-limit-warn')).toHaveAttribute('data-at', '0.85');
  await expect(disk.getByTestId('curve-limit-bad')).toHaveAttribute('data-at', '0.95');
  // The scale: the top, the middle and the foot are written, so that 92 % is read without the pointer.
  await expect(disk.getByTestId('curve-max')).toHaveText('100 %');
  await expect(disk.getByTestId('curve-tick')).toHaveText(['50 %', '0 %']);
  // The line is painted by a gradient that turns amber over 85 % and red over 95 %, from the bottom to the top.
  const colours = await disk.locator('path.line').evaluate((p) => {
    const id = (p as SVGElement).style.stroke.match(/#([^")]+)/)?.[1] ?? '';
    return [...document.querySelectorAll(`[id="${id}"] stop`)].map((s) => getComputedStyle(s).stopColor);
  });
  expect(colours.length).toBe(6);
  const [bad, warn, accent] = await Promise.all(['var(--bad)', 'var(--warn)', 'var(--accent)'].map((c) => colour(page, c)));
  expect(colours).toEqual([bad, bad, warn, warn, accent, accent]);
  // The pointer reads a value under it, in the colour of its state.
  await disk.locator('svg[role="img"]').hover();
  await expect(disk.getByTestId('curve-value')).toHaveText('92 %');
  // The directory of the data is named on the health of the broker, its disk chosen.
  await page.goto('/c/agents/b/5?tab=health&win=1h&lu=disk');
  await expect(page.getByTestId('screen')).toContainText('/var/lib/kafka/data');

  // A broker whose disk is at ease says so: no colour but the accent.
  await page.goto('/c/agents/b/1?tab=health&win=1h&view=curves');
  const calm = await drawn(page, 'curve-broker_disk_ratio');
  await expect(calm.getByTestId('curve-value')).toHaveAttribute('data-level', 'ok');
  await expect(calm.getByTestId('curve-limit-warn')).toHaveText('85 %');
});

test('the map shows the disk of the broker that is full, as the node_exporter and the problem do', async ({ page }) => {
  await ready(page);
  const map = await (await page.request.get('/api/v1/clusters/agents/map')).json();
  const brokers = map.racks.flatMap((r: any) => r.machines).flatMap((m: any) => m.brokers) as { id: number; disk_total: number; disk_usable: number }[];
  const used = (id: number) => {
    const b = brokers.find((x) => x.id === id)!;
    return 1 - b.disk_usable / b.disk_total;
  };
  expect(used(5)).toBeGreaterThan(0.91);
  expect(used(5)).toBeLessThan(0.93);
  expect(used(6)).toBeLessThan(0.5);
  // The problem of a disk nearly full is the same broker.
  await expect
    .poll(async () => ((await (await page.request.get('/api/v1/clusters/agents/issues')).json()).items as { kind: string; focus?: { brokers?: number[] } }[]).some((i) => i.kind === 'disk_full' && i.focus?.brokers?.includes(5)), {
      timeout: 30_000,
    })
    .toBe(true);
});

test('the idle time of the request threads has its thresholds, under which it is a problem', async ({ page }) => {
  await ready(page);
  await page.goto('/c/agents/b/4?tab=health&win=1h&view=curves');
  const idle = await drawn(page, 'curve-broker_metric-request_handler_idle');
  // Saturated: idle under 10 % of the time.
  await expect(idle.getByTestId('curve-value')).toHaveAttribute('data-level', 'bad');
  await expect(idle.getByTestId('curve-limit-warn')).toHaveText('20 %');
  await expect(idle.getByTestId('curve-limit-bad')).toHaveText('10 %');
  // The bad side is the low one: the 10 % line is under the 20 % line.
  const [warn, bad] = [await idle.getByTestId('curve-limit-warn').boundingBox(), await idle.getByTestId('curve-limit-bad').boundingBox()];
  expect(warn && bad && warn.y < bad.y).toBe(true);
  // The line turns amber under 20 % and red under 10 %: from the top, the accent, the amber, the red.
  const colours = await idle.locator('path.line').evaluate((p) => {
    const id = (p as SVGElement).style.stroke.match(/#([^")]+)/)?.[1] ?? '';
    return [...document.querySelectorAll(`[id="${id}"] stop`)].map((s) => getComputedStyle(s).stopColor);
  });
  const [bad2, warn2, accent] = await Promise.all(['var(--bad)', 'var(--warn)', 'var(--accent)'].map((c) => colour(page, c)));
  expect(colours).toEqual([accent, accent, warn2, warn2, bad2, bad2]);

  // A broker whose threads are idle most of the time is at ease.
  await page.goto('/c/agents/b/1?tab=health&win=1h&view=curves');
  const calm = await drawn(page, 'curve-broker_metric-request_handler_idle');
  await expect(calm.getByTestId('curve-value')).toHaveAttribute('data-level', 'ok');
  // The other measures of the broker judge nothing: no line, no colour.
  const cpu = await drawn(page, 'curve-broker_metric-process_cpu');
  await expect(cpu.getByTestId('curve-limit-warn')).toHaveCount(0);
  await expect(cpu.getByTestId('curve-value')).not.toHaveAttribute('data-level', /.*/);
  await expect(cpu.getByTestId('curve-tick')).toHaveText(['50 %', '0 %']);
  const rate = await drawn(page, 'curve-broker_metric-bytes_in');
  await expect(rate.getByTestId('curve-tick')).toHaveCount(0);
});

test('a file system of a machine has its thresholds, read without the pointer', async ({ page }) => {
  test.setTimeout(90_000); // four curves read, then the language changed and restored
  await ready(page);
  await page.goto('/c/agents/m/kafka-b?win=1h&pane=health&view=curves');
  const full = await drawn(page, 'curve-host_metric-fs_used_ratio@/data/broker-5');
  await expect(full.getByTestId('curve-value')).toHaveText('92 %');
  await expect(full.getByTestId('curve-value')).toHaveAttribute('data-level', 'warn');
  await expect(full.getByTestId('curve-limit-warn')).toHaveText('85 %');
  await expect(full.getByTestId('curve-limit-bad')).toHaveText('95 %');
  await expect(full.getByTestId('curve-max')).toHaveText('100 %');
  await expect(full.getByTestId('curve-tick')).toHaveText(['50 %', '0 %']);
  const root = await drawn(page, 'curve-host_metric-fs_used_ratio@/');
  await expect(root.getByTestId('curve-value')).toHaveAttribute('data-level', 'ok');
  // The CPU and the memory of a machine are not judged by the server.
  const cpu = await drawn(page, 'curve-host_metric-cpu_busy');
  await expect(cpu.getByTestId('curve-limit-warn')).toHaveCount(0);
  // The thresholds are said in English too.
  await prefs(page).lang('en');
  try {
    await expect(full.getByTestId('curve-limit-warn')).toHaveAttribute('title', 'To watch: beyond 85 %');
    await expect(full.getByTestId('curve-limit-bad')).toHaveAttribute('title', 'To handle: beyond 95 %');
  } finally {
    const saved = page.waitForResponse((r) => r.url().endsWith('/me/prefs') && r.request().method() === 'PUT');
    await prefs(page).lang('fr');
    await saved;
  }
});
