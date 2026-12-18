import { test, expect } from '@playwright/test';
import { after, during, issue, login, scenario, tile } from './helpers';
import { expectMapView } from './physique-helpers';
import { DEFAULT_LAYER, fill, layerIdOf, layerOf, layersOf, type LayerBroker } from '../src/lib/physique/layers';
import { CURVE_KEYS, curveKey, curveReads, curvesByBroker, missing } from '../src/lib/physique/series';
import { bandSource, sumSeries } from '../src/lib/physique/bandSeries';
import { rackFlowColumns } from '../src/lib/physique/flow';
import type { Flow, FlowLink, FlowNode } from '../src/lib/api/flow';
import { brokerState, homeState, movesState, spreadState, versionsState, type Say } from '../src/lib/physique/state';

// v34 P z2: the state of the screens of the physical domain, and its advice, outside the browser (pure functions).
const say: Say = (key, params, n) => `${key}${n === undefined ? '' : `#${n}`}${params ? `|${Object.values(params).join(',')}` : ''}`;
const ids = (s: { conseils?: { texteTestid?: string }[] }) => s.conseils?.map((c) => c.texteTestid);

test.describe('the state of the home', () => {
  const calm = { past: false, empty: false, first: false, bad: 0, warn: 0, mute: [], brokers: 6 };
  test('nothing to say: ok, one line of advice; nothing collected: mute', () => {
    const s = homeState(calm, say);
    expect([s.niveau, ids(s)]).toEqual(['ok', ['phys-home-none']]);
    const e = homeState({ ...calm, empty: true }, say);
    expect([e.niveau, ids(e)]).toEqual(['mute', ['phys-home-empty']]);
  });
  test('the worst comes first: an old reading, silent brokers, then the problems; the verdict follows the problems', () => {
    const s = homeState({ ...calm, bad: 2, warn: 1, stale: { age: '4 min' }, mute: [3, 4, 5, 6] }, say);
    expect(s.niveau).toBe('bad');
    expect(ids(s)).toEqual(['phys-home-stale', 'phys-home-mute', 'phys-home-bad', 'phys-home-warn']);
    expect(s.conseils?.[1].texte).toContain('3, 4, 5 +1');
    expect(homeState({ ...calm, warn: 2 }, say).niveau).toBe('warn');
    expect(homeState({ ...calm, mute: [2] }, say).niveau).toBe('warn');
  });
  test('the agents that do not answer are said by a piece of advice of their own, and lift the verdict to « to watch »', () => {
    const s = homeState({ ...calm, agents: true }, say);
    expect([s.niveau, ids(s)]).toEqual(['warn', ['phys-home-agents']]);
    expect(ids(homeState({ ...calm, past: true, agents: true }, say))).toEqual(['phys-home-none']);
  });
  test('every broker silent: the source is mute; the first reading is only to watch', () => {
    expect(homeState({ ...calm, mute: [1, 2, 3, 4, 5, 6] }, say).niveau).toBe('mute');
    const first = homeState({ ...calm, first: true }, say);
    expect([first.niveau, ids(first)]).toEqual(['warn', ['phys-home-first']]);
  });
  test('on a past date the reading and the brokers say nothing; the problems of that date still do', () => {
    const s = homeState({ ...calm, past: true, bad: 1, stale: { age: '4 min' }, mute: [1, 2, 3, 4, 5, 6] }, say);
    expect([s.niveau, ids(s)]).toEqual(['bad', ['phys-home-bad']]);
  });
});

test.describe('the state of a broker', () => {
  const calm = { past: false, fenced: false, lost: false, level: { state: 'ok' as const } };
  test('nothing to say: ok', () => {
    const s = brokerState(calm, say);
    expect([s.niveau, ids(s)]).toEqual(['ok', ['phys-broker-none']]);
  });
  test('each fact has the testid of its v33 banner', () => {
    const s = brokerState({ ...calm, level: { state: 'bad' }, fenced: true, stale: { at: '09:00' }, mute: { since: '09:00', age: '12 min' } }, say);
    expect([s.niveau, s.texte, ids(s)]).toEqual(['bad', 'phys.broker.state.fenced', ['broker-fenced', 'broker-stale', 'broker-mute-banner']]);
    expect(brokerState({ ...calm, level: { state: 'mute' }, mute: { since: '09:00' } }, say).niveau).toBe('mute');
    expect(brokerState({ ...calm, level: { state: 'warn' }, stale: { at: '09:00' } }, say).niveau).toBe('warn');
    // The level served decides, not the facts: a disk at 96 % (bad, no banner) is bad.
    expect(brokerState({ ...calm, level: { state: 'bad', cause: 'disk_full' } }, say).niveau).toBe('bad');
  });
  test('a lost broker is not said to be silent; on a past date neither is a silent one', () => {
    const lost = brokerState({ ...calm, level: { state: 'bad' }, lost: true, mute: { since: '09:00' }, stale: { at: '09:00' } }, say);
    expect([lost.niveau, lost.texte, ids(lost)]).toEqual(['bad', 'phys.broker.state.lost', ['broker-lost']]);
    expect(ids(brokerState({ ...calm, past: true, mute: { since: '09:00' } }, say))).toEqual(['phys-broker-none']);
  });
});

test.describe('the state of the reassignments', () => {
  const idle = { running: 0, paused: 0, stalled: 0, mute: false };
  test('nothing running: idle and ok; running: the count is in the state', () => {
    const s = movesState(idle, say);
    expect([s.niveau, s.texte, ids(s)]).toEqual(['ok', 'phys.moves.state.idle', ['phys-moves-none']]);
    const r = movesState({ ...idle, running: 2 }, say);
    expect([r.niveau, r.texte, ids(r)]).toEqual(['ok', 'phys.moves.state.ok#2|2', ['phys-moves-running']]);
  });
  test('a silent source, a job that does not move, caps left in place, paused jobs: in that order', () => {
    const s = movesState({ running: 3, paused: 1, capped: '50 Mo/s', stalled: 1, mute: true }, say);
    expect([s.niveau, ids(s)]).toEqual(['mute', ['phys-moves-mute', 'phys-moves-stalled', 'phys-moves-capped', 'phys-moves-paused']]);
    expect(movesState({ ...idle, running: 1, stalled: 1 }, say).niveau).toBe('bad');
    expect(movesState({ ...idle, running: 1, capped: '50 Mo/s' }, say).niveau).toBe('warn');
    expect(movesState({ ...idle, running: 1, paused: 1 }, say).niveau).toBe('warn');
  });
});

test.describe('the state of the versions', () => {
  const calm = { versions: 1, unread: 0, unreadable: false };
  test('one version: ok; nothing readable: mute with the v33 testid', () => {
    const s = versionsState(calm, say);
    expect([s.niveau, ids(s)]).toEqual(['ok', ['phys-versions-none']]);
    const u = versionsState({ ...calm, unreadable: true }, say);
    expect([u.niveau, ids(u)]).toEqual(['mute', ['versions-unreadable']]);
  });
  test('a mix and a partial reading are to watch; an old reading comes first and is mute', () => {
    const s = versionsState({ ...calm, versions: 2, mixedSince: '2 j', unread: 1 }, say);
    expect([s.niveau, ids(s)]).toEqual(['warn', ['versions-partial', 'phys-versions-mixed']]);
    const old = versionsState({ ...calm, versions: 2, stale: { at: '09:00', age: '3 h' } }, say);
    expect([old.niveau, ids(old)]).toEqual(['mute', ['versions-stale', 'phys-versions-mixed']]);
  });
});

test.describe('the state of the gaps', () => {
  test('no figure: mute; a partial average and brokers missing from it: to watch; all there: ok', () => {
    const none = spreadState({ offline: [], partial: 0, none: true }, say);
    expect([none.niveau, ids(none)]).toEqual(['mute', ['phys-spread-nofigure']]);
    const s = spreadState({ offline: [4, 5], partial: 2, none: false }, say);
    expect([s.niveau, ids(s)]).toEqual(['warn', ['phys-spread-partial', 'phys-spread-offline']]);
    const ok = spreadState({ offline: [], partial: 0, none: false }, say);
    expect([ok.niveau, ids(ok)]).toEqual(['ok', ['phys-spread-ok']]);
  });
});

// v34 P1 a4: the home is served by `Racks`; the gestures keep the guards of v33 (closed(): a reader, a cluster closed to actions, a past date).
test.describe('the gestures of the home, in the browser', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('a cluster closed to actions: rebalance and elect are not offered, and the header says why', async ({ page }) => {
    await page.goto('/c/banc');
    await expect(page.getByTestId('cluster-map')).toBeVisible();
    await expect(page.getByTestId('cluster-readonly')).toBeVisible();
    await expect(page.getByTestId('cluster-rebalance-action')).toHaveCount(0);
    await expect(page.getByTestId('cluster-leaders-action')).toHaveCount(0);
  });

  test('a past date: rebalance and elect are not offered, and the bar says that they wait for the present', async ({ page }) => {
    await page.goto('/c/atelier');
    await expect(page.getByTestId('cluster-rebalance-action')).toBeVisible();
    await expect(page.getByTestId('cluster-leaders-action')).toBeVisible();
    await expect(page.getByTestId('actions-past')).toHaveCount(0);
    await page.goto(`/c/atelier?at=${Date.now() - 60_000}`);
    await expect(page.getByTestId('actions-past')).toBeVisible();
    await expect(page.getByTestId('cluster-rebalance-action')).toHaveCount(0);
    await expect(page.getByTestId('cluster-leaders-action')).toHaveCount(0);
  });

  test('a plan of the assistant opens the form of the rebalance, filled, and leaves the address', async ({ page }) => {
    const body = { kind: 'placement.rebalance', within: { topics: ['orders'] } };
    await page.route('**/assistant/plans/*', (r) => r.fulfill({ json: { cluster: 'atelier', kind: 'placement.rebalance', body } }));
    await page.goto('/c/atelier?plan=r1');
    await expect(page.getByTestId('cluster-rebalance-action')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('action-panel')).toContainText('Rééquilibrer le cluster');
    await expect(page.getByTestId('scope-topics-count')).toBeVisible();
    await expect(page).not.toHaveURL(/plan=/);
  });
});

// v34 P1 a5b: the remedies stand in the column of 320 px; a long label and a procedure of the team break inside it (a measure of overflow, no delay).
test.describe('the remedies in the column of the problems', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(150_000);
    await login(page);
  });

  test('a long procedure of the team does not widen the column of 320 px', async ({ page }) => {
    const long = 'Procedure-of-the-team-with-a-very-long-label-that-has-no-space-to-break-at-all-'.repeat(2);
    await page.route(/\/clusters\/retard\/remedies\?issue=[^&]*$/, async (r) => {
      const res = await r.fetch();
      const body = await res.json();
      await r.fulfill({ response: res, json: { ...body, procedures: [{ label: long, url: 'https://wiki.example.local/' + long }] } });
    });
    await page.goto('/c/retard');
    const issue = page.getByTestId('issue-growing_lag');
    await expect(issue).toBeVisible({ timeout: 90_000 });
    await page.locator('li', { has: issue }).getByTestId('issue-ask').click();
    await expect(page.getByTestId('remedy-procedure').first()).toBeVisible();
    const panel = page.getByTestId('side-panel');
    const fits = await panel.evaluate((el) => ({ scroll: el.scrollWidth, client: el.clientWidth }));
    expect(fits.scroll).toBeLessThanOrEqual(fits.client);
    const box = await page.getByTestId('remedy-box').boundingBox();
    const column = await panel.boundingBox();
    expect(box && column && box.x + box.width <= column.x + column.width).toBe(true);
    expect(column?.width).toBeLessThanOrEqual(321);
  });

  test('the box of a problem with its entries and its gestures stays inside the column', async ({ page }) => {
    await page.goto('/c/retard');
    const issue = page.getByTestId('issue-growing_lag');
    await expect(issue).toBeVisible({ timeout: 90_000 });
    await page.locator('li', { has: issue }).getByTestId('issue-ask').click();
    await expect(page.getByTestId('remedy-entry').first()).toBeVisible();
    const list = await page.getByTestId('remedy-box').evaluate((el) => {
      const column = el.closest('[data-testid="side-panel"]') as HTMLElement;
      return { scroll: column.scrollWidth, client: column.clientWidth, box: el.scrollWidth, boxClient: el.clientWidth };
    });
    expect(list.scroll).toBeLessThanOrEqual(list.client);
    expect(list.box).toBeLessThanOrEqual(list.boxClient);
  });
});

// v34 P1 a9: the layers of the map, as data (pure functions, no browser).
test.describe('the layers of the map', () => {
  const MiB = 1 << 20;
  const b = (id: number, over: Partial<LayerBroker> = {}): LayerBroker => ({ id, online: true, leaders: 10, disk: 0.3, read: 10 * MiB, ...over });
  const fleet = [b(1, { read: 20 * MiB, leaders: 12, disk: 0.5 }), b(2, { read: 40 * MiB, leaders: 6, disk: 0.2 }), b(3, { online: false, read: 99 * MiB, leaders: 99, disk: 0.9 })];

  test('flow: the read of each broker, the scale is the highest, the broker that reads most is marked, a broker that is out has no value', () => {
    const l = layerOf('flow', fleet, { agents: true });
    expect([l.label, l.unit, l.approx, l.off]).toEqual(['phys.layer.flow', 'bytes_per_s', false, undefined]);
    expect([l.values.get(1), l.values.get(2), l.values.get(3)]).toEqual([20 * MiB, 40 * MiB, null]);
    expect([l.scale, l.top, fill(l, 1), fill(l, 2), fill(l, 3)]).toEqual([40 * MiB, 2, 0.5, 1, 0]);
  });
  test('flow is approximate as soon as one figure that counts is an estimate', () => {
    expect(layerOf('flow', [b(1, { readEstimated: true }), b(2)], { agents: false }).approx).toBe(true);
    expect(layerOf('flow', [b(1, { online: false, readEstimated: true }), b(2)], { agents: false }).approx).toBe(false);
  });
  test('disk is a share on the whole width, leaders a count on the highest', () => {
    const d = layerOf('disk', fleet, { agents: false });
    expect([d.scale, d.top, d.values.get(3)]).toEqual([1, 1, null]);
    expect(fill(d, 1)).toBe(0.5);
    const l = layerOf('leaders', fleet, { agents: false });
    expect([l.scale, l.top, fill(l, 2)]).toEqual([12, 1, 0.5]);
  });
  test('nothing above zero: no broker is marked and the scale is 1, not 0', () => {
    const l = layerOf('leaders', [b(1, { leaders: 0 }), b(2, { leaders: 0 })], { agents: false });
    expect([l.top, l.scale, fill(l, 1), l.off]).toEqual([null, 1, 0, undefined]);
  });
  test('replication is always approximate; without the server saying it, it has no figure and says why', () => {
    expect(layerOf('replication', [b(1, { replicated: 5 * MiB }), b(2, { replicated: 2 * MiB })], { agents: false }).approx).toBe(true);
    const l = layerOf('replication', fleet, { agents: true });
    expect([l.off, l.offReason, l.top, [...l.values.values()]]).toEqual(['no_data', 'phys.layer.off.no_data', null, [null, null, null]]);
  });
  test('requests need agents: greyed with its reason without them, drawn with them', () => {
    const without = layerOf('requests', [b(1, { requests: 3 })], { agents: false });
    expect([without.off, without.offReason, without.values.get(1)]).toEqual(['agents', 'phys.layer.off.agents', null]);
    const withAgents = layerOf('requests', [b(1, { requests: 3 }), b(2, { requests: 1.5 })], { agents: true });
    expect([withAgents.off, withAgents.scale, withAgents.top, fill(withAgents, 2)]).toEqual([undefined, 3, 1, 0.5]);
    expect(layerOf('requests', [b(1)], { agents: true }).off).toBe('no_data');
  });
  test('the layers come in the order of the bar; an address names one, anything else is the default', () => {
    expect(layersOf(fleet, { agents: false }).map((l) => l.id)).toEqual(['flow', 'disk', 'leaders', 'replication', 'requests']);
    expect([layerIdOf('disk'), layerIdOf('nothing'), layerIdOf(null)]).toEqual(['disk', DEFAULT_LAYER, DEFAULT_LAYER]);
  });
  test('a layer is a datum: another screen hands its own to the map, whole', () => {
    const own = { id: 'moves', label: 'phys.layer.moves', unit: 'count' as const, approx: false, values: new Map([[1, 4], [2, null]]), scale: 4, top: 1 };
    expect(fill(own, 1)).toBe(1);
    expect(fill(own, 2)).toBe(0);
    expect(fill(own, 9)).toBe(0);
  });
});

// v34 P1 a11: the mini-curve of the blades on screen, outside the browser (pure functions): one read for all of them, a blade without series has no curve.
test.describe('the mini-curve of the blades', () => {
  test('the visible blades go out in one read, each key once and in order', () => {
    expect(curveReads([3, 1, 2, 1])).toEqual([[curveKey(1), curveKey(2), curveKey(3)]]);
    expect(curveReads([])).toEqual([]);
  });
  test('beyond the keys of one read, the reads are cut and no key is lost', () => {
    const ids = Array.from({ length: CURVE_KEYS + 5 }, (_, i) => i + 1);
    const reads = curveReads(ids);
    expect(reads.map((r) => r.length)).toEqual([CURVE_KEYS, 5]);
    expect(reads.flat()).toHaveLength(ids.length);
  });
  test('the answer is put back by broker: an absent series or one with no measure gives no curve, without error', () => {
    const out = curvesByBroker([1, 2, 3], [
      { key: curveKey(1), cells: [1, null, 3] },
      { key: curveKey(2), cells: [null, null] },
    ]);
    expect(out.get(1)).toEqual([1, null, 3]);
    expect(out.get(2)).toBeNull();
    expect(out.get(3)).toBeNull();
  });
  test('only the blades not yet answered are asked again', () => {
    expect(missing([1, 2, 3], new Set([2]))).toEqual([1, 3]);
  });
});

// v34 P1 a12: the layer of the map, in the browser: the choice goes to the address, the tiles carry the mark of the layer, a layer that is off says why.
test('the map layer: a block sets `layer` in the address, the tiles carry its mark, a layer that is off keeps its reason', async ({ page }) => {
  await login(page);
  await page.goto('/c/demo');
  await expect(page.getByTestId('map-layers')).toBeVisible();
  await page.getByTestId('map-layer-disk').click();
  await expect(page).toHaveURL(/layer=disk/);
  await expect(page.locator('[data-testid^="tile-layer-"][data-layer="disk"]').first()).toBeVisible();
  await expect(page.getByTestId('map-legend-layer')).toContainText(/disque|disk/i);
  // A layer that cannot be drawn stays proposed, switched off, its reason in the name of the block.
  const requests = page.getByTestId('map-layer-requests');
  await expect(requests).toBeVisible();
  if (await requests.isDisabled()) await expect(requests).toHaveAttribute('aria-label', /agents/i);
});

// v34 P1 a17: the columns of S-4, pure (no browser): racks and brokers, the replication ribbons, the one scale, the unmeasured and the empty.
const fnode = (id: string, kind: FlowNode['kind'], name: string, rate = 0, extra: Partial<FlowNode> = {}): FlowNode => ({ id, kind, name, count: 1, rate, pairs: 0, trouble: 0, readers: 0, ...extra });
const flink = (source: string, target: string, kind: FlowLink['kind'], rate: number, extra: Partial<FlowLink> = {}): FlowLink => ({ source, target, kind, rate, lag: 0, state: '', pairs: 0, trouble: 0, ...extra });
const physical = (brokers: FlowNode[], links: FlowLink[]): Flow =>
  ({ level: 'topics', view: 'physical', producers: [fnode('p:t:orders', 'producers', 'orders', 100)], scope: null, topics: [fnode('t:orders', 'topic', 'orders', 100)], brokers, members: null, groups: [fnode('g:billing', 'group', 'billing', 80)], links }) as unknown as Flow;
const racks3 = [fnode('r:a', 'rack', 'a', 40), fnode('r:b', 'rack', 'b', 30), fnode('r:c', 'rack', 'c', 30)];
const withRacks = (extra: FlowLink[]) =>
  physical(racks3, [
    flink('p:t:orders', 't:orders', 'produced', 100),
    flink('t:orders', 'r:a', 'leader', 40),
    flink('t:orders', 'r:b', 'leader', 30),
    flink('t:orders', 'r:c', 'leader', 30),
    flink('r:a', 'g:billing', 'read', 80),
    ...extra,
  ]);
const mapBrokers = [{ id: 1, rack: 'a' }, { id: 2, rack: 'b' }, { id: 3, rack: 'c' }, { id: 4, rack: 'a' }];

test.describe('S-4 columns (pure)', () => {
  test('three racks: producers, racks with their brokers, readers, one scale for the three columns', () => {
    const cols = rackFlowColumns(withRacks([flink('r:a', 'r:b', 'replica', 50, { replica: { partitions: 6 } }), flink('r:b', 'r:c', 'replica', 20, { replica: { partitions: 2 } })]), mapBrokers)!;
    expect(cols.zoomed).toBe(false);
    expect(cols.middle.map((n) => n.id)).toEqual(['r:a', 'r:b', 'r:c']);
    expect(cols.middle[0].brokers).toEqual([1, 4]);
    expect(cols.producers).toHaveLength(1);
    expect(cols.readers.map((n) => n.id)).toEqual(['g:billing']);
    expect(cols.scale).toBe(80);
    const by = (s: string, t: string) => cols.links.find((l) => l.source === s && l.target === t)!;
    expect(by('p:t:orders', 'r:a').rate).toBe(40);
    expect(by('p:t:orders', 'r:a').kind).toBe('produced');
    expect(by('r:a', 'g:billing').weight).toBe(1);
    expect(by('r:a', 'r:b').weight).toBeCloseTo(50 / 80);
    expect(by('r:a', 'r:b').approx).toBe(true);
    expect(cols.links.every((l) => l.weight >= 0 && l.weight <= 1)).toBe(true);
  });
  test('a broker without a rack goes last, in a group of its own', () => {
    const flow = physical([fnode('r:a', 'rack', 'a', 10), fnode('r:', 'rack', '', 5)], [flink('t:orders', 'r:a', 'leader', 10), flink('t:orders', 'r:', 'leader', 5), flink('p:t:orders', 't:orders', 'produced', 15), flink('r:a', 'r:', 'replica', 5, { replica: { partitions: 1 } })]);
    const cols = rackFlowColumns(flow, [{ id: 1, rack: 'a' }, { id: 2 }])!;
    expect(cols.middle.map((n) => n.id)).toEqual(['r:a', 'r:']);
    expect(cols.racks.map((r) => r.name)).toEqual(['a', '']);
    expect(cols.middle[1].brokers).toEqual([2]);
  });
  test('zoomed: brokers by rack then by id, broker to broker ribbons, an out-of-ISR link keeps its count', () => {
    const flow = physical([fnode('b:4', 'broker', '4', 10), fnode('b:2', 'broker', '2', 10), fnode('b:1', 'broker', '1', 20)], [
      flink('p:t:orders', 't:orders', 'produced', 40),
      flink('t:orders', 'b:1', 'leader', 20),
      flink('t:orders', 'b:2', 'leader', 10),
      flink('t:orders', 'b:4', 'leader', 10),
      flink('b:1', 'b:2', 'replica', 10, { replica: { partitions: 3, out_of_sync: 1 } }),
    ]);
    const cols = rackFlowColumns(flow, mapBrokers)!;
    expect(cols.zoomed).toBe(true);
    expect(cols.middle.map((n) => n.broker)).toEqual([1, 4, 2]);
    expect(cols.racks.map((r) => r.ids.length)).toEqual([2, 1]);
    const rep = cols.links.find((l) => l.kind === 'replica')!;
    expect(rep.outOfSync).toBe(1);
    expect(rep.partitions).toBe(3);
  });
  test('a ribbon without a known rate stays drawn, unmeasured, at no rate and no weight', () => {
    const cols = rackFlowColumns(withRacks([flink('r:a', 'r:c', 'replica', 0, { replica: { partitions: 4, unmeasured: 4 } })]), mapBrokers)!;
    const l = cols.links.find((x) => x.kind === 'replica')!;
    expect(l.unmeasured).toBe(true);
    expect(l.rate).toBe(0);
    expect(l.weight).toBe(0);
    expect(l.stopped).toBe(false);
    expect(cols.hasUnmeasured).toBe(true);
  });
  test('nothing to draw: no link, no broker, or a logical answer gives null', () => {
    expect(rackFlowColumns(physical(racks3, []), mapBrokers)).toBeNull();
    expect(rackFlowColumns(physical([], [flink('a', 'b', 'read', 1)]), mapBrokers)).toBeNull();
    expect(rackFlowColumns({ ...withRacks([]), view: 'logical' } as Flow, mapBrokers)).toBeNull();
    expect(rackFlowColumns(null)).toBeNull();
  });
});

// v34 P1 a19: the view « Flux » of the home (`map=flow`), on the demo cluster which has traffic and racks.
test.describe('the view Flux of the home', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  test('it draws the producers, the racks and the readers; a click on a broker opens its card; the date and the window stay', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo?map=flow&at=${after(s)}&win=6h`);
    await expect(page.getByTestId('flow-view')).toBeVisible();
    await expect(page.getByTestId('rack-flow')).toBeVisible();
    await expect(page.locator('[data-testid="rack-flow-node"].producers').first()).toBeVisible();
    await expect(page.locator('[data-testid="rack-flow-node"].rack').first()).toBeVisible();
    await expect(page.locator('[data-testid="rack-flow-node"].reader').first()).toBeVisible();
    await page.getByTestId('rack-flow-broker').first().click();
    await expect(page.getByTestId('broker-sheet')).toBeVisible();
    await expect(page).toHaveURL(/[?&]b=\d+/);
    await expect(page).toHaveURL(new RegExp(`at=${after(s)}`));
    await expect(page).toHaveURL(/win=6h/);
    await expect(page).toHaveURL(/map=flow/);
  });
});

// v34 P1 a21: the view « Tableau » of the home (rule 12): one row per broker, a bar or a curve beside each figure, a sort that the address keeps.
test.describe('the view Tableau of the home', () => {
  test.beforeEach(async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await login(page);
  });
  const brokerIds = async (page: import('@playwright/test').Page, cluster: string): Promise<number[]> => {
    const r = await page.request.get(`/api/v1/clusters/${cluster}/brokers`);
    expect(r.ok()).toBe(true);
    return (((await r.json()) as { brokers?: { id: number }[] | null }).brokers ?? []).map((b) => b.id).sort((a, b) => a - b);
  };
  const rowIds = (page: import('@playwright/test').Page) => page.locator('[data-testid^="brokers-row-"]').evaluateAll((els) => els.map((el) => Number(el.getAttribute('data-broker'))));

  test('it is the last view, draws one row per broker of the cluster, and a figure always has its bar or its curve beside it', async ({ page }) => {
    await page.goto('/c/demo?map=table');
    await expect(page.getByTestId('brokers-table')).toBeVisible();
    await expectMapView(page, 'table');
    const views = await page.getByTestId('map-view').locator('button').evaluateAll((els) => els.map((el) => el.getAttribute('data-testid')));
    expect(views[views.length - 1]).toBe('map-view-table');
    const ids = await brokerIds(page, 'demo');
    expect(ids.length).toBeGreaterThan(0);
    expect([...(await rowIds(page))].sort((a, b) => a - b)).toEqual(ids);
    // Every value cell holds a bar track beside its figure.
    const bare = await page.locator('[data-testid^="brokers-row-"]').evaluateAll((rows) => rows.filter((r) => r.querySelectorAll('.meter .track').length !== 4).length);
    expect(bare).toBe(0);
  });

  test('a click on a heading sorts on it and the address keeps it; a second click reverses it', async ({ page }) => {
    await page.goto('/c/demo?map=table');
    await expect(page.getByTestId('brokers-table')).toBeVisible();
    const asc = await rowIds(page);
    expect(asc).toEqual([...asc].sort((a, b) => a - b));
    await page.getByTestId('brokers-sort-id').click();
    await expect(page).toHaveURL(/dir=desc/);
    expect(await rowIds(page)).toEqual([...asc].reverse());
    await page.getByTestId('brokers-sort-rack').click();
    await expect(page).toHaveURL(/sort=rack/);
    await expect(page).not.toHaveURL(/dir=desc/);
    await page.reload();
    await expect(page.getByTestId('brokers-sort-rack')).toContainText('▲');
  });

  test('a click on a row opens the card of the broker, `b` in the address, the table stays', async ({ page }) => {
    await page.goto('/c/demo?map=table');
    const first = (await rowIds(page))[0];
    await page.getByTestId(`brokers-row-${first}`).click();
    await expect(page.getByTestId('broker-sheet')).toBeVisible();
    await expect(page).toHaveURL(new RegExp(`[?&]b=${first}(&|$)`));
    await expect(page).toHaveURL(/map=table/);
    await expect(page.getByTestId('brokers-table')).toBeVisible();
  });

  for (const cluster of ['demo', 'banc', 'suite']) {
    test(`${cluster}: the table does not overflow the page at 1280 px, whatever the racks and the names`, async ({ page }) => {
      await page.goto(`/c/${cluster}?map=table`);
      await expect(page.getByTestId('brokers-table')).toBeVisible();
      const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      expect(over).toBeLessThanOrEqual(0);
    });
  }
});

// v34 P1 a23: the awkward states of the home render cleanly. Where no cluster of the suite has the case, the real answer of `/map` is
// rewritten on its way (only the field that matters changes: the name of a machine, the number of brokers).
type MapBroker = { id: number; [k: string]: unknown };
type MapAnswer = { racks: { name: string; machines: { name: string; brokers: MapBroker[] }[] }[] };

test.describe('the awkward states of the home', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });
  const overflow = (page: import('@playwright/test').Page) => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);

  test('a silent source: the tile is hatched and dashed, and says it in words (its tip, the line under the map)', async ({ page }) => {
    await page.goto('/c/mute');
    const t7 = tile(page, 7);
    await expect(t7).toHaveAttribute('data-stale', 'true');
    await expect(t7).toHaveCSS('border-top-style', 'dashed');
    expect(await t7.evaluate((el) => getComputedStyle(el).backgroundImage)).toContain('repeating-linear-gradient');
    await expect(t7).toContainText('périmé depuis');
    await t7.locator('a.body').hover();
    await expect(page.locator('#tip-bubble')).toContainText('Périmé depuis');
    await expect(page.getByTestId('map-mute')).toContainText('muet');
  });

  test('a lost broker says so on its tile and the map does not move sideways', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo?at=${during(s)}`);
    await expect(tile(page, 5)).toHaveAttribute('data-lost', 'true');
    await expect(tile(page, 5)).toContainText('hors ligne');
    await expect(tile(page, 5)).toHaveClass(/hatch-lost/);
    // The lost tile keeps the width of the others (its height is its own: it says « hors ligne » and draws no curve).
    const [lost, live] = await Promise.all([tile(page, 5), tile(page, 1)].map((l) => l.evaluate((e) => e.getBoundingClientRect().width)));
    expect(Math.abs(lost - live)).toBeLessThanOrEqual(2);
    expect(await overflow(page)).toBeLessThanOrEqual(0);
  });

  // v34 L1a rest: the tabs of a host do not wait for the map; the answer of `/map` is held, the tabs are read, then it is released.
  test('the tabs of a host are there before the map has its data', async ({ page }) => {
    let release!: () => void;
    const held = new Promise<void>((r) => (release = r));
    await page.route('**/api/v1/clusters/agents/map*', async (route) => {
      await held;
      await route.continue();
    });
    await page.goto('/c/agents/m/kafka-b');
    await expect(page.getByTestId('object-tabs')).toBeVisible();
    release();
    await expect(page.getByTestId('object-tabs')).toBeVisible();
  });

  test('a machine named with 60 characters is cut, whole in its tip, and the page does not overflow', async ({ page }) => {
    const long = `machine-${'a'.repeat(52)}`;
    expect(long).toHaveLength(60);
    await page.route('**/api/v1/clusters/atelier/map*', async (route) => {
      const r = await route.fetch();
      const body = (await r.json()) as MapAnswer;
      body.racks[0].machines[0].name = long;
      await route.fulfill({ response: r, json: body });
    });
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto('/c/atelier');
    const link = page.getByTestId(`map-machine-${long}`).locator('a.name');
    await expect(link).toBeVisible();
    expect(await link.evaluate((e) => e.scrollWidth > e.clientWidth || e.querySelector('.nm')!.scrollWidth > e.querySelector('.nm')!.clientWidth)).toBe(true);
    expect(await overflow(page)).toBeLessThanOrEqual(0);
    await link.hover();
    await expect(page.locator('#tip-bubble')).toContainText(long);
  });

  test('48 brokers (between the detailed map and the dense one): no horizontal bar at 1280 px', async ({ page }) => {
    // The real map of `large` (36 brokers) is completed with copies of its machines, new ids and names, up to 48.
    await page.route('**/api/v1/clusters/large/map*', async (route) => {
      const r = await route.fetch();
      const body = (await r.json()) as MapAnswer;
      const rack = body.racks[0];
      let n = body.racks.reduce((k, d) => k + d.machines.reduce((j, m) => j + m.brokers.length, 0), 0);
      for (let i = 0; n < 48; i++) {
        const src = rack.machines[i % rack.machines.length];
        const room = 48 - n;
        const brokers = src.brokers.slice(0, room).map((b, j) => ({ ...b, id: 1000 + i * 10 + j }));
        rack.machines.push({ ...src, name: `${src.name}-x${i}`, brokers });
        n += brokers.length;
      }
      await route.fulfill({ response: r, json: body });
    });
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto('/c/large');
    await expect(page.getByTestId('cluster-map')).toBeVisible();
    await expect(page.locator('[data-testid^="map-broker-"]')).toHaveCount(48);
    expect(await overflow(page)).toBeLessThanOrEqual(0);
  });

  test('a past date: the gestures of writing are closed, and the bar says it', async ({ page }) => {
    await page.goto(`/c/atelier?at=${Date.now() - 60_000}`);
    await expect(page.getByTestId('actions-past')).toContainText('Les actions se font au présent');
    for (const id of ['cluster-rebalance-action', 'cluster-leaders-action']) await expect(page.getByTestId(id)).toHaveCount(0);
  });
});

// v34 P1 a28: the criteria of the plan of lot P in the browser (rules 20 and 21: the list of the problems is never pushed under the fold; first screen, commands, bar, trends).
test.describe('the criteria of the home in the browser', () => {
  test.beforeEach(async ({ page }) => {
    test.setTimeout(120_000);
    await page.setViewportSize({ width: 1440, height: 900 });
    await login(page);
  });
  type P = import('@playwright/test').Page;
  // The verdict and the first line of the list (a problem, or the « all good » list) end above the bottom of the window, read by their box.
  async function expectIssuesInView(page: P, why: string) {
    const panel = page.getByTestId('issues-panel');
    await expect(panel).toBeVisible();
    const verdict = await page.getByTestId('verdict').boundingBox();
    const line = page.locator('[data-testid="issues-panel"] button.issue, [data-testid="all-good"]').first();
    await expect(line).toBeVisible();
    const first = await line.boundingBox();
    const height = page.viewportSize()?.height ?? 900;
    expect(verdict && verdict.y + verdict.height, `${why}: bottom of the verdict`).toBeLessThanOrEqual(height);
    expect(first && first.y + first.height, `${why}: bottom of the first line`).toBeLessThanOrEqual(height);
  }

  // `demo` at the moment its machine kafka-b is lost: a problem (`machine_lost`) that the history keeps, with no replay to wait for.
  test('the list of the problems is in the first screen: on arrival, after a click on a blade, and on a zoom of the rack', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo?at=${during(s)}`);
    await expect(issue(page, 'machine_lost')).toBeVisible();
    await expectIssuesInView(page, 'arrival');
    await tile(page, 1).click();
    await expect(page).toHaveURL(/[?&]b=1(&|$)/);
    await expectIssuesInView(page, 'a blade open in the column');
    await page.goto(`/c/demo/rack/dc-a?at=${during(s)}`);
    await expect(page.getByTestId('cluster-map')).toBeVisible();
    await expectIssuesInView(page, 'zoom of a rack');
  });

  test('the list of the problems is in the first screen during a simulation', async ({ page }) => {
    await page.goto('/c/demo');
    await page.getByTestId('sim-machine-kafka-a').click();
    await expect(page.getByTestId('sim-panel')).toContainText('hot-events');
    await expectIssuesInView(page, 'simulation of a machine');
  });

  test('the first screen of 1440 x 900 holds the whole map, with no horizontal scrollbar', async ({ page }) => {
    await page.goto('/c/demo');
    await expect(page.getByTestId('cluster-map')).toBeVisible();
    const bottom = await page.locator('[data-testid^="map-rack-"]').evaluateAll((els) => Math.max(...els.map((e) => e.getBoundingClientRect().bottom)));
    expect(bottom, 'bottom of the last rack').toBeLessThanOrEqual(900);
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0);
  });

  // The commands of the work zone outside the frame (criterion of the frame: « 35 commandes au plus hors charpente »), as in topic-v34.spec.ts:
  // the rows of the tables, the menu band and the side panel are left out, and so are the blades, which the map repeats for each broker
  // (`map-broker-*`, with the buttons and links they carry). The first screen only.
  for (const [name, url] of [['the map', '/c/demo'], ['the table', '/c/demo?map=table']]) {
    test(`${name}: 35 commands at most in the first screen, the blades and the rows aside`, async ({ page }) => {
      await page.goto(url);
      await expect(page.getByTestId('action-bar')).toBeVisible();
      await expect(page.getByTestId(url.includes('table') ? 'brokers-table' : 'cluster-map')).toBeVisible();
      const n = await page
        .getByTestId('screen')
        .locator('button:visible, a:visible, input:visible, select:visible')
        .evaluateAll((els) => els.filter((e) => !e.closest('tbody, [data-testid^="map-broker-"], [data-testid^="topic-broker-"], [data-testid="menu-band"], [data-testid="side-panel"]') && e.getBoundingClientRect().top < 900).length);
      expect(n, 'visible commands').toBeGreaterThan(0);
      expect(n, 'visible commands').toBeLessThanOrEqual(35);
    });
  }

  test('1280 px: the bar of actions is on one line', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto('/c/atelier');
    await expect(page.getByTestId('cluster-rebalance-action')).toBeVisible();
    const spread = await page.getByTestId('action-bar').evaluate((b) => {
      const c = [...b.children].filter((x) => x.getClientRects().length).map((x) => { const r = x.getBoundingClientRect(); return r.top + r.height / 2; });
      return c.length ? Math.max(...c) - Math.min(...c) : 0;
    });
    expect(spread, 'vertical spread of the children of the bar').toBeLessThanOrEqual(4);
    // One line: the bar is lower than two lines of actions, gap between them included (since v34 the actions are 24 px high and the bar
    // fills the row of the header, 48 px: two lines would measure two actions and the gap).
    const bar = await page.getByTestId('action-bar').boundingBox();
    const action = await page.getByTestId('cluster-rebalance-action').boundingBox();
    const gap = await page.getByTestId('action-bar').evaluate((b) => parseFloat(getComputedStyle(b).rowGap) || 0);
    expect(bar && action && bar.height, 'the bar is lower than two lines of actions').toBeLessThan((action?.height ?? 0) * 2 + gap);
  });

  // The counts of objects (brokers, topics, groups) vary by nature but are no series: they carry no mark of trend by construction, and none is asked.
  // The three quantities that flow or fill up carry a micro-curve (`-serie`) or an arrow (`.tendance`).
  // What is read has its curve only where the estimate is written (none where the consumers may read from a replica of their rack, none
  // on `demo`): it is not asked here.
  test('the quantities of the band carry a trend mark: produced, storage', async ({ page }) => {
    await page.goto('/c/demo');
    await expect(page.getByTestId('summary-band')).toBeVisible();
    for (const id of ['summary-produced', 'summary-storage']) {
      await expect(page.getByTestId(id).locator('[data-testid$="-serie"], .tendance'), id).not.toHaveCount(0);
    }
  });
});

test.describe('the micro-curves of the band (pure)', () => {
  test('the series of the cluster is the sum of its brokers by column; a column without measure stays null', () => {
    const s = sumSeries([[1, null, 3, null], [2, null, null, 4], null], 100, 900);
    expect(s).toEqual({ cells: [3, null, 3, 4], from: 100, step: 900 });
  });
  test('fewer than two points: no series', () => {
    expect(sumSeries([[null, 5, null]], 0, 60)).toBeUndefined();
    expect(sumSeries([], 0, 60)).toBeUndefined();
    expect(sumSeries([null, [null, null]], 0, 60)).toBeUndefined();
  });
  test('the keys of the series of a broker', () => {
    expect(bandSource('produced', 3)).toEqual({ kind: 'broker_est', key: '3|messages_in' });
    expect(bandSource('read', 3)).toEqual({ kind: 'broker_est', key: '3|bytes_out' });
    expect(bandSource('storage', 3)).toEqual({ kind: 'broker_disk', key: '3' });
  });
});
