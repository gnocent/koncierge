import { test, expect } from '@playwright/test';
import { brokerTab } from './physique-helpers';
import { after, during, login, scenario } from './helpers';

// The broker seen from the inside (v31, lot A2a). One block per section of the page of a broker.

test.beforeEach(async ({ page }) => {
  await login(page);
});

test.describe('identité', () => {
  test('the broker that announces an IP address on its replication listener differs from its peers, on its page and on its tile', async ({ page }) => {
    const detail = await (await page.request.get('/api/v1/clusters/agents/brokers/3')).json();
    expect(detail.identity.odd).toContain('address');
    await page.goto('/c/agents/b/3?tab=description');
    const card = page.getByTestId('broker-identity');
    await expect(card).toBeVisible();
    await expect(page.getByTestId('broker-identity-verdict')).toHaveText('diffère de ses pairs');
    // The card is folded (v34, BR-3): the verdict is on its line, the rest opens with a click.
    await page.getByTestId('broker-identity-toggle').click();
    await expect(page.getByTestId('broker-identity-odd-address')).toContainText('adresse IP');
    await expect(page.getByTestId('broker-identity-listeners')).toContainText('REPLICATION');
    await expect(page.getByTestId('broker-identity-collected')).toContainText(':');
    // The tile of the map carries the line in its bubble, the other tiles do not.
    await page.goto('/c/agents');
    await expect(page.getByTestId('map-broker-3')).toBeVisible();
    await page.getByTestId('map-broker-3').getByRole('link').first().hover();
    await expect(page.locator('.tip-bubble')).toContainText('Identité :');
  });

  test('a broker like its peers says so, and its listeners are named', async ({ page }) => {
    await page.goto('/c/agents/b/1?tab=description');
    await expect(page.getByTestId('broker-identity-verdict')).toHaveText('comme ses pairs');
    await expect(page.getByTestId('broker-identity-odd')).toHaveCount(0);
    await page.getByTestId('broker-identity-toggle').click();
    await expect(page.getByTestId('broker-identity-listeners')).toBeVisible();
    await expect(page.getByTestId('broker-identity-listeners')).not.toBeEmpty();
  });
});

test.describe('intérieur', () => {
  test('the page opens on the measure Rôle, the picture of the replicas, and says nothing of the others before they are asked', async ({ page }) => {
    await page.goto('/c/agents/b/1?tab=replicas');
    await expect(page.getByTestId('inside-measure-role')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('replica-canvas')).toBeVisible();
    await expect(page.getByTestId('inside-rank')).toHaveCount(0);
  });

  test('the measure Disque ranks the topics by share of the disk, unfolds one into its partitions, and links to it', async ({ page }) => {
    const api = await (await page.request.get('/api/v1/clusters/agents/brokers/1/inside?measure=disk')).json();
    expect(api.topics.length).toBeGreaterThan(0);
    const top = api.topics[0];
    await page.goto('/c/agents/b/1?tab=replicas');
    await page.getByTestId('inside-measure-disk').click();
    await expect(page.getByTestId('inside-rank')).toBeVisible();
    await expect(page.getByTestId('inside-summary')).toContainText('sur ce broker');
    const first = page.getByTestId(`inside-topic-${top.topic}`);
    await expect(first).toBeVisible();
    // The cluster is alive between the call and the screen: the share is the same to a point or two.
    expect(Math.abs(Number(await first.getAttribute('data-share')) - top.share)).toBeLessThan(2);
    // What is read is a percentage of 0 to 100 (the server's share, not ×100): the figure of the line, and the one of the bar.
    const shown = (await first.locator('.share b').first().innerText()).replace(/\s/g, '');
    const expected = top.share < 1 ? '<1%' : `${Math.round(top.share)}%`;
    const near = (a: string, b: string) => a === b || Math.abs(parseInt(a) - parseInt(b)) <= 2;
    expect(near(shown, expected), `the line says ${shown}, the route ${top.share}`).toBe(true);
    expect(shown).toMatch(/^(<1|\d{1,2}|100)%$/);
    await page.getByTestId(`inside-fold-${top.topic}`).click();
    await expect(page.locator('[data-testid^="inside-part-"]').first()).toBeVisible();
    await expect(page.getByTestId(`inside-open-${top.topic}`)).toHaveAttribute('href', new RegExp(`/c/agents/t/${top.topic.replace(/\./g, '\\.')}`));
    // The shortcut to the groups that read it: the picture of the page it opens, then ↗.
    const groups = page.getByTestId(`inside-groups-${top.topic}`);
    await expect(groups).toHaveAttribute('href', /tab=consumers/);
    await expect(groups.getByTestId('inside-groups-picto')).toBeVisible();
    // The name carries the retention of the topic in its bubble.
    await first.locator('.cut').first().hover();
    await expect(page.locator('#tip-bubble')).toContainText(top.topic);
  });

  test('the measure Croissance 24 h says what it deduces: with no capture of yesterday, it says so and offers the oldest', async ({ page }) => {
    // The cluster is young (15 minutes of history): the capture of yesterday does not exist, and nothing is ranked.
    const api = await (await page.request.get('/api/v1/clusters/agents/brokers/1/inside?measure=growth')).json();
    expect(api.then_missing).toBe(true);
    await page.goto('/c/agents/b/1?tab=replicas');
    await page.getByTestId('inside-measure-growth').click();
    await expect(page.getByTestId('inside-lack')).toContainText('Aucune capture à la date comparée');
    await expect(page.getByTestId('inside-rank')).toHaveCount(0);
    await expect(page.getByTestId('inside-summary')).toHaveCount(0);
  });

  test('the measure Écrit (msg/s) counts the partitions the broker leads, in messages and in bytes', async ({ page }) => {
    const api = await (await page.request.get('/api/v1/clusters/agents/brokers/1/inside?measure=msgs')).json();
    await page.goto('/c/agents/b/1?tab=replicas');
    await page.getByTestId('inside-measure-msgs').click();
    await expect(page.getByTestId('inside-summary')).toContainText(`${api.led.toLocaleString('fr-FR')} partitions menées`);
    await page.getByTestId('inside-measure-bytes').click();
    await expect(page.getByTestId('inside-summary')).toContainText('≈');
  });
});

test.describe('carte', () => {
  test('the proportional map draws the replicas by the size they take, and the partitions written by the rate they receive, with its legend', async ({ page }) => {
    await page.goto('/c/agents/b/1?tab=replicas');
    await page.getByTestId('inside-measure-disk').click();
    const map = page.getByTestId('inside-map');
    await expect(map).toBeVisible();
    expect(Number(await map.getAttribute('data-tiles'))).toBeGreaterThan(0);
    await expect(map).toContainText('moins de 2 %');
    await page.getByTestId('inside-measure-msgs').click();
    await expect(page.getByTestId('inside-map')).toContainText('messages écrits par seconde');
    // The growth has no map: it is read by topic.
    await page.getByTestId('inside-measure-growth').click();
    await expect(page.getByTestId('inside-map')).toHaveCount(0);
  });

  test('?focus= frames the partition on the picture of the replicas', async ({ page }) => {
    const b = await (await page.request.get('/api/v1/clusters/agents/brokers/1')).json();
    const r = b.items[0];
    await page.goto(`/c/agents/b/1?tab=replicas&focus=${encodeURIComponent(`${r.topic}/${r.partition}`)}`);
    await expect(page.getByTestId('replica-canvas')).toBeVisible();
    await expect(page.getByTestId('replica-focus')).toBeVisible();
    await page.goto('/c/agents/b/1?tab=replicas&focus=nothing/0');
    await expect(page.getByTestId('replica-canvas')).toBeVisible();
    await expect(page.getByTestId('replica-focus')).toHaveCount(0);
  });
});

test.describe('comparer', () => {
  test('the week before compares the disk alone, says when no capture holds the date, and compares with the oldest on a click', async ({ page }) => {
    await expect
      .poll(async () => (await (await page.request.get('/api/v1/clusters/demo/brokers/1/inside?cmp=week')).json()).oldest_at ?? 0, { timeout: 60_000 })
      .toBeGreaterThan(0);
    await page.goto('/c/demo/b/1?tab=replicas');
    await page.getByTestId('inside-view-compare').click();
    await expect(page.getByTestId('broker-compare')).toBeVisible();
    await page.getByTestId('compare-cmp-week').click();
    // The writes by partition are kept 72 hours: their blocks are off, the reason in the bubble.
    await expect(page.getByTestId('compare-measure-msgs')).toBeDisabled();
    await expect(page.getByTestId('compare-measure-bytes')).toBeDisabled();
    await expect(page.getByTestId('compare-missing')).toContainText('La plus ancienne est du');
    await page.getByTestId('compare-oldest').click();
    await expect(page.getByTestId('compare-missing')).toHaveCount(0);
    // The oldest capture holds the date compared: the sentence of the two sizes, estimated from the partitions.
    await expect(page.getByTestId('compare-head')).toContainText('≈');
  });

  test('a comparison with the hour before: the three blocks of dates, the folded topics and the writes', async ({ page }) => {
    // How old the server is decides whether a capture holds the hour before: the answer is fixed here, the route has its own tests.
    const day = { at: Date.now(), live: true, measure: 'disk', cmp: 'hour', then: Date.now() - 3_600_000, total: 3000, total_before: 2000, replicas: 3, estimated: true, topics: [
      { topic: 'orders', replicas: 2, replicas_before: 2, led: 1, led_before: 1, bytes: 2000, bytes_before: 500, share: 66, share_before: 25, change: 'grew' },
      { topic: 'clickstream', replicas: 1, replicas_before: 0, led: 0, led_before: 0, bytes: 1000, bytes_before: 0, share: 34, share_before: 0, change: 'arrived' },
    ] };
    await page.route(/\/clusters\/agents\/brokers\/1\/inside\?.*cmp=hour/, (r) => r.fulfill({ json: r.request().url().includes('measure=msgs') ? { ...day, measure: 'msgs', traffic_then: '', total: 9, total_before: 5, led: 1, topics: [] } : day }));
    await page.goto('/c/agents/b/1?tab=replicas');
    await page.getByTestId('inside-view-compare').click();
    await expect(page.getByTestId('compare-cmp-day')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('compare-cmp-hour').click();
    await expect(page.getByTestId('compare-cmp-hour')).toHaveAttribute('aria-pressed', 'true');
    // 66 % now against 25 % an hour before: the shares are the percentages of the route, drawn as such.
    await expect(page.getByTestId('compare-topic-orders')).toContainText('25 %');
    await expect(page.getByTestId('compare-topic-orders')).toContainText('66 %');
    await expect(page.getByTestId('compare-topic-orders')).toContainText('+41 pts');
    await expect(page.getByTestId('compare-topic-clickstream')).toHaveAttribute('data-change', 'arrived');
    await expect(page.getByTestId('compare-frise')).toHaveAttribute('href', /events\?.*subject=1/);
    await page.getByTestId('compare-measure-msgs').click();
    await expect(page.getByTestId('compare-measure-msgs')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('compare-head')).toContainText('+');
    // Back to the present.
    await page.getByTestId('inside-view-now').click();
    await expect(page.getByTestId('replica-canvas')).toBeVisible();
  });
});

test.describe('dans le temps', () => {
  test('one row per partition led, each named by its topic, on the period of the band; a row leads to its partition', async ({ page }) => {
    const api = await (await page.request.get('/api/v1/clusters/agents/brokers/1/inside?measure=msgs')).json();
    expect(api.heat_keys.length).toBeGreaterThan(0);
    expect(api.heat_keys.length).toBeLessThanOrEqual(48);
    await page.goto('/c/agents/b/1?tab=replicas');
    await page.getByTestId('inside-view-time').click();
    const heat = page.getByTestId('partition-heat');
    await expect(heat).toBeVisible();
    await expect(heat).toHaveAttribute('data-rows', String(api.heat_keys.length));
    await expect(heat).toContainText(api.heat_keys[0].replace('/', ' · '));
    await expect(heat).toHaveAttribute('data-others', '0');
  });
});

test.describe('bande', () => {
  test('the lag of the partitions led and the deleted rate are in the strip, live; a past date has neither', async ({ page }) => {
    const b = await (await page.request.get('/api/v1/clusters/agents/brokers/1')).json();
    await page.goto('/c/agents/b/1?tab=health');
    // The groups of `agents` read partitions that broker 1 leads: the lag is told, live.
    expect(b.led_lag, 'the route of the broker tells the lag of what it leads').toBeDefined();
    const fig = page.getByTestId('broker-led-lag');
    await expect(fig).toBeVisible();
    await fig.hover();
    await expect(page.locator('#tip-bubble')).toContainText('Somme des retards des consumer groups');
    await page.goto(`/c/agents/b/1?tab=health&at=${Date.now() - 60_000}`);
    await expect(page.getByTestId('broker-curves')).toBeVisible();
    await expect(page.getByTestId('broker-led-lag')).toHaveCount(0);
    await expect(page.getByTestId('broker-deleted')).toHaveCount(0);
  });
});

test.describe('impact', () => {
  test('a broker in service: the potential impact is the one of « Et si ce broker tombait ? », with the groups it touches', async ({ page }) => {
    const exposure = await (await page.request.get('/api/v1/clusters/agents/exposure?scope=broker&name=1')).json();
    // The real mode asked of a broker that has not left (the date of the page moved): the potential answers, no error.
    const asked = await page.request.get('/api/v1/clusters/agents/brokers/1/impact?mode=real');
    expect(asked.status()).toBe(200);
    expect((await asked.json()).mode).toBe('potential');
    await page.goto('/c/agents/b/1?tab=restarts&as=table');
    const impact = page.getByTestId('broker-impact');
    await expect(impact).toHaveAttribute('data-mode', 'potential');
    // One mode only: the broker is in service, nothing fell.
    await expect(page.getByTestId('impact-mode')).toHaveCount(0);
    await expect(page.getByTestId('impact-leaders')).toHaveText(Number(exposure.leaders_moved).toLocaleString('fr-FR'));
    await expect(page.getByTestId('impact-groups-total')).toBeVisible();
    await expect(page.getByTestId('impact-auto')).toHaveCount(0);
  });

  test('a broker that is lost: what fell is chosen at once, against the capture from before its departure', async ({ page }) => {
    test.setTimeout(150_000);
    const s = await scenario(page);
    const at = during(s);
    const map = await (await page.request.get(`/api/v1/clusters/demo/map?at=${at}`)).json();
    const lost = (map.racks as { machines: { brokers: { id: number; lost: boolean }[] }[] }[]).flatMap((r) => r.machines.flatMap((m) => m.brokers)).find((b) => b.lost);
    expect(lost, 'a broker is lost in the window').toBeTruthy();
    await page.goto(`/c/demo/b/${lost!.id}?tab=restarts&at=${at}`);
    const impact = page.getByTestId('broker-impact');
    await expect(impact).toHaveAttribute('data-mode', 'real');
    await expect(impact).toHaveAttribute('data-state', 'lost');
    await expect(page.getByTestId('impact-auto')).toContainText('est choisi d’office');
    await expect(page.getByTestId('impact-where')).toContainText('face à la dernière capture où il répondait');
    // The potential mode stays on offer.
    await page.getByTestId('impact-mode-potential').click();
    await expect(impact).toHaveAttribute('data-mode', 'potential');
    await page.getByTestId('impact-mode-real').click();
    await expect(impact).toHaveAttribute('data-mode', 'real');
    // After the return of the machine the broker came back: the real mode is offered, not chosen.
    await page.goto(`/c/demo/b/${lost!.id}?tab=restarts&at=${after(s)}`);
    await expect(page.getByTestId('broker-impact')).toHaveAttribute('data-state', 'returned');
  });

  test('a broker that says nothing: what fell is chosen at once, from the start of the silence', async ({ page }) => {
    test.setTimeout(150_000);
    await expect
      .poll(
        async () => {
          const r = await page.request.get('/api/v1/clusters/mute/brokers');
          return r.ok() && !!((await r.json()).brokers as { id: number; stale_since?: number }[] | undefined)?.find((b) => b.id === 7)?.stale_since;
        },
        { timeout: 100_000, intervals: [1000] },
      )
      .toBe(true);
    await page.goto('/c/mute/b/7?tab=restarts');
    const impact = page.getByTestId('broker-impact');
    await expect(impact).toHaveAttribute('data-state', 'mute');
    await expect(impact).toHaveAttribute('data-mode', 'real');
    await expect(page.getByTestId('impact-auto')).toContainText('ne répond plus à la collecte');
  });
});

test.describe('réplication', () => {
  const answer = {
    at: Date.now(),
    live: true,
    measure: 'disk',
    total: 1,
    replicas: 3,
    topics: [],
    out_of_isr: [
      { topic: 'orders.v2', partition: 5, leader: 2, state: 'catching', gap: 1_932_735_283, gap_before: 16_000_000_000, rate: 48_000_000, eta_seconds: 40 },
      { topic: 'audit.trail', partition: 0, leader: 3, state: 'stalled', gap: 440_000_000, gap_before: 440_000_000 },
    ],
    moves: { in: 2, out: 0, copied: 128_000_000_000, to_copy: 312_000_000_000, free: 0, rate: 38_000_000, throttle: 52_428_800, job: { id: 41, state: 'running', end_ms: Date.now() + 3_600_000 } },
  };

  test('the replicas out of the ISR say their gap and their return, the reassignment its rate against the throttle and its job', async ({ page }) => {
    await page.route(/\/clusters\/agents\/brokers\/1\/inside\?measure=disk$/, (r) => r.fulfill({ json: answer }));
    await page.goto('/c/agents/b/1?tab=health&view=repl&as=table');
    const section = page.getByTestId('broker-replication');
    await expect(section).toBeVisible();
    await expect(page.getByTestId('repl-gap-orders.v2/5')).toContainText('ESTIMATION'.toLowerCase());
    await expect(page.getByTestId('repl-gap-audit.trail/0')).toContainText('ne se résorbe pas');
    await expect(page.getByTestId('repl-total')).toContainText('à recopier');
    await expect(page.getByTestId('repl-in')).toContainText('pour un throttle de');
    await expect(page.getByTestId('repl-job')).toContainText('Travail 41');
    // Past dates have none of it.
    await page.goto(`/c/agents/b/1?tab=health&view=repl&at=${Date.now() - 60_000}`);
    await expect(page.getByTestId('broker-replication')).toHaveCount(0);
  });

  test('a reassignment started outside Koncierge says so; a broker with nothing to catch up has no section', async ({ page }) => {
    await page.route(/\/clusters\/agents\/brokers\/1\/inside\?measure=disk$/, (r) =>
      r.fulfill({ json: { ...answer, out_of_isr: [], moves: { in: 1, out: 0, copied: 1, to_copy: 2, free: 0, outside: true } } }),
    );
    await page.goto('/c/agents/b/1?tab=health&view=repl&as=table');
    await expect(page.getByTestId('repl-job')).toContainText('hors de Koncierge');
    await page.unroute(/\/clusters\/agents\/brokers\/1\/inside\?measure=disk$/);
    await page.route(/\/clusters\/agents\/brokers\/2\/inside\?measure=disk$/, (r) => r.fulfill({ json: { ...answer, out_of_isr: [], moves: undefined } }));
    await page.goto('/c/agents/b/2?tab=replicas');
    await expect(page.getByTestId('broker-inside')).toBeVisible();
    await brokerTab(page, 'health');
    await expect(page.getByTestId('broker-curves')).toBeVisible();
    await expect(page.getByTestId('broker-replication')).toHaveCount(0);
  });
});

test.describe('santé interne', () => {
  test('a fold under the internal metrics holds the 11 curves that nothing drew, drawn once it is open', async ({ page }) => {
    await page.goto('/c/agents/b/1?tab=health&view=sat&win=1h');
    const fold = page.getByTestId('agent-health');
    await expect(fold).toBeVisible();
    await expect(page.getByTestId('agent-health-curves')).toHaveCount(0);
    await fold.locator('summary').click();
    const curves = page.getByTestId('agent-health-curves');
    await expect(curves).toBeVisible();
    await expect(curves.locator('[data-testid^="curve-broker_metric-"]')).toHaveCount(11);
    await expect(curves).toContainText('Lecture suiveur, 99e centile');
    // The curves of the metrics already drawn stay eight, apart.
    await expect(page.getByTestId('agent-curves').locator('[data-testid^="curve-broker_metric-"]')).toHaveCount(8);
  });
});

test.describe('états', () => {
  test('a broker with no replica says so, and what it will receive', async ({ page }) => {
    await page.route(/\/clusters\/agents\/brokers\/1(\?.*)?$/, async (route) => {
      const res = await route.fetch();
      const b = await res.json();
      await route.fulfill({ response: res, json: { ...b, items: [], replicas: 0, leaders: 0, followers: 0, out_of_isr: 0, bytes: 0 } });
    });
    await page.goto('/c/agents/b/1?tab=replicas');
    await expect(page.getByTestId('inside-empty')).toContainText('Aucun réplica sur ce broker');
    await page.getByTestId('inside-measure-disk').click();
    await expect(page.getByTestId('inside-empty')).toBeVisible();
  });

  test('sizes that are refused are unknown, never 0, and the writes are still read', async ({ page }) => {
    await page.route(/\/clusters\/agents\/brokers\/1\/inside\?measure=(disk|growth)/, (r) =>
      r.fulfill({ json: { at: Date.now(), live: true, measure: 'disk', total: 0, replicas: 3, unknown: 3, sizes_unknown: true, topics: [] } }),
    );
    await page.goto('/c/agents/b/1?tab=replicas');
    await page.getByTestId('inside-measure-disk').click();
    await expect(page.getByTestId('inside-lack')).toContainText('jamais 0');
    await expect(page.getByTestId('inside-rank')).toHaveCount(0);
    await page.getByTestId('inside-measure-msgs').click();
    await expect(page.getByTestId('inside-summary')).toContainText('partitions menées');
  });

  test('a section that fails says so and offers to try again, the rest of the page stays', async ({ page }) => {
    await page.route(/\/clusters\/agents\/brokers\/1\/inside\?measure=disk/, (r) => r.fulfill({ status: 500, json: { error: 'boom', message: 'boom' } }));
    await page.goto('/c/agents/b/1?tab=replicas');
    await page.getByTestId('inside-measure-disk').click();
    await expect(page.getByTestId('inside-failed')).toContainText('n’a pas pu être calculé');
    // The other panes stay drawn; coming back to the replicas, the failure is asked again.
    await brokerTab(page, 'summary');
    await expect(page.locator('.strip')).toBeVisible();
    await brokerTab(page, 'health');
    await expect(page.getByTestId('broker-curves')).toBeVisible();
    await brokerTab(page, 'replicas');
    await page.getByTestId('inside-measure-disk').click();
    await expect(page.getByTestId('inside-failed')).toBeVisible();
    await page.unroute(/\/clusters\/agents\/brokers\/1\/inside\?measure=disk/);
    await page.getByTestId('inside-failed').getByRole('button', { name: 'Réessayer' }).click();
    await expect(page.getByTestId('inside-rank')).toBeVisible();
  });

  test('at a past date the sizes are estimated and the live sections are gone', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo/b/1?tab=replicas&at=${during(s)}`);
    await page.getByTestId('inside-measure-disk').click();
    await expect(page.getByTestId('inside-summary')).toContainText('≈');
    await expect(page.getByTestId('inside-map')).toHaveCount(0);
    await brokerTab(page, 'health');
    await expect(page.getByTestId('broker-curves')).toBeVisible();
    await expect(page.getByTestId('broker-replication')).toHaveCount(0);
    await expect(page.getByTestId('broker-led-lag')).toHaveCount(0);
    await brokerTab(page, 'summary');
    await expect(page.locator('.strip')).toBeVisible();
  });

  test('a reader sees the inside, the identity and the impact, and none of the gestures', async ({ browser }, info) => {
    const ctx = await browser.newContext({ baseURL: info.project.use.baseURL, locale: 'fr-FR' });
    const page = await ctx.newPage();
    await login(page, 'alice');
    await page.goto('/c/demo/b/1?tab=replicas');
    await expect(page.getByTestId('broker-inside')).toBeVisible();
    await brokerTab(page, 'description');
    await expect(page.getByTestId('broker-identity')).toBeVisible();
    await brokerTab(page, 'restarts');
    await expect(page.getByTestId('broker-impact')).toBeVisible();
    // The gestures stay in place, closed for a reader, and open nothing.
    for (const id of ['broker-move-action', 'broker-drain-action']) {
      await expect(page.getByTestId(id)).toHaveAttribute('aria-disabled', 'true');
      await page.getByTestId(id).click({ force: true });
    }
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await ctx.close();
  });
});
