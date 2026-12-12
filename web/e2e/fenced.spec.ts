import { test, expect, type Route } from '@playwright/test';
import { issue, login, tile } from './helpers';
import { prefs } from './frame-helpers';

// A broker isolated from its controller is not a lost one (v17, B4, B8): it runs, the metadata does not
// list it. The preset fenced has broker 4 isolated and broker 9 stopped, side by side on the map. It is
// replayed at the start of the server (5 minutes in, at a speed of 30), so the test waits for the two.

interface Broker {
  id: number;
  lost: boolean;
  fenced?: boolean;
}

test.beforeEach(async ({ page }) => {
  test.setTimeout(90_000);
  await login(page);
  await expect
    .poll(
      async () => {
        const r = await page.request.get('/api/v1/clusters/fenced/map');
        if (!r.ok()) return 'no map yet';
        const brokers: Broker[] = (await r.json()).racks.flatMap((d: { machines: { brokers: Broker[] }[] }) => d.machines.flatMap((m) => m.brokers));
        const of = (id: number) => brokers.find((b) => b.id === id);
        return of(4)?.fenced && of(9)?.lost && !of(9)?.fenced ? 'both' : 'waiting';
      },
      { timeout: 60_000, intervals: [1000] },
    )
    .toBe('both');
});

test('the isolated broker has its flag and not the look of a lost one; the lost one is unchanged', async ({ page }) => {
  await page.goto('/c/fenced');
  await expect(tile(page, 4)).toHaveAttribute('data-fenced', 'true');
  await expect(tile(page, 4)).toHaveAttribute('data-lost', 'false');
  await expect(tile(page, 4)).not.toHaveClass(/\blost\b/);
  await expect(tile(page, 4)).not.toHaveClass(/hatch-lost/);
  await expect(page.getByTestId('map-fenced-4')).toContainText('isolé');
  await expect(page.getByTestId('map-fenced-icon-4')).toHaveCount(1);
  await expect(tile(page, 4).getByText('perdu')).toHaveCount(0);
  // It is still a broker that runs: its figures are told, not "perdu".
  await expect(tile(page, 4)).toContainText('0 L · 0 S');

  await expect(tile(page, 9)).toHaveAttribute('data-lost', 'true');
  await expect(tile(page, 9)).toHaveAttribute('data-fenced', 'false');
  await expect(tile(page, 9)).toHaveClass(/\blost\b/);
  await expect(tile(page, 9)).toContainText('hors ligne');
  await expect(page.getByTestId('map-fenced-9')).toHaveCount(0);
  // Nothing else is flagged.
  await expect(page.locator('[data-testid^="map-fenced-"]:not([data-testid^="map-fenced-icon-"])')).toHaveCount(1);

  await tile(page, 4).locator('a.body').hover();
  await expect(page.locator('#tip-bubble')).toContainText('absent des métadonnées, mais répond encore');
});

test('the legend of the map tells the isolated broker', async ({ page }) => {
  await page.goto('/c/fenced');
  await expect(page.getByTestId('map-legend-fenced')).toContainText('isolé : en marche, sans leader');
  await expect(page.getByTestId('map-legend-fenced-icon')).toHaveCount(1);
});

test('the home has a card for each: broker_fenced for 4, broker_lost for 9', async ({ page }) => {
  await page.goto('/c/fenced');
  const fenced = issue(page, 'broker_fenced');
  const lost = issue(page, 'broker_lost');
  await expect(fenced).toHaveCount(1);
  await expect(lost).toHaveCount(1);
  await expect(fenced).toHaveAttribute('data-issue', 'broker_fenced:4');
  await expect(lost).toHaveAttribute('data-issue', 'broker_lost:9');
  await expect(fenced).toContainText('Broker 4 isolé');
  await expect(lost).toContainText('Broker 9 perdu');
  await expect(fenced).toHaveClass(/warn/);
  await expect(lost).toHaveClass(/severe/);
  await expect(fenced).toContainText('partitions');

  // Unfolded: the sentence, with the hour, and what to check.
  await fenced.click();
  await expect(page.getByTestId('issue-fenced-line')).toContainText(/Broker 4 isolé par le contrôleur depuis (\d\d\/\d\d )?\d\d:\d\d : il répond encore, mais ne porte plus aucun leader et ses réplicas sortent des ISR\./);
  await expect(page.getByTestId('issues-panel')).toContainText('le réseau entre ce broker et les contrôleurs');
  // Its objects are topics, as those of a lost broker.
  await expect(page.locator('ol.objects a.obj').first()).toHaveAttribute('href', /\/t\//);
});

test('the page of the isolated broker says it, where the lost one says "perdu"', async ({ page }) => {
  await page.goto('/c/fenced/b/4');
  await expect(page.getByTestId('broker-fenced')).toContainText('isolé');
  await page.goto('/c/fenced/b/9');
  await expect(page.getByTestId('broker-fenced')).toHaveCount(0);
  await expect(page.getByTestId('broker-lost')).toContainText('perdu');
});

test('in English the words are those of the interface', async ({ page }) => {
  await page.goto('/c/fenced');
  await prefs(page).lang('en');
  await expect(page.getByTestId('map-fenced-4')).toContainText('isolated');
  await expect(issue(page, 'broker_fenced')).toContainText('Broker 4 isolated');
  await expect(page.getByTestId('map-legend-fenced')).toContainText('isolated: running, no leader');
  // Back to French, which the account keeps.
  const saved = page.waitForResponse((r) => r.url().endsWith('/me/prefs') && r.request().method() === 'PUT');
  await prefs(page).lang('fr');
  await saved;
});

test('on a dense map the isolated cell has its own amber mark, the lost one stays red', async ({ page }) => {
  const sized = async (route: Route) => {
    const res = await route.fetch();
    const body = await res.json();
    const machines: { lost: boolean; brokers: Record<string, unknown>[] }[] = body.racks.flatMap((d: { machines: never[] }) => d.machines);
    const template = machines[0].brokers[0];
    for (const m of machines) m.brokers = [];
    for (let i = 0; i < 70; i++) machines[i % machines.length].brokers.push({ ...template, id: i + 1, lost: i < 2, fenced: i === 0 });
    for (const m of machines) m.lost = false;
    for (const d of body.racks) d.lost = false;
    await route.fulfill({ response: res, json: body });
  };
  await page.route('**/api/v1/clusters/fenced/map*', sized);
  await page.goto('/c/fenced');
  await expect(page.locator('[data-testid^="map-broker-"].dense')).toHaveCount(70);
  await expect(tile(page, 1)).toHaveAttribute('data-fenced', 'true');
  await expect(tile(page, 1)).toHaveClass(/fenced/);
  await expect(tile(page, 1)).not.toHaveClass(/\blost\b/);
  await expect(tile(page, 2)).toHaveClass(/\blost\b/);
  await expect(tile(page, 2)).not.toHaveClass(/fenced/);
  // A cell has no flag: its tooltip says it.
  await expect(page.locator('[data-testid^="map-fenced-"]')).toHaveCount(0);
  await tile(page, 1).locator('a.body').hover();
  await expect(page.locator('#tip-bubble')).toContainText('absent des métadonnées, mais répond encore');
});
