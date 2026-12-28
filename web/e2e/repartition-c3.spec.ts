import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { openFilters } from './donnees-helpers';
import { covered } from './overlap';
import { showColumns } from './frame-helpers';

// The lot C3a of v31: the distribution of a topic between its partitions, the verdict on its number of partitions with its proposals, the view
// and the filter of the list, the thresholds in the settings. `split31` is the preset split31 (e2e/serve.sh): a topic for each verdict, a day of
// the ends of its partitions written in its history by web/e2e/seed, open to actions with no approval. Nothing here is run: the previews only.

const C = '/c/split31';
const LONG = 'entreprise.domaine-paiements.flux-temps-reel.transactions-interbancaires.reglements-differes.region-europe-ouest';

async function call(page: Page, method: 'GET' | 'PUT' | 'POST', path: string, data?: unknown) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  return page.request.fetch(`/api/v1${path}`, { method, data, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
}
const verdict = async (page: Page, topic: string) => (await (await call(page, 'GET', `/clusters/split31/topics/${encodeURIComponent(topic)}/distribution`)).json()).partitioning;

// The page of a person who may write the settings, and what it saves goes back to the version found (as settings-form.spec.ts does).
let baseline = 0;
async function restore(page: Page) {
  const now = (await (await call(page, 'GET', '/settings')).json()).saved as number;
  if (baseline && now !== baseline) {
    const body = { base_version: now, comment: 'e2e: back to the version found' };
    const shown = await (await call(page, 'POST', `/settings/versions/${baseline}/rollback`, { ...body, dry_run: true })).json();
    const r = await call(page, 'POST', `/settings/versions/${baseline}/rollback`, { ...body, confirm_weaker: true, confirmed: shown.weaker ?? [] });
    expect(r.status(), await r.text()).toBe(200);
  }
}

test.describe('seuils', () => {
  test('a threshold changed in the form changes the verdict of clics.web without a restart', async ({ page }) => {
    await login(page, 'supa');
    baseline = (await (await call(page, 'GET', '/settings')).json()).saved as number;
    // A partition of clics.web receives more than 5 MiB/s: under partitioned by its rate.
    const before = await verdict(page, 'clics.web');
    expect(before.verdict).toBe('under');
    expect(before.reasons.map((r: { kind: string }) => r.kind)).toContain('rate');
    await page.goto('/settings?section=alerts&edit=1');
    await expect(page.getByTestId('settings-form')).toBeVisible();
    const group = page.getByTestId('settings-group:split');
    await expect(group).toBeVisible();
    await group.locator('summary').click();
    const field = page.getByTestId('settings-field:partitioning.under_rate');
    await expect(field).toBeVisible();
    // The form shows MiB/s, the file keeps bytes.
    await field.fill('1000');
    await expect(page.getByTestId('settings-form-errors')).toHaveCount(0);
    await page.getByTestId('settings-form-diff').click();
    await expect(page.getByTestId('settings-valid')).toBeVisible();
    await page.getByLabel('Commentaire').fill('e2e: a threshold of the partitioning');
    await page.getByRole('button', { name: /Enregistrer la version/ }).click();
    await expect(page.getByTestId('settings-saved')).toBeVisible();
    const after = await verdict(page, 'clics.web');
    expect(after.thresholds.under_rate).toBe(1000 * 1048576);
    expect(after.reasons.map((r: { kind: string }) => r.kind)).not.toContain('rate');
    await restore(page);
    expect((await verdict(page, 'clics.web')).reasons.map((r: { kind: string }) => r.kind)).toContain('rate');
  });
});

const topicUrl = (name: string, extra = '') => `${C}/t/${encodeURIComponent(name)}?tab=partitions&by=size${extra}`;
const splitUrl = (name: string) => topicUrl(name, '&lu=split');

test.describe('répartition', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('a topic with a heavy partition: the phrase, the four axes, a line per partition, the brokers and the curves', async ({ page }) => {
    await page.goto(topicUrl('commandes.validees'));
    await expect(page.getByTestId('topic-parts-top-verdict')).toContainText('p0');
    await expect(page.getByTestId('topic-parts-skew')).toContainText('×');
    for (const k of ['size', 'rate', 'read', 'lag']) await expect(page.getByTestId(`topic-parts-by-${k}`)).toBeVisible();
    await page.getByTestId('topic-parts-by-rate').click();
    await expect(page.locator('[data-testid^="partition-row-"]')).toHaveCount(12);
    await expect(page.locator('[data-testid^="topic-broker-"]').first()).toBeVisible();
    await expect(page.getByTestId('topic-partitions')).toContainText('Copies et leaders par broker');
    await expect(page.getByTestId('partition-history-0')).toHaveAttribute('href', /(?=.*tab=activity)(?=.*view=curves)(?=.*partition=0)/);
    await expect(page.getByTestId('dist-explain')).toContainText('clé dominante');
  });

  test('the rebalance limited to the topic is the gesture that exists, opened from the block', async ({ page }) => {
    await page.goto(topicUrl('hors-regle.demandes'));
    await page.getByTestId('dist-rebalance-action').click();
    await expect(page.getByTestId('action-panel')).toBeVisible();
    // The scope is the topic, not the whole cluster.
    await expect(page.getByTestId('scope-pick-topics')).toBeVisible();
    await expect(page.getByTestId('scope-topic-hors-regle.demandes')).toBeVisible();
  });

  test('400 partitions are a square each, the first sixty of the table those to look at; one partition says why nothing is to be done', async ({ page }) => {
    await page.goto(topicUrl('gros.volume'));
    await expect(page.getByTestId('topic-parts-top-verdict')).toBeVisible();
    await expect(page.locator('[data-testid^="partition-row-"]')).toHaveCount(400);
    await page.getByTestId('topic-parts-form-table').click();
    await expect(page.locator('[data-testid^="partition-row-"]')).toHaveCount(60);
    await expect(page.getByTestId('partitions-show-all')).toBeVisible();
    await page.goto(topicUrl('fraude.alertes'));
    await expect(page.getByTestId('topic-parts-advice').first()).toContainText('il faut deux partitions');
  });

  test('a long name opens and the rule of the racks is named above the drawing', async ({ page }) => {
    await page.goto(topicUrl('hors-regle.demandes'));
    await expect(page.getByTestId('topic-parts-said')).toContainText('même rack');
    await page.goto(topicUrl(LONG));
    await expect(page.getByTestId('topic-partitions').locator('svg.draw')).toBeVisible();
  });

  test('at a date with no capture, the server says there is nothing, and gives no verdict', async ({ page }) => {
    // The server has just started: no capture an hour ago. (The placement and the size without a verdict, at a date that has a capture, are checked in Go.)
    const r = await call(page, 'GET', `/clusters/split31/topics/commandes.validees/distribution?at=${Date.now() - 3600_000}`);
    expect(r.status()).toBe(404);
  });
});

test.describe('découpage', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('under partitioned: its reasons with the thresholds, the proposal, and the slider set on it', async ({ page }) => {
    await page.goto(splitUrl('clics.web'));
    const v = page.getByTestId('topic-split');
    await expect(v).toHaveAttribute('data-verdict', 'under');
    await expect(page.getByTestId('split-reasons')).toContainText('seuil réglé');
    const said = (await page.getByTestId('split-proposal').innerText()).match(/de 6 à (\d+) partitions/);
    expect(said, 'a proposal from 6 partitions').not.toBeNull();
    const to = said![1];
    expect(Number(to) % 12).toBe(0);
    await expect(page.getByTestId('split-calc')).toContainText('Calcul');
    await page.getByTestId('split-go-add').click();
    await expect(page.getByTestId('action-total')).toBeVisible();
    await expect(page.getByTestId('action-panel')).toContainText(to);
  });

  test('over partitioned: a load for the brokers, the four steps, the copy at 12 partitions', async ({ page }) => {
    await page.goto(splitUrl('audit.connexions'));
    await expect(page.getByTestId('topic-split')).toHaveAttribute('data-verdict', 'over');
    await expect(page.getByTestId('split-shares')).toContainText('réplicas du cluster');
    await expect(page.getByTestId('split-steps').locator('li')).toHaveCount(4);
    await page.getByTestId('split-go-copy').click();
    await expect(page.getByTestId('copy-count')).toHaveValue('12');
    await page.getByTestId('copy-name').fill('audit.connexions.v2');
    await expect(page.getByTestId('copy-differ')).toBeVisible();
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('plan-copy')).toContainText('12');
  });

  test('compacted and co-partitioned: only a new topic, the two reasons written', async ({ page }) => {
    test.setTimeout(150_000);
    for (const name of ['profils.clients', 'profils.evenements']) {
      // The group of the profiles has to be seen growing over a window of readings (one a second here), and the verdicts are made again
      // once a minute at most (partRefresh): the verdict comes within two minutes.
      await expect.poll(async () => JSON.stringify((await verdict(page, name)).verdict), { timeout: 120_000, intervals: [2000] }).toBe('"under"');
      const d = await verdict(page, name);
      await page.goto(splitUrl(name));
      await expect(page.getByTestId('topic-split')).toBeVisible();
      expect(d.proposal.kind).toBe('new_topic');
      expect(d.proposal.warnings).toEqual(expect.arrayContaining(['compacted', 'copartitioned']));
      await expect(page.getByTestId('split-warn-compacted')).toBeVisible();
      await expect(page.getByTestId('split-warn-copartitioned')).toBeVisible();
      await expect(page.getByTestId('split-go-add')).toHaveCount(0);
      await expect(page.getByTestId('split-go-copy')).toBeVisible();
    }
  });

  test('adapted, not judged', async ({ page }) => {
    await page.goto(splitUrl('correct.equilibre'));
    await expect(page.getByTestId('topic-split')).toHaveAttribute('data-verdict', 'fine');
    await page.goto(`${C}/t/__consumer_offsets?tab=partitions&lu=split`);
    await expect(page.getByTestId('split-unknown')).toContainText('Topic technique');
  });

  test('read only: the proposal without a button, the reason said once', async ({ page }) => {
    await page.context().clearCookies();
    await login(page, 'lecteur');
    await page.goto(splitUrl('clics.web'));
    await expect(page.getByTestId('split-readonly')).toContainText('rôle opérateur');
    await expect(page.getByTestId('split-go-add')).toHaveCount(0);
  });
});

test.describe('liste et vue', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('the table has the skew and the readers, the mark of the verdict, the filter with its counts and the sort', async ({ page }) => {
    await page.goto(`${C}/org?tab=topics&as=table`);
    // The skew is one of the columns asked for, beyond the ten of the table.
    await showColumns(page, 'org-topics', 'skew');
    await expect(page.getByTestId('org-topics')).toContainText('Écart');
    await expect(page.getByTestId('org-split-mark').first()).toBeVisible();
    await openFilters(page);
    await expect(page.getByTestId('org-split-under')).toContainText('Sous-partitionnés (');
    await page.getByTestId('org-split-over').click();
    await expect(page).toHaveURL(/split=over/);
    await expect(page.getByTestId('org-topics')).toContainText('audit.connexions');
    await expect(page.getByTestId('org-topics')).not.toContainText('clics.web');
    await expect(page.getByTestId('filter-line')).toContainText('Sur-partitionnés');
    await page.goto(`${C}/org?tab=topics&sort=skew&dir=desc`);
    await expect(page.getByTestId('org-skew').first()).toContainText('×');
  });

  test('the view Découpage: the counts, the two lists, the heaviest partitions, the concentrated topics, a click opens the topic', async ({ page }) => {
    await page.goto(`${C}/org?tab=topics`);
    await page.getByTestId('org-by-split').click();
    await expect(page).toHaveURL(/by=split/);
    // One line a faulty topic, the three faults together; the counts of the right and wrong numbers at the foot.
    const line = (topic: string) => page.locator(`[data-testid="org-split-line"][data-topic="${topic}"]`);
    await expect(line('clics.web')).toBeVisible();
    await expect(line('audit.connexions')).toBeVisible();
    await expect(page.getByTestId('org-split-view')).toContainText(/bon nombre/);
    // A click chooses the topic, and its detail opens its sheet.
    await line('clics.web').click();
    await page.getByTestId('topic-detail-sheet').click();
    await expect(page).toHaveURL(/\/t\/clics\.web/);
    // The concentrated topics have no line here: the table of the topics keeps them by its filter.
    await page.goto(`${C}/org?tab=topics&as=table&split=concentrated`);
    await expect(page.getByTestId('org-topics')).toContainText('rapprochement.lots');
    // The heaviest partitions are the table of the view, sorted by its heads.
    await page.goto(`${C}/org?tab=topics&by=split&as=table`);
    const heavy = page.getByTestId('topics-heavy');
    await expect(heavy.locator('tbody tr').first()).toBeVisible();
    await page.getByTestId('sort-size').click();
    await expect(heavy.locator('th[data-head="size"]')).toHaveAttribute('aria-sort', /ascending|descending/);
    await expect(heavy.locator('tbody tr').first()).toBeVisible();
  });

  test('in a low window, no word of the topic told at length covers another', async ({ page }) => {
    for (const [width, height] of [[1440, 900], [1280, 720]]) {
      await page.setViewportSize({ width, height });
      // One topic alone, then the one chosen under the lines of a few.
      for (const q of ['clics.web', 'c']) {
        await page.goto(`${C}/org?tab=topics&by=split&q=${q}`);
        await expect(page.getByTestId('org-split-alone')).toBeVisible({ timeout: 20_000 });
        expect(await page.evaluate(covered, '[data-testid="org-split"]'), `${q} at ${width} px`).toEqual([]);
      }
    }
  });
});

async function plan(page: Page, name: string, args: Record<string, unknown>) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const tk = await page.request.post('/api/v1/me/tokens', { data: { name: `c3 ${Date.now()}` }, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
  const bearer = (await tk.json()).token;
  const r = await page.request.post('/mcp', {
    data: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: { cluster: 'split31', ...args } } },
    headers: { Authorization: `Bearer ${bearer}` },
  });
  const res = (await r.json()).result;
  expect(res.isError ?? false, res.content[0].text).toBe(false);
  const url = new URL(JSON.parse(res.content[0].text).link);
  return url.pathname + url.search;
}

test.describe('liens des plans', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('plan_topic_partitions opens the slider at the total asked, plan_topic_copy the copy at its partitions', async ({ page }) => {
    const a = await plan(page, 'plan_topic_partitions', { topic: 'clics.web', total: 24 });
    await page.goto(a);
    await expect(page.getByTestId('action-panel')).toContainText('24');
    await expect(page).not.toHaveURL(/plan=/);
    const b = await plan(page, 'plan_topic_copy', { source: 'audit.connexions', topic: 'audit.connexions.v2', partitions: 12 });
    await page.goto(b);
    await expect(page.getByTestId('copy-count')).toHaveValue('12');
    await expect(page.getByTestId('copy-name')).toHaveValue('audit.connexions.v2');
  });
});
