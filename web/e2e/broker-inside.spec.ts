import { test, expect, type Page } from '@playwright/test';
import { brokerTab } from './physique-helpers';
import { pickAtFoot } from './foot-helpers';
import { after, during, login, scenario } from './helpers';

// The broker seen from the inside (v31, lot A2a). One block per section of the page of a broker.

test.beforeEach(async ({ page }) => {
  await login(page);
});

type Json = Record<string, unknown>;
type Replica = Json & { id: number; role?: string; size?: number; rate?: number };
type Topic = Json & { topic: string; replicas: Replica[] };
type Answer = Json & { summary: Json; topics: Topic[] };

/** The replicas of broker 1 of `agents` as the route gives them, to be served altered. */
async function replicasOf(page: Page, query = ''): Promise<Answer> {
  const res = await page.request.get(`/api/v1/clusters/agents/brokers/1/replicas${query}`);
  expect(res.ok()).toBe(true);
  const { advice: _a, whole: _w, ...answer } = await res.json();
  return answer as Answer;
}
const REPLICAS = /\/clusters\/agents\/brokers\/1\/replicas(\?.*)?$/;

test.describe('identité', () => {
  test('the broker that announces an IP address on its replication listener differs from its peers, on its page and on its tile', async ({ page }) => {
    const detail = await (await page.request.get('/api/v1/clusters/agents/brokers/3')).json();
    expect(detail.identity.odd).toContain('address');
    await page.goto('/c/agents/b/3?tab=description');
    // The figure at the head says it, its bubble in what; the drawing names the listeners and where the broker answers.
    const odd = page.getByTestId('broker-identity-odd');
    await expect(odd).toContainText('adresse différente des autres');
    await expect(page.locator('[aria-description*="adresse IP"]').and(odd).or(odd.locator('[aria-description*="adresse IP"]')).first()).toBeVisible();
    await expect(page.getByTestId('broker-identity')).toHaveAttribute('aria-description', /REPLICATION\s: \S+:\d+/);
    // The broker chosen on the map says it in the column, another one does not.
    await page.goto('/c/agents');
    const column = page.getByRole('complementary');
    await page.getByTestId('board-broker-3').click();
    await expect(column).toContainText('réseau différent des autres');
    await page.getByTestId('board-broker-1').click();
    await expect(column).toContainText('broker 1');
    await expect(column).not.toContainText('réseau différent des autres');
  });

  test('a broker like its peers says so, and its listeners are named', async ({ page }) => {
    await page.goto('/c/agents/b/1?tab=description');
    await expect(page.getByTestId('broker-description-listeners')).toBeVisible();
    await expect(page.getByTestId('broker-identity-odd')).toHaveCount(0);
    await expect(page.getByTestId('broker-identity')).toHaveAttribute('aria-description', /\S+\s: \S+:\d+/);
  });
});

test.describe('intérieur', () => {
  test('the page opens on the drawing of the replicas by size, and shows neither the time nor the table before they are asked', async ({ page }) => {
    await page.goto('/c/agents/b/1?tab=replicas');
    await expect(page.getByTestId('broker-replicas-by-size')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('broker-replicas-card').getByRole('button', { name: / p\d+, / }).first()).toBeVisible();
    await expect(page.getByTestId('broker-replicas-table')).toHaveCount(0);
    await expect(page.getByTestId('broker-replicas-time')).toHaveCount(0);
  });

  test('the table ranks the topics by size, says the share of a topic, unfolds it into its partitions, and links to it', async ({ page }) => {
    const api = await (await page.request.get('/api/v1/clusters/agents/brokers/1/inside?measure=disk')).json();
    expect(api.topics.length).toBeGreaterThan(0);
    const top = api.topics[0];
    await page.goto('/c/agents/b/1?tab=replicas&as=table');
    const first = page.locator('[data-testid^="broker-replicas-line-"]').first();
    await expect(first).toHaveAttribute('data-testid', `broker-replicas-line-${top.topic}`);
    const parts = page.locator(`[data-testid^="broker-replicas-line-${top.topic}/"]`);
    // The topic of what the screen chose may be open already: folded first, so that the unfolding is seen.
    const fold = first.locator('.fold');
    await expect(fold).toBeVisible();
    if ((await fold.innerText()) === '▾') await first.locator('.group b').click();
    await expect(parts).toHaveCount(0);
    await first.locator('.group b').click();
    await expect(parts.first()).toBeVisible();
    const detail = page.getByTestId('broker-replicas-detail');
    // What is read is a percentage of 0 to 100 (the server's share, not ×100); the cluster is alive between the call and the screen.
    const shown = (await detail.locator('dt', { hasText: 'De ce broker' }).locator('+ dd').innerText()).replace(/\s/g, '');
    expect(shown).toMatch(/^(<1|\d{1,2}|100)%$/);
    expect(Math.abs(parseInt(shown.replace('<', '')) - top.share), `the column says ${shown}, the route ${top.share}`).toBeLessThan(2);
    const name = top.topic.replace(/\./g, '\\.');
    await expect(detail.getByRole('link', { name: 'Topic' })).toHaveAttribute('href', new RegExp(`/c/agents/t/${name}`));
    // Who reads it: the list of the consumer groups, of this topic alone.
    await expect(detail.getByRole('link', { name: 'Consumer groups' })).toHaveAttribute('href', new RegExp(`/c/agents/org\\?tab=groups&topic=${name}$`));
    // The column is that of this topic, with what the topic asks of its copies.
    await expect(detail.locator('h4')).toContainText(top.topic);
    await expect(detail.locator('dt', { hasText: 'min.insync.replicas' })).toBeVisible();
  });

  test('a growth compared with yesterday says what it deduces: with no capture of that date, it says so and offers the oldest', async ({ page }) => {
    // The cluster is young (15 minutes of history): the capture of yesterday does not exist, and nothing is compared.
    const api = await (await page.request.get('/api/v1/clusters/agents/brokers/1/inside?measure=growth')).json();
    expect(api.then_missing).toBe(true);
    await page.goto('/c/agents/b/1?tab=replicas&by=growth&as=table');
    await pickAtFoot(page, 'foot-compare-1d');
    await expect(page.getByTestId('compare-missing')).toContainText('Aucune capture à cette date');
    await expect(page.getByTestId('broker-replicas-oldest')).toContainText('Utiliser la plus ancienne');
    await expect(page.getByTestId('sort-gap')).toHaveCount(0);
  });

  test('what is produced counts the partitions the broker leads, in messages and in bytes, the bytes marked as deduced', async ({ page }) => {
    const api = await (await page.request.get('/api/v1/clusters/agents/brokers/1/inside?measure=msgs')).json();
    await page.goto('/c/agents/b/1?tab=replicas');
    await page.getByTestId('broker-replicas-by-produced').click();
    await expect(page.getByTestId('broker-replicas-leaders')).toContainText(`${api.led.toLocaleString('fr-FR')} leaders`);
    await expect(page.getByTestId('broker-replicas-by-produced')).toContainText('msg/s');
    await page.getByTestId('foot-unit-button').click();
    await page.getByTestId('foot-unit-panel').getByRole('button', { name: 'octets/s' }).click();
    await expect(page.getByTestId('broker-replicas-by-produced')).toContainText(/≈.*o\/s/);
  });
});

test.describe('dessin', () => {
  test('the drawing gives each replica a width by what the axis measures, and its legend says which', async ({ page }) => {
    await page.goto('/c/agents/b/1?tab=replicas');
    const card = page.getByTestId('broker-replicas-card');
    await expect(card.getByRole('button', { name: / p\d+, / }).first()).toBeVisible();
    await expect(card).toContainText('largeur : ce qu’elle pèse');
    await page.getByTestId('broker-replicas-by-produced').click();
    await expect(card).toContainText('largeur : ce qu’elle reçoit');
    await page.getByTestId('broker-replicas-by-growth').click();
    await expect(card).toContainText('largeur : sa croissance');
  });

  test('?focus= chooses the partition on the drawing and in the column', async ({ page }) => {
    const b = await (await page.request.get('/api/v1/clusters/agents/brokers/1')).json();
    const r = b.items[0];
    await page.goto(`/c/agents/b/1?tab=replicas&focus=${encodeURIComponent(`${r.topic}/${r.partition}`)}`);
    await expect(page).toHaveURL(/lu=partition/);
    const detail = page.getByTestId('broker-replicas-detail');
    await expect(detail).toContainText(`p${r.partition}, `);
    await expect(detail).toContainText(r.topic);
    await expect(page.getByRole('button', { name: new RegExp(`^${r.topic.replace(/\./g, '\\.')} p${r.partition}, `) })).toHaveAttribute('aria-pressed', 'true');
    // A focus on a partition this broker does not hold marks nothing and says so.
    await page.goto('/c/agents/b/1?tab=replicas&focus=nothing/0');
    await expect(detail).toContainText('Ce broker ne le porte pas.');
    await expect(page.getByTestId('broker-replicas-card').locator('[role="button"][aria-pressed="true"]')).toHaveCount(0);
  });
});

test.describe('comparer', () => {
  test('the week before compares the sizes alone, says when no capture holds the date, and compares with the oldest on a click', async ({ page }) => {
    await expect
      .poll(async () => (await (await page.request.get('/api/v1/clusters/demo/brokers/1/replicas?cmp=week')).json()).oldest_at ?? 0, { timeout: 60_000 })
      .toBeGreaterThan(0);
    // What is produced is kept 72 hours: the week is off on that axis.
    await page.goto('/c/demo/b/1?tab=replicas&by=produced');
    await page.getByTestId('foot-compare-button').click();
    await expect(page.getByTestId('foot-compare-1w')).toBeDisabled();
    await page.keyboard.press('Escape');
    await page.goto('/c/demo/b/1?tab=replicas');
    await pickAtFoot(page, 'foot-compare-1w');
    await expect(page.getByTestId('compare-missing')).toContainText('Aucune capture à cette date');
    await page.getByTestId('broker-replicas-oldest').click();
    await expect(page.getByTestId('compare-missing')).toHaveCount(0);
    // The oldest capture holds the date compared: the sentence of the two sizes, estimated from the partitions.
    await page.getByTestId('broker-replicas-total').hover();
    await expect(page.locator('#tip-bubble')).toContainText('≈');
  });

  test('a comparison with the hour before: the dates of the foot, what came and left, the share before and after', async ({ page }) => {
    // How old the server is decides whether a capture holds the hour before: the answer is fixed here, the route has its own tests.
    const real = await replicasOf(page);
    const one = (topic: string, size: number, before: number, now: number, role = 'leader', more: Json = {}): Topic => ({ topic, family: topic, bytes_before: before, bytes_now: now, replicas: [{ id: 0, role, leader: 1, others: [2], left: 1, size, ...more }] });
    const topics = [one('orders', 2000, 500, 2000), one('clickstream', 1000, 0, 1000, 'leader', { change: 'arrived' }), one('audit', 0, 1500, 0, 'leader', { change: 'gone' })];
    const day = { ...real, at: Date.now(), live: true, then: Date.now() - 3_600_000, then_missing: false, topics, summary: { ...real.summary, replicas: 3, topics: 3, leaders: 3, copies: 0, late: 0, moving: 0, bytes: 3000, bytes_unknown: 0 } };
    await page.route(/\/clusters\/agents\/brokers\/1\/replicas\?.*cmp=hour/, (r) => r.fulfill({ json: day }));
    await page.goto('/c/agents/b/1?tab=replicas&as=table');
    await pickAtFoot(page, 'foot-compare-1h');
    await expect(page.getByTestId('sort-gap')).toBeVisible();
    await expect(page.getByTestId('broker-replicas-line-clickstream')).toContainText(/arrivé/);
    await page.getByTestId('broker-replicas-line-orders').click();
    // 500 of 2,000 an hour before, 2,000 of 3,000 now: percentages of 0 to 100.
    await expect(page.getByTestId('broker-replicas-detail').locator('dt', { hasText: 'Sa part, avant → après' }).locator('+ dd')).toHaveText(/≈\s*25\s*% → 67\s*%/);
    await expect(page.getByRole('link', { name: 'Événements ↗' })).toHaveAttribute('href', /events\?.*subject=1/);
    // Back to the present.
    await page.getByTestId('foot-compare-button').click();
    await page.getByTestId('foot-compare-none').click();
    await expect(page.getByTestId('sort-gap')).toHaveCount(0);
  });
});

test.describe('dans le temps', () => {
  test('one row per topic, each named, on the period of the band; a row unfolds into its partitions, which lead to the partition', async ({ page }) => {
    const api = await replicasOf(page);
    const led = api.topics.find((t) => t.replicas.some((r) => r.role === 'leader'))!;
    await page.goto('/c/agents/b/1?tab=replicas&by=produced');
    await page.getByTestId('broker-replicas-as-time').click();
    const time = page.getByTestId('broker-replicas-time');
    await expect(time).toBeVisible();
    for (const t of api.topics) await expect(time.getByTestId(`org-time-topic/${t.topic}`)).toBeVisible();
    await time.getByTestId(`org-time-topic/${led.topic}`).click();
    const partition = led.replicas.find((r) => r.role === 'leader')!.id;
    await time.getByTestId(`org-time-partition/${led.topic}/${partition}`).click();
    await expect(page).toHaveURL(/lu=partition/);
    await expect(page.getByTestId('broker-replicas-partition')).toHaveAttribute('href', new RegExp(`partition=${partition}(&|$)`));
  });
});

test.describe('bande', () => {
  test('the lag of the partitions led and the deleted rate are in the figures, live; a past date has neither', async ({ page }) => {
    const b = await (await page.request.get('/api/v1/clusters/agents/brokers/1')).json();
    await page.goto('/c/agents/b/1?tab=health');
    // The groups of `agents` read partitions that broker 1 leads: the lag is told, live.
    expect(b.led_lag, 'the route of the broker tells the lag of what it leads').toBeDefined();
    const fig = page.getByTestId('broker-led-lag');
    await expect(fig).toBeVisible();
    await expect(fig).not.toHaveAttribute('data-indisponible', 'true');
    await fig.hover();
    await expect(page.locator('#tip-bubble')).toContainText('Somme des retards des consumer groups');
    await page.goto(`/c/agents/b/1?tab=health&at=${Date.now() - 60_000}`);
    await expect(page.getByTestId('broker-health-top')).toBeVisible();
    for (const id of ['broker-led-lag', 'broker-deleted']) await expect(page.getByTestId(id)).toHaveAttribute('data-indisponible', 'true');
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
    const table = page.getByTestId('broker-restarts-table');
    await expect(table.locator('tbody tr').first()).toBeVisible();
    // The leaders to elect, topic by topic, are those the exposure moves; those it leaves with no copy have nobody to take them over, and are said apart.
    const elect = (await table.locator('tbody td.n b').allInnerTexts()).reduce((a, x) => a + (parseInt(x.replace(/\s/g, '')) || 0), 0);
    expect(exposure.leaders_moved).toBeGreaterThan(0);
    expect(elect).toBe(exposure.leaders_moved);
    const alone = [...(await table.locator('tbody').innerText()).matchAll(/(\d+) sans repreneur/g)].reduce((a, m) => a + Number(m[1]), 0);
    expect(exposure.offline_added).toBeGreaterThan(0);
    expect(alone).toBe(exposure.offline_added);
    await expect(table.locator('tbody a[href*="/c/agents/g/"]').first()).toBeVisible();
    // One mode only: the broker is in service, nothing fell.
    await expect(page.locator('[data-testid^="impact-mode-"]')).toHaveCount(0);
    await expect(table).not.toContainText('son absence');
  });

  test('a broker that is lost: what fell is told at once, against the capture from before its departure', async ({ page }) => {
    test.setTimeout(150_000);
    const s = await scenario(page);
    const at = during(s);
    const map = await (await page.request.get(`/api/v1/clusters/demo/map?at=${at}`)).json();
    const lost = (map.racks as { machines: { brokers: { id: number; lost: boolean }[] }[] }[]).flatMap((r) => r.machines.flatMap((m) => m.brokers)).find((b) => b.lost);
    expect(lost, 'a broker is lost in the window').toBeTruthy();
    await page.goto(`/c/demo/b/${lost!.id}?tab=restarts&at=${at}&as=table`);
    await expect(page.getByRole('status')).toContainText('Perdu');
    await expect(page.getByTestId('broker-restarts-table')).toContainText(/son absence a changé\s: à .*, comparé à /);
    const detail = page.getByTestId('broker-restarts-detail');
    await expect(detail).toContainText('Partitions sans leader');
    await expect(detail).toContainText('Leaders réélus');
    // After the return of the machine the broker came back: what fell is no longer chosen.
    await page.goto(`/c/demo/b/${lost!.id}?tab=restarts&at=${after(s)}`);
    await expect(page.getByTestId('broker-restarts-card')).toBeVisible();
    await expect(page.getByTestId('broker-restarts-detail')).not.toContainText('Partitions sans leader');
    await expect(page.getByRole('status').filter({ hasText: 'Perdu' })).toHaveCount(0);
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
    await page.goto('/c/mute/b/7?tab=restarts&as=table');
    await expect(page.getByText('Ne répond plus').first()).toBeVisible();
    await expect(page.getByTestId('impact-mode-real')).toHaveAttribute('aria-pressed', 'true');
    const table = page.getByTestId('broker-restarts-table');
    await expect(table).toContainText('son absence a changé');
    // The potential mode stays on offer.
    await page.getByTestId('impact-mode-potential').click();
    await expect(page.getByTestId('impact-mode-potential')).toHaveAttribute('aria-pressed', 'true');
    await expect(table).not.toContainText('son absence a changé');
    await page.getByTestId('impact-mode-real').click();
    await expect(table).toContainText('son absence a changé');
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

  test('a reassignment started outside Koncierge says so; a broker with nothing to catch up says so, with no gap and no job', async ({ page }) => {
    await page.route(/\/clusters\/agents\/brokers\/1\/inside\?measure=disk$/, (r) =>
      r.fulfill({ json: { ...answer, out_of_isr: [], moves: { in: 1, out: 0, copied: 1, to_copy: 2, free: 0, outside: true } } }),
    );
    await page.goto('/c/agents/b/1?tab=health&view=repl&as=table');
    await expect(page.getByTestId('repl-job')).toContainText('hors de Koncierge');
    await page.unroute(/\/clusters\/agents\/brokers\/1\/inside\?measure=disk$/);
    await page.route(/\/clusters\/agents\/brokers\/2\/inside\?measure=disk$/, (r) => r.fulfill({ json: { ...answer, out_of_isr: [], moves: undefined } }));
    const read = page.waitForResponse(/\/clusters\/agents\/brokers\/2\/inside\?measure=disk$/);
    await page.goto('/c/agents/b/2?tab=health&view=repl&as=table');
    await (await read).finished();
    await expect(page.getByTestId('broker-replication')).toContainText('Aucun réplica en retard sur ce broker');
    await expect(page.getByTestId('repl-job')).toHaveCount(0);
    await expect(page.getByTestId('repl-gaps')).toHaveCount(0);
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
  test('a broker with no replica says so, and offers to give it some', async ({ page }) => {
    const real = await replicasOf(page);
    await page.route(REPLICAS, (r) => r.fulfill({ json: { ...real, topics: [], summary: { ...real.summary, replicas: 0, topics: 0, leaders: 0, copies: 0, late: 0, bytes: 0 } } }));
    await page.goto('/c/agents/b/1?tab=replicas');
    await expect(page.getByTestId('broker-replicas-none')).toContainText('Aucun réplica sur ce broker');
    await expect(page.getByTestId('broker-replicas-card').getByRole('button', { name: / p\d+, / })).toHaveCount(0);
  });

  test('sizes that are refused are unknown, never 0, and the writes are still read', async ({ page }) => {
    const real = await replicasOf(page);
    const topics = real.topics.map((t) => ({ ...t, replicas: t.replicas.map(({ size: _s, growth: _g, ...r }) => r) }));
    const { bytes: _b, growth: _g, heavy: _h, ...sums } = real.summary;
    await page.route(REPLICAS, (r) => r.fulfill({ json: { ...real, topics, summary: { ...sums, bytes_unknown: sums.replicas } } }));
    await page.goto('/c/agents/b/1?tab=replicas&as=table');
    const size = page.getByTestId('broker-replicas-size');
    await expect(size).toHaveAttribute('data-indisponible', 'true');
    await expect(size).toContainText('—');
    await expect(page.locator('[data-testid^="broker-replicas-line-"]').first()).toContainText('pas mesuré');
    await page.getByTestId('broker-replicas-by-produced').click();
    await expect(page.getByTestId('broker-replicas-by-produced')).toContainText('msg/s');
    await expect(page.getByTestId('broker-replicas-leaders')).toContainText('leaders');
  });

  test('a tab that fails says so and offers to try again, the rest of the page stays', async ({ page }) => {
    await page.route(REPLICAS, (r) => r.fulfill({ status: 500, json: { error: 'boom', message: 'boom' } }));
    await page.goto('/c/agents/b/1?tab=replicas');
    await expect(page.getByTestId('broker-replicas-failed')).toContainText('n’ont pas pu être lus');
    // The other panes stay drawn; coming back to the replicas, the failure is asked again.
    await brokerTab(page, 'summary');
    await expect(page.getByTestId('frieze')).toBeVisible();
    await brokerTab(page, 'health');
    await expect(page.getByTestId('broker-health-top')).toBeVisible();
    await brokerTab(page, 'replicas');
    await expect(page.getByTestId('broker-replicas-failed')).toBeVisible();
    await page.unroute(REPLICAS);
    await page.getByTestId('broker-replicas-failed').getByRole('button', { name: 'Réessayer' }).click();
    await expect(page.getByTestId('broker-replicas-card')).toBeVisible();
    await expect(page.getByTestId('broker-replicas-failed')).toHaveCount(0);
  });

  test('at a past date the sizes are estimated and the live sections are gone', async ({ page }) => {
    const s = await scenario(page);
    await page.goto(`/c/demo/b/1?tab=replicas&at=${during(s)}`);
    await expect(page.getByTestId('broker-replicas-size')).toContainText('≈');
    await brokerTab(page, 'health');
    await expect(page.getByTestId('broker-health-top')).toBeVisible();
    await expect(page.getByTestId('broker-led-lag')).toHaveAttribute('data-indisponible', 'true');
    await page.goto(`/c/demo/b/1?tab=health&view=repl&at=${during(s)}`);
    await expect(page.getByTestId('broker-repl-past')).toBeVisible();
    await expect(page.getByTestId('broker-replication')).toHaveCount(0);
    await brokerTab(page, 'summary');
    await expect(page.getByTestId('frieze')).toBeVisible();
  });

  test('a reader sees the replicas, the identity and the impact, and none of the gestures', async ({ browser }, info) => {
    const ctx = await browser.newContext({ baseURL: info.project.use.baseURL, locale: 'fr-FR' });
    const page = await ctx.newPage();
    await login(page, 'alice');
    await page.goto('/c/demo/b/1?tab=replicas');
    await expect(page.getByTestId('broker-replicas-card')).toBeVisible();
    await brokerTab(page, 'description');
    await expect(page.getByTestId('broker-identity')).toBeVisible();
    await brokerTab(page, 'restarts');
    await page.getByTestId('broker-restarts-view-table').click();
    await expect(page.getByTestId('broker-restarts-table').locator('tbody tr').first()).toBeVisible();
    // The gestures stay in place, closed for a reader, and open nothing.
    for (const id of ['broker-move-action', 'broker-drain-action']) {
      await expect(page.getByTestId(id)).toHaveAttribute('aria-disabled', 'true');
      await page.getByTestId(id).click({ force: true });
    }
    await expect(page.getByTestId('action-panel')).toHaveCount(0);
    await ctx.close();
  });
});
