import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { brokerTab } from './physique-helpers';

// The broker from the inside, the sequel (lot A2b of v32). On `jbod`, six brokers whose runs the
// simulator tells: the 2 restarts five times, the 4 leaves cleanly and stays away, the 5 returns with a directory fewer.
// Open to actions for the form of the maintenance only: nothing is run.

test.beforeEach(async ({ page }) => {
  test.setTimeout(90_000);
  await login(page);
});

test.describe('répertoires', () => {
  test('two directories: a click opens Réplicas filtered on one, the filter is removed by its cross', async ({ page }) => {
    await page.goto('/c/jbod/b/1');
    const dirs = page.getByTestId('disk-dir');
    await expect(dirs).toHaveCount(2, { timeout: 60_000 });
    const path = (await dirs.first().getAttribute('aria-label')) as string;
    await dirs.first().click();
    const detail = page.getByTestId('broker-description-side').getByTestId('object-detail');
    await expect(detail).toContainText(/Réplicas\s*\d/);
    await detail.getByRole('link', { name: 'Réplicas' }).click();
    await expect(page).toHaveURL(/tab=replicas/);
    await expect(page).toHaveURL(/dir=/);
    const chip = page.getByTestId('broker-replicas-dir');
    await expect(chip).toContainText(path);
    // The chip counts the replicas of this directory, as the server reads them.
    const read = await (await page.request.get(`/api/v1/clusters/jbod/brokers/1/replicas?dir=${encodeURIComponent(path)}`)).json();
    expect(read.summary.replicas).toBeGreaterThan(0);
    await expect(chip).toContainText(new RegExp(String(read.summary.replicas).replace(/\B(?=(\d{3})+(?!\d))/g, '\\s')));
    await expect(page.getByTestId('broker-replicas-failed')).toHaveCount(0);
    for (const by of ['size', 'growth', 'produced']) await expect(page.getByTestId(`broker-replicas-by-${by}`)).toBeVisible();
    await chip.click();
    await expect(chip).toHaveCount(0);
    await expect(page).not.toHaveURL(/dir=/);
  });

  test('two directories on one disk are said so, a broker with its own disks is not', async ({ page }) => {
    await page.goto('/c/jbod/b/3');
    const detail = page.getByTestId('broker-description-side').getByTestId('object-detail');
    await page.getByTestId('disk-dir').first().click({ timeout: 60_000 });
    await expect(detail).toContainText(/Même disque\s*oui/);
    await page.goto('/c/jbod/b/1');
    await page.getByTestId('disk-dir').first().click({ timeout: 60_000 });
    await expect(detail).toContainText('Libre');
    await expect(detail).not.toContainText('Même disque');
  });

  test('a broker back with a directory fewer announces what it costs, from the inside', async ({ page }) => {
    await page.route('**/brokers/5/inside*', async (route) => {
      const real = await (await route.fetch()).json();
      const at = real.at ?? Date.now();
      await route.fulfill({ json: { ...real, dirs_change: { at: at - 1_200_000, before: 2, now: 1, added: 0, removed: 1, replicas: 1548, gap: 1_200_000_000_000, eta_seconds: 19_800 } } });
    });
    await page.goto('/c/jbod/b/5?tab=health&view=repl&as=table');
    const box = page.getByTestId('repl-dirs');
    await expect(box).toBeVisible({ timeout: 60_000 });
    await expect(box).toContainText('1 répertoire de logs sur 2');
    await expect(box).toContainText('ne dit pas pourquoi');
    await expect(box).toContainText('1 548 réplicas à recopier');
    await expect(box).toContainText('retour estimé');
  });
});

test.describe('états d e k', () => {
  test('d: sizes refused, the count of replicas is said, the size is not', async ({ page }) => {
    await page.route('**/brokers/5/inside*', async (route) => {
      const real = await (await route.fetch()).json();
      const at = real.at ?? Date.now();
      await route.fulfill({ json: { ...real, dirs_change: { at: at - 600_000, before: 1, now: 2, added: 1, removed: 0, replicas: 802, unknown: 802 } } });
    });
    await page.goto('/c/jbod/b/5?tab=health&view=repl&as=table');
    const box = page.getByTestId('repl-dirs');
    await expect(box).toBeVisible({ timeout: 60_000 });
    await expect(box).toContainText('répertoire de logs de plus');
    await expect(box).toContainText('802 réplicas à recopier');
    await expect(page.getByTestId('repl-dirs-unknown')).toContainText('Taille inconnue');
  });

  test('e: one directory only, no filter and no warning', async ({ page }) => {
    await page.goto('/c/atelier/b/1');
    await expect(page.getByTestId('broker-disks')).toBeVisible({ timeout: 60_000 });
    await page.getByTestId('disk-dir').click();
    const detail = page.getByTestId('broker-description-side').getByTestId('object-detail');
    await expect(detail.getByRole('link', { name: 'Réplicas' })).not.toHaveAttribute('href', /dir=/);
    await expect(detail).not.toContainText('Même disque');
    await brokerTab(page, 'replicas');
    await expect(page.getByTestId('broker-replicas-card')).toBeVisible();
    await expect(page.getByTestId('broker-replicas-dir')).toHaveCount(0);
  });

  test('k: no directory told by the change, no announcement', async ({ page }) => {
    // the same broker as the case that announces (the 5), the change taken out of its answer
    await page.route('**/brokers/5/inside*', async (route) => {
      const real = await (await route.fetch()).json();
      const { dirs_change: _gone, ...rest } = real;
      await route.fulfill({ json: rest });
    });
    await page.goto('/c/jbod/b/5');
    await expect(page.getByTestId('broker-disks')).toBeVisible({ timeout: 60_000 });
    await expect(page.getByTestId('disk-dir')).toHaveCount(2);
    await page.goto('/c/jbod/b/5?tab=health&view=repl&as=table');
    // Something of the reading is on the page before the absence of the announcement is judged.
    await expect(page.getByTestId('broker-repl-none').or(page.getByTestId('repl-gaps')).or(page.getByTestId('repl-moves')).first()).toBeVisible({ timeout: 60_000 });
    await expect(page.getByTestId('repl-dirs')).toHaveCount(0);
  });

  test('a long path is cut, the whole is in the tip', async ({ page }) => {
    await page.route(/\/brokers\/1\/flow(\?.*)?$/, async (route) => {
      if (route.request().method() !== 'GET') return route.fallback();
      const real = await (await route.fetch()).json();
      // Long enough to overflow the line of the drawing.
      const long = `/mnt/kafka/${'un-chemin-de-montage-tres-long-impose-par-l-equipe-stockage/'.repeat(8)}data3`;
      await route.fulfill({ json: { ...real, disks: [...real.disks, { dir: long, offline: true }] } });
    });
    await page.goto('/c/jbod/b/1');
    const long = page.locator('[data-testid="disk-dir"][aria-label$="data3"]');
    await expect(long).toBeVisible({ timeout: 60_000 });
    await expect(long).toContainText('ne répond plus');
    await expect(long).toContainText('…');
    const path = (await long.getAttribute('aria-label')) as string;
    await expect(long).not.toContainText(path);
    await expect(long).toHaveAttribute('aria-description', path);
    await long.click();
    await expect(page.getByTestId('broker-description-side')).toContainText('contenu inconnu');
  });
});
