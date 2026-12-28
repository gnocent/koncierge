import { test, expect, type Page } from '@playwright/test';
import { actionCall, login } from './helpers';
import { view } from './frame-helpers';

// A cancel that Kafka refused wholly, told the same at the journal and in the approved request (figure 7 of restes-v33). The simulator
// does not produce this refusal: the real answer (a real line of the audit of `annule`, a real request of `approvals`) is completed with
// the exact form of the server (`cancelOutcome`, internal/clusters/cancel_run.go).
type Entry = { id: number; ts: number; actor: string; action: string; target?: string; details?: Record<string, unknown>; nature?: string };

const refused = { status: 'done', cancelled: 0, skipped: 0, refused: [{ code: 'NO_REASSIGNMENT_IN_PROGRESS', text: 'No reassignment is in progress for the partition.', n: 5, objects: ['orders/0', 'orders/1', 'orders/3'] }], unknown: 0, not_sent: 0 };
const silent = { ...refused, refused: [{ code: 'error', text: 'dial tcp: connection reset', n: 2, objects: ['orders/2', 'payments.events/5'] }] };
const unread = 'cancel_unread: the reassignments were not read just now: nothing was cancelled, prepare the cancel again';

test('the journal tells a refused cancel: number, objects, "and N more", the sentence of the code, the original text of Kafka or not', async ({ page }) => {
  await login(page);
  await page.route('**/api/v1/audit?*', async (route) => {
    const response = await route.fetch();
    const real = ((await response.json()) ?? []) as Entry[];
    const base = real.find((e) => /placement\.cancel$/.test(e.action)) ?? real[0];
    expect(base, 'a real line of the audit of annule').toBeTruthy();
    const failed = (id: number, details: Record<string, unknown>): Entry => ({ ...base, id, action: 'action.failed.placement.cancel', nature: 'gesture', details: { ...base.details, state: 'failed', ...details } });
    await route.fulfill({ response, json: [failed(9_000_001, { result: refused }), failed(9_000_002, { result: silent }), failed(9_000_003, { error: unread })] });
  });
  await page.goto('/c/annule/journal');
  await view(page, 'audit-view-table');
  const row = (id: number) => page.locator(`[data-testid="journal-entry"][data-id="${id}"]`);
  // What a line says in full is in the column on the right, once the line is chosen.
  const open = async (id: number) => {
    await row(id).locator('td').first().click();
    const sheet = page.getByTestId('object-detail').filter({ has: page.getByTestId('audit-picked') });
    await expect(sheet).toHaveCount(1);
    return sheet;
  };
  const first = await open(9_000_001);
  const one = first.getByTestId('journal-refusal');
  await expect(one).toHaveCount(1);
  await expect(one).toContainText('Kafka a refusé les 5 annulations');
  await expect(one).toContainText('orders/0, orders/1, orders/3 et 2 autres');
  await expect(one).toContainText('Plus rien ne bouge sur cette partition');
  await expect(first.locator('summary')).toHaveText('Texte d’origine de Kafka');
  await expect(first.locator('pre')).toHaveText('NO_REASSIGNMENT_IN_PROGRESS: No reassignment is in progress for the partition.');
  await expect(first).not.toContainText(/\berror\b/);
  const two = await open(9_000_002);
  await expect(two.getByTestId('journal-refusal')).toContainText('Les 2 annulations ont échoué');
  await expect(two.getByTestId('journal-refusal')).toContainText('Cause non dite par Kafka.');
  await expect(two.getByTestId('journal-refusal')).toContainText('orders/2, payments.events/5');
  await expect(two.locator('summary')).toHaveText('Texte d’origine');
  await expect(two).not.toContainText('de Kafka »');
  await expect(two).not.toContainText(/\berror\b/);
  const three = await open(9_000_003);
  await expect(three.getByTestId('journal-sentnothing')).toContainText('Rien n’a été annulé');
  await expect(three.locator('summary')).toHaveText('Texte d’origine');
  for (const id of [9_000_001, 9_000_002, 9_000_003]) await expect(row(id)).not.toContainText(/\berror\b/);
});

test('the approved request tells the same refusal', async ({ page }) => {
  await login(page, 'auteur');
  const topic = `refg-${Date.now().toString(36)}`;
  const make = { kind: 'topic.create', topic, partitions: 3, replication: 3 };
  const made = await (await actionCall(page, 'plan', make, 'approvals')).json();
  expect((await actionCall(page, 'execute', { ...make, fingerprint: made.fingerprint }, 'approvals')).status()).toBe(200);
  const body = { kind: 'topic.delete', topic };
  const plan = await (await actionCall(page, 'plan', body, 'approvals')).json();
  const sent = await actionCall(page, 'execute', { ...body, fingerprint: plan.fingerprint, confirm: plan.confirm }, 'approvals');
  expect(sent.status()).toBe(202);
  const id = (await sent.json()).approval.id;
  const tell = async (result: unknown) => {
    await page.unroute(`**/clusters/approvals/approvals/${id}`);
    await page.route(`**/clusters/approvals/approvals/${id}`, async (route) => {
      const response = await route.fetch();
      const d = await response.json();
      await route.fulfill({ response, json: { ...d, kind: 'placement.cancel', state: 'failed', can_decide: false, can_approve: false, result: typeof result === 'string' ? result : JSON.stringify(result) } });
    });
    await page.goto(`/c/approvals/approvals?approval=${id}`);
  };
  await tell(refused);
  const groups = page.getByTestId('approval-detail').getByTestId('approval-refusal');
  await expect(groups).toContainText('Kafka a refusé les 5 annulations');
  await expect(groups).toContainText('orders/0, orders/1, orders/3 et 2 autres');
  await expect(groups).toContainText('Plus rien ne bouge sur cette partition');
  await expect(page.getByTestId('approval-detail').locator('summary')).toHaveText('Texte d’origine de Kafka');
  await tell(silent);
  await expect(page.getByTestId('approval-detail').getByTestId('approval-refusal')).toContainText('Les 2 annulations ont échoué');
  await expect(page.getByTestId('approval-detail').locator('summary')).toHaveText('Texte d’origine');
  await tell(unread);
  await expect(page.getByTestId('approval-sentnothing')).toContainText('Rien n’a été annulé');
  await expect(page.getByTestId('approval-detail').locator('summary')).toHaveText('Texte d’origine');
  await expect(page.getByTestId('approval-detail')).not.toContainText(/\berror\b/);
});
