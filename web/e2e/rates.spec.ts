import { test, expect, type Locator, type Page } from '@playwright/test';
import { login, scenario, titleHelp } from './helpers';
import { domain, prefs, showColumns } from './frame-helpers';
import { crossingUrl } from './conso-helpers';
import { chosen } from './flow-panel';

// A rate says by its gesture what it is (v4, criterion 1): produced into
// a topic, or read by groups. The unit of a rate must have one of these words
// on its own line, in the element that holds it (a rate, a figure of a strip,
// a curve, the facts of a block) or in the head of its column. The throttle of
// a reassignment, a copy between brokers, is neither: it is named a throttle
//. What retention purges (v16, column « Purgé » of the topics) is a
// third gesture, named as such; how fast a lag grows (« Prend du retard ») is the difference of the two, and its label says it.
const UNIT = /msg\/s|\b[KMGTP]?i?B\/s|\b(?:[KMGT]?io|o)\/s/;
// « lit » (a consumer group), « entrent » and « sortent » (the families) name the same two gestures; in English the
// heads « In, msg/s » and « Out, msg/s ».
// « écrits » (a broker) is what is produced into it.
const GESTURE = /(?<![\p{L}])(produits?|lus?|lit|lisent|écrits?|écritures?|entrent|sortent|produced|reads?|written|writes|unread)(?![\p{L}])|\b(in|out), (msg|bytes)\/s/iu;

test.beforeEach(async ({ page }) => {
  await login(page);
});

interface Seen {
  rates: number;
  bad: string[];
}

/** The rates shown in the page, and those that say neither produced nor read. */
async function audit(page: Page): Promise<Seen> {
  return page.locator('main').evaluate(
    (top, [unit, gesture]) => {
      const U = new RegExp(unit);
      const G = new RegExp(gesture, 'iu');
      const named = (s: string | null | undefined) => G.test(s ?? '') || /throttle|purg(é|e)|r(é|e)plication|prend du retard|fall(s|ing) behind/i.test(s ?? '');
      // The texts of an element apart: a figure and its label are not one word.
      const words = (e: Element | null | undefined) => {
        const out: string[] = [];
        if (!e) return '';
        const w = document.createTreeWalker(e, NodeFilter.SHOW_TEXT);
        for (let t = w.nextNode(); t; t = w.nextNode()) out.push(t.textContent ?? '');
        return out.join(' ');
      };
      const out = { rates: 0, bad: [] as string[] };
      const walk = document.createTreeWalker(top, NodeFilter.SHOW_TEXT);
      for (let n = walk.nextNode(); n; n = walk.nextNode()) {
        const lines = (n.textContent ?? '').split('\n').filter((l) => U.test(l));
        if (!lines.length) continue;
        const el = n.parentElement as Element;
        const scope = el.closest('.rate, .figure, figure, td, .facts, .ind, .lay, .tile, g[role="button"]');
        let head = '';
        // The bubble of a figure.
        const told = el.closest('[aria-description]')?.getAttribute('aria-description');
        // The activity of a topic paints what is produced and what is read, one colour each: the legend of its card names the first,
        // and the second as soon as a group is drawn.
        const card = el.closest('[data-testid="frieze"]') && el.closest('[data-testid="topic-live"]');
        const legend = card ? words(card.querySelector('.legende')) : '';
        const painted = /\bprodu/i.test(legend) && (/\b(lu|read)\b/i.test(legend) || !card?.querySelector('[data-testid^="frieze-group:"]'));
        // A row of facts: its term is its head.
        const dd = el.closest('dd');
        if (dd) head = words(dd.previousElementSibling);
        if (scope instanceof HTMLTableCellElement) {
          const rows = scope.closest('table')?.tHead?.rows;
          head = words(rows?.[rows.length - 1]?.cells[scope.cellIndex]);
        }
        for (const line of lines) {
          out.rates++;
          if (named(line) || named(words(scope)) || named(head) || named(told) || painted) continue;
          const where = scope ? `${scope.tagName.toLowerCase()}.${scope.getAttribute('class')}` : 'no known container';
          out.bad.push(`« ${line.trim()} » in ${el.tagName.toLowerCase()}.${el.getAttribute('class')} (${where})`);
        }
      }
      return out;
    },
    [UNIT.source, GESTURE.source],
  );
}

async function labelled(page: Page, what: string, least = 1) {
  const seen = await audit(page);
  expect(seen.bad, what).toEqual([]);
  expect(seen.rates, `${what}: rates on screen`).toBeGreaterThanOrEqual(least);
}

/** The lines of a bubble that show a rate say produced or read. */
async function bubble(tip: Locator, what: string) {
  await expect(tip).toBeVisible();
  await expect(tip).toContainText(UNIT);
  const lines = ((await tip.textContent()) ?? '').split('\n').filter((l) => UNIT.test(l));
  expect(lines.filter((l) => !GESTURE.test(l)), what).toEqual([]);
}

async function walk(page: Page) {
  await page.goto('/c/demo');
  await expect(page.getByTestId('summary-band')).toBeVisible();
  await expect(page.getByTestId('board-card')).toBeVisible();
  await labelled(page, 'cluster overview', 0);

  await page.goto('/c/demo/b/1?tab=health');
  await expect(page.getByTestId('broker-health-side')).toBeVisible();
  await labelled(page, 'broker', 0);

  // A topic: produced on the left, read on the right by its groups, added up.
  await page.goto('/c/demo/t/clickstream');
  await expect(page.getByTestId('topic-live-produced')).toBeVisible();
  await expect(page.getByTestId('topic-live-read')).toBeVisible();
  await labelled(page, 'topic', 3);
  await page.goto('/c/demo/t/clickstream?tab=description');
  await expect(page.getByTestId('topic-reader-clickstream-agg')).toContainText(UNIT);
  await page.goto('/c/demo/t/clickstream?tab=curves&win=1h');
  await expect(page.getByTestId('curve-topic_end').getByTestId('curve-value')).toBeVisible({ timeout: 15_000 });
  await expect(page.getByTestId('partition-heat-said')).toBeVisible({ timeout: 15_000 });
  await labelled(page, 'curves of a topic', 2);
  await page.goto('/c/demo/t/clickstream?tab=consumers&view=table');
  await expect(page.getByTestId('consumer-clickstream-agg')).toContainText(UNIT);
  await labelled(page, 'consumers of a topic');

  await page.goto('/c/demo/g/clickstream-agg?view=topics');
  await expect(page.getByTestId('group-lag-reads')).toBeVisible();
  await labelled(page, 'group');
  await page.goto(crossingUrl('demo', 'clickstream-agg', 'clickstream'));
  await expect(page.getByTestId('group-lag-reads')).toBeVisible();
  await labelled(page, 'crossing of a group and a topic', 2);

  // The flow at each level, and what a ribbon says.
  for (const zoom of ['', '?family=clickstream', '?topic=clickstream', '?group_family=clickstream', '?group=clickstream-agg']) {
    await page.goto(`/c/demo/flow${zoom}`);
    // The rates are written in the drawing, with their unit in the words: there is no `.rate` element left to audit there.
    await expect(page.locator('[data-testid="flow"] g.ribbon').first()).toBeAttached();
    await expect(page.getByTestId('flow-group').first()).toBeVisible();
  }
  await page.goto('/c/demo/flow');
  await page.locator('[data-testid="flow"] g.ribbon path').first().hover({ force: true });
  await bubble(page.locator('#tip-bubble'), 'tip of a ribbon');

  // The organization: two views, every measure of the blocks, and the tables.
  const views: [string, string, string[]][] = [
    ['topics', 'org-topic-clickstream', ['size', 'produced', 'read', 'lag']],
  ];
  for (const [tab, block, measures] of views) {
    await page.goto(`/c/demo/org?tab=${tab}`);
    await expect(page.getByTestId(block)).toBeVisible();
    await expect(page.getByTestId('org-by-produced')).toHaveCount(1);
    // A block says its rates in the column, once chosen: no bubble of figures.
    await page.getByTestId(block).click();
    await expect(page.getByRole('complementary')).toContainText(UNIT);
    await labelled(page, `detail of a block of ${tab}`);
    for (const by of measures) {
      await page.goto(`/c/demo/org?tab=${tab}&by=${by}`);
      await expect(page.getByTestId(`org-by-${by}`)).toHaveAttribute('aria-pressed', 'true');
      await expect(page.getByTestId(block)).toBeVisible();
      await labelled(page, `${tab} by ${by}`, by === 'size' ? 0 : 1);
    }
    await page.goto(`/c/demo/org?tab=${tab}&as=table`);
    await expect(page.getByTestId('org-topics').locator('tbody tr').first()).toBeVisible();
    await labelled(page, `table of ${tab}`, 2);
  }
}

test('no rate on screen without produced or read', async ({ page }) => {
  test.setTimeout(150_000);
  await scenario(page);
  await walk(page);
});

test.describe('in English', () => {
  let english = false;
  // The language is that of the account: given back even when the test fails or runs out of time.
  test.afterEach(async ({ page }) => {
    if (!english) return;
    await page.goto('/c/demo', { timeout: 15_000 });
    const back = page.waitForResponse((r) => r.url().endsWith('/me/prefs') && r.request().method() === 'PUT', { timeout: 15_000 });
    await prefs(page).lang('fr');
    await back;
    english = false;
  });

  test('nor in English', async ({ page }) => {
    test.setTimeout(150_000);
    await scenario(page);
    await page.goto('/c/demo');
    // The language stays in the account: the next page must find it saved.
    const saved = page.waitForResponse((r) => r.url().endsWith('/me/prefs') && r.request().method() === 'PUT');
    english = true;
    await prefs(page).lang('en');
    await saved;
    await domain(page, 'consommation');
    await expect(page.getByTestId('tab-flow')).toHaveText(/Flow/);
    await walk(page);
  });
});

test('the families and the topics have a read rate, the groups only that one', async ({ page }) => {
  await scenario(page);
  // clickstream-agg reads clickstream about half as fast as it is produced.
  await page.goto('/c/demo/org?tab=families&as=table&sort=read&dir=desc');
  const first = page.getByTestId('org-families').locator('tbody tr').first();
  await expect(first).toContainText('clickstream');
  await expect(page.getByTestId('sort-produced')).toContainText('Entrent, msg/s');
  await expect(page.getByTestId('sort-read')).toContainText('Sortent, msg/s');
  await page.goto('/c/demo/org?tab=topics&by=read');
  await expect(page.getByTestId('org-topic-clickstream')).toContainText(/[\d,.]+ msg\/s.*1 consumer group lit/);
  // Nobody reads hot-events: its block says so, with no read rate. The longer « personne ne lit » is only written where the block
  // has the room, which depends on what the topics weigh.
  await expect(page.getByTestId('org-topic-hot-events')).toContainText(/aucun\s*sans lecteur/);
  await expect(page.getByTestId('org-topic-hot-events')).not.toContainText(UNIT);
  await page.goto('/c/demo/org?tab=groups&lu=group:clickstream-agg');
  await expect(page.getByTestId('groups-detail-read')).toContainText('msg/s');
  await page.goto('/c/demo/t/clickstream');
  // With a late reader it is its share of what is produced, and the lag beside names it.
  await expect(page.getByTestId('topic-live-read')).toContainText(/%\s*lus\s*\S+ sur \S+ msg\/s/);
  await expect(page.getByTestId('topic-live-lag')).toContainText('clickstream-agg');
});

// v20 (T6.1): one topic had several rates, each over its own time. Each says over which: beside the figure where there
// is room (the head of a topic, the head of a curve, the flow), in the tooltip of the head of a column or on the card.
test('each rate says the time it is computed over', async ({ page }) => {
  test.setTimeout(400_000);
  await scenario(page);

  // The head of its curve: a slice of 5 minutes.
  await page.goto('/c/demo/t/clickstream?tab=curves&win=1h');
  const curve = page.getByTestId('curve-topic_end');
  await expect(curve.getByTestId('curve-value')).toBeVisible({ timeout: 15_000 });
  await expect(curve.getByTestId('curve-window')).toHaveText('sur 5 min');

  // The list: the tooltip of the head of the column.
  await page.goto('/c/demo/org?tab=topics&as=table');
  await expect(page.getByTestId('sort-produced')).toBeVisible();
  await page.getByTestId('sort-produced').hover();
  await expect(page.locator('#tip-bubble')).toContainText('24 derniers relevés');
  // The read column of the topics folds under 1400 px (its figure stays in the bubble of the row): a wide screen shows it.
  await page.setViewportSize({ width: 1700, height: 900 });
  await page.goto('/c/demo/org?tab=topics&as=table');
  await page.getByTestId('sort-read').hover();
  await expect(page.locator('#tip-bubble')).toContainText('24 derniers relevés');
  // The families: what one produces is the sum of the rates of the window of its topics, not of the last two readings.
  await page.goto('/c/demo/org?as=table');
  await expect(page.getByTestId('org-families')).toBeVisible();
  await page.getByTestId('sort-produced').hover();
  await expect(page.locator('#tip-bubble')).toContainText('24 derniers relevés');
  await expect(page.locator('#tip-bubble')).not.toContainText('Calculé sur les deux dernières lectures');
  // The groups: what they read, over the window of the flow.
  await page.goto('/c/demo/org?tab=groups&as=table');
  await expect(page.getByTestId('sort-read')).toBeVisible();
  await page.getByTestId('sort-read').hover();
  await expect(page.locator('#tip-bubble')).toContainText('24 derniers relevés');

  // What a group reads, on its page, on its crossing with a topic (beside what is produced into it), in the readers of a
  // topic and in its table of consumers: the window of the flow, by the bubble of the rate.
  const flux = /24 derniers relevés/;
  for (const url of ['/c/demo/g/clickstream-agg?view=topics', crossingUrl('demo', 'clickstream-agg', 'clickstream')]) {
    await page.goto(url);
    const reads = page.getByTestId('group-lag-reads');
    await expect(reads).toContainText(/lit .* sur /);
    await page.mouse.move(0, 0);
    await reads.hover();
    await expect(page.locator('#tip-bubble')).toContainText(flux);
  }

  // The flow: said once for the page, behind the bubble of the title.
  await page.goto('/c/demo/flow');
  await titleHelp(page).hover();
  await expect(page.locator('#tip-bubble')).toContainText('Débits sur les 6 dernières minutes');
  await expect(page.locator('#tip-bubble')).toContainText('24 derniers relevés');

  // The card of a relative rule says over what the reading was taken (the replay of kafka4-replay lasts a few minutes).
  await page.goto('/c/kafka4-replay');
  const card = page.locator('[data-testid="issue-rule_crossed"][data-issue="rule_crossed:chute-production"]');
  // The map opens on an object: the list of problems is behind « Ailleurs », the lesser ones folded under the severe.
  const elsewhere = page.getByTestId('board-elsewhere');
  await expect(elsewhere.or(page.getByTestId('issues-panel')).first()).toBeVisible({ timeout: 60_000 });
  if (await elsewhere.isVisible()) await elsewhere.click();
  await expect(card).toBeAttached({ timeout: 300_000 });
  if (!(await card.isVisible())) await page.getByTestId('issues-lesser').click();
  await card.click();
  const reading = page.getByRole('complementary').getByTestId('issue-reading-window').first();
  await expect(reading).toHaveText('sur 5 min');
  await expect(reading).toHaveAttribute('title', /tranche de 5 minutes/);

  // The head of a topic: what is produced and what its groups read, over the same window of the flow,
  // each in the bubble of its tile.
  await page.goto('/c/demo/t/clickstream');
  for (const [id, over] of [['topic-live-produced', flux], ['topic-live-read', flux]] as const) {
    await page.mouse.move(0, 0);
    await page.getByTestId(id).hover();
    await expect(page.locator('#tip-bubble')).toContainText(over);
  }

  // The readers of a topic and its table of consumers: the window of the flow, by the bubble of the rate.
  await page.goto('/c/demo/t/clickstream?tab=description');
  await expect(page.getByTestId('topic-reader-clickstream-agg').locator('title', { hasText: flux })).toHaveCount(2); // what is produced and what it reads, over the same window
  await page.goto('/c/demo/t/clickstream?tab=consumers&view=table&form=table');
  await page.mouse.move(0, 0);
  await page.getByTestId('consumer-clickstream-agg').locator('[data-col="rate"]').hover();
  await expect(page.locator('#tip-bubble')).toContainText(flux);
});

// v25 (25-3, « Volume »): the bytes per second beside the messages per second. By topic they are an estimate and say
// so (« ≈ », a tooltip that names the source); where there is none, « — » says why; the lists sort on them.
test.describe('the bytes per second beside the messages per second', () => {
  test('the lists of topics and of families, and their sort on the bytes/s', async ({ page }) => {
    await scenario(page);
    await page.goto('/c/demo/org?tab=topics&as=table');
    const row = page.locator('tr', { hasText: 'clickstream' }).first();
    await expect(row.locator('[data-col="produced"]')).toContainText('msg/s');
    // The bytes are their own column, folded until ticked.
    await showColumns(page, 'org-topics', 'bytes_rate');
    const cell = row.locator('[data-col="bytes_rate"]');
    const est = cell.getByTestId('volume');
    await expect(est).toHaveText(/^≈ .*o\/s$/);
    await expect(est).toHaveAttribute('data-estimate', 'true');
    await est.hover();
    await expect(page.locator('#tip-bubble')).toContainText(/Estimation\s: .* × taille moyenne d’un message/);
    await expect(page.locator('#tip-bubble')).toContainText('Kafka ne mesure les octets que par broker');
    // A compacted topic has none, and says why: its size does not follow its messages.
    const compacted = page.locator('tr', { hasText: 'audit-log' }).first().locator('[data-col="bytes_rate"]').getByTestId('volume');
    await expect(compacted).toHaveText('—');
    await compacted.hover();
    await expect(page.locator('#tip-bubble')).toContainText('Topic compacté');
    // The sort on the bytes/s is its own key, beside the sort on the messages/s.
    const sorted = page.waitForResponse((r) => r.url().includes('/topics?') && r.url().includes('sort=bytes_rate') && r.ok());
    await page.getByTestId('sort-produced-bytes').click();
    await sorted;
    await expect(page.locator('th[data-head="bytes_rate"]')).toHaveAttribute('aria-sort', 'descending');
    expect(new URL(page.url()).searchParams.get('sort')).toBe('bytes_rate');
    await expect(page.getByTestId('sort-produced')).toContainText('Produits');
    await labelled(page, 'topics sorted on the bytes/s', 3);

    // The families: the unit of what comes in is chosen at the foot; in bytes the column sorts on them.
    await page.goto('/c/demo/org?tab=families&as=table&unit=bytes');
    await expect(page.locator('tr', { hasText: 'clickstream' }).first().locator('[data-col="produced"]').getByTestId('volume')).toHaveText(/^[≈≥] .*o\/s$/);
    await expect(page.getByTestId('sort-produced')).toContainText('Entrent, octets/s');
    await page.getByTestId('sort-produced').click();
    await expect(page.locator('th[data-head="produced"]')).toHaveAttribute('aria-sort', 'descending');
    expect(new URL(page.url()).searchParams.get('sort')).toBe('bytes_rate');
    // The groups have no column of bytes/s: nothing is written to them.
    await page.goto('/c/demo/org?tab=groups&as=table');
    await expect(page.getByTestId('sort-read')).toBeVisible();
    await expect(page.getByTestId('sort-produced-bytes')).toHaveCount(0);
  });

  test('a topic whose rate is not measured yet has « — » and says so, not « 0 B/s »; the sort ranks it with the unknown', async ({ page }) => {
    await scenario(page);
    // What the server serves in the first seconds after its start: a rate of 0 that nothing measured, and no bytes/s.
    await page.route('**/api/v1/clusters/demo/topics?*', async (route) => {
      const res = await route.fetch();
      const body = await res.json();
      for (const it of body.items) if (it.name === 'clickstream') (it.rate = 0), delete it.bytes_rate;
      await route.fulfill({ response: res, json: body });
    });
    await page.goto('/c/demo/org?tab=topics&as=table');
    await showColumns(page, 'org-topics', 'bytes_rate');
    const unmeasured = page.locator('tr', { hasText: 'clickstream' }).first().locator('[data-col="bytes_rate"]').getByTestId('volume');
    await expect(unmeasured).toHaveText('—');
    await unmeasured.hover();
    await expect(page.locator('#tip-bubble')).toContainText('pas encore mesuré');
  });

  test('the head of a topic and the nodes of the flow', async ({ page }) => {
    await scenario(page);
    // The flow: the volume is a row of the detail, an estimate for a topic as for a group; a broker has none.
    await page.goto('/c/demo/flow?topic=clickstream&lu=topic%3Aclickstream');
    await expect(chosen(page)).toContainText(/Volume\s*≈ [^/]*o\/s/);
    await page.goto('/c/demo/flow?topic=clickstream&lu=group%3Aclickstream-agg');
    await expect(chosen(page)).toContainText(/Volume\s*[≈≥] [^/]*o\/s/);
    await page.goto('/c/demo/flow?view=physical&lu=broker%3A1');
    await expect(chosen(page)).toContainText('Produits');
    await expect(chosen(page)).not.toContainText('Volume');
    // The head of a topic: the bytes are in the bubble of what is produced, an estimate; a compacted topic says why it has none.
    await page.goto('/c/demo/t/clickstream');
    await page.getByTestId('topic-live-produced').hover();
    await expect(page.locator('#tip-bubble')).toContainText(/≈ [\d,.\s]+ ?[KMGT]?i?o\/s · Estimation\s: .* × taille moyenne d’un message/);
    await labelled(page, 'head of a topic', 3);
    await page.goto('/c/demo/t/audit-log');
    await page.mouse.move(0, 0);
    await page.getByTestId('topic-live-produced').hover();
    await expect(page.locator('#tip-bubble')).toContainText('Topic compacté');
    await expect(page.locator('#tip-bubble')).not.toContainText('o/s ·');
  });

  test('the table of the brokers: exact from an agent, estimated without', async ({ page }) => {
    test.setTimeout(120_000);
    const cell = (id: number, col: 'in' | 'out') => page.getByTestId(`board-row-${id}`).locator(`[data-col="${col}"]`);
    const bubbleSays = async (at: Locator, words: string) => {
      await page.mouse.move(0, 0);
      await at.hover();
      await expect(page.locator('#tip-bubble')).toContainText(words);
    };
    // The cluster `agents`: the agent of broker 3 is silent, the others answer. A measure of an agent is written alone,
    // an estimate says so in the bubble of its cell.
    await page.goto('/c/agents?as=table');
    await showColumns(page, 'board-table', 'out');
    await expect(cell(1, 'in')).toHaveText(/^\s*[\d,.\s]+ ?[KMGT]?i?[Bo]\/s\s*$/, { timeout: 60_000 });
    await cell(1, 'in').hover();
    await expect(page.locator('#tip-bubble', { hasText: 'estimé' })).toHaveCount(0);
    await expect(cell(1, 'out')).toContainText('/s');
    await bubbleSays(cell(3, 'in'), 'estimé');
    await bubbleSays(cell(3, 'out'), 'Lu estimé d’après la hausse des positions');
    await labelled(page, 'brokers with agents', 3);
    await page.getByTestId('board-row-3').locator('b').click();
    await expect(page.getByRole('complementary')).toContainText('agent muet');

    // A cluster without any agent: what it takes in is an estimate.
    await page.goto('/c/demo?as=table');
    await showColumns(page, 'board-table', 'out');
    await expect(cell(1, 'in')).toContainText('/s', { timeout: 60_000 });
    await bubbleSays(cell(1, 'in'), 'estimé');
    // `demo` reads from the replica of the rack: no read is estimated for a leader, and the bubble says why.
    await expect(cell(1, 'out')).toHaveText('–');
    await bubbleSays(cell(1, 'out'), 'RackAwareReplicaSelector');
    await labelled(page, 'brokers without agents', 3);
  });
});
