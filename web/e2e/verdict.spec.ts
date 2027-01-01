import { test, expect, type Page } from '@playwright/test';
import { showColumns } from './frame-helpers';
import { login } from './helpers';
import { openFilters, groupUrl } from './conso-helpers';
import { problems } from './physique-helpers';

// The verdict of a group, one word with its proofs (v16, item 3, criterion 6): the cluster `verdicts` plays the stream of
// __consumer_offsets over the preset of the same name, nine groups for the nine verdicts, replayed over 15 minutes in 30 s
// (the stuck one is told after the window of 5 minutes of its advances).

test.beforeEach(async ({ page }) => {
  await login(page);
});

/** Each group of the preset, with the verdict it has and the word of the list. */
const GROUPS = [
  ['archivage-sessions', 'retention', 'rattrapé par la rétention'],
  ['commandes-facturation', 'stuck', 'bloqué'],
  ['reporting-mensuel', 'stopped', 'arrêté'],
  ['signaux-fraude', 'hot_partition', 'partition chaude'],
  ['notifications-push', 'slow', 'lent'],
  ['suivi-livraisons', 'unsettled', 'instable'],
  ['paiements-svc', 'healthy', 'sain'],
  ['referentiel-clients', 'idle', 'inactif'],
  ['ancien-chargeur', 'unknown', 'indéterminé'],
] as const;

/** The word of a verdict that counts or filters groups: of the retention, whether messages are lost already or not. */
const kind = (verdict: string, word: string) => (verdict === 'retention' ? 'menacé par la rétention' : word);

/** The verdicts of the list, asked until the replay has made them all. */
const allJudged = (page: Page) =>
  expect
    .poll(
      async () => {
        const r = await page.request.get('/api/v1/clusters/verdicts/groups?limit=100');
        const items = ((await r.json()).items ?? []) as { name: string; verdict?: { name: string } }[];
        return Object.fromEntries(items.map((g) => [g.name, g.verdict?.name]));
      },
      { timeout: 120_000, intervals: [1000] },
    )
    .toEqual(Object.fromEntries(GROUPS.map(([name, verdict]) => [name, verdict])));

test('the list says the nine verdicts, in a column and in blocks that filter it', async ({ page }) => {
  test.setTimeout(150_000);
  await allJudged(page);
  await page.goto('/c/verdicts/org?tab=groups&as=table');
  const table = page.getByTestId('org-groups');
  await expect(table.locator('thead th')).toContainText(['Consumer group', 'État', 'État Kafka', 'Membres']);
  await expect(table.locator('thead th')).not.toContainText(['Activité']);
  await showColumns(page, 'org-groups', 'coordination', 'last_advance');
  await expect(table.locator('thead th', { hasText: 'Dernière avancée' })).toBeVisible();
  for (const [name, , word] of GROUPS) await expect(table.locator('tbody tr', { hasText: name }).locator('td[data-col="verdict"]')).toHaveText(`${word[0].toUpperCase()}${word.slice(1)}`);
  // What the verdict dates is in the last column; the server dates the groups that are in good order too (a decision of the review).
  await expect(table.locator('tbody tr', { hasText: 'commandes-facturation' }).locator('td[data-col="last_advance"]')).toContainText('il y a');
  await expect(table.locator('tbody tr', { hasText: 'paiements-svc' }).locator('td[data-col="last_advance"]')).toHaveText(/il y a/);

  // The options: the nine verdicts, each counted.
  await openFilters(page);
  await expect(page.getByTestId('org-activity')).toHaveCount(0);
  for (const [, verdict] of GROUPS) await expect(page.getByTestId(`org-verdict-${verdict}`)).toContainText('(1)');
  for (const [name, verdict, word] of GROUPS) {
    await page.goto(`/c/verdicts/org?tab=groups&as=table&verdict=${verdict}`);
    await expect(table.locator('tbody tr')).toHaveCount(1);
    await expect(table.locator('tbody tr')).toContainText(name);
    await expect(page.getByTestId(`org-verdict-${verdict}-retirer`)).toContainText(new RegExp(kind(verdict, word), 'i'));
  }
  await page.getByTestId('org-verdict-unknown-retirer').click();
  await expect(table.locator('tbody tr')).toHaveCount(9);
});

test('the card of the groups without a reader keeps its groups, says the verdict of each, and counts the stopped ones as the list does', async ({ page }) => {
  test.setTimeout(150_000);
  await allJudged(page);
  // The API: each object of the card has the verdict the list gives its group, and the issue counts them.
  const issues = (await (await page.request.get('/api/v1/clusters/verdicts/issues')).json()).items as { kind: string; by_verdict?: Record<string, number>; total: number; items: { name: string; verdict?: string }[] }[];
  const card = issues.find((i) => i.kind === 'stopped_with_lag')!;
  expect(card.total).toBe(3);
  expect(card.by_verdict).toEqual({ stopped: 1, retention: 1, unknown: 1 });
  const listed = (await (await page.request.get('/api/v1/clusters/verdicts/groups?limit=100')).json()).items as { name: string; verdict?: { name: string } }[];
  for (const o of card.items) expect(o.verdict, o.name).toBe(listed.find((g) => g.name === o.name)?.verdict?.name);
  expect(card.items.map((o) => o.name).sort()).toEqual(['ancien-chargeur', 'archivage-sessions', 'reporting-mensuel']);

  // The home: the title says the count by verdict, and each row its verdict.
  await page.goto('/c/verdicts');
  await problems(page, 'stopped_with_lag');
  const button = page.getByTestId('issue-stopped_with_lag');
  await expect(button).toContainText('3 consumer groups en retard sans lecteur : 1 arrêté, 1 menacé par la rétention, 1 indéterminé');
  const stopped = Number((await button.innerText()).match(/(\d+) arrêtés?/)![1]);
  await button.click();
  await expect(page.getByTestId('issue-verdict')).toHaveCount(3);
  for (const [name, verdict, word] of GROUPS) {
    const row = page.locator('.objects li', { hasText: name });
    if (['retention', 'stopped', 'unknown'].includes(verdict)) {
      await expect(row.getByTestId('issue-verdict')).toHaveAttribute('data-verdict', verdict);
      await expect(row.getByTestId('issue-verdict')).toHaveText(new RegExp(`^${kind(verdict, word)}$`, 'i'));
    } else await expect(row).toHaveCount(0);
  }
  // The "stopped" of the card is the "Arrêté" block of the list.
  await page.goto('/c/verdicts/org?tab=groups&as=table');
  await openFilters(page);
  await expect(page.getByTestId('org-verdict-stopped')).toContainText(`(${stopped})`);
});

test('the list sorts by verdict, the worst first, and says it when a block holds no group', async ({ page }) => {
  test.setTimeout(150_000);
  await allJudged(page);
  await page.goto('/c/verdicts/org?tab=groups&as=table&sort=verdict');
  const names = page.getByTestId('org-groups').locator('tbody tr td:first-child');
  await expect(names).toHaveText(GROUPS.map(([name]) => name));
  await page.goto('/c/verdicts/org?tab=groups&as=table&sort=verdict&dir=desc');
  await expect(names).toHaveText(GROUPS.map(([name]) => name).reverse());
  // A cluster with no stuck group.
  await page.goto('/c/banc/org?tab=groups&verdict=stuck');
  await openFilters(page);
  await expect(page.getByTestId('org-no-verdict')).toContainText('Aucun consumer group bloqué sur ce cluster.');
  await expect(page.getByTestId('org-verdict-stuck')).toContainText('(0)');
  // Another filter on: the sentence would not be true of the cluster.
  await page.goto('/c/banc/org?tab=groups&verdict=stuck&state=Stable');
  await expect(page.getByTestId('org-no-verdict')).toHaveCount(0);
  await expect(page.getByTestId('org-no-match')).toBeVisible();
});

test('the page of each group has its verdict at the head, in the colour of its gravity', async ({ page }) => {
  test.setTimeout(150_000);
  await allJudged(page);
  // 0.42: the colour of the verdict is the level the server serves for the group (one verdict per object), the worst of its
  // problems and of the judgement of its flow: to watch or to treat by its delay and its slope (a lag that grows is to treat,
  // choice A for a stopped or blocked one: to treat once the retention threatens it or past 5 min of delay for an active one).
  // These four move with the time of the reading. An idle group has nothing to read: healthy; an unknown one with a lag is judged on its delay, red from 5 min.
  // The pill says the same gravity as the verdict.
  const tone = { retention: 'bad', stuck: 'warn|bad', stopped: 'warn|bad', hot_partition: 'warn|bad', slow: 'warn|bad', unsettled: 'warn', healthy: 'ok', idle: 'ok', unknown: 'warn|bad' };
  for (const [name, verdict, word] of GROUPS) {
    // The verdict and the strip of figures are the head of the Lag pane.
    await page.goto(groupUrl('verdicts', name, 'topics'));
    // The verdict is the state of the screen (its pill, in the header), above the figures, its proofs in the bubble.
    const pill = page.getByTestId('state-pill');
    await expect(pill).toHaveText(word[0].toUpperCase() + word.slice(1));
    await expect(pill, name).toHaveAttribute('data-niveau', new RegExp(`^(?:${tone[verdict]})$`));
    await expect(pill).toHaveAttribute('title', /\n.+/);
    const [p, strip] = await Promise.all([pill.boundingBox(), page.getByRole('navigation', { name: 'Indicateurs' }).boundingBox()]);
    expect(p!.y).toBeLessThan(strip!.y);
  }
});

test('the page of a stuck group says since when, who is there, and marks the partitions that no longer advance', async ({ page }) => {
  test.setTimeout(150_000);
  await allJudged(page);
  // The head (verdict, last advance) is read on the Summary, then the view of the partitions.
  await page.goto(groupUrl('verdicts', 'commandes-facturation'));
  const pill = page.getByTestId('state-pill');
  await expect(pill).toHaveText('Bloqué');
  const bubble = page.getByRole('tooltip');
  // The delay is counted by the page from the date of the proof, not read from the English text.
  await expect(pill).toHaveAttribute('title', /Aucune position n’avance depuis (le \d\d\/\d\d à )?\d\d:\d\d sur \d+ partitions sur 6, avec [\d\s]+ messages en attente\./);
  await expect(pill).toHaveAttribute('title', /Les 3 membres sont présents et le consumer group n’est pas arrêté\s: un traitement coincé, pas un arrêt\./);
  await page.getByRole('navigation', { name: 'Indicateurs' }).getByRole('group', { name: 'Verdict' }).hover();
  await expect(bubble).toContainText('D’après __consumer_offsets');
  // The v15 banners that the verdict says are gone: no banner of a manual group on a coordinated one.
  await expect(page.getByTestId('group-manual-banner')).toHaveCount(0);
  // The last advance is a figure of the strip, in the Lag pane.
  await page.goto(groupUrl('verdicts', 'commandes-facturation', 'topics'));
  await page.getByRole('button', { name: 'commandes.validees.v3 · p0', exact: true }).click();
  const column = page.getByRole('complementary', { name: 'Colonne de droite' });
  await expect(column).toContainText('Dernière avancée');
  await expect(column).toContainText('n’avance plus');
  await page.goto('/c/verdicts/g/commandes-facturation?view=topics&sub=map&form=table');

  // The frozen partitions are those the server counts, marked on their row of the table, with their last advance.
  const summary = (await (await page.request.get('/api/v1/clusters/verdicts/groups/commandes-facturation')).json()).summary;
  const frozen = summary.stalled.length as number;
  expect(frozen).toBeGreaterThan(0);
  const stuck = page.locator('[data-testid="group-lag-row"][data-stuck="true"]');
  await expect(stuck).toHaveCount(frozen);
  await showColumns(page, 'group-lag-table', 'last', 'commit', 'member');
  await expect(stuck.first().locator('td[data-col="last"]')).toContainText('n’avance plus');
  // The column of the last advances is in the table; a member that holds frozen partitions says so on its sheet.
  await expect(page.getByTestId('group-lag-table')).toContainText('Dernière avancée');
  const holder = (await stuck.first().locator('td[data-col="member"]').textContent())!.match(/facturation-\d+/)![0];
  await page.goto('/c/verdicts/g/commandes-facturation?view=members&sub=balance');
  await page.getByTestId('balance-member').filter({ hasText: holder }).first().click();
  await expect(page.getByTestId('group-member-stuck')).toContainText('n’avance');
});

test('a group that assigns its partitions itself says its verdict, and its partition that no longer commits stays marked', async ({ page }) => {
  test.setTimeout(150_000);
  await allJudged(page);
  await page.goto(groupUrl('verdicts', 'signaux-fraude'));
  const pill = page.getByTestId('state-pill');
  await expect(pill).toHaveText('Partition chaude');
  await expect(pill).toHaveAttribute('title', /La partition 4 de signaux\.fraude porte/);
  await page.getByRole('navigation', { name: 'Indicateurs' }).getByRole('group', { name: 'Verdict' }).hover();
  await expect(page.getByRole('tooltip')).toContainText('D’après __consumer_offsets');
  await page.goto('/c/verdicts/g/signaux-fraude?view=topics&form=table');
  await expect(page.locator('[data-testid="group-lag-row"][data-stuck="true"]')).toHaveCount(1);
  // Judged on its commits, with no sentence of the v15 banners that the verdict has taken over.
  await page.goto(groupUrl('verdicts', 'ancien-chargeur'));
  await expect(pill).toHaveText('Indéterminé');
  await expect(pill).toHaveAttribute('title', /moins de deux avancées/);
  await expect(page.getByTestId('group-manual-banner')).toHaveCount(0);
});
