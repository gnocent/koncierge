import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The second tab of "Equivalent command": the command of the tools of Kafka, beside the call to Koncierge. Previews only,
// nothing is written. The names are the tests' own (the simulated cluster `atelier` keeps what it is given in memory).

test.beforeEach(async ({ page }) => {
  await login(page);
});

async function openKafka(page: Page) {
  await page.getByTestId('action-api-toggle').click();
  // The call to Koncierge stays the first, and the one shown.
  await expect(page.getByTestId('action-way-api')).toHaveAttribute('aria-pressed', 'true');
  await expect(page.getByTestId('action-api-body')).toBeVisible();
  await page.getByTestId('action-way-kafka').click();
  await expect(page.getByTestId('action-api-body')).toHaveCount(0);
}

test('an ACL previewed gives its Kafka command, with what it skips', async ({ page }) => {
  await page.goto('/c/atelier/security');
  await page.getByTestId('acl-new').click();
  await page.getByTestId('acl-who').fill(`User:e2e-cmd-${Date.now()}`);
  await page.getByTestId('acl-name').fill('orders');
  await page.getByTestId('acl-operations-Read').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-acl-binding')).toHaveCount(1);
  await openKafka(page);
  await expect(page.getByTestId('action-kafka-command')).toContainText('kafka-acls.sh --bootstrap-server');
  await expect(page.getByTestId('action-kafka-command')).toContainText('--command-config admin.properties');
  // The ACLs of this cluster are followed: what was made outside Koncierge will be at the Journal, without its author.
  await expect(page.getByTestId('action-kafka-warning')).toHaveText('Hors de Koncierge : le Journal dira que ces ACL sont apparues, sans dire par qui.');
  await expect(page.getByTestId('action-kafka-file')).toHaveCount(0);
  await page.screenshot({ path: 'test-results/security/kafka-command-acl.png' });
  await page.getByTestId('action-way-api').click();
  await expect(page.getByTestId('action-api-body')).toBeVisible();
  await page.getByTestId('action-cancel').click();

});

test('an account gives its file with words for the password, never the one typed', async ({ page }) => {
  await page.goto('/c/atelier/security?tab=users');
  await page.getByTestId('user-new').click();
  await page.getByTestId('scram-user').fill('e2e-cmd-service');
  await page.getByTestId('scram-password-how-typed').click();
  await page.getByTestId('scram-password').fill('typed-secret-9f3');
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-scram-after')).toBeVisible();
  await openKafka(page);
  await expect(page.getByTestId('action-kafka-command')).toContainText('kafka-configs.sh');
  await expect(page.getByTestId('action-kafka-command')).toContainText('compte.properties');
  await expect(page.getByTestId('action-kafka-file')).toHaveText(/^SCRAM-SHA-(256|512)=iterations=\d+,password=<le mot de passe>$/);
  await expect(page.getByTestId('action-kafka-file-copy')).toBeVisible();
  await expect(page.getByTestId('action-kafka-warning')).toHaveText('Hors de Koncierge : sans trace au Journal, qui ne suit pas les comptes.');
  await expect(page.getByTestId('action-panel')).not.toContainText('typed-secret-9f3');
  await page.screenshot({ path: 'test-results/security/kafka-command-scram.png' });
});

test('a quota gives its command, and says that the Journal does not follow the quotas', async ({ page }) => {
  await page.goto('/c/atelier/security?tab=quotas');
  await page.getByTestId('quota-new').click();
  await page.getByTestId('quota-name-user').fill(`e2e-cmd-q-${Date.now()}`);
  await page.getByTestId('quota-set-producer_byte_rate').check();
  await page.getByTestId('quota-producer_byte_rate-mark-10').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-quota-producer_byte_rate')).toBeVisible();
  await openKafka(page);
  await expect(page.getByTestId('action-kafka-command')).toContainText('--entity-type users');
  await expect(page.getByTestId('action-kafka-command')).toContainText('producer_byte_rate=10485760');
  await expect(page.getByTestId('action-kafka-warning')).toHaveText('Hors de Koncierge : sans trace au Journal, qui ne suit pas les quotas.');
  await page.screenshot({ path: 'test-results/security/kafka-command-quota.png' });
});

test('where a second operator agrees, the command says what it goes without', async ({ page }) => {
  await page.goto('/c/approvals/security');
  await page.getByTestId('acl-new').click();
  await page.getByTestId('acl-who').fill(`User:e2e-cmd-${Date.now()}`);
  await page.getByTestId('acl-name').fill('orders');
  await page.getByTestId('acl-operations-Read').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('plan-acl-binding')).toHaveCount(1);
  await openKafka(page);
  await expect(page.getByTestId('action-kafka-warning')).toHaveText('Hors de Koncierge : sans le second accord que ce cluster demande. Le Journal dira que ces ACL sont apparues, sans dire par qui.');
  await page.getByTestId('action-cancel').click();
});

test('a plan that is blocked gives no command', async ({ page }) => {
  await page.goto('/c/atelier/security');
  await page.getByTestId('acl-new').click();
  // The cluster holds this ACL already: there is nothing to write, here or from a shell.
  await page.getByTestId('acl-who').fill('User:contractor');
  await page.getByTestId('acl-name').fill('audit-log');
  await page.getByTestId('acl-operations-Read').click();
  await page.getByTestId('acl-permission-deny').click();
  await page.getByTestId('action-preview-button').click();
  await expect(page.getByTestId('action-blocker-no_change')).toBeVisible();
  await page.getByTestId('action-api-toggle').click();
  await expect(page.getByTestId('action-way-kafka')).toHaveCount(0);
});
