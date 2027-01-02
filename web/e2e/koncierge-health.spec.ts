import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The page "Santé de Koncierge" (v29, lot I1, figure 4): the verdict, the grid of the sources by
// cluster, the resources and the errors of the collection. It says whether Koncierge manages to watch, never whether a cluster is well.

test.beforeEach(() => {
  test.setTimeout(150_000);
});

type Cell = { source: string; state: string; level: string; muted?: number[]; silent?: number; total?: number };

/** Waits until the health that the account reads says something of a cell. */
async function waitCell(page: Page, cluster: string, source: string, ok: (c: Cell) => boolean) {
  await expect
    .poll(
      async () => {
        const r = await page.request.get('/api/v1/koncierge/health');
        if (!r.ok()) return false;
        const h = await r.json();
        const c = h.clusters.find((x: { id: string }) => x.id === cluster)?.cells.find((x: Cell) => x.source === source);
        return !!c && ok(c);
      },
      { timeout: 120_000, intervals: [1000] },
    )
    .toBe(true);
}

test('a reader of two clusters sees those two, a partial source with its broker, a source that is not configured without colour', async ({ page }) => {
  await login(page, 'ecoute');
  await waitCell(page, 'mute', 'metadata', (c) => c.state === 'partial');
  await waitCell(page, 'agents', 'agents', (c) => c.state === 'partial');
  await page.goto('/koncierge/health');
  await expect(page.getByRole('heading', { name: 'Santé de Koncierge' })).toBeVisible();
  // Only the clusters where the account has a role.
  await expect(page.locator('[data-testid^="health-row-"]')).toHaveCount(2);
  await expect(page.getByTestId('health-row-mute')).toBeVisible();
  await expect(page.getByTestId('health-row-agents')).toBeVisible();
  await expect(page.getByTestId('health-row-banc')).toHaveCount(0);
  // The mute broker, in words, under the cell of the metadata, on the line of its cluster.
  const meta = page.getByTestId('health-cell-mute-metadata');
  await expect(meta).toHaveAttribute('data-state', 'partial');
  await expect(page.getByTestId('health-row-mute')).toContainText('broker 7 muet');
  // The agents: some of them are silent, said as a count.
  const agents = page.getByTestId('health-cell-agents-agents');
  await expect(agents).toHaveAttribute('data-state', 'partial');
  await expect(page.getByTestId('health-row-agents')).toContainText(/muets? sur/);
  // A source that the cluster does not use has no colour: it is not a defect.
  const off = page.getByTestId('health-cell-mute-connect');
  await expect(off).toHaveAttribute('data-state', 'off');
  await expect(off).toHaveAttribute('data-level', 'none');
  // An empty box: the words are in its label.
  await expect(off).toHaveText('');
  await expect(off).toHaveAttribute('aria-label', /non configuré/);
  // The verdict is orange, and says why in the words of the sources.
  const verdict = page.getByTestId('health-verdict');
  await expect(verdict).toHaveAttribute('data-level', 'warn');
  await expect(verdict).toContainText(/sources? sur \d+ hors limite/);
  // The resources of Koncierge itself, and the page says what it holds.
  await expect(page.getByTestId('health-resources')).toContainText('de mémoire');
  await expect(page.getByTestId('health-volume')).toBeVisible();
});

test('a cluster whose address answers for another one is lost, and the grid does not call it ill', async ({ page }) => {
  await login(page);
  await waitCell(page, 'swapped', 'metadata', (c) => c.state === 'lost');
  await page.goto('/koncierge/health');
  await expect(page.getByTestId('health-verdict')).toBeVisible({ timeout: 30_000 });
  const lost = page.getByTestId('health-cell-swapped-metadata');
  await expect(lost).toHaveAttribute('data-state', 'lost');
  await expect(lost).toContainText('perdu');
  // The lines to look at come first; a cluster that is well says nothing of the kind on its own line.
  await expect(page.getByTestId('health-row-swapped')).toContainText('perdu');
  // A line, or a box past sixteen clusters.
  const well = page.getByTestId(/^health-(row|card)-banc$/);
  await expect(well).toBeVisible();
  await expect(well).not.toContainText('perdu');
});

test('a reader of clusters that are well sees a green verdict that says what it proves', async ({ page }) => {
  await login(page, 'sain');
  await waitCell(page, 'banc', 'offsets', (c) => c.state === 'ok');
  await waitCell(page, 'atelier', 'offsets', (c) => c.state === 'ok');
  await page.goto('/koncierge/health');
  const verdict = page.getByTestId('health-verdict');
  await expect(verdict).toHaveAttribute('data-level', 'ok');
  await expect(verdict).toContainText('Koncierge voit tout');
  await expect(verdict).toContainText(/\d+ sources lues à l’heure/);
});

test('a cell opens its detail: the cause of a mute broker, and the curve of the hour, said to be kept in memory', async ({ page }) => {
  await login(page, 'ecoute');
  await waitCell(page, 'mute', 'metadata', (c) => c.state === 'partial');
  await page.goto('/koncierge/health');
  // The screen chooses a source to read, and writes nothing in the address.
  await expect(page.getByTestId('health-detail')).toBeVisible();
  await expect(page).toHaveURL(/\/koncierge\/health$/);
  await page.getByTestId('health-cell-mute-metadata').click();
  const detail = page.getByTestId('health-detail');
  await expect(detail.locator('h4')).toHaveText('Mute');
  await expect(detail.locator('dd').first()).toHaveText('métadonnées');
  // The cause is told as a broker that does not answer Koncierge: never as a failure of the cluster, nor as a refused right.
  await page.getByTestId('health-detail-state').hover();
  await expect(page.locator('.tip-bubble')).toContainText('Un broker ne répond pas à Koncierge');
  await expect(detail.locator('a[href="/c/mute/b/7"]')).toBeVisible();
  await expect(page.getByTestId('health-curve')).toBeVisible({ timeout: 20_000 });
  await page.getByTestId('health-curve-memory').hover();
  await expect(page.locator('.tip-bubble')).toContainText('mémoire');
  await expect(page.locator('.tip-bubble')).toContainText('redémarrage');
});

test('a cluster that was never joined says so, with the number of tries and the command to copy', async ({ page }) => {
  await login(page);
  await waitCell(page, 'closed', 'metadata', (c) => c.state === 'never' && c.level === 'bad');
  await page.goto('/koncierge/health');
  await page.getByTestId('health-cell-closed-metadata').click();
  await expect(page.getByTestId('health-detail-never')).toContainText('jamais été joint');
  await expect(page.getByTestId('health-detail-command')).toHaveText('koncierge check -cluster closed');
  await expect(page.getByTestId('health-closes-note')).toHaveCount(0); // it grants nothing
  await expect(page.getByTestId('health-detail-error')).toBeVisible();
  // The pastille is red for a cluster that is not read, and says which.
  await expect(page.getByTestId('health-badge')).toHaveAttribute('data-level', 'bad');
});

test('a source that is refused for a right is told apart from a mute broker and from a server that is down: the right is named', async ({ page }) => {
  await login(page);
  await waitCell(page, 'refuse', 'metadata', (c) => c.state === 'denied');
  await page.goto('/koncierge/health');
  const cell = page.getByTestId('health-cell-refuse-metadata');
  await expect(cell).toHaveAttribute('data-state', 'denied');
  await expect(cell).toContainText('refusée');
  await expect(page.getByTestId('health-row-refuse')).toContainText(/manque Describe.*Group/);
  await cell.click();
  // A missing right is fixed on the Kafka side: it is not a defect of the collection, and the delays are not affected.
  await expect(page.getByTestId('health-detail-cause')).toContainText('Le compte de Koncierge n’a pas ce droit');
  await expect(page.getByTestId('health-detail-rights')).toContainText('Describe sur Group');
  // Neither the words of a broker that does not answer nor those of a server that is down.
  await expect(page.getByTestId('health-detail')).not.toContainText('ne répond pas');
  await expect(page.getByTestId('server-down')).toHaveCount(0);
});

test('a super administrator gets the line that grants a refused right, which says that it may close the groups to the other accounts', async ({ page }) => {
  await login(page, 'supa');
  await waitCell(page, 'refuse', 'metadata', (c) => c.state === 'denied');
  // The line comes from the rights, which are read from the brokers apart.
  const read = async () => (await (await page.request.get('/api/v1/koncierge/rights')).json()).clusters?.some((c: { id: string; read_at: number }) => c.id === 'refuse' && c.read_at > 0) ?? false;
  await expect.poll(read, { timeout: 120_000, intervals: [1000] }).toBe(true);
  await page.goto('/koncierge/health');
  await page.getByTestId('health-cell-refuse-metadata').click();
  await expect(page.getByTestId('health-detail-command')).toContainText("--group '*'");
  await expect(page.getByTestId('health-closes-note')).toContainText('allow.everyone.if.no.acl.found=true');
});
