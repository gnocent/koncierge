import { test, expect, type Page } from '@playwright/test';
import { issue, login } from './helpers';
import { brokerAct, problems } from './physique-helpers';

// A reading of the cluster that lacks topics and partitions another broker still holds (v19, step C3b). `partial` is
// `small` read in full for ten seconds, then without four topics (16 partitions of them) for good, with a second opinion that
// still holds them (see serve.sh): the problem on the home, the placement previews refused with 409 reading_incomplete, and
// the action that names its topic let through. It is open to actions for their previews only, nothing is run there.

// Set ASIDE_SHOTS to a folder to keep the captures of the human pass there.
async function shot(page: Page, name: string) {
  const dir = process.env.ASIDE_SHOTS;
  if (dir) await page.screenshot({ path: `${dir}/${name}.png` });
}

test.beforeEach(async ({ page }) => {
  test.setTimeout(150_000);
  await login(page);
});

/** Waits until the collection says the reading incomplete, and gives what the server says of it. */
async function incomplete(page: Page): Promise<{ topics: number; partitions: number; broker?: number }> {
  let found: { topics: number; partitions: number; broker?: number } | undefined;
  await expect
    .poll(
      async () => {
        const r = await page.request.get('/api/v1/clusters/partial/issues');
        if (!r.ok()) return false;
        found = ((await r.json()).items as { kind: string; reading?: { topics: number; partitions: number; broker?: number } }[] | undefined)?.find((i) => i.kind === 'reading_incomplete')?.reading;
        return !!found;
      },
      { timeout: 90_000, intervals: [1000] },
    )
    .toBe(true);
  return found as { topics: number; partitions: number; broker?: number };
}

async function plan(page: Page, body: Record<string, unknown>) {
  const csrf = ((await (await page.request.get('/api/v1/session')).json()).csrf as string) ?? '';
  return page.request.post('/api/v1/clusters/partial/actions/plan', { data: body, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf } });
}

test('the home says that the reading is incomplete, with what it lacks and the broker that still knows it', async ({ page }) => {
  const lack = await incomplete(page);
  expect(lack).toEqual({ topics: 4, partitions: 16, broker: 1 });

  await page.goto('/c/partial');
  // The head of the map does not say that nothing is missing.
  await expect(page.getByTestId('summary-band')).toContainText('Lecture du cluster incomplète', { timeout: 90_000 });
  await expect(page.getByTestId('summary-band')).not.toContainText('rien ne manque');
  await problems(page, 'reading_incomplete');
  const card = issue(page, 'reading_incomplete');
  await expect(card).toHaveCount(1);
  await expect(card).toContainText('Lecture du cluster incomplète');
  await shot(page, '02a-lecture-incomplete-accueil');

  // Its bubble says what it means for the previews and what to do.
  await card.hover();
  await expect(page.locator('#tip-bubble')).toContainText('refusés tant que cela dure');
  await expect(page.locator('#tip-bubble')).toContainText('Attendez');

  // Opened, it says what is lacking.
  await card.click();
  const panel = page.getByTestId('issues-panel');
  await expect(panel).toContainText('4 topics concernés');
  await expect(panel).toContainText('16 partitions manquantes');
  await expect(panel).toContainText('le broker 1 les connaît encore');
  await shot(page, '02b-lecture-incomplete-deplie');
});

test('the preview of a drain is refused with its message, and so is the one of the server', async ({ page }) => {
  await incomplete(page);

  await page.goto('/c/partial/b/1');
  await brokerAct(page, 'broker-drain-action');
  await page.getByTestId('action-preview-button').click();
  const error = page.getByTestId('action-error');
  await expect(error).toContainText('La lecture du cluster est incomplète');
  await expect(error).toContainText('Rien n’a été écrit');
  await expect(page.getByTestId('action-preview')).toHaveCount(0);
  await expect(page.getByTestId('action-confirm')).toHaveCount(0);
  await shot(page, '02c-lecture-incomplete-apercu-refuse');

  // The server says it in its own words: 409 and its code, for a neighbour kind too.
  for (const body of [{ kind: 'placement.drain', broker: 1 }, { kind: 'placement.rebalance' }]) {
    const r = await plan(page, body);
    expect(r.status(), body.kind).toBe(409);
    expect((await r.json()).code, body.kind).toBe('reading_incomplete');
  }
});

test('the preview of an action that names its topic is not refused', async ({ page }) => {
  await incomplete(page);

  const r = await plan(page, { kind: 'topic.config', topic: 'orders', config: { 'retention.ms': '3600000' } });
  expect(r.status()).toBe(200);
  expect((await r.json()).kind).toBe('topic.config');
});
