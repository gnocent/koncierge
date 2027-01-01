import { test, expect } from '@playwright/test';
import { login } from './helpers';
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';

// The register is read as text (the components of the interface use runes, which Node does not compile): is there a selector in it?
const dir = fileURLToPath(new URL('../src/lib/zones', import.meta.url));
const withSelectors = readdirSync(dir)
  .filter((f) => f.endsWith('.zones.ts'))
  .some((f) => /sel:\s*\[\s*['"`]/.test(readFileSync(join(dir, f), 'utf8')));

// v33.1: ?zones=1 draws the zones of the register over the real screen, ?zones=0 removes them. The register is read as it stands: the
// spec asks only that a zone that a selector finds on the home of a cluster shows its badge and its outline.
test.describe('zones', () => {
  test('?zones=1 pose les badges et les contours, ?zones=0 les retire', async ({ page }) => {
    test.skip(!withSelectors, 'le registre des zones est vide : à activer à la fusion des registres');
    await login(page);
    await page.goto('/c/demo?zones=1');
    await expect(page.getByTestId('zones-overlay')).toBeAttached();
    await expect(page.getByTestId('zone-badge').first()).toBeVisible();
    await expect(page.getByTestId('zone-outline').first()).toBeAttached();
    await expect(page.getByTestId('zones-panel')).toBeVisible();

    await page.goto('/c/demo?zones=0');
    await expect(page.getByTestId('zones-overlay')).toHaveCount(0);
    await expect(page.getByTestId('zone-badge')).toHaveCount(0);
  });
});

// v34: the card of a zone is editable. The two routes of the labels are answered by the spec (the server is coded apart).
test.describe('zones : étiquettes', () => {
  test.skip(!withSelectors, 'le registre des zones est vide');
  const LABELS = /\/api\/v1\/zones\/labels(\/.*)?$/;

  test('étiqueter une zone : PUT envoyé, marque du badge, compte', async ({ page }) => {
    await login(page);
    const puts: { id: string; body: unknown }[] = [];
    const store: Record<string, unknown> = {};
    await page.route(LABELS, async (route) => {
      const req = route.request();
      if (req.method() === 'GET') return route.fulfill({ json: { labels: store } });
      const id = decodeURIComponent(new URL(req.url()).pathname.split('/').pop() ?? '');
      const body = req.postDataJSON();
      puts.push({ id, body });
      const label = { ...body, at: '2026-12-02T10:00:00Z', by: 'admin' };
      store[id] = label;
      return route.fulfill({ json: { label } });
    });
    await page.goto('/c/demo?zones=1');
    const badge = page.getByTestId('zone-badge').first();
    await expect(badge).toBeVisible();
    const id = (await badge.getAttribute('data-zone')) ?? '';
    await expect(page.getByTestId('zones-labelled')).toContainText(/Étiquetées\s: 0 sur/);
    // Pinned by its id: the badges are measured again as the page fills, `first()` could name another zone at the click.
    await page.locator(`[data-testid="zone-badge"][data-zone="${id}"]`).first().click();
    await expect(page.getByTestId('zone-registry')).toBeVisible();
    await page.getByTestId('zone-domain-physique').click();
    await page.getByTestId('zone-state-fusion').click();
    await page.getByTestId('zone-comment').fill('à fondre avec la carte voisine');
    await page.getByTestId('zone-save').click();
    await expect(page.getByTestId('zone-saved')).toContainText('admin');
    expect(puts).toHaveLength(1);
    expect(puts[0]).toEqual({ id, body: { domain: 'physique', state: 'fusion', comment: 'à fondre avec la carte voisine' } });
    const marked = page.locator(`[data-testid="zone-badge"][data-zone="${id}"]`).first();
    await expect(marked).toHaveAttribute('data-mine', '1');
    await expect(marked).toHaveClass(/fusion/);
    await expect(page.getByTestId('zones-labelled')).toContainText(/Étiquetées\s: 1 sur/);
    // Echap closes the card; the filter hides the labelled zone; the copy gives the labels.
    await page.keyboard.press('Escape');
    await expect(page.getByTestId('zone-card')).toHaveCount(0);
    await page.getByTestId('zones-only-unlabelled').check();
    await expect(page.locator(`[data-testid="zone-badge"][data-zone="${id}"]`)).toHaveCount(0);
    await page.getByTestId('zones-only-unlabelled').uncheck();
    await page.getByTestId('zones-copy').click();
    await expect(page.getByTestId('zones-copied').or(page.getByTestId('zones-copy-text'))).toBeVisible();
  });

  // The server answers 403, or 404 when it hides the route from an account that is not a super administrator.
  for (const status of [403, 404]) {
    test(`${status} : la carte reste en lecture seule`, async ({ page }) => {
      await login(page);
      await page.route(LABELS, (route) =>
        route.request().method() === 'GET' ? route.fulfill({ json: { labels: {} } }) : route.fulfill({ status, json: { error: 'refused', code: 'forbidden' } }),
      );
      await page.goto('/c/demo?zones=1');
      await page.getByTestId('zone-badge').first().click();
      await page.getByTestId('zone-state-garde').click();
      await page.getByTestId('zone-save').click();
      await expect(page.getByTestId('zone-readonly')).toBeVisible();
      await expect(page.getByTestId('zone-save')).toBeDisabled();
    });
  }
});
