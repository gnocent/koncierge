import { test, expect } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import { login } from './helpers';

// The diagnostic bundle (v29, lot I1, figure 6): a preview before the file, what stays in clear, an
// item that is unchecked, the file downloaded and its list; for the super administrators only, like the settings.

test.beforeEach(() => {
  test.setTimeout(120_000);
});

const zipEntry = (path: string, name?: string) =>
  execFileSync('python3', ['-I', '-c', 'import sys,zipfile\nz=zipfile.ZipFile(sys.argv[1])\nprint("\\n".join(z.namelist()) if len(sys.argv)<3 else z.read(sys.argv[2]).decode())', path, ...(name ? [name] : [])]).toString();

test('a super administrator previews the bundle, unchecks an item, and downloads a zip without secret', async ({ page }) => {
  await login(page, 'supa');
  await page.goto('/koncierge/health');
  await page.getByTestId('diagnostic-open').click();
  const dialog = page.getByTestId('diagnostic-dialog');
  await expect(dialog).toBeVisible();
  // The first thing read: no message data, no secret. Then what stays in clear.
  await expect(page.getByTestId('diagnostic-first')).toContainText('Sans donnée de message ni secret');
  await expect(page.getByTestId('diagnostic-clear')).toContainText('Restent en clair');
  await expect(page.getByTestId('diagnostic-clear')).toContainText('les noms des clusters');
  await expect(page.getByTestId('diagnostic-total')).toContainText('8 éléments');
  // The configuration unfolded shows how a secret appears: defined or absent, never its value.
  await page.getByTestId('diagnostic-open-configuration.yaml').click();
  const config = page.getByTestId('diagnostic-content-configuration.yaml');
  await expect(config).toContainText('‹défini›');
  await expect(config).not.toContainText('e2e-inline-key');
  // An item that is unchecked leaves the bundle.
  await page.getByTestId('diagnostic-check-erreurs.json').uncheck();
  await expect(page.getByTestId('diagnostic-total')).toContainText('7 éléments');
  await expect(page.getByTestId('diagnostic-file-erreurs.json')).toHaveClass(/off/);
  // The file is downloaded: its list, and what it holds.
  const [download] = await Promise.all([page.waitForEvent('download'), page.getByTestId('diagnostic-download').click()]);
  expect(download.suggestedFilename()).toMatch(/^koncierge-diagnostic-\d{8}-\d{4}\.zip$/);
  const path = await download.path();
  const names = zipEntry(path).trim().split('\n');
  expect(names).toEqual(['LISEZ-MOI.txt', 'version.json', 'configuration.yaml', 'collecte.json', 'base.json', 'clusters.json', 'droits.json']);
  const yaml = zipEntry(path, 'configuration.yaml');
  // The preview shows the head of a long file: the rest of the configuration is read in the file.
  expect(yaml).toContain('data_dir');
  expect(yaml).not.toContain('e2e-inline-key');
  expect(yaml).not.toContain(process.env.KONCIERGE_BOOTSTRAP_PASSWORD ?? 'koncierge-e2e-bootstrap');
  expect(zipEntry(path, 'LISEZ-MOI.txt')).toContain('erreurs.json');
  await page.getByTestId('diagnostic-cancel').click();
  await expect(dialog).toHaveCount(0);
});

test('a reader finds neither the button nor the route', async ({ page }) => {
  await login(page, 'lecteur');
  await page.goto('/koncierge/health');
  await expect(page.getByTestId('health-verdict')).toBeVisible({ timeout: 30_000 });
  await expect(page.getByTestId('diagnostic-open')).toHaveCount(0);
  expect((await page.request.get('/api/v1/koncierge/diagnostic')).status()).toBe(404);
});
