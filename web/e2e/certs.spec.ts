import { test, expect } from '@playwright/test';
import { issue, login } from './helpers';
import type { Page } from '@playwright/test';

// The problems of the map: the column shows a broker first, and leads to them.
async function problems(page: Page) {
  const panel = page.getByTestId('issues-panel');
  const elsewhere = page.getByTestId('board-elsewhere');
  await expect(panel.or(elsewhere)).toBeVisible();
  if (await elsewhere.isVisible()) await elsewhere.click();
  await expect(panel).toBeVisible();
}

test.beforeEach(async ({ page }) => {
  await login(page);
});

// The preset kafka4 has simulated certificates, relative to its clock: the client certificate of Koncierge in
// 6 days, a broker in 27 days, a file of authorities in 29, eight brokers that end together in 20, a long
// host name, and a certificate of the Schema Registry that ended 2 days ago.
test('the card of the certificates puts the client certificate near its end first, groups the eight brokers and says what has expired', async ({ page }) => {
  await page.goto('/c/kafka4');
  await problems(page);
  const card = issue(page, 'cert_expiring');
  await expect(card).toHaveCount(1);
  await expect(card).toContainText('Certificats : 1 expiré, 12 expirent sous 30 jours, le plus proche dans 6 jours');
  await card.click();
  // Two are severe (the client certificate and the registry that has ended), eleven only warn.
  const panel = page.getByTestId('issues-panel');
  await expect(panel).toContainText('à traiter : 2');
  await expect(panel).toContainText('à surveiller : 11');

  const lines = page.getByTestId('issue-cert');
  await expect(lines).toHaveCount(6);
  // The registry that has ended, then the client certificate, which is severe; sorted by their end.
  await expect(lines.nth(0)).toContainText('Schema Registry');
  await expect(lines.nth(0)).toContainText(/expiré le \d\d\/\d\d\/\d{4}, depuis 2 jours/);
  await expect(lines.nth(0)).toHaveAttribute('data-expired', 'true');
  await expect(lines.nth(1)).toContainText('Certificat client de Koncierge (CN=koncierge-prod)');
  await expect(lines.nth(1)).toContainText(/expire le \d\d\/\d\d\/\d{4}, dans 6 jours/);
  await expect(lines.nth(1).getByTestId('issue-cert-severe')).toHaveText('à traiter');
  // The eight brokers of one end make one line.
  await expect(lines.nth(2)).toContainText(/8 brokers, même échéance le \d\d\/\d\d\/\d{4}/);
  await expect(lines.nth(2)).toContainText('dans 20 jours');
  await expect(lines.nth(2).getByTestId('issue-cert-severe')).toHaveCount(0);
  // The authority comes last, by its file.
  await expect(lines.nth(5)).toContainText('Autorité ca-interne.pem');
  await expect(lines.nth(5)).toContainText('dans 29 jours');
  // Each line has its drawing.
  await expect(page.getByTestId('issue-cert-icon')).toHaveCount(6);
});

test('a long host name has its whole name in its tooltip', async ({ page }) => {
  await page.goto('/c/kafka4');
  await problems(page);
  await issue(page, 'cert_expiring').click();
  const label = page.getByTestId('issue-cert-label').filter({ hasText: 'kafka-dc3-12.paiements-prod' });
  await expect(label).toHaveCount(1);
  await label.hover();
  await expect(page.getByRole('tooltip')).toContainText('kafka-dc3-12.paiements-prod.region-nord.exemple.net:9093');
});

test('a cluster without simulated certificates has no such card', async ({ page }) => {
  await page.goto('/c/banc');
  await problems(page);
  await expect(issue(page, 'cert_expiring')).toHaveCount(0);
  const issues = await (await page.request.get('/api/v1/clusters/banc/issues')).json();
  expect((issues.items ?? []).filter((i: { kind: string }) => i.kind === 'cert_expiring')).toHaveLength(0);
});

test('the API serves the problem with its thresholds, and its objects with their end', async ({ page }) => {
  const issues = await (await page.request.get('/api/v1/clusters/kafka4/issues')).json();
  const p = issues.items.find((i: { kind: string }) => i.kind === 'cert_expiring');
  expect(p.severity).toBe('severe');
  expect(p.within_ms).toBe(30 * 86_400_000);
  expect(p.total).toBe(6);
  expect(p.items[0]).toMatchObject({ source: 'registry', expired: true, severe: true });
  expect(p.items[1]).toMatchObject({ source: 'client', subject: 'CN=koncierge-prod', severe: true });
  expect(p.items[2].group.count).toBe(8);
});
