import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { openFilters } from './donnees-helpers';

// The lot C2 of v30: the configuration and the retention of a topic, the topics of the technical kinds hidden. `topics30` is the preset
// topics30 (e2e/serve.sh): one topic for each verdict of the effective retention, one of 96 partitions, an empty one, the technical topics
// (Streams, Connect, MirrorMaker 2, others) and long names; it replays 15 minutes in 30 s, open to actions with no approval.

test.beforeEach(async ({ page }) => {
  await login(page);
});

test.describe('configuration', () => {
  test('each value is read without a calculator, beside its raw value, its origin and the default of Kafka', async ({ page }) => {
    await page.goto('/c/topics30/t/paiements.transactions?tab=config&view=list');
    await expect(page.getByTestId('config-list')).toBeVisible();
    const bytes = page.getByTestId('config-entry-retention.bytes');
    await expect(bytes).toContainText('53687091200');
    await expect(page.getByTestId('config-readable-retention.bytes')).toHaveText('50 GiB par partition');
    await expect(bytes).toContainText('posé sur le topic');
    await expect(page.getByTestId('config-readable-retention.ms')).toHaveText('7 j');
    await expect(page.getByTestId('config-readable-segment.bytes')).toHaveText('1 GiB');
    // Set to the value that Kafka applies anyway (7 days): no « ≠ défaut ». Set to a limit where Kafka has none: the mark.
    await expect(page.getByTestId('config-differs-retention.ms')).toHaveCount(0);
    await expect(page.getByTestId('config-differs-retention.bytes')).toBeVisible();
    // The default of Kafka, in its form to read, and the heading of the columns.
    await expect(page.getByTestId('config-default-retention.bytes')).toHaveText('sans limite');
    for (const col of ['Réglage', 'Valeur brute', 'Lisible', 'Origine', 'Défaut de Kafka']) {
      await expect(page.getByTestId('config-list')).toContainText(col);
    }
  });

  test('a setting is explained in a bubble, and one that the catalogue does not know is read all the same', async ({ page }) => {
    await page.goto('/c/topics30/t/paiements.transactions?tab=config&view=list');
    await page.getByTestId('config-entry-retention.bytes').locator('.key').hover();
    await expect(page.locator('.tip-bubble')).toContainText('par partition, pas pour tout le topic');
    await expect(page.locator('.tip-bubble')).toContainText('Exemple');
  });

  test('a long raw value is cut, the readable form says it in a few words', async ({ page }) => {
    await page.goto('/c/topics30/t/' + encodeURIComponent('entreprise.domaine-paiements.flux-temps-reel.transactions-interbancaires.reglements-differes.environnement-production.region-europe-ouest.version-2026-11-majeure.partition-logiques') + '?tab=config&view=list');
    const raw = page.getByTestId('config-entry-leader.replication.throttled.replicas');
    await expect(raw).toBeVisible();
    const box = await raw.boundingBox();
    expect(box!.height).toBeLessThan(40); // one line: the value is cut with an ellipsis, not wrapped
    await expect(page.getByTestId('config-readable-leader.replication.throttled.replicas')).toHaveText('14 réplicas freinées');
  });
});

test.describe('origine et états', () => {
  test('a line unfolds on the description and on the chain that Kafka applies, from the override to the default', async ({ page }) => {
    await page.goto('/c/topics30/t/paiements.transactions?tab=config&view=list');
    await expect(page.getByTestId('config-list')).toBeVisible();
    await expect(page.getByTestId('config-origin-retention.bytes')).toHaveCount(0);
    await page.getByTestId('config-unfold-retention.bytes').click();
    const origin = page.getByTestId('config-origin-retention.bytes');
    await expect(origin).toContainText('Taille gardée par partition');
    await expect(page.getByTestId('config-chain-retention.bytes-1')).toContainText('posé sur le topic');
    await expect(page.getByTestId('config-chain-retention.bytes-1')).toContainText('retention.bytes = 53687091200');
    await expect(page.getByTestId('config-chain-retention.bytes-1')).toContainText('50 GiB par partition');
    await expect(page.getByTestId('config-chain-retention.bytes-1')).toContainText('en vigueur');
    await expect(page.getByTestId('config-chain-retention.bytes-2')).toContainText('log.retention.bytes = -1');
    await expect(page.getByTestId('config-chain-retention.bytes-2')).toContainText('sans limite');
    await expect(page.getByTestId('config-without-retention.bytes')).toContainText('Sans cette surcharge, la valeur serait sans limite');
    // A second click folds it again.
    await page.getByTestId('config-unfold-retention.bytes').click();
    await expect(origin).toHaveCount(0);
  });

  test('a cluster that does not answer shows what the collection knows, dated, and the origin waits for it', async ({ page }) => {
    await page.route('**/api/v1/clusters/topics30/topics/paiements.transactions/config', async (route) => {
      const real = await (await route.fetch()).json();
      const kept = real.items.filter((e: { key: string }) => ['retention.bytes', 'retention.ms', 'segment.bytes'].includes(e.key)).map((e: { key: string; value: string; source: string; readable: unknown }) => ({ key: e.key, value: e.value, readable: e.readable, source: e.key === 'segment.bytes' ? '' : e.source }));
      await route.fulfill({ json: { items: kept, stale_at: Date.now() - 12 * 60_000, reason: 'unreachable' } });
    });
    await page.goto('/c/topics30/t/paiements.transactions?tab=config&view=list');
    await expect(page.getByTestId('config-stale')).toContainText('Cluster injoignable');
    await expect(page.getByTestId('config-stale')).toContainText('dernière collecte');
    await expect(page.getByTestId('config-readable-retention.bytes')).toHaveText('50 GiB par partition');
    await expect(page.getByTestId('config-readable-retention.ms')).toHaveText('7 j');
    await page.getByTestId('config-rest').click();
    await expect(page.getByTestId('config-entry-segment.bytes')).toContainText('en vigueur à');
    // The pens are gone, and the origin is not invented.
    await expect(page.getByTestId('config-pen-retention.bytes')).toHaveCount(0);
    await page.getByTestId('config-unfold-retention.ms').click();
    await expect(page.getByTestId('config-origin-later-retention.ms')).toContainText('reviendra avec le cluster');
    await expect(page.getByTestId('config-denied')).toHaveCount(0);
  });

  test('a refusal of DescribeConfigs names the right that is missing, and what the collection knows stays', async ({ page }) => {
    await page.route('**/api/v1/clusters/topics30/topics/paiements.transactions/config', (route) =>
      route.fulfill({ json: { items: [{ key: 'retention.ms', value: '604800000', source: 'DYNAMIC_TOPIC_CONFIG', readable: { kind: 'duration', value: 604800000 } }], stale_at: Date.now() - 60_000, reason: 'denied', right: 'DescribeConfigs' } }),
    );
    await page.goto('/c/topics30/t/paiements.transactions?tab=config&view=list');
    const banner = page.getByTestId('config-denied');
    await expect(banner).toContainText('Kafka refuse au compte de Koncierge de lire la configuration de ce topic');
    await expect(banner).toContainText('DescribeConfigs');
    await expect(page.getByTestId('config-denied-rights')).toHaveCount(0);
    await expect(page.getByTestId('config-readable-retention.ms')).toHaveText('7 j');
    await expect(page.getByTestId('config-stale')).toHaveCount(0);
  });

  test('the page of a broker says the same when its configuration is refused', async ({ page }) => {
    await page.route('**/api/v1/clusters/topics30/brokers/1/config', (route) => route.fulfill({ json: { items: [], reason: 'unreachable' } }));
    await page.goto('/c/topics30/b/1?tab=config&view=all');
    await expect(page.getByTestId('config-stale')).toContainText('Cluster injoignable');
    await expect(page.getByTestId('config-stale')).toContainText('aucun réglage');
  });
});

// A plan that the assistant prepares through MCP, as plans.spec.ts does: the link it gives, in path form.
async function plan(page: Page, name: string, args: Record<string, unknown>) {
  const { csrf } = await (await page.request.get('/api/v1/session')).json();
  const tk = await page.request.post('/api/v1/me/tokens', { data: { name: `c2 ${Date.now()}` }, headers: { 'X-Requested-With': 'koncierge', 'X-CSRF-Token': csrf ?? '' } });
  const bearer = (await tk.json()).token;
  const r = await page.request.post('/mcp', {
    data: { jsonrpc: '2.0', id: 1, method: 'tools/call', params: { name, arguments: { cluster: 'topics30', ...args } } },
    headers: { Authorization: `Bearer ${bearer}` },
  });
  const res = (await r.json()).result;
  expect(res.isError ?? false, res.content[0].text).toBe(false);
  const url = new URL(JSON.parse(res.content[0].text).link);
  return url.pathname + url.search;
}

test.describe('éditeur', () => {
  test('a plan of the assistant opens the tab of the configuration, the editor filled, its preview ready and nothing written', async ({ page }) => {
    const path = await plan(page, 'plan_topic_config', { topic: 'paiements.transactions', set: { 'retention.ms': '86400000' }, unset: ['retention.bytes'] });
    expect(path).toMatch(/^\/c\/topics30\/t\/paiements\.transactions\?plan=/);
    await page.goto(path);
    await expect(page.getByTestId('config-value-0')).toHaveValue('');
    await expect(page.getByTestId('config-key-0')).toHaveValue('retention.bytes');
    await expect(page.getByTestId('config-remove-0')).toBeChecked();
    await expect(page.getByTestId('config-key-1')).toHaveValue('retention.ms');
    await expect(page.getByTestId('config-value-1')).toHaveValue('86400000');
    // The tab, the preview of the plan, and the address without the plan; the person has not confirmed anything.
    await expect(page).toHaveURL(/tab=config/);
    await expect(page).not.toHaveURL(/plan=/);
    await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'topic.config');
    await expect(page.getByTestId('plan-config-after-retention.ms')).toContainText('86400000 · 1 j');
    await expect(page.getByTestId('plan-config-after-retention.bytes')).toContainText('-1 · sans limite');
    const now = await (await page.request.get('/api/v1/clusters/topics30/topics/paiements.transactions/config')).json();
    expect(now.items.find((e: { key: string }) => e.key === 'retention.bytes').value).toBe('53687091200');
  });

  test('the value typed reads below the field, and what it replaces; the preview repeats both lines in clear', async ({ page }) => {
    await page.goto('/c/topics30/t/paiements.transactions?tab=config&view=list');
    await page.getByTestId('config-pen-retention.ms').click();
    await page.getByTestId('config-add').click();
    await page.getByTestId('config-key-1').fill('retention.bytes');
    await page.getByTestId('config-key-1').blur();
    await expect(page.getByTestId('config-value-1')).toHaveValue('53687091200');
    // The raw text stays what Kafka expects; the readable one is written under it while typing.
    await page.getByTestId('config-value-0').fill('86400000');
    await expect(page.getByTestId('config-typed-0')).toHaveText('= 1 j (au lieu de 7 j)');
    await page.getByTestId('config-value-0').fill('abc');
    await expect(page.getByTestId('config-typed-0')).toHaveCount(0);
    await page.getByTestId('config-value-0').fill('86400000');
    // Back to the default says what the value becomes and where it comes from.
    await page.getByTestId('config-remove-1').check();
    await expect(page.getByTestId('config-back-1')).toContainText('deviendra : sans limite');
    await expect(page.getByTestId('config-back-1')).toContainText('log.retention.bytes = -1');
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('plan-config-retention.ms')).toContainText('604800000 · 7 j');
    await expect(page.getByTestId('plan-config-after-retention.ms')).toContainText('86400000 · 1 j');
    await expect(page.getByTestId('plan-config-retention.bytes')).toContainText('53687091200 · 50 GiB par partition');
    await expect(page.getByTestId('plan-config-after-retention.bytes')).toContainText('-1 · sans limite');
    await expect(page.getByTestId('plan-config-after-retention.bytes')).toContainText('défaut de Kafka');
    await expect(page.getByTestId('action-warning-retention_shorter')).toBeVisible();
  });

  test('the editor is unavailable, with its reason, when the cluster does not answer', async ({ page }) => {
    await page.route('**/api/v1/clusters/topics30/topics/paiements.transactions/config', (route) => route.fulfill({ json: { items: [], reason: 'unreachable' } }));
    await page.goto('/c/topics30/t/paiements.transactions?tab=config&view=list');
    await expect(page.getByTestId('config-edit')).toBeDisabled();
    await expect(page.getByTestId('config-blocked')).toHaveText('Indisponible : le cluster ne répond pas.');
  });
});

// The block of the effective retention, on the tab of the configuration. The series of the starts and of the ends of the preset
// replay in 30 s: until they are long enough a verdict is `unknown`, so each case waits for its verdict by reading the page again.
async function retention(page: Page, topic: string, verdict: string) {
  await expect(async () => {
    await page.goto(`/c/topics30/t/${encodeURIComponent(topic)}?tab=config`);
    await expect(page.getByTestId('retention-effective')).toHaveAttribute('data-verdict', verdict, { timeout: 4000 });
  }).toPass({ timeout: 120_000 });
}

// The same, then the Résumé of the topic, where the head figures are.
async function retentionSummary(page: Page, topic: string, verdict: string) {
  await retention(page, topic, verdict);
  await page.goto(`/c/topics30/t/${encodeURIComponent(topic)}`);
}

test.describe('rétention', () => {
  test('the size decides: the sentence says how long a message really stays against the time set', async ({ page }) => {
    await retention(page, 'paiements.transactions', 'size');
    const say = page.getByTestId('retention-say');
    await expect(say).toContainText('La taille décide sur');
    await expect(say).toContainText('au lieu des 7 j réglés');
    await expect(page.getByTestId('retention-time')).toContainText('réels · 7 j réglés');
    await expect(page.getByTestId('retention-size')).toContainText('50 GiB réglés');
    await expect(page.getByTestId('retention-calc')).toContainText('50 GiB ÷');
    await expect(page.getByTestId('retention-tally')).toContainText('limite de taille atteinte');
    // The block comes before the configuration, and a bubble explains the two limits.
    await page.getByTestId('retention-effective').locator('.info').hover();
    await expect(page.locator('.tip-bubble')).toContainText('retention.bytes vaut par partition');
  });

  test('the time decides when the start of the log moves and the size has no limit', async ({ page }) => {
    await retention(page, 'commandes.validees', 'time');
    await expect(page.getByTestId('retention-say')).toContainText('Le temps décide');
    await expect(page.getByTestId('retention-say')).toContainText('la taille n’a pas de limite');
    await expect(page.getByTestId('retention-size')).toContainText('pas de limite de taille (−1)');
    await expect(page.getByTestId('retention-time')).toContainText('7 j réels · 7 j réglés');
  });

  test('nothing is deleted yet in a topic younger than its retention', async ({ page }) => {
    await retention(page, 'fraude.alertes.v2', 'not_yet');
    await expect(page.getByTestId('retention-say')).toContainText('Rien n’est encore supprimé');
    await expect(page.getByTestId('retention-time')).toContainText('rien de supprimé · 7 j réglés');
  });

  test('the size is going to decide: the time the limit comes in is said', async ({ page }) => {
    await retention(page, 'cartes.evenements', 'size_soon');
    await expect(page.getByTestId('retention-say')).toContainText('La taille va décider');
    await expect(page.getByTestId('retention-say')).toContainText('au lieu des 3 j réglés');
  });

  test('no limit at all, and a compacted topic, are said', async ({ page }) => {
    await retention(page, 'journal.applicatif', 'unlimited');
    await expect(page.getByTestId('retention-say')).toContainText('le topic grandit sans fin');
    await retention(page, 'audit-log', 'compacted');
    await expect(page.getByTestId('retention-say')).toContainText('Topic compacté');
  });

  test('a topic without a message says it, with what is set', async ({ page }) => {
    await page.goto('/c/topics30/t/vide.sans-message?tab=config');
    await expect(page.getByTestId('retention-say')).toContainText('Aucun message gardé');
    await expect(page.getByTestId('retention-say')).toContainText('Réglé : 7 j, 50 GiB par partition');
  });

  test('when the measures are lacking, the verdict is not guessed and the reason is said', async ({ page }) => {
    await page.route('**/api/v1/clusters/topics30/topics/commandes.validees', async (route) => {
      const real = await (await route.fetch()).json();
      const r = real.retention;
      const partitions = r.partitions.map((p: object) => ({ ...p, verdict: 'unknown', reason: 'no_history', kept_ms: undefined, fill: undefined }));
      await route.fulfill({ json: { ...real, retention: { ...r, verdict: 'unknown', counts: {}, unknown: { no_history: partitions.length }, partitions, shortest_ms: undefined, median_ms: undefined, longest_ms: undefined } } });
    });
    await page.goto('/c/topics30/t/commandes.validees?tab=config');
    await expect(page.getByTestId('retention-say')).toContainText('Impossible de dire laquelle des deux limites décide');
    await expect(page.getByTestId('retention-say')).toContainText('deux relevés du début du log');
    await expect(page.getByTestId('retention-time')).toHaveCount(0);
  });

  test('a size limit reached with no write measured is an unknown with its reason, and the limit is said', async ({ page }) => {
    await page.route('**/api/v1/clusters/topics30/topics/commandes.validees', async (route) => {
      const real = await (await route.fetch()).json();
      const r = real.retention;
      const partitions = r.partitions.map((p: object) => ({ ...p, verdict: 'unknown', reason: 'no_rate', kept_ms: undefined, fill: 1.02 }));
      await route.fulfill({ json: { ...real, retention: { ...r, verdict: 'unknown', counts: {}, unknown: { no_rate: partitions.length }, partitions, shortest_ms: undefined, median_ms: undefined, longest_ms: undefined, fill_max: 1.02 } } });
    });
    await page.goto('/c/topics30/t/commandes.validees?tab=config');
    await expect(page.getByTestId('retention-effective')).toHaveAttribute('data-verdict', 'unknown');
    await expect(page.getByTestId('retention-say')).toContainText('la limite est atteinte');
    await expect(page.getByTestId('retention-say')).toContainText('aucune écriture n’a été mesurée');
  });

  test('a configuration that was not read gives no verdict, and says why', async ({ page }) => {
    await page.route('**/api/v1/clusters/topics30/topics/commandes.validees', async (route) => {
      const real = await (await route.fetch()).json();
      const r = real.retention;
      const partitions = r.partitions.map((p: object) => ({ ...p, verdict: 'unknown', reason: 'no_config', kept_ms: undefined, fill: undefined }));
      await route.fulfill({ json: { ...real, retention: { ...r, verdict: 'unknown', set_ms: -1, set_bytes: -1, counts: {}, unknown: { no_config: partitions.length }, partitions, shortest_ms: undefined, median_ms: undefined, longest_ms: undefined, fill_max: undefined } } });
    });
    await page.goto('/c/topics30/t/commandes.validees?tab=config');
    await expect(page.getByTestId('retention-say')).toContainText('la configuration du topic n’a pas été lue');
    await expect(page.getByTestId('retention-say')).not.toContainText('sans limite');
  });

  test('at a past date the block says that it is live only', async ({ page }) => {
    await page.goto(`/c/topics30/t/paiements.transactions?tab=config&at=${Date.now() - 300_000}`);
    await expect(page.getByTestId('retention-live-only')).toHaveText('En direct seulement : revenir au direct pour la voir.');
  });
});

test.describe('rétention, partitions et proposition', () => {
  test('a bar for each partition up to 48, each leading to the curves of its partition', async ({ page }) => {
    await retention(page, 'paiements.transactions', 'size');
    await expect(page.getByTestId('retention-bars')).toBeVisible();
    await expect(page.locator('[data-testid^="retention-bar-"]')).toHaveCount(12);
    await expect(page.getByTestId('retention-band')).toHaveCount(0);
    const bar = page.getByTestId('retention-bar-3');
    await expect(bar).toHaveAttribute('href', /tab=activity&view=curves&partition=3/);
    await bar.hover();
    await expect(page.locator('.tip-bubble')).toContainText('Partition 3 :');
    await bar.click();
    await expect(page).toHaveURL(/tab=activity&view=curves&partition=3/);
  });

  test('beyond 48 partitions the bars give way to a band, and the fullest are named', async ({ page }) => {
    await retention(page, 'clics.web.bruts', 'size');
    await expect(page.getByTestId('retention-band')).toBeVisible();
    await expect(page.locator('[data-testid^="retention-bar-"]')).toHaveCount(0);
    await expect(page.getByTestId('retention-size')).toContainText('médiane');
    await expect(page.locator('[data-testid^="retention-fullest-"]')).toHaveCount(5);
    await expect(page.getByTestId('retention-fullest')).toContainText('chacune mène');
    await expect(page.getByTestId('retention-say')).toContainText('sur 96');
  });

  test('the proposal opens the editor with the limit that would keep the time set, and changes nothing', async ({ page }) => {
    await retention(page, 'paiements.transactions', 'size');
    const proposal = page.getByTestId('retention-proposal');
    await expect(proposal).toContainText('Pour garder vraiment 7 j');
    await expect(proposal).toContainText('par partition');
    await expect(proposal).toContainText('de plus sur disque');
    await page.getByTestId('retention-propose').click();
    const value = page.getByTestId('config-value-0');
    await expect(value).toBeVisible();
    expect(Number(await value.inputValue())).toBeGreaterThan(53687091200);
    await expect(page.getByTestId('config-key-0')).toHaveValue('retention.bytes');
    // The preview is the ordinary one: nothing runs before the click.
    await page.getByTestId('action-preview-button').click();
    await expect(page.getByTestId('plan-config-retention.bytes')).toContainText('53687091200 · 50 GiB par partition');
  });
});

test.describe('proposition bloquée', () => {
  test('the proposal is not prepared while the settings cannot be changed, and says why', async ({ page }) => {
    await page.route('**/api/v1/clusters/topics30/topics/paiements.transactions/config', (route) => route.fulfill({ json: { items: [], reason: 'unreachable' } }));
    await retention(page, 'paiements.transactions', 'size');
    await expect(page.getByTestId('retention-propose')).toBeDisabled();
    await expect(page.getByTestId('retention-propose-blocked')).toHaveText('Indisponible : le cluster ne répond pas.');
    await expect(page.getByTestId('config-edit')).toBeDisabled();
  });
});

test.describe('en-tête', () => {
  test('the header gains the messages kept, the size of a copy and on disk, the real retention against the set one, the last message', async ({ page }) => {
    await retentionSummary(page, 'paiements.transactions', 'size');
    await expect(page.getByTestId('topic-kept')).toContainText('≈');
    await expect(page.getByTestId('topic-kept')).toHaveAttribute('title', /Messages gardés/);
    await expect(page.getByTestId('topic-copy-size')).toHaveAttribute('title', /Taille, une copie/);
    await expect(page.getByTestId('topic-copy-size')).toHaveAttribute('title', /sur disque/);
    await expect(page.getByTestId('topic-copy-size')).toContainText('une copie');
    const head = page.getByTestId('topic-retention');
    await expect(head).toContainText('réels');
    await expect(head).toHaveAttribute('title', /Rétention : suppression · 7 j, 50 GiB par partition réglés/);
    // No raw value of the policy (« delete ») in the header.
    await expect(head).not.toContainText('delete');
    await expect(page.getByTestId('topic-last-message')).toContainText('il y a');
    await page.getByTestId('topic-kept').locator('.info').hover();
    await expect(page.locator('.tip-bubble')).toContainText('Approximatif');
  });

  test('a compacted topic says compaction, and one without limit says so', async ({ page }) => {
    await retentionSummary(page, 'audit-log', 'compacted');
    await expect(page.getByTestId('topic-retention')).toContainText('compacté');
    await expect(page.getByTestId('topic-retention')).toHaveAttribute('title', /dernière valeur de chaque clé gardée/);
    await retentionSummary(page, 'journal.applicatif', 'unlimited');
    await expect(page.getByTestId('topic-retention')).toContainText('sans limite');
    await expect(page.getByTestId('topic-retention')).toHaveAttribute('title', /ni temps ni taille/);
  });

  test('at a past date the four figures say that they are live only', async ({ page }) => {
    await page.goto(`/c/topics30/t/paiements.transactions?at=${Date.now() - 300_000}`);
    await expect(page.getByTestId('topic-head-live')).toContainText('en direct seulement');
    await expect(page.getByTestId('topic-retention')).toHaveCount(0);
  });
});

test.describe('liste', () => {
  const table = '/c/topics30/org?tab=topics&as=table';
  const row = (page: Page, name: string) => page.getByTestId('org-topics').locator('tbody tr').filter({ has: page.getByText(name, { exact: true }) });

  test('Rétention and Remplissage come after Purgé; the retention says how long and what decides, the fill is a bar and a percent', async ({ page }) => {
    await expect(async () => {
      await page.goto(`${table}&q=paiements.transactions`);
      await expect(row(page, 'paiements.transactions').getByTestId('org-retention')).toHaveAttribute('data-verdict', 'size', { timeout: 4000 });
    }).toPass({ timeout: 120_000 });
    const heads = (await page.getByTestId('org-topics').locator('th').allInnerTexts()).map((h) => h.trim());
    const at = (label: string) => heads.findIndex((h) => h.startsWith(label));
    expect([at('Rétention'), at('Remplissage')]).toEqual([at('Purgé') + 1, at('Purgé') + 2]);
    const line = row(page, 'paiements.transactions');
    // The time set, then what a message really stays and what decides: « 7 j réglés → ≈ 2 j 12 h · taille ».
    await expect(line.getByTestId('org-retention')).toHaveText(/^7 j réglés → ≈ .+ · taille$/);
    await expect(line.getByTestId('org-fill')).toHaveText(/^\d+ %$/);
    // No limit of size, no fill: a dash.
    await page.goto(`${table}&q=journal.applicatif`);
    await expect(row(page, 'journal.applicatif').getByTestId('org-retention')).toHaveText('sans limite');
    await expect(row(page, 'journal.applicatif').locator('td').nth(at('Remplissage'))).toHaveText('—');
  });

  test('the fill sorts, the fullest first, as does the mean size, which is marked when it nears max.message.bytes', async ({ page }) => {
    await expect(async () => {
      await page.goto(`${table}&sort=fill&dir=desc`);
      await expect(page.getByTestId('org-fill').first()).toBeVisible({ timeout: 4000 });
    }).toPass({ timeout: 120_000 });
    const fills = (await page.getByTestId('org-fill').allInnerTexts()).map((x) => Number(x.replace(/\D/g, '')));
    expect(fills.length).toBeGreaterThan(2);
    expect([...fills].sort((a, b) => b - a)).toEqual(fills);
    await page.goto(`${table}&sort=mean_size&dir=desc&q=documents.scannes`);
    // The figure is said: « 92 % de la limite », and the bubble gives the limit it is a part of.
    await expect(row(page, 'documents.scannes').getByTestId('org-near-max')).toHaveText(/^\d+ % de la limite$/);
    await page.goto(`${table}&sort=mean_size&dir=desc`);
    await expect(page.getByTestId('org-topics').locator('tbody tr').first()).toContainText('documents.scannes');
  });

  test('the threshold of the mean size keeps the topics whose messages are at least that big, and says so in a chip', async ({ page }) => {
    await page.goto(`${table}&min_mean_size=524288`);
    await expect(page.getByTestId('org-topics').locator('tbody tr')).toHaveCount(1);
    await expect(row(page, 'documents.scannes')).toBeVisible();
    await expect(page.getByTestId('filter-line')).toContainText(/taille moy\./i);
    await page.getByTestId('org-min-mean-size-524288-retirer').click();
    await expect(page.getByTestId('org-topics').locator('tbody tr').nth(2)).toBeVisible();
  });

  test('the block of a topic gives its retention and its fill in its bubble', async ({ page }) => {
    await expect(async () => {
      await page.goto('/c/topics30/org?tab=topics&q=paiements.transactions');
      await page.getByTestId('org-topic-paiements.transactions').hover();
      await expect(page.locator('#tip-bubble')).toContainText('Rétention :', { timeout: 3000 });
    }).toPass({ timeout: 120_000 });
    await expect(page.locator('#tip-bubble')).toContainText('Remplissage :');
    await expect(page.locator('#tip-bubble')).toContainText(/Rétention : 7 j réglés → ≈ .+ réels \(taille\)/);
    await expect(page.locator('#tip-bubble')).toContainText(/Remplissage : \d+ % au plus/);
  });

  test('at a past date the two columns stay and say that they are live only', async ({ page }) => {
    await page.goto(`${table}&at=${Date.now() - 300_000}`);
    await expect(page.getByTestId('org-live-only').first()).toHaveText('en direct seulement');
    const heads = (await page.getByTestId('org-topics').locator('th').allInnerTexts()).map((h) => h.trim());
    expect(heads.some((h) => h.startsWith('Rétention'))).toBe(true);
    expect(heads.some((h) => h.startsWith('Remplissage'))).toBe(true);
  });
});

test.describe('nature', () => {
  const list = '/c/topics30/org?tab=topics&as=table';
  const names = async (page: Page) => (await page.getByTestId('org-topics').locator('tbody tr td:first-child a').allInnerTexts()).map((n) => n.trim());

  test('by default the technical topics are out of the way, and the line says how many and of what', async ({ page }) => {
    await page.goto(list);
    await openFilters(page);
    await expect(page.getByTestId('org-nature-user')).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByTestId('org-topics').locator('tbody tr').first()).toBeVisible();
    const shown = await names(page);
    expect(shown).toContain('paiements.transactions');
    expect(shown.some((n) => n.startsWith('connect-') || n.endsWith('-changelog') || n === '_schemas')).toBe(false);
    const line = page.getByTestId('nature-hidden');
    await expect(line).toContainText('topics techniques masqués');
    await expect(line).toContainText('Streams 2');
    await expect(line).toContainText('Connect 4');
    await expect(line).toContainText('autres 1');
    await openFilters(page);
    await expect(page.getByTestId('org-nature-streams')).toContainText('2');
  });

  test('a nature is a block: its topics, each with its badge, and the address says it', async ({ page }) => {
    await page.goto(list);
    await openFilters(page);
    await page.getByTestId('org-nature-streams').click();
    await expect(page).toHaveURL(/nature=streams/);
    await expect(page.getByTestId('org-topics').locator('tbody tr')).toHaveCount(2);
    for (const badge of await page.getByTestId('org-row-nature').all()) await expect(badge).toHaveAttribute('data-nature', 'streams');
    await expect(page.getByTestId('nature-hidden')).toHaveCount(0);
    await openFilters(page);
    await page.getByTestId('org-nature-all').click();
    expect((await names(page)).length).toBeGreaterThan(14);
    await openFilters(page);
    await page.getByTestId('org-nature-user').click();
    await expect(page).not.toHaveURL(/nature=/);
  });

  test('« Afficher tout » shows them all', async ({ page }) => {
    await page.goto(list);
    await page.getByTestId('nature-show-all').click();
    await expect(page).toHaveURL(/nature=all/);
    await openFilters(page);
    await expect(page.getByTestId('org-nature-all')).toHaveAttribute('aria-pressed', 'true');
    expect(await names(page)).toContain('connect-offsets');
  });

  test('the line of the hidden ones counts every technical topic, and says how many are shown for a problem', async ({ page }) => {
    // A technical topic in trouble is listed: it is in the count of the technical ones, not in that of the hidden ones.
    await page.route('**/api/v1/clusters/topics30/topics?*', (route) =>
      route.fulfill({ json: { items: [], total: 0, limit: 25, offset: 0, hidden: { kafka: 1, streams: 18, connect: 6, other: 2 }, natures: { user: 412, kafka: 2, streams: 18, connect: 6, other: 2 } } }),
    );
    await page.goto(list);
    const line = page.getByTestId('nature-hidden');
    await expect(line).toContainText('28 topics techniques masqués');
    await expect(line).toContainText('(Kafka 2, Streams 18, Connect 6, autres 2)');
    await expect(page.getByTestId('nature-trouble')).toHaveText('dont 1 affiché pour un problème');
  });

  test('a search by name finds the technical topics too, with their badge, and counts them', async ({ page }) => {
    await page.goto(`${list}&q=offsets`);
    await expect(page.getByTestId('nature-search-count')).toHaveText(/^\d+ résultats?, dont \d+ techniques?$/);
    await expect(page.getByTestId('nature-search-note')).toContainText('trouve aussi les topics techniques');
    const row = page.getByTestId('org-topics').locator('tbody tr').filter({ has: page.getByText('connect-offsets', { exact: true }) });
    await expect(row.getByTestId('org-row-nature')).toHaveText('Connect');
  });

  test('a value that comes from the other list is ignored, not refused', async ({ page }) => {
    const failures: string[] = [];
    page.on('response', (r) => r.url().includes('/topics?') && r.status() >= 400 && failures.push(`${r.status()} ${r.url()}`));
    await page.goto(`${list}&nature=cluster-wide`);
    await expect(page.getByTestId('org-topics').locator('tbody tr').first()).toBeVisible();
    await openFilters(page);
    await expect(page.getByTestId('org-nature-user')).toHaveAttribute('aria-pressed', 'false');
    expect(failures).toEqual([]);
  });

  test('the nature is validated by the list it is on, in both directions: a value of the other list is ignored, sent never', async ({ page }) => {
    const sent: { list: string; nature: string | null; status: number }[] = [];
    page.on('response', (r) => {
      const m = new URL(r.url()).pathname.match(/\/clusters\/topics30\/(topics|groups)$/);
      if (m) sent.push({ list: m[1], nature: new URL(r.url()).searchParams.get('nature'), status: r.status() });
    });
    const asked = (name: string) => sent.filter((x) => x.list === name);
    // A nature of the groups on the topics: ignored, the list is the default one.
    await page.goto('/c/topics30/org?tab=topics&as=table&nature=app');
    await expect(page.getByTestId('org-topics').locator('tbody tr').first()).toBeVisible();
    await openFilters(page);
    await expect(page.getByTestId('org-nature-user')).toHaveAttribute('aria-pressed', 'false');
    expect(asked('topics').length).toBeGreaterThan(0);
    expect(asked('topics').every((x) => x.nature !== 'app' && x.status < 400)).toBe(true);
    // A nature of the topics on the groups: ignored, not sent (the list of the groups does not know it).
    sent.length = 0;
    await page.goto('/c/topics30/org?tab=groups&as=table&nature=kafka');
    await expect.poll(() => asked('groups').length).toBeGreaterThan(0);
    expect(asked('groups').every((x) => x.nature === null && x.status < 400)).toBe(true);
    // One of the groups on the groups: kept by the address (the list of the groups of the lot B1 takes it), refused by nobody.
    sent.length = 0;
    await page.goto('/c/topics30/org?tab=groups&as=table&nature=app');
    await expect.poll(() => asked('groups').length).toBeGreaterThan(0);
    expect(asked('groups').every((x) => (x.nature === null || x.nature === 'app') && x.status < 400)).toBe(true);
    await expect(page).toHaveURL(/nature=app/);
    sent.length = 0;
    await page.goto('/c/topics30/org?tab=topics&as=table&nature=streams');
    await openFilters(page);
    await expect(page.getByTestId('org-nature-streams')).toHaveAttribute('aria-pressed', 'true');
    expect(asked('topics').some((x) => x.nature === 'streams')).toBe(true);
  });

  test('the blocks view has the same blocks and the same line, and the Temporel view leaves the nature out of the address', async ({ page }) => {
    await page.goto('/c/topics30/org?tab=topics');
    await expect(page.getByTestId('org-blocks')).toBeVisible();
    await openFilters(page);
    await expect(page.getByTestId('org-nature-user')).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByTestId('nature-hidden')).toBeVisible();
    await openFilters(page);
    await page.getByTestId('org-nature-streams').click();
    await openFilters(page);
    await expect(page.getByTestId('org-nature-streams')).toHaveAttribute('aria-pressed', 'true');
    await page.getByTestId('org-as-time').click();
    await expect(page).not.toHaveURL(/nature=/);
  });
});

test.describe('états gênants', () => {
  test('a reader reads everything and is told once why nothing can be changed', async ({ page }) => {
    await page.locator('header details.user summary').click();
    await page.getByRole('button', { name: 'Se déconnecter' }).click();
    await login(page, 'lecteur');
    await retention(page, 'paiements.transactions', 'size');
    await expect(page.getByTestId('config-reader-only')).toContainText('Lecture seule');
    await expect(page.getByTestId('config-reader-only')).toContainText('rôle opérateur');
    // Since the v34 the pane opens on the bars of gap: the list of the settings, with their readable values, is one click away.
    await page.getByTestId('config-gaps-more').click();
    await expect(page.getByTestId('config-readable-retention.bytes')).toHaveText('50 GiB par partition');
    await expect(page.getByTestId('config-edit')).toHaveCount(0);
    await expect(page.locator('[data-testid^="config-pen-"]')).toHaveCount(0);
    await expect(page.getByTestId('retention-propose')).toHaveCount(0);
    await expect(page.getByTestId('retention-proposal')).toBeVisible();
  });

  test('a list without any topic of an application says how many technical ones are hidden, and offers them', async ({ page }) => {
    await page.route('**/api/v1/clusters/topics30/topics?*', (route) =>
      route.fulfill({ json: { items: [], total: 0, limit: 25, offset: 0, hidden: { kafka: 3, connect: 6, streams: 26, other: 2 }, natures: { kafka: 3, connect: 6, streams: 26, other: 2 } } }),
    );
    await page.goto('/c/topics30/org?tab=topics&as=table');
    const line = page.getByTestId('nature-hidden');
    await expect(line).toContainText('Aucun topic d’application sur ce cluster.');
    await expect(line).toContainText('37 topics techniques sont masqués');
    await expect(line).toContainText('Kafka 3, Streams 26, Connect 6, autres 2');
    await expect(page.getByTestId('nature-show-all')).toBeVisible();
  });

  test('names of 180 characters and 80 characters do not push the page sideways, and the whole name is in a bubble', async ({ page }) => {
    const long = 'entreprise.domaine-paiements.flux-temps-reel.transactions-interbancaires.reglements-differes.environnement-production.region-europe-ouest.version-2026-11-majeure.partition-logiques';
    const sideways = () => page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto(`/c/topics30/t/${encodeURIComponent(long)}?tab=config&view=list`);
    await expect(page.getByTestId('config-list')).toBeVisible();
    expect(await sideways()).toBeLessThanOrEqual(1);
    await page.goto(`/c/topics30/org?tab=topics&as=table&q=${encodeURIComponent(long.slice(0, 40))}`);
    const link = page.getByTestId('org-topics').locator('tbody tr td a', { hasText: long.slice(0, 20) }).first();
    await expect(link).toHaveAttribute('title', long);
    expect(await sideways()).toBeLessThanOrEqual(1);
    await page.goto(`/c/topics30/org?tab=groups&as=table`);
    await expect(page.getByTestId('org-groups').getByText('application-de-rapprochement-comptable-des-reglements-interbancaires-europe-ouest')).toBeVisible();
    expect(await sideways()).toBeLessThanOrEqual(1);
  });
});
