import { test, expect } from '@playwright/test';
import { actionCall, login } from './helpers';

// The reasons that an offsets plan is refused (v28, lot 6 bis, T18.12): the server gives the cause and what it names, the
// interface words them in its language and keeps the English sentence of the server in the bubble of the note.
test.beforeEach(async ({ page }) => {
  await login(page);
});

interface Note {
  code: string;
  detail?: string;
  reason?: string;
  names?: string[];
}

test('a reset to an offset outside the log is refused with its cause and the partitions it names', async ({ page }) => {
  const plan = await (await actionCall(page, 'plan', { kind: 'offsets.reset', group: 'analytics', topic: 'orders', to: '999999999' })).json();
  const refused = (plan.blockers as Note[]).find((n) => n.code === 'offsets_refused')!;
  expect(refused.reason).toBe('outside_log');
  expect(refused.names?.slice(0, 2)).toEqual(['999999999', expect.stringMatching(/^orders\/0 \[/)]);
  expect(refused.detail).toContain('offset 999999999 is outside the log of');
});

test('a group transferred onto itself says so', async ({ page }) => {
  const plan = await (await actionCall(page, 'plan', { kind: 'offsets.transfer', group: 'analytics', source: 'analytics', topic: 'orders' })).json();
  expect((plan.blockers as Note[]).find((n) => n.code === 'offsets_refused')).toMatchObject({
    reason: 'same_group',
    names: ['analytics'],
    detail: 'source and destination are the same group analytics',
  });
});

test('the preview says the refusal in French, with the English of the server in the bubble of the note', async ({ page }) => {
  await page.goto('/c/atelier/g/analytics');
  await page.getByTestId('group-action-reset').click();
  await page.getByTestId('offsets-to-offset').click();
  await page.getByTestId('offsets-offset').fill('999999999');
  await page.getByTestId('action-preview-button').click();
  const note = page.getByTestId('action-blocker-offsets_refused');
  await expect(note).toContainText("Déplacement refusé : l’offset 999999999 est hors du log de : orders/0 [");
  await expect(note).not.toContainText('is outside the log');
  await note.locator('span').hover();
  await expect(page.getByRole('tooltip')).toContainText('offset 999999999 is outside the log of:');
});
