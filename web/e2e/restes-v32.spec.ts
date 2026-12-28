import { test, expect } from '@playwright/test';
import { actionCall, login } from './helpers';
import { crossingUrl, crossingTab } from './conso-helpers';

// The rests of the v30, v32 lot R0. Block "who reads": under the preview of a registration, who reads the subject and which side
// to update first (SCH-12). It comes from the collection and stops nothing.

test.beforeEach(async ({ page }) => {
  await login(page);
});

const v1 = '{"type":"record","name":"Evt","namespace":"e2e","fields":[{"name":"id","type":"string"}]}';

test('who reads: the panel of a registration tells the order and the absence of a topic, and stops nothing', async ({ page }) => {
  await page.goto('/c/atelier/schemas');
  await page.getByTestId('schemas-new').click();
  await page.getByTestId('schema-register-name').fill('e2e-readers-nowhere-value');
  await page.getByTestId('schema-register-text').fill(v1);
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-preview')).toHaveAttribute('data-kind', 'schema.register');
  const block = page.getByTestId('schema-readers');
  await expect(block).toBeVisible();
  await expect(page.getByTestId('schema-readers-order')).toContainText(/d’abord|indifférent|ne vérifie rien/);
  await expect(page.getByTestId('schema-readers-notopic')).toContainText('e2e-readers-nowhere-value');
  await expect(page.getByTestId('action-confirm')).toBeEnabled();
  await page.screenshot({ path: 'test-results/restes-v32/who-reads.png' });
});

test('who reads: the plan carries the readers outside the fingerprint, the same twice', async ({ page }) => {
  const body = { kind: 'schema.register', subject: 'e2e-readers-nowhere-value', schema: v1, schema_type: 'AVRO' };
  const a = await (await actionCall(page, 'plan', body)).json();
  const b = await (await actionCall(page, 'plan', body)).json();
  expect(a.schema_readers.order).toMatch(/consumers_first|producers_first|any|none/);
  expect(a.fingerprint).toBe(b.fingerprint);
});

test('references: a subject or a version that does not exist is said, with the last version, and nothing is asked of the schema', async ({ page }) => {
  await page.goto('/c/atelier/schemas');
  await page.getByTestId('schemas-new').click();
  await page.getByTestId('schema-register-name').fill('e2e-readers-nowhere-value');
  await page.getByTestId('schema-register-text').fill(v1);
  await page.getByTestId('schema-ref-add').click();
  await page.getByTestId('schema-ref-name').fill('com.x.Money');
  await page.getByTestId('schema-ref-subject').fill('money-nowhere');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-blocker-reference_unknown')).toContainText('« com.x.Money »');
  await expect(page.getByTestId('action-blocker-reference_unknown')).toContainText('aucun sujet money-nowhere');
  await expect(page.getByTestId('action-confirm')).toBeDisabled();
  await page.getByTestId('schema-ref-subject').fill('common-money');
  await page.getByTestId('schema-ref-version').fill('9');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-blocker-reference_unknown')).toContainText('pas de version 9 (dernière : 1)');
  await page.screenshot({ path: 'test-results/restes-v32/references.png' });
});

test('identifier: the search finds a schema by its identifier in the collection, and asks the registry only on the click', async ({ page }) => {
  // An identifier the collection knows: the first that the search finds.
  let id = 0;
  for (let n = 1; n <= 60 && !id; n++) {
    const r = await (await page.request.get('/api/v1/search', { params: { q: `id ${n}`, cluster: 'atelier' } })).json();
    if ((r.items ?? []).some((h: { kind: string }) => h.kind === 'schema')) id = n;
  }
  expect(id).toBeGreaterThan(0);
  await page.goto('/c/atelier');
  const box = page.getByTestId('search-input');
  await box.fill(`#${id}`);
  const hit = page.getByTestId('search-hit').filter({ hasText: `Schéma ${id}` }).first();
  await expect(hit).toBeVisible();
  await expect(page.getByTestId('search-schema-ask')).toHaveCount(0);
  await page.screenshot({ path: 'test-results/restes-v32/id-known.png' });
  // An identifier that no last version carries: nothing is asked of the registry until the click.
  const asked: string[] = [];
  page.on('request', (rq) => rq.url().includes('/schema-ids/') && asked.push(rq.url()));
  await box.fill('987654');
  await expect(page.getByTestId('search-schema-ask')).toContainText('La collecte ne connaît pas l’identifiant 987654');
  expect(asked).toEqual([]);
  await page.getByTestId('search-schema-ask-button').dispatchEvent('mousedown');
  await expect(page.getByTestId('search-schema-absent')).toContainText('n’a aucun schéma 987654');
  expect(asked).toHaveLength(1);
  await page.screenshot({ path: 'test-results/restes-v32/id-absent.png' });
});

test.describe('trend of the partitions of a crossing', () => {
  const path = crossingUrl('gestes', 'history-sink', 'orders.history', 'tiles');

  test('live: a column, a summary with the rising ones and a sort by trend', async ({ page }) => {
    test.setTimeout(150_000);
    await page.goto(path);
    // The partitions that do not keep up are counted at the top of the pane; the column and the sort are those of its table.
    await expect(page.getByTestId('group-lag-catch')).toContainText(/ne rattrape pas\s*à cause de \d+ partitions/, { timeout: 90_000 });
    await page.getByTestId('group-form-table').click();
    const head = page.locator('th[data-head="trend"]');
    await expect(head).toContainText('En ce moment');
    await expect(page.locator('th[data-head="day"]')).toContainText('24 h');
    await page.getByTestId('group-lag-sort-trend').click();
    await expect(head).toHaveAttribute('aria-sort', 'descending');
    await expect(page.getByTestId('group-lag-row').first()).toContainText('↗ +');
    await page.screenshot({ path: 'test-results/restes-v32/trend.png' });
  });

  test('the answer without from and to is the one it always was: no trend on a partition', async ({ page }) => {
    const r = await page.request.get('/api/v1/clusters/gestes/groups/history-sink/topics/orders.history');
    const j = await r.json();
    expect(j.trend_window).toBeUndefined();
    expect(j.positions.some((p: { trend?: string }) => p.trend !== undefined)).toBe(false);
  });
});
