import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { openMenu } from './frame-helpers';
import { open, panel, zoomOn } from './flow-panel';
import { openFilters, crossingUrl } from './conso-helpers';

// The flow, small gaps filled (lot H0 of v30): the filter « En difficulté », the ways out of a group and of a topic, the curve of what is
// produced against what is read, the gaps upstream, the comparison of two dates. Each block reads the names it needs in the answer of the
// API (the clusters of the suite change), never in the text of this file.
const node = (page: Page, id: string) => page.getByTestId(`flow-node-${id}`);
const api = async (page: Page, path: string) => (await page.request.get(`/api/v1/clusters/${path}`)).json();

test.beforeEach(async ({ page }) => {
  await login(page);
});

test.describe('difficulté', () => {
  test('the filter keeps the readers in trouble, their topics and their producers, and the address carries it through the zooms', async ({ page }) => {
    const all = await api(page, 'banc/flow?level=topics');
    const bad = await api(page, 'banc/flow?level=topics&trouble=1');
    const names = (f: { groups: { name: string }[] | null }) => (f.groups ?? []).map((g) => g.name).sort();
    const count = (all.groups as { trouble: number }[]).reduce((n, g) => n + g.trouble, 0);
    expect(count).toBeGreaterThan(0);
    expect(names(bad).length).toBeGreaterThan(0);
    expect(names(bad).length).toBeLessThan(names(all).length);

    await page.goto('/c/banc/flow?level=topics');
    await openFilters(page);
    const blocks = page.getByTestId('flow-filter-trouble');
    await expect(blocks).toContainText(String(count));
    await expect(blocks).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByTestId('flow-filter-hidden')).toHaveCount(0);

    await blocks.click();
    await expect(page).toHaveURL(/trouble=1/);
    await expect(blocks).toHaveAttribute('aria-pressed', 'true');
    // What stays is what the server kept: the same groups, and the same count in the block.
    await expect(page.locator('[data-testid^="flow-node-g:"]')).toHaveCount(names(bad).length);
    for (const n of names(bad)) await expect(node(page, `g:${n}`)).toBeVisible();
    await expect(blocks).toContainText(String(count));
    await page.getByTestId('filter-drawer-close').click();
    await expect(page.getByTestId('flow-summary')).toContainText(`${bad.topics_total} topic`);
    // The topics nobody reads are not told apart, and the filter says what it hides.
    await expect(page.getByTestId('flow-noreader')).toHaveCount(0);
    await expect(page.getByTestId('flow-filter-hidden')).toBeVisible();

    // A zoom keeps the filter, and so does a reload.
    const first = names(bad)[0];
    await zoomOn(page, node(page, `g:${first}`));
    await expect(page).toHaveURL(new RegExp(`group=${encodeURIComponent(first).replace(/\./g, '\\.')}`));
    await expect(page).toHaveURL(/trouble=1/);
    await page.reload();
    await openFilters(page);
    await expect(page.getByTestId('flow-filter-trouble')).toHaveAttribute('aria-pressed', 'true');

    // « Tout afficher » gives everything back.
    await page.getByTestId('flow-filter-hidden-all').click();
    await expect(page).not.toHaveURL(/trouble=/);
  });

  test('a scope where nothing is in trouble says so, with the hour it was looked at, and gives everything back', async ({ page }) => {
    // The answer of the server with nothing left in it: what a calm cluster gives with the filter on.
    await page.route(/\/api\/v1\/clusters\/banc\/flow\?.*trouble=1/, async (route) => {
      const real = await (await route.fetch({ url: route.request().url().replace(/trouble=1&?/, '') })).json();
      await route.fulfill({ json: { ...real, producers: [], scope: [], topics: [], brokers: [], members: [], groups: [], links: [], topics_total: 0, groups_total: 0 } });
    });
    await page.goto('/c/banc/flow?level=topics&trouble=1');
    const none = page.getByTestId('flow-filter-none');
    await expect(none).toContainText('Aucun flux ne correspond à ces filtres');
    await expect(none).toContainText(/\d{2}:\d{2}/);
    await expect(page.getByTestId('flow-summary')).toContainText('0 topic');
    await openFilters(page);
    await expect(page.getByTestId('flow-filter-trouble')).toContainText('0');
    await page.getByTestId('filter-drawer-close').click();
    await page.getByTestId('flow-filter-none-all').click();
    await expect(page).not.toHaveURL(/trouble=/);
    await expect(page.locator('[data-testid^="flow-node-g:"]').first()).toBeVisible();
    void [open, panel];
  });

  test('the viewbar keeps its single line with the new header', async ({ page }) => {
    await page.setViewportSize({ width: 1280, height: 900 });
    await page.goto('/c/banc/flow?level=topics&trouble=1');
    const bar = page.getByTestId('viewbar');
    await expect(bar).toBeVisible();
    // No item starts under another: the bar is on one line.
    const stacked = await bar.locator(':scope > *').evaluateAll((els) => {
      const rects = els.map((e) => e.getBoundingClientRect()).filter((r) => r.width > 1 && r.height > 1);
      return rects.some((a) => rects.some((b) => b !== a && b.top >= a.bottom - 1));
    });
    expect(stacked).toBe(false);
  });
});

test.describe('sorties', () => {
  // A group of banc that reads, and the topic it is most behind on, as the server says it.
  const aGroup = async (page: Page) => {
    const flow = await api(page, 'banc/flow?level=topics');
    const g = (flow.groups as { name: string; worst_topic?: string }[]).find((n) => n.worst_topic);
    expect(g, 'a group with a worst topic on banc').toBeTruthy();
    return g!;
  };

  test('the panel of a group leads to its topics, its position on the worst topic and the messages at that position, the flow itself reading nothing', async ({ page }) => {
    const g = await aGroup(page);
    const reads: string[] = [];
    page.on('request', (r) => {
      if (/\/topics\/[^/]+\/messages(\?|$)/.test(new URL(r.url()).pathname + new URL(r.url()).search) && !r.url().includes('/estimate')) reads.push(r.url());
    });
    await page.goto('/c/banc/flow?level=topics');
    await open(page, node(page, `g:${g.name}`));
    // The way out that existed stays the first.
    await expect(panel(page).locator('[data-menu="open"] a').first()).toHaveAttribute('data-testid', 'flow-panel-exit-groups');
    const href = (key: string) => page.getByTestId(`flow-panel-exit-${key}`).getAttribute('href');
    expect(await href('group-topics')).toMatch(new RegExp(`/c/banc/g/${encodeURIComponent(g.name)}\\?.*view=topics`));
    expect(await href('position')).toContain(crossingUrl('banc', g.name, g.worst_topic!));
    await expect(page.getByTestId('flow-panel-exit-position')).toContainText(g.worst_topic!);
    const messages = await href('group-messages');
    expect(messages).toContain('/c/banc/messages');
    expect(messages).toContain(`topic=${encodeURIComponent(g.worst_topic!)}`);
    expect(messages).toContain(`group=${encodeURIComponent(g.name)}`);

    await openMenu(page.getByTestId('flow-panel'));
    await page.getByTestId('flow-panel-exit-position').click();
    await expect(page).toHaveURL(new RegExp(`/g/${encodeURIComponent(g.name)}/t/`));
    await page.goBack();
    await open(page, node(page, `g:${g.name}`));
    // The flow, its panel and its ways out read no message: only the screen of the messages does, on arriving (it goes to where the group
    // stopped, as it does from any link with a group).
    await page.waitForTimeout(500);
    expect(reads).toEqual([]);
    await openMenu(page.getByTestId('flow-panel'));
    await page.getByTestId('flow-panel-exit-group-messages').click();
    await expect(page).toHaveURL(/\/c\/banc\/messages\?/);
  });

  // The maquette says « rien n'est lu à l'ouverture ». Today the screen of the messages reads on arriving when a group is given (it goes
  // to where the group stopped). The change is made in TopicMessages.svelte, which lot C1b also changes: the coordinator makes it at the
  // integration and turns this test on.
  test('the screen of the messages, opened from the panel of a group, reads nothing on arriving, and « Lire » reads', async ({ page }) => {
    const g = await aGroup(page);
    const reads: string[] = [];
    page.on('request', (r) => {
      if (/\/topics\/[^/]+\/messages(\?|$)/.test(new URL(r.url()).pathname + new URL(r.url()).search) && !r.url().includes('/estimate')) reads.push(r.url());
    });
    await page.goto('/c/banc/flow?level=topics');
    await open(page, node(page, `g:${g.name}`));
    await openMenu(page.getByTestId('flow-panel'));
    await page.getByTestId('flow-panel-exit-group-messages').click();
    await expect(page).toHaveURL(/\/c\/banc\/messages\?/);
    // The jump to where the group stopped fills the form (the address says the message to read around) and reads nothing.
    await expect(page).toHaveURL(/around=/);
    await page.waitForTimeout(1000);
    expect(reads).toEqual([]);
    await expect(page).toHaveURL(/wait=1/);
    await page.getByTestId('messages-read').click();
    await expect.poll(() => reads.length).toBeGreaterThan(0);
    await expect(page).not.toHaveURL(/wait=1/);
  });

  test('a reader keeps the way out to the messages, greyed, with the role it needs', async ({ page }) => {
    await page.context().clearCookies();
    await login(page, 'lecteur');
    const flow = await api(page, 'banc/flow?level=topics');
    const g = (flow.groups as { name: string; worst_topic?: string }[]).find((n) => n.worst_topic)!;
    await page.goto('/c/banc/flow?level=topics');
    await open(page, node(page, `g:${g.name}`));
    const off = page.getByTestId('flow-panel-exit-group-messages');
    await expect(off).toHaveAttribute('aria-disabled', 'true');
    await expect(off).toContainText('rôle opérateur');
    await expect(off).not.toHaveAttribute('href', /.+/);
    await expect(page.getByTestId('flow-panel-exit-position')).toHaveAttribute('href', /\/t\//);
    void zoomOn;
  });
});

test.describe('panneau du topic', () => {
  type TopicNode = { id: string; name: string; last_write?: number; last_write_open?: boolean; never_written?: boolean; mean_size?: number };
  const topicsOf = async (page: Page, cluster: string) => ((await api(page, `${cluster}/flow?level=topics`)).topics ?? []) as TopicNode[];

  test('the panel of a topic says its last write and the mean size of a message, and leads to the schemas only where there is a registry', async ({ page }) => {
    test.setTimeout(240_000);
    for (const [cluster, registry] of [['atelier', true], ['banc', false]] as const) {
      // The last writes are dated from the series: a cluster that has just started has none for a minute or two.
      let t: TopicNode | undefined;
      await expect
        .poll(async () => (t = (await topicsOf(page, cluster)).find((n) => n.last_write !== undefined && n.mean_size !== undefined)), { timeout: 90_000, intervals: [3000] })
        .toBeTruthy();
      await page.goto(`/c/${cluster}/flow?level=topics`);
      await open(page, node(page, t!.id));
      const write = page.getByTestId('flow-panel-write');
      await expect(write).toContainText(t!.last_write_open ? /Dernière écriture avant le/ : /Dernière écriture (il y a|moins)/);
      await expect(write).toContainText('taille moyenne d’un message');
      // Never told to the second.
      await expect(write).not.toContainText(/\d+ s\b/);
      await expect(page.getByTestId('flow-panel-exit-schemas')).toHaveCount(registry ? 1 : 0);
      if (registry) {
        expect(await page.getByTestId('flow-panel-exit-schemas').getAttribute('href')).toContain(`/c/atelier/t/${encodeURIComponent(t!.name)}?tab=schemas`);
      }
      await expect(page.getByTestId('flow-panel-exit-messages')).toContainText('lecture attend');
    }
  });

  test('never written, older than the data, and a past date', async ({ page }) => {
    const nodes = await topicsOf(page, 'banc');
    const one = nodes[0];
    await page.route(/\/api\/v1\/clusters\/banc\/flow\?/, async (route) => {
      const res = await route.fetch();
      const flow = await res.json();
      flow.topics = (flow.topics ?? []).map((n: TopicNode, i: number) =>
        i === 0 ? { ...n, never_written: true, last_write: undefined, last_write_open: undefined } : i === 1 ? { ...n, last_write: Date.parse('2026-11-12T09:40:00Z'), last_write_open: true, mean_size: 310 } : n,
      );
      await route.fulfill({ response: res, json: flow });
    });
    await page.goto('/c/banc/flow?level=topics');
    await open(page, node(page, one.id));
    await expect(page.getByTestId('flow-panel-write')).toContainText('Jamais écrit');
    await page.getByTestId('flow-panel-close').click();
    await open(page, node(page, nodes[1].id));
    await expect(page.getByTestId('flow-panel-write')).toContainText(/Dernière écriture avant le .*début des données gardées · taille moyenne d’un message 310 B/);
  });

  test('at a past date the panel says that the last write is live only', async ({ page }) => {
    const nodes = await topicsOf(page, 'kafka4-replay');
    const at = Date.now() - 3600_000;
    await page.goto(`/c/kafka4-replay/flow?level=topics&at=${at}`);
    await node(page, nodes[0].id).locator('.name').first().click();
    await expect(page.getByTestId('flow-panel-write')).toContainText('en direct seulement');
  });
});

test.describe('produit et lu', () => {
  const series = (cols = 12) => {
    const to = Date.now();
    return `series=1&cols=${cols}&from=${to - 3600_000}&to=${to}`;
  };
  const readers = async (page: Page) => {
    const flow = await api(page, `kafka4-replay/flow?level=topics&${series()}`);
    const g = (flow.groups as { id: string; name: string }[]).find((n) => flow.read_series?.[n.id]?.cells?.some((c: number | null) => c !== null));
    return { flow, g };
  };

  test('a group draws what its topics produce against what it reads, the area between them coloured', async ({ page }) => {
    test.setTimeout(180_000);
    let found: Awaited<ReturnType<typeof readers>> | undefined;
    // The curves need a few readings after the start of the cluster.
    await expect.poll(async () => (found = await readers(page)).g, { timeout: 120_000, intervals: [3000] }).toBeTruthy();
    const { flow, g } = found!;
    expect(flow.intake_series?.[g!.id]?.cells?.length, 'the server gives the intake of the group').toBeGreaterThan(0);
    await page.goto('/c/kafka4-replay/flow?level=topics&win=1h');
    await open(page, node(page, g!.id));
    const spark = page.getByTestId('flow-panel-spark-read');
    await expect(spark).toHaveAttribute('data-pair', '');
    // The same size as the curves of the panel.
    expect((await spark.boundingBox())!.width).toBeGreaterThanOrEqual(199);
    expect((await spark.boundingBox())!.height).toBeGreaterThanOrEqual(39);
    await expect(page.getByTestId('flow-panel-curve-read')).toContainText('Produit et lu');
    await expect(page.getByTestId('flow-panel-pair-key')).toContainText('produit dans ses topics');
    await expect(page.getByTestId('flow-panel-pair-key')).toContainText('écart qui se creuse');
    // The curve of a topic stays what it was.
    await page.keyboard.press('Escape');
    const topic = (flow.topics as { id: string }[])[0];
    await open(page, node(page, topic.id));
    await expect(page.getByTestId('flow-panel-spark-produced')).not.toHaveAttribute('data-pair', '');
  });

  test('red where the production is above the reading, green where the reading is above, cut where they cross', async ({ page }) => {
    const { flow, g } = await readers(page).then(async (r) => (r.g ? r : { ...r, g: undefined }));
    test.skip(!g, 'no group with a curve yet');
    const id = g!.id;
    const n = flow.read_series[id].cells.length;
    const read = Array.from({ length: n }, (_, i) => (i < n / 2 ? 10 : 30));
    const intake = Array.from({ length: n }, () => 20);
    await page.route(/\/api\/v1\/clusters\/kafka4-replay\/flow\?.*series=1/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.read_series = { ...body.read_series, [id]: { cells: read } };
      body.intake_series = { ...body.intake_series, [id]: { cells: intake } };
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/kafka4-replay/flow?level=topics&win=1h');
    await open(page, node(page, id));
    const areas = page.getByTestId('flow-panel-spark-read-area');
    await expect.poll(() => areas.count()).toBeGreaterThan(2);
    const kinds = await areas.evaluateAll((els) => els.map((e) => e.getAttribute('data-widening')));
    expect(kinds[0]).toBe('true');
    expect(kinds[kinds.length - 1]).toBe('false');
  });

  test('a request with no room for the production says so and keeps the curve of the reading alone', async ({ page }) => {
    const { g } = await readers(page);
    test.skip(!g, 'no group with a curve yet');
    await page.route(/\/api\/v1\/clusters\/kafka4-replay\/flow\?.*series=1/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.intake_series = { [g!.id]: { na: 'capped' } };
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/kafka4-replay/flow?level=topics&win=1h');
    await open(page, node(page, g!.id));
    await expect(page.getByTestId('flow-panel-spark-read')).not.toHaveAttribute('data-pair', '');
    await expect(page.getByTestId('flow-panel-intake-na')).toContainText('plafond de la requête');
  });
});

test.describe('écarts', () => {
  type FNode = { id: string; name: string };
  type FLink = { source: string; target: string; kind: string };
  /** A group of banc and a topic it reads, as the flow says it. */
  const pair = async (page: Page) => {
    const flow = await api(page, 'banc/flow?level=topics');
    const l = (flow.links as FLink[]).find((x) => x.kind === 'read' && x.target.startsWith('g:') && x.source.startsWith('t:'))!;
    expect(l, 'a read link between a topic and a group').toBeTruthy();
    return { group: l.target, topic: l.source, groups: flow.groups as FNode[] };
  };
  const give = async (page: Page, patch: (body: Record<string, any>) => void) => {
    await page.route(/\/api\/v1\/clusters\/banc\/flow\?/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      patch(body);
      await route.fulfill({ response: res, json: body });
    });
  };

  test('« D’où vient l’écart ? » lights the topics read that produce above their usual, with their ratio, and lists those not drawn', async ({ page }) => {
    const { group, topic, groups } = await pair(page);
    await give(page, (b) => {
      b.upstream = {
        [group]: {
          slow: 0.68,
          is_slow: true,
          read: 183,
          usual: 270,
          topics: [
            { name: topic.slice(2), burst: 1.54, now: 412, usual: 268, drawn: true },
            { name: 'shipments.scan-events', burst: 1.8, now: 610, usual: 340, drawn: false, why: 'folded' },
          ],
          below: [{ name: 'orders.retry', ratio: 1.1 }],
          looked: 14,
        },
      };
    });
    await page.goto('/c/banc/flow?level=topics');
    await open(page, node(page, group));
    await expect(page.getByTestId('flow-panel-gap-text')).toHaveCount(0);
    await page.getByTestId('flow-panel-gap').click();
    const text = page.getByTestId('flow-panel-gap-text');
    await expect(text).toContainText('Lit 0,68 fois son habitude');
    await expect(text).toContainText('1,5');
    await expect(page.getByTestId(`flow-panel-gap-topic-${topic.slice(2)}`)).toContainText('1,54 fois');
    // Why a topic is not drawn is said (here, folded into the others of its column).
    await expect(page.getByTestId('flow-panel-gap-topic-shipments.scan-events')).toContainText(/non dessiné : regroupé dans « \d+ autres topics »/);
    // What was looked at and is under the threshold is named with its ratio, and how many were looked at when not all are named.
    await expect(page.getByTestId('flow-panel-gap-below')).toContainText('Sous le seuil : orders.retry (1,1 fois).');
    await expect(page.getByTestId('flow-panel-gap-below')).toContainText('14 topics lus regardés, dessinés ou non.');
    await expect(text).toContainText('pas une cause');
    await expect(page.getByTestId(`flow-gap-badge-${topic}`)).toHaveText('× 1,54');
    // The group says its own ratio too, the other topics are sent back.
    await expect(page.getByTestId(`flow-gap-badge-${group}`)).toHaveText('× 0,68');
    expect(await page.locator('[data-testid^="flow-gap-badge-"]').count()).toBe(2);
    await page.getByTestId('flow-panel-gap').click();
    await expect(page.locator('[data-testid^="flow-gap-badge-"]')).toHaveCount(0);
    // A group without an entry has no button.
    const other = groups.find((g) => g.id !== group);
    if (other) {
      await page.keyboard.press('Escape');
      await open(page, node(page, other.id));
      await expect(page.getByTestId('flow-panel-gap')).toHaveCount(0);
    }
  });

  test('a group that reads slowly with no topic above its usual says so; a group with no usual yet says why', async ({ page }) => {
    const { group, groups } = await pair(page);
    const other = groups.find((g) => g.id !== group)!;
    await give(page, (b) => {
      b.upstream = { [group]: { slow: 0.62, is_slow: true, read: 183, usual: 295 } };
      b.usual = { ...(b.usual ?? {}), [other.id]: { read: { days: 4, reason: 'short_history', age_days: 4 } } };
    });
    await page.goto('/c/banc/flow?level=topics');
    await open(page, node(page, group));
    await page.getByTestId('flow-panel-gap').click();
    await expect(page.getByTestId('flow-panel-gap-none')).toContainText('Aucun topic lu ne produit au-dessus de 1,5 fois son habitude');
    await page.keyboard.press('Escape');
    await open(page, node(page, other.id));
    await expect(page.getByTestId('flow-panel-gap-nousual')).toContainText('4 jours de données sur les 7');
    await expect(page.getByTestId('flow-panel-gap')).toHaveCount(0);
  });

  test('a group that has stopped reads 0 of its usual: it is slow, never « as usual »', async ({ page }) => {
    const { group, groups } = await pair(page);
    await give(page, (b) => {
      // What the server serves for a reader that has stopped: the share is 0, so it is absent, and is_slow says it.
      b.upstream = { [group]: { is_slow: true, read: 0, usual: 270 } };
    });
    await page.goto('/c/banc/flow?level=topics');
    await open(page, node(page, group));
    const button = page.getByTestId('flow-panel-gap');
    await button.hover();
    await expect(page.locator('#tip-bubble')).toContainText('lit 0 fois son habitude');
    await expect(page.locator('#tip-bubble')).not.toContainText('comme d’habitude');
    await button.click();
    await expect(page.getByTestId('flow-panel-gap-text')).toContainText('Lit 0 fois son habitude : 0 msg/s, habituellement 270');
    await expect(page.getByTestId(`flow-gap-badge-${group}`)).toHaveText('× 0');
    void groups;
  });

  test('at a past date the button is there, off, and says why', async ({ page }) => {
    // A date the history holds: the group is read from the answer for that date.
    const at = Date.now() - 300_000;
    let g: FNode | undefined;
    await expect.poll(async () => (g = ((await api(page, `demo/flow?level=topics&at=${at}`)).groups as FNode[] | undefined)?.find((n) => n.id.startsWith('g:'))), { timeout: 60_000 }).toBeTruthy();
    await page.goto(`/c/demo/flow?level=topics&at=${at}`);
    await node(page, g!.id).locator('.name').first().click();
    const button = page.getByTestId('flow-panel-gap');
    await expect(button).toBeDisabled();
    await button.hover({ force: true });
    await expect(page.locator('#tip-bubble')).toContainText('qu’en direct');
  });

  test('on a real cluster, the entries are those of groups drawn, and each topic listed is read by its group', async ({ page }) => {
    const flow = await api(page, 'large/flow?level=topics');
    const up = (flow.upstream ?? {}) as Record<string, { slow?: number; topics?: { name: string; burst: number; drawn: boolean }[] }>;
    for (const [id, e] of Object.entries(up)) {
      expect(id.startsWith('g:')).toBe(true);
      expect((flow.groups as FNode[]).some((g) => g.id === id)).toBe(true);
      expect(e.slow !== undefined || (e.topics ?? []).length > 0).toBe(true);
      for (const x of e.topics ?? []) expect(x.burst).toBeGreaterThanOrEqual(1.5);
    }
  });
});

test.describe('comparaison, rangée', () => {
  // demo holds 72 hours of history: its dates are all readable.
  const SPAN = { 'flow-compare-h1': 3600_000, 'flow-compare-d1': 24 * 3600_000, 'flow-compare-d7': 7 * 24 * 3600_000 };

  test('the blocks write vs, the flow is read once, « Actualiser » reads it again, « Quitter » leaves, a zoom keeps it', async ({ page }) => {
    test.setTimeout(120_000);
    const withVs: string[] = [];
    page.on('request', (r) => {
      const u = new URL(r.url());
      if (u.pathname === '/api/v1/clusters/demo/flow' && u.searchParams.has('vs')) withVs.push(u.search);
    });
    // The replay of `demo` is over when its clock is the one of the day.
    await expect.poll(async () => Math.abs(Date.now() - ((await api(page, 'demo/flow?level=topics')).at as number)), { timeout: 90_000, intervals: [2000] }).toBeLessThan(120_000);
    await page.goto('/c/demo/flow?level=topics');
    await expect(page.getByTestId('flow-compare-row')).toHaveCount(0);
    await page.getByTestId('flow-compare-open').click();
    await expect(page.getByTestId('flow-compare-row')).toBeVisible();
    await expect(page).not.toHaveURL(/vs=/);
    expect(withVs).toEqual([]);

    await page.getByTestId('flow-compare-h1').click();
    await expect(page).toHaveURL(/vs=\d+/);
    await expect(page.getByTestId('flow-compare-h1')).toHaveAttribute('aria-pressed', 'true');
    await expect.poll(() => withVs.length).toBe(1);
    const vs1 = Number(new URL(page.url()).searchParams.get('vs'));
    // The flow drawn is not live any more: the rates are those of slices of 5 minutes.
    await expect(page.getByTestId('flow-rate-window')).toContainText('5 min');
    // One read: no poll (the live flow reads every 10 s).
    await page.waitForTimeout(12_000);
    expect(withVs.length).toBe(1);

    await page.getByTestId('flow-compare-reload').click();
    await expect.poll(() => withVs.length).toBe(2);

    await page.getByTestId('flow-compare-d1').click();
    await expect.poll(() => Number(new URL(page.url()).searchParams.get('vs'))).toBeLessThan(vs1 - 20 * 3600_000);
    await expect(page.getByTestId('flow-compare-d1')).toHaveAttribute('aria-pressed', 'true');
    const res = await page.request.get(`/api/v1/clusters/demo/flow?level=topics&vs=${new URL(page.url()).searchParams.get('vs')}`);
    const flow = await res.json();
    expect(res.status(), JSON.stringify(flow).slice(0, 300)).toBe(200);
    // The two sides are 24 hours apart, to a slice of 5 minutes.
    expect(Math.abs(flow.compare.at - flow.compare.vs - SPAN['flow-compare-d1'])).toBeLessThan(300_000);

    await page.getByTestId('flow-compare-d7').click();
    await expect(page.getByTestId('flow-compare-d7')).toHaveAttribute('aria-pressed', 'true');
    // Another date: a field, on the clock chosen.
    await page.getByTestId('flow-compare-other').click();
    await expect(page.getByTestId('flow-compare-date')).toBeVisible();

    // A zoom keeps the comparison.
    await page.getByTestId('flow-compare-d1').click();
    await expect(page.getByTestId('flow-compare-d1')).toHaveAttribute('aria-pressed', 'true');
    const topic = page.locator('[data-testid^="flow-node-t:"]').first();
    await topic.locator('.name').first().click();
    await openMenu(page.getByTestId('flow-panel'));
    await page.getByTestId('flow-panel-zoom').click();
    await expect(page).toHaveURL(/topic=/);
    await expect(page).toHaveURL(/vs=\d+/);

    await page.getByTestId('flow-compare-quit').click();
    await expect(page).not.toHaveURL(/vs=/);
    await expect(page.getByTestId('flow-compare-row')).toHaveCount(0);
  });
});

test.describe('comparaison, synthèse', () => {
  type Link = { source: string; target: string; kind: string };
  type FNode = { id: string; name: string };
  const base = '/api/v1/clusters/kafka4-replay/flow';
  /** Real ids of the flow: a topic, two groups, and a read link between a topic and a group. */
  const ids = async (page: Page) => {
    const flow = await api(page, 'kafka4-replay/flow?level=topics');
    const topics = (flow.topics as FNode[]).filter((n) => n.id.startsWith('t:'));
    const groups = (flow.groups as FNode[]).filter((n) => n.id.startsWith('g:'));
    const link = (flow.links as Link[]).find((l) => l.kind === 'read' && l.source.startsWith('t:') && l.target.startsWith('g:'))!;
    expect(topics.length).toBeGreaterThan(1);
    expect(groups.length).toBeGreaterThan(1);
    expect(link).toBeTruthy();
    return { topics, groups, link };
  };
  /** Gives the answer of the flow, with a comparison, the flow itself being the real one. */
  const compareWith = async (page: Page, make: (b: Record<string, any>) => Record<string, any> | undefined) => {
    await page.route(/\/api\/v1\/clusters\/kafka4-replay\/flow\?.*vs=/, async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      body.compare = make(body);
      await route.fulfill({ response: res, json: body });
    });
  };
  // The clock of the cluster is the one of its simulation, not the one of the browser: the older date is counted back from the flow.
  const vsAt = async (page: Page, span: number) => ((await api(page, 'kafka4-replay/flow?level=topics')).at as number) - span;
  const vsOf = (b: Record<string, any>) => ({ vs: b.at - 86_400_000, at: b.at });

  test('the marks on the nodes and on the ribbon of a couple, the sentence, the ones gone below, and the replay that leaves the comparison', async ({ page }) => {
    const { topics, groups, link } = await ids(page);
    const [t1, t2] = topics;
    const [g1, g2] = groups;
    await compareWith(page, (b) => ({
      ...vsOf(b),
      nodes: [
        { id: t1.id, kind: 'topic', name: t1.name, change: 'new', before: 0, after: 50 },
        { id: g1.id, kind: 'group', name: g1.name, change: 'from_zero', before: 0, after: 12 },
        { id: g2.id, kind: 'group', name: g2.name, change: 'rate', before: 10, after: 14, pct: 40 },
        { id: t2.id, kind: 'topic', name: t2.name, change: 'rate', before: 10, after: 5, pct: -50 },
        { id: 't:zz.old-topic', kind: 'topic', name: 'zz.old-topic', change: 'gone', before: 8, after: 0 },
      ],
      links: [
        { id: `${link.source}>${link.target}`, kind: 'pair', name: 'x', source: link.source, target: link.target, change: 'rate', before: 5, after: 0, pct: -100 },
        { id: 't:zz.old-topic>g:zz.old-group', kind: 'pair', name: 'zz.old-topic > zz.old-group', source: 't:zz.old-topic', target: 'g:zz.old-group', change: 'gone', before: 8, after: 0 },
      ],
      new: 1,
      gone: 2,
      rate: 3,
      from_zero: 1,
    }));
    await page.goto(`/c/kafka4-replay/flow?level=topics&vs=${await vsAt(page, 86_400_000)}`);
    await expect(page.getByTestId(`flow-mark-${t1.id}`)).toHaveText('nouveau');
    await expect(page.getByTestId(`flow-mark-${g1.id}`)).toHaveText('parti de zéro');
    await expect(page.getByTestId(`flow-mark-${g2.id}`)).toHaveText('+40 %');
    await expect(page.getByTestId(`flow-mark-${t2.id}`)).toHaveText('−50 %');
    await expect(page.getByTestId(`flow-mark-pair-${link.source}>${link.target}`)).toHaveText('−100 %');
    // The members, the partitions and the brokers have no mark: only the nodes of the answer do.
    expect(await page.locator('[data-testid^="flow-mark-"]').count()).toBe(5);
    const summary = page.getByTestId('flow-compare-summary');
    await expect(summary).toContainText('nouveaux 1 topic');
    await expect(summary).toContainText('parti de zéro 1 consumer group');
    await expect(summary).toContainText('disparus 1 topic et 1 lecture');
    await expect(summary).toContainText('débits changés de 25 % ou plus 3, dont 1 lecture arrêtée (−100 %)');
    await expect(summary).toContainText('Débits sur 5 min');
    await expect(page.getByTestId('flow-compare-hidden')).toContainText('écart à l’habituel');
    for (const word of ['octets', 'partage entre partitions', 'rééquilibrage', 'positions absentes', 'topics muets']) await expect(page.getByTestId('flow-compare-hidden')).toContainText(word);
    // What is gone has no place on the drawing: it is under it, with its nature and the rate it had; a couple is written « group → topic ».
    await expect(page.getByTestId('flow-gone-t:zz.old-topic')).toBeVisible();
    await expect(page.getByTestId('flow-gone-t:zz.old-topic')).toContainText('topic absent à la date récente · produisait 8 msg/s');
    await expect(page.getByTestId('flow-gone-t:zz.old-topic>g:zz.old-group')).toContainText('zz.old-group → zz.old-topic');
    await expect(page.getByTestId('flow-gone-t:zz.old-topic>g:zz.old-group')).toContainText('lecture absente à la date récente · lisait 8 msg/s');

    await expect(page.getByTestId('flow-compare-gone')).toContainText('Disparus depuis');
    await expect(page.getByTestId('flow-rate-window')).toContainText('5 min');

    // The replay between the two dates leaves the comparison and stays on the flow.
    const href = await page.getByTestId('flow-compare-play').getAttribute('href');
    expect(href).toMatch(/play_from=\d+/);
    expect(href).toMatch(/play_to=\d+/);
    expect(href).not.toMatch(/[?&]vs=/);
    await page.getByTestId('flow-compare-play').click();
    await expect(page).toHaveURL(/\/flow/);
    await expect(page).not.toHaveURL(/vs=/);
    await expect(page.getByTestId('flow-compare-row')).toHaveCount(0);
  });

  test('what is gone says its nature and the rate it had, a couple is written « group → topic », a topic and a group of one name are told apart', async ({ page }) => {
    await compareWith(page, (b) => ({
      ...vsOf(b),
      nodes: [
        { id: 't:zz.same', kind: 'topic', name: 'zz.same', change: 'gone', before: 3, after: 0 },
        { id: 'g:zz.same', kind: 'group', name: 'zz.same', change: 'gone', before: 2.5, after: 0 },
        { id: 'f:zz.fam', kind: 'family', name: 'zz.fam', change: 'gone', before: 7, after: 0 },
        { id: 'gf:zz.gfam', kind: 'group_family', name: 'zz.gfam', change: 'gone', before: 6, after: 0 },
      ],
      links: [{ id: 't:zz.same>g:zz.same', kind: 'pair', name: 'zz.same > zz.same', source: 't:zz.same', target: 'g:zz.same', change: 'gone', before: 2.5, after: 0 }],
      new: 0,
      gone: 5,
      rate: 0,
      from_zero: 0,
    }));
    await page.goto(`/c/kafka4-replay/flow?level=topics&vs=${await vsAt(page, 86_400_000)}`);
    const gone = page.getByTestId('flow-compare-gone');
    await expect(gone).toBeVisible();
    await expect(page.getByTestId('flow-gone-t:zz.same')).toContainText('zz.same');
    await expect(page.getByTestId('flow-gone-t:zz.same')).toContainText('topic absent à la date récente · produisait 3 msg/s');
    await expect(page.getByTestId('flow-gone-g:zz.same')).toContainText('consumer group absent à la date récente · lisait');
    await expect(page.getByTestId('flow-gone-g:zz.same')).not.toContainText('produisait');
    await expect(page.getByTestId('flow-gone-f:zz.fam')).toContainText('famille absente à la date récente · produisait 7 msg/s');
    await expect(page.getByTestId('flow-gone-gf:zz.gfam')).toContainText('famille de consumer groups absente à la date récente · lisait 6 msg/s');
    await expect(page.getByTestId('flow-gone-t:zz.same>g:zz.same')).toContainText('zz.same → zz.same');
    await expect(page.getByTestId('flow-gone-t:zz.same>g:zz.same')).toContainText('lecture absente à la date récente · lisait');
    await expect(page.locator('[data-testid^="flow-gone-"]')).toHaveCount(5);
  });

  test('the marks of a couple are on its ribbons at every level: through a broker, a partition or a member', async ({ page }) => {
    const { link } = await ids(page);
    const pair = { id: `${link.source}>${link.target}`, kind: 'pair', name: 'x', source: link.source, target: link.target, change: 'rate', before: 10, after: 4, pct: -60 };
    await compareWith(page, (b) => ({ ...vsOf(b), nodes: [], links: [pair], new: 0, gone: 0, rate: 1, from_zero: 0 }));
    const group = link.target.slice(2);
    const topic = link.source.slice(2);
    const at = await vsAt(page, 86_400_000);
    // The physical view: the ribbons leave the racks (a cluster) or the brokers (a topic zoomed), and carry the topics read through them.
    await page.goto(`/c/kafka4-replay/flow?level=topics&view=physical&vs=${at}`);
    await expect(page.locator(`[data-testid^="flow-mark-pair-r:"][data-testid$=">${link.target}"]`).first()).toHaveText('−60 %');
    await page.goto(`/c/kafka4-replay/flow?topic=${encodeURIComponent(topic)}&view=physical&vs=${at}`);
    await expect(page.locator(`[data-testid^="flow-mark-pair-b:"][data-testid$=">${link.target}"]`).first()).toHaveText('−60 %');
    // The members of the group zoomed: the ribbons end on a member.
    await page.goto(`/c/kafka4-replay/flow?group=${encodeURIComponent(group)}&members=1&vs=${at}`);
    await expect(page.locator(`[data-testid^="flow-mark-pair-"][data-testid*=">m:${group}/"]`).first()).toHaveText('−60 %');
    // The topic zoomed: the ribbons leave its partitions.
    await page.goto(`/c/kafka4-replay/flow?topic=${encodeURIComponent(topic)}&vs=${at}`);
    await expect(page.locator(`[data-testid^="flow-mark-pair-pa:"][data-testid$=">${link.target}"]`).first()).toHaveText('−60 %');
  });

  test('no reading at that date: the sentence says from when the history goes; nothing marked', async ({ page }) => {
    await compareWith(page, (b) => ({ vs: b.at - 86_400_000, at: b.at, none: 'no_history', history_from: b.at - 3_600_000 }));
    await page.goto(`/c/kafka4-replay/flow?level=topics&vs=${await vsAt(page, 86_400_000)}`);
    await expect(page.getByTestId('flow-compare-none')).toContainText('l’historique commence le');
    await expect(page.getByTestId('flow-compare-none')).toContainText('Choisissez une date après celle-ci');
    await expect(page.locator('[data-testid^="flow-mark-"]')).toHaveCount(0);
    await expect(page.getByTestId('flow-compare-summary')).toHaveCount(0);
    await expect(page.locator('[data-testid^="flow-node-t:"]').first()).toBeVisible();
  });

  test('nothing changed by 25 % or more, and a comparison cut at 200 changes says so', async ({ page }) => {
    await compareWith(page, (b) => ({ ...vsOf(b), nodes: [], links: [], new: 0, gone: 0, rate: 0, from_zero: 0 }));
    await page.goto(`/c/kafka4-replay/flow?level=topics&vs=${await vsAt(page, 3_600_000)}`);
    await expect(page.getByTestId('flow-compare-summary')).toContainText('aucune lecture ni aucun topic nouveau ou disparu, aucun débit changé de 25 % ou plus');
    await page.unroute(/\/api\/v1\/clusters\/kafka4-replay\/flow\?.*vs=/);
    const many = Array.from({ length: 200 }, (_, i) => ({ id: `t:big-${i}`, kind: 'topic', name: `big-${i}`, change: 'rate', before: 10, after: 20, pct: 100 }));
    await compareWith(page, (b) => ({ ...vsOf(b), nodes: many, links: [], new: 0, gone: 0, rate: 1284, from_zero: 0, truncated: true }));
    await page.reload();
    await expect(page.getByTestId('flow-compare-summary')).toContainText(/1\s?284 changements entre les deux dates : les 200 plus grands écarts/);
    await expect(page.getByTestId('flow-compare-summary')).toContainText('Zoomez sur une famille');
    // The sentence by kind stays when the lists are cut: it counts every change.
    await expect(page.getByTestId('flow-compare-totals')).toContainText(/Dont 1\s?284 débits changés/);
  });

  test('a comparison that cannot be read leaves the flow drawn, with the reason and « Réessayer »', async ({ page }) => {
    let failing = true;
    await page.route(/\/api\/v1\/clusters\/kafka4-replay\/flow\?.*vs=/, async (route) => {
      if (failing) await route.fulfill({ status: 500, json: { error: 'internal error', code: 'internal' } });
      else await route.continue();
    });
    await page.goto(`/c/kafka4-replay/flow?level=topics&vs=${await vsAt(page, 86_400_000)}`);
    const failed = page.getByTestId('flow-compare-failed');
    await expect(failed).toContainText('La comparaison n’a pas pu être lue : l’historique de Koncierge n’a pas répondu à temps.');
    await expect(failed).not.toContainText('internal');
    await expect(page.locator('[data-testid^="flow-node-t:"]').first()).toBeVisible();
    await expect(page.locator('[data-testid^="flow-mark-"]')).toHaveCount(0);
    failing = false;
    await page.getByTestId('flow-compare-retry').click();
    await expect(page.getByTestId('flow-compare-failed')).toHaveCount(0);
    // Read again: the sentence of the changes, or why there is none (the history may not reach that date).
    await expect(page.getByTestId('flow-compare-summary').or(page.getByTestId('flow-compare-none'))).toBeVisible();
  });

  test('the newer side is the last reading when the collection stopped, and nothing is compared when it has been silent for an hour', async ({ page }) => {
    // The last reading, 12 minutes before the last slice ended: the sentence says so and dates it.
    await compareWith(page, (b) => ({ vs: b.at - 86_400_000, at: b.at - 720_000, last_read: b.at - 720_000, nodes: [], links: [], new: 0, gone: 0, rate: 0, from_zero: 0 }));
    await page.goto(`/c/kafka4-replay/flow?level=topics&vs=${await vsAt(page, 86_400_000)}`);
    await expect(page.getByTestId('flow-compare-summary')).toContainText('(dernière lecture)');
    await page.unroute(/\/api\/v1\/clusters\/kafka4-replay\/flow\?.*vs=/);
    // Silent for more than an hour: the answer refuses, says since when, and serves the live flow, not a flow where everything is gone.
    await compareWith(page, (b) => {
      b.live = true;
      return { vs: b.at - 86_400_000, at: b.at, none: 'collect_silent', last_read: b.at - 2 * 3_600_000 };
    });
    await page.reload();
    await expect(page.getByTestId('flow-compare-silent')).toContainText('muette depuis plus d’une heure');
    await expect(page.getByTestId('flow-compare-silent')).toContainText('dernière lecture date du');
    await expect(page.getByTestId('flow-compare-summary')).toHaveCount(0);
    await expect(page.locator('[data-testid^="flow-mark-"]')).toHaveCount(0);
    await expect(page.getByTestId('flow-compare-gone')).toHaveCount(0);
    // The flow is the live one: its rates are the sliding window, and the live figures are not said to be hidden.
    await expect(page.getByTestId('flow-rate-window')).toContainText('24 relevés');
    await expect(page.getByTestId('flow-compare-hidden')).toHaveCount(0);
    await expect(page.locator('[data-testid^="flow-node-t:"]').first()).toBeVisible();
  });

  test('after a failure the flow read without the comparison is read again, with the header of a live flow; a date out of order can be tried again; no reading of the newer side is the state of a date with nothing', async ({ page }) => {
    test.setTimeout(120_000);
    let mode: 'fail' | 'order' | 'nodata' | 'ok' = 'fail';
    const plain: string[] = [];
    page.on('request', (r) => {
      const u = new URL(r.url());
      if (u.pathname === '/api/v1/clusters/kafka4-replay/flow' && !u.searchParams.has('vs')) plain.push(u.search);
    });
    await page.route(/\/api\/v1\/clusters\/kafka4-replay\/flow\?.*vs=/, async (route) => {
      if (mode === 'fail') await route.fulfill({ status: 500, json: { error: 'internal error', code: 'internal' } });
      else if (mode === 'order') await route.fulfill({ status: 400, json: { error: 'vs must be before', code: 'bad_request' } });
      else if (mode === 'nodata') await route.fulfill({ status: 404, json: { error: 'no reading', code: 'no_data' } });
      else await route.continue();
    });
    await page.goto(`/c/kafka4-replay/flow?level=topics&vs=${await vsAt(page, 86_400_000)}`);
    await expect(page.getByTestId('flow-compare-failed')).toContainText('La comparaison n’a pas pu être lue');
    // The header is the one of the flow that is on screen: a live flow, 24 readings, no live figure said to be hidden.
    await expect(page.getByTestId('flow-rate-window')).toContainText('24 relevés');
    await expect(page.getByTestId('flow-compare-hidden')).toHaveCount(0);
    // And it is read again, as a live flow is (every 10 s).
    const before = plain.length;
    await expect.poll(() => plain.length, { timeout: 30_000 }).toBeGreaterThan(before + 1);

    // A date that is not before the one of the flow: told, with « Réessayer ».
    mode = 'order';
    await page.getByTestId('flow-compare-reload').click();
    await expect(page.getByTestId('flow-compare-failed')).toContainText('n’est pas avant celle du flux');
    await expect(page.getByTestId('flow-compare-retry')).toBeVisible();
    // Nothing recent in the history: the state of a date with nothing, not an error of the page.
    mode = 'nodata';
    await page.getByTestId('flow-compare-retry').click();
    await expect(page.getByTestId('flow-compare-none')).toContainText('Pas encore de lecture de ce cluster dans l’historique');
    await expect(page.getByTestId('flow-compare-failed')).toHaveCount(0);
    await expect(page.locator('[data-testid^="flow-node-t:"]').first()).toBeVisible();
    // Read well again: the comparison is back.
    mode = 'ok';
    await page.getByTestId('flow-compare-reload').click();
    await expect(page.getByTestId('flow-compare-summary').or(page.getByTestId('flow-compare-none'))).toBeVisible();
    await expect(page.getByTestId('flow-compare-failed')).toHaveCount(0);
  });

  test('on the real history, the sentence tells what the server counted', async ({ page }) => {
    const at = (await api(page, 'kafka4-replay/flow?level=topics')).at as number;
    const vs = at - 3_600_000;
    // The answer that the screen itself reads (the clock of this cluster runs on): its marks are those of its changes.
    const answered = page.waitForResponse((r) => r.url().includes('/api/v1/clusters/kafka4-replay/flow?') && r.url().includes(`vs=${vs}`));
    await page.goto(`/c/kafka4-replay/flow?level=topics&vs=${vs}`);
    const real = (await (await answered).json()).compare;
    expect(real, 'the history holds an hour ago').toBeTruthy();
    if (real.none) await expect(page.getByTestId('flow-compare-none')).toBeVisible();
    else {
      await expect(page.getByTestId('flow-compare-summary')).toBeVisible();
      const marked = ((real.nodes ?? []) as { change: string }[]).filter((c) => c.change !== 'gone').length;
      // Every node of the answer that is drawn carries its mark (a folded node is not drawn: at most).
      expect(await page.locator('[data-testid^="flow-mark-t:"], [data-testid^="flow-mark-g:"], [data-testid^="flow-mark-f:"], [data-testid^="flow-mark-gf:"]').count()).toBeLessThanOrEqual(marked);
    }
  });
});
