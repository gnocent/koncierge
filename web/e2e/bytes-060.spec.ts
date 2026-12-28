import { test, expect, type Locator, type Page } from '@playwright/test';
import { login } from './helpers';

// The bytes beside the messages in the bubbles (0.60): « msg/s » and « o/s » where the mean size of the messages is known, « msg/s » alone where it is not.
const MESSAGES = /msg\/s/;
const BYTES = /[≈≥]\s*[\d,]+\s*(o|Kio|Mio|Gio)\/s/;

// The wait below counts in the time of a test.
test.describe.configure({ timeout: 120_000 });

// The cluster `suite` is served with the 24 hours before its start, and its topic `clickstream` is written and read all the time.
test.beforeEach(async ({ page }) => {
  await login(page);
  const topics = async () => ((await (await page.request.get('/api/v1/clusters/suite/flow?level=topics')).json()).topics ?? []) as { name: string; bytes_rate?: number }[];
  await expect.poll(async () => (await topics()).find((n) => n.name === 'clickstream')?.bytes_rate ?? 0, { timeout: 60_000, intervals: [1000] }).toBeGreaterThan(0);
});

/** Walks along a drawing in time, the present first, until its bubble says it: a column may hold no message at all. */
async function walk(page: Page, area: Locator, want: RegExp): Promise<string> {
  const box = (await area.boundingBox())!;
  let said = '';
  await expect
    .poll(async () => {
      for (const part of [0.92, 0.85, 0.75, 0.6, 0.5]) {
        await page.mouse.move(box.x + box.width * part, box.y + box.height / 2, { steps: 2 });
        const bubble = page.getByTestId('readout');
        said = (await bubble.isVisible()) ? await bubble.innerText() : '';
        if (want.test(said)) return true;
      }
      return false;
    }, { timeout: 60_000 })
    .toBe(true);
  return said;
}

/** What the bubble of an element says: its words are the description of the element. */
const says = (at: Locator) => at.first().locator('[aria-description]').first();

test('the history of a topic says the bytes beside the messages under the pointer', async ({ page }) => {
  await page.goto('/c/suite/t/clickstream?tab=activity&win=1h');
  const made = page.getByTestId('frieze-made').first();
  await expect(made).toBeVisible({ timeout: 30_000 });
  expect(await walk(page, made, BYTES)).toMatch(MESSAGES);
});

test('at a past date the history of a topic says the messages only', async ({ page }) => {
  await page.goto(`/c/suite/t/clickstream?tab=activity&win=1h&at=${Date.now() - 2 * 3_600_000}`);
  const made = page.getByTestId('frieze-made').first();
  await expect(made).toBeVisible({ timeout: 30_000 });
  expect(await walk(page, made, MESSAGES)).not.toMatch(BYTES);
});

test('the activity of a consumer group says the bytes beside the messages under the pointer', async ({ page }) => {
  await page.goto('/c/suite/g/clickstream-agg?win=1h');
  const flux = page.getByTestId('activity-flux');
  await expect(flux).toBeVisible({ timeout: 30_000 });
  expect(await walk(page, flux, BYTES)).toMatch(MESSAGES);
});

test('the flow says the bytes of a topic, of a consumer group and of what is read between them', async ({ page }) => {
  await page.goto('/c/suite/flow?topic=clickstream');
  const topic = page.getByTestId('flow-topic').first();
  await expect(topic).toBeVisible({ timeout: 30_000 });
  await topic.hover();
  await expect(page.locator('#tip-bubble')).toContainText(BYTES);
  for (const it of [says(topic), says(page.getByTestId('flow-group')), page.locator('[data-anchor="lectures"]').first()]) {
    await expect(it).toHaveAttribute('aria-description', MESSAGES);
    await expect(it).toHaveAttribute('aria-description', BYTES);
  }
});

test('by broker and end to end, the flow says the bytes of the brokers, of the consumers and of the consumer groups', async ({ page }) => {
  await page.goto('/c/suite/flow?view=physical');
  const lines = new RegExp(['produits', 'lus', 'recopiés'].map((w) => `msg/s, ${BYTES.source} ${w}`).join('[^]*'));
  await expect(says(page.getByTestId('flow-broker'))).toHaveAttribute('aria-description', lines, { timeout: 30_000 });
  await page.goto('/c/suite/flow?view=path');
  await expect(page.getByTestId('flow-path')).toBeVisible({ timeout: 30_000 });
  for (const id of ['flow-path-topic', 'flow-path-broker', 'flow-path-consumer', 'flow-path-group']) {
    // Some of them carry nothing: one at least says its bytes, after its messages.
    await expect.poll(async () => (await page.getByTestId(id).locator('[aria-description]').evaluateAll((l) => l.map((e) => e.getAttribute('aria-description') ?? ''))).some((w) => /msg\/s, [≈≥]/.test(w)), { message: id, timeout: 20_000 }).toBe(true);
  }
});

test('in the tables of the flow, a rate says its bytes in its bubble', async ({ page }) => {
  for (const [at, name] of [['?level=topics&as=table', 'clickstream'], ['?view=path&as=table', 'clickstream'], ['?view=physical&as=table', '']]) {
    await page.goto(`/c/suite/flow${at}`);
    const table = page.getByTestId('flow-table');
    await expect(table).toBeVisible({ timeout: 30_000 });
    const row = name ? table.locator('tr', { hasText: name }) : table;
    await expect(row.locator('[aria-description*="msg/s, "]').first(), at).toHaveAttribute('aria-description', BYTES);
  }
});
