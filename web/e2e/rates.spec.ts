import { test, expect, type Locator, type Page } from '@playwright/test';
import { login, scenario } from './helpers';
import { domain, prefs } from './frame-helpers';
import { crossingUrl } from './conso-helpers';

// A rate says by its gesture what it is (v4, criterion 1): produced into
// a topic, or read by groups. The unit of a rate must have one of these words
// on its own line, in the element that holds it (a rate, a figure of a strip,
// a curve, the facts of a block) or in the head of its column. The throttle of
// a reassignment, a copy between brokers, is neither: it is named a throttle
//. What retention purges (v16, column « Purgé » of the topics) is a
// third gesture, named as such.
const UNIT = /msg\/s|\b[KMGTP]?i?B\/s|\b[KMGT]?io\/s/;
const GESTURE = /\b(produits?|lus?|produced|read)\b/i;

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
      const G = new RegExp(gesture, 'i');
      const named = (s: string | null | undefined) => G.test(s ?? '') || /throttle|purg(é|e)|r(é|e)plication/i.test(s ?? '');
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
        const scope = el.closest('.rate, .figure, figure, td, .facts, .ind, .lay, .tile');
        let head = '';
        if (scope instanceof HTMLTableCellElement) {
          const rows = scope.closest('table')?.tHead?.rows;
          head = words(rows?.[rows.length - 1]?.cells[scope.cellIndex]);
        }
        for (const line of lines) {
          out.rates++;
          if (named(line) || named(words(scope)) || named(head)) continue;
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
  await expect(page.getByTestId('cluster-map')).toBeVisible();
  await labelled(page, 'cluster overview', 0);

  await page.goto('/c/demo/b/1?tab=health');
  await expect(page.getByTestId('curve-broker_disk_ratio')).toBeVisible();
  await labelled(page, 'broker', 0);

  // A topic: produced on the left, read on the right by its groups, added up.
  await page.goto('/c/demo/t/clickstream');
  await expect(page.getByTestId('topic-produced')).toBeVisible();
  await expect(page.getByTestId('topic-read')).toBeVisible();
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
  await expect(page.getByTestId('group-read')).toBeVisible();
  await labelled(page, 'group');
  await page.goto(crossingUrl('demo', 'clickstream-agg', 'clickstream'));
  await expect(page.getByTestId('crossing-read')).toBeVisible();
  await labelled(page, 'crossing of a group and a topic', 2);

  // The flow at each level, and what a ribbon says.
  for (const zoom of ['', '?family=clickstream', '?topic=clickstream', '?group_family=clickstream', '?group=clickstream-agg']) {
    await page.goto(`/c/demo/flow${zoom}`);
    // A ribbon between two nodes face to face is a flat line: the nodes tell it is drawn.
    await expect(page.locator('[data-testid="flow-link"]').first()).toBeAttached();
    await expect(page.locator('[data-testid^="flow-node-g"]').first()).toBeVisible();
    await labelled(page, `flow${zoom}`, 2);
  }
  await page.goto('/c/demo/flow');
  const ribbon = page.locator('[data-testid="flow-link"][data-target="gf:clickstream"]').first();
  const box = await ribbon.boundingBox();
  await page.mouse.move((box?.x ?? 0) + (box?.width ?? 0) / 2, (box?.y ?? 0) + (box?.height ?? 0) / 2);
  await bubble(page.getByTestId('flow-tip'), 'tip of a ribbon');

  // The organization: three views, every measure of the blocks, and the tables.
  const views: [string, string, string[]][] = [
    ['families', 'org-family-clickstream', ['size', 'produced', 'read', 'lag']],
    ['topics', 'org-topic-clickstream', ['size', 'produced', 'read', 'lag']],
    ['groups', 'org-group-clickstream-agg', ['size', 'read', 'lag']],
  ];
  for (const [tab, block, measures] of views) {
    await page.goto(`/c/demo/org?tab=${tab}`);
    await expect(page.getByTestId(block)).toBeVisible();
    await expect(page.getByTestId('org-by-produced')).toHaveCount(tab === 'groups' ? 0 : 1);
    await page.getByTestId(block).hover();
    await bubble(page.locator('#tip-bubble'), `tip of a block of ${tab}`);
    for (const by of measures) {
      await page.goto(`/c/demo/org?tab=${tab}&by=${by}`);
      await expect(page.getByTestId(`org-by-${by}`)).toHaveAttribute('aria-pressed', 'true');
      await expect(page.getByTestId('org-blocks-note')).toBeVisible();
      await expect(page.getByTestId(block)).toBeVisible();
      await labelled(page, `${tab} by ${by}`, by === 'size' ? 0 : 1);
    }
    await page.goto(`/c/demo/org?tab=${tab}&as=table`);
    await expect(page.locator('[data-testid="org"] tbody tr').first()).toBeVisible();
    await labelled(page, `table of ${tab}`, 2);
  }
}

test('no rate on screen without produced or read', async ({ page }) => {
  test.setTimeout(150_000);
  await scenario(page);
  await walk(page);
});

test('nor in English', async ({ page }) => {
  test.setTimeout(150_000);
  await scenario(page);
  await page.goto('/c/demo');
  // The language stays in the account: the next page must find it saved.
  const saved = page.waitForResponse((r) => r.url().endsWith('/me/prefs') && r.request().method() === 'PUT');
  await prefs(page).lang('en');
  await saved;
  await domain(page, 'consommation');
  await expect(page.getByTestId('tab-flow')).toHaveText(/Flow/);
  try {
    await walk(page);
  } finally {
    const back = page.waitForResponse((r) => r.url().endsWith('/me/prefs') && r.request().method() === 'PUT');
    await prefs(page).lang('fr');
    await back;
  }
});

test('the families and the topics have a read rate, the groups only that one', async ({ page }) => {
  await scenario(page);
  // clickstream-agg reads clickstream about half as fast as it is produced.
  await page.goto('/c/demo/org?tab=families&as=table&sort=read&dir=desc');
  const first = page.getByTestId('org-families').locator('tbody tr').first();
  await expect(first).toContainText('clickstream');
  await expect(page.getByTestId('sort-produced')).toContainText('Débit produit');
  await expect(page.getByTestId('sort-read')).toContainText('Débit lu');
  await page.goto('/c/demo/org?tab=topics&by=read');
  await expect(page.getByTestId('org-topic-clickstream')).toContainText(/msg\/s lus par 1 consumer group/);
  // Nobody reads hot-events: no read rate, and no block for it.
  await expect(page.getByTestId('org-topic-hot-events')).toHaveCount(0);
  await page.goto('/c/demo/org?tab=groups&by=read');
  await expect(page.getByTestId('org-group-clickstream-agg')).toContainText(/msg\/s lus/);
  await page.goto('/c/demo/t/clickstream');
  // 0.38: the tile names the consumer group it follows; the reads of several groups are never added up there.
  await expect(page.getByTestId('topic-read')).toContainText(/msg\/s\s*lu par clickstream-agg/);
});

// v20 (T6.1): one topic had several rates, each over its own time. Each says over which: beside the figure where there
// is room (the head of a topic, the head of a curve, the flow), in the tooltip of the head of a column or on the card.
test('each rate says the time it is computed over', async ({ page }) => {
  test.setTimeout(400_000);
  await scenario(page);

  // The head of a topic: what is produced over the last two readings, what its groups read over the window of the flow.
  await page.goto('/c/demo/t/clickstream');
  // 0.38: on the band of five tiles the window is the tooltip of the figure, the long forms being in bubbles there.
  await expect(page.getByTestId('topic-produced-fig')).toHaveAttribute('title', /deux dernières lectures/);
  await expect(page.getByTestId('topic-read-fig')).toHaveAttribute('title', /24 derniers relevés/);
  // The head of its curve: a slice of 5 minutes.
  await page.goto('/c/demo/t/clickstream?tab=curves&win=1h');
  const curve = page.getByTestId('curve-topic_end');
  await expect(curve.getByTestId('curve-value')).toBeVisible({ timeout: 15_000 });
  await expect(curve.getByTestId('curve-window')).toHaveText('sur 5 min');

  // The list: the tooltip of the head of the column.
  await page.goto('/c/demo/org?tab=topics&as=table');
  await expect(page.getByTestId('sort-produced')).toBeVisible();
  await page.getByTestId('sort-produced').hover();
  await expect(page.locator('#tip-bubble')).toContainText('deux dernières lectures');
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

  // What a group reads, on its page, on its crossing with a topic (and what is produced into it), in the readers of a
  // topic and in its table of consumers: the window of the flow, by the tooltip of the rate.
  const flux = /24 derniers relevés/;
  await page.goto('/c/demo/g/clickstream-agg?view=topics');
  await expect(page.getByTestId('group-read').locator('.rate')).toHaveAttribute('title', flux);
  await page.goto(crossingUrl('demo', 'clickstream-agg', 'clickstream'));
  await expect(page.getByTestId('crossing-produced').locator('.rate')).toHaveAttribute('title', flux);
  await expect(page.getByTestId('crossing-read').locator('.rate')).toHaveAttribute('title', flux);
  await page.goto('/c/demo/t/clickstream?tab=description');
  await expect(page.getByTestId('topic-reader-clickstream-agg').locator('.rate')).toHaveAttribute('title', flux);
  await page.goto('/c/demo/t/clickstream?tab=consumers&view=table');
  await expect(page.getByTestId('consumer-clickstream-agg').locator('.rate')).toHaveAttribute('title', flux);

  // The flow: said once for the page, and on each rate of a node.
  await page.goto('/c/demo/flow');
  await expect(page.getByTestId('flow-rate-window')).toHaveText('Débits sur 24 relevés');
  await expect(page.locator('[data-testid^="flow-node-"] .rate[data-window="flux"]').first()).toHaveAttribute('title', /24 derniers relevés/);

  // The card of a relative rule says over what the reading was taken (the replay of kafka4-replay lasts a few minutes).
  await page.goto('/c/kafka4-replay');
  const card = page.locator('[data-testid="issue-rule_crossed"][data-issue="rule_crossed:chute-production"]');
  await expect(card).toBeVisible({ timeout: 300_000 });
  await card.click();
  const window = page.getByTestId('issue-reading-window').first();
  await expect(window).toHaveText('sur 5 min');
  await expect(window).toHaveAttribute('title', /tranche de 5 minutes/);
});

// v25 (25-3, « Volume »): the bytes per second beside the messages per second. By topic they are an estimate and say
// so (« ≈ », a tooltip that names the source); where there is none, « — » says why; the lists sort on them.
test.describe('the bytes per second beside the messages per second', () => {
  test('the lists of topics and of families, and their sort on the bytes/s', async ({ page }) => {
    await scenario(page);
    await page.goto('/c/demo/org?tab=topics&as=table');
    const row = page.locator('tr', { hasText: 'clickstream' }).first();
    const cell = row.locator('[data-col="produced"]');
    await expect(cell).toContainText('msg/s');
    const est = cell.getByTestId('volume');
    await expect(est).toHaveText(/^≈ .*B\/s$/);
    await expect(est).toHaveAttribute('data-estimate', 'true');
    await est.hover();
    await expect(page.locator('#tip-bubble')).toContainText(/Estimation : .* × taille moyenne d’un message/);
    await expect(page.locator('#tip-bubble')).toContainText('Kafka ne mesure les octets que par broker');
    // A compacted topic has none, and says why: its size does not follow its messages.
    const compacted = page.locator('tr', { hasText: 'audit-log' }).first().locator('[data-col="produced"]').getByTestId('volume');
    await expect(compacted).toHaveText('—');
    await compacted.hover();
    await expect(page.locator('#tip-bubble')).toContainText('Topic compacté');
    // The sort on the bytes/s is its own key, beside the sort on the messages/s.
    const sorted = page.waitForResponse((r) => r.url().includes('/topics?') && r.url().includes('sort=bytes_rate') && r.ok());
    await page.getByTestId('sort-produced-bytes').click();
    await sorted;
    await expect(page.getByTestId('sort-produced-bytes')).toHaveAttribute('aria-pressed', 'true');
    expect(new URL(page.url()).searchParams.get('sort')).toBe('bytes_rate');
    await expect(page.getByTestId('sort-produced')).toContainText('Débit produit');
    await labelled(page, 'topics sorted on the bytes/s', 3);

    await page.goto('/c/demo/org?tab=families&as=table');
    await expect(page.locator('tr', { hasText: 'clickstream' }).first().locator('[data-col="produced"]').getByTestId('volume')).toHaveText(/^[≈≥] .*B\/s$/);
    const families = page.waitForResponse((r) => r.url().includes('/families?') && r.url().includes('sort=bytes_rate') && r.ok());
    await page.getByTestId('sort-produced-bytes').click();
    await families;
    await expect(page.getByTestId('sort-produced-bytes')).toHaveAttribute('aria-pressed', 'true');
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
    const unmeasured = page.locator('tr', { hasText: 'clickstream' }).first().locator('[data-col="produced"]').getByTestId('volume');
    await expect(unmeasured).toHaveText('—');
    await unmeasured.hover();
    await expect(page.locator('#tip-bubble')).toContainText('pas encore mesuré');
  });

  test('the head of a topic and the nodes of the flow', async ({ page }) => {
    await scenario(page);
    await page.goto('/c/demo/t/clickstream');
    await expect(page.getByTestId('topic-produced').getByTestId('volume')).toHaveText(/^≈ .*B\/s$/);
    await labelled(page, 'head of a topic', 3);
    await page.goto('/c/demo/t/audit-log');
    await expect(page.getByTestId('topic-produced').getByTestId('volume')).toHaveText('—');
    // The flow: a topic is written, a group reads, and the figure is an estimate in both; the broker nodes have none.
    await page.goto('/c/demo/flow?topic=clickstream');
    await expect(page.getByTestId('flow-node-t:clickstream').getByTestId('volume')).toHaveText(/^≈ .*B\/s$/);
    await expect(page.getByTestId('flow-node-g:clickstream-agg').getByTestId('volume')).toHaveText(/^[≈≥] .*B\/s$/);
    await expect(page.locator('[data-kind="broker"] [data-testid="volume"]')).toHaveCount(0);
    await page.getByTestId('flow-node-t:clickstream').locator('.facts').first().hover(); // the words of a middle node, not the blank beside them
    await page.getByTestId('flow-node-t:clickstream').getByTestId('volume').hover();
    await expect(page.locator('#tip-bubble')).toContainText('Estimation');
    await page.goto('/c/demo/flow');
    await expect(page.locator('[data-testid^="flow-node-f:"] [data-testid="volume"]').first()).toHaveText(/^[≈≥] .*B\/s$/);
    await labelled(page, 'flow with the bytes/s', 2);
  });

  test('the cards of the brokers: exact from an agent, estimated without', async ({ page }) => {
    test.setTimeout(120_000);
    // The cluster `agents`: the agent of broker 3 is silent, the others answer.
    await page.goto('/c/agents');
    const one = page.getByTestId('tile-produced-1');
    await expect(one).toHaveText(/^[\d,.\s  ]+ ?[KMGT]?i?B\/s$/, { timeout: 60_000 });
    await expect(one).not.toContainText('≈');
    await expect(page.getByTestId('tile-read-1')).toBeVisible();
    await one.hover();
    await expect(page.locator('#tip-bubble')).toContainText('mesurés par son agent');
    await expect(page.getByTestId('tile-produced-3')).toHaveText(/^≈ /);
    await expect(page.getByTestId('tile-read-3')).toHaveText(/^≈ /);
    await page.getByTestId('tile-read-3').hover();
    await expect(page.locator('#tip-bubble')).toContainText('estimés d’après la hausse des positions');
    await expect(page.getByTestId('broker-agent-mute-3')).toBeVisible();
    await labelled(page, 'brokers with agents', 3);

    // A cluster without any agent: what it takes in is an estimate.
    await page.goto('/c/demo');
    await expect(page.getByTestId('tile-produced-1')).toHaveText(/^≈ /, { timeout: 60_000 });
    // `demo` reads from the replica of the rack: no read is estimated for a leader, and the bubble says why.
    await expect(page.getByTestId('tile-read-1')).toHaveText('—');
    await page.getByTestId('tile-read-1').hover();
    await expect(page.locator('#tip-bubble')).toContainText('RackAwareReplicaSelector');
    await labelled(page, 'brokers without agents', 3);
  });
});
