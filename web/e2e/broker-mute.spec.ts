import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';
import { brokerAct } from './physique-helpers';

// A broker that says nothing within a step is set aside by the collection, and the screens say so
// (v11, step 5, sections 1 and 2). `mute` is `small` whose broker 7 falls
// silent from the fifth second on (see serve.sh); open to actions for their previews only, nothing is run.
// Set ASIDE_SHOTS to a folder to keep the captures of the human pass there.

test.beforeEach(async ({ page }) => {
  test.setTimeout(120_000); // the cluster falls silent a few seconds after the start, and the collection sees it a cycle later
  await login(page);
});

interface Broker {
  id: number;
  stale_since?: number;
  values_at?: number;
}

/** Waits until the collection has set broker 7 aside, and gives its two dates. */
async function silent(page: Page): Promise<Required<Broker>> {
  let found: Broker | undefined;
  await expect
    .poll(
      async () => {
        const r = await page.request.get('/api/v1/clusters/mute/brokers');
        if (!r.ok()) return false;
        found = ((await r.json()).brokers as Broker[] | undefined)?.find((b) => b.id === 7);
        return !!found?.stale_since && !!found.values_at;
      },
      { timeout: 90_000, intervals: [1000] },
    )
    .toBe(true);
  return found as Required<Broker>;
}

const lang = 'fr-FR';
const hm = (ms: number) => new Date(ms).toLocaleTimeString(lang, { hour: '2-digit', minute: '2-digit' });
const hms = (ms: number) => new Date(ms).toLocaleTimeString(lang, { hour: '2-digit', minute: '2-digit', second: '2-digit' });

async function shot(page: Page, name: string) {
  const dir = process.env.ASIDE_SHOTS;
  if (dir) await page.screenshot({ path: `${dir}/${name}.png` });
}

test('the API gives its two dates to the broker that says nothing, and to it alone', async ({ page }) => {
  const at = await silent(page);
  expect(at.values_at).toBeLessThan(at.stale_since);
  const map = await (await page.request.get('/api/v1/clusters/mute/map')).json();
  const all = map.racks.flatMap((r: { machines: { brokers: Broker[] }[] }) => r.machines.flatMap((m) => m.brokers)) as Broker[];
  expect(all).toHaveLength(12);
  expect(all.filter((b) => b.stale_since).map((b) => b.id)).toEqual([7]);
  // Another cluster has no stale broker.
  const banc = await (await page.request.get('/api/v1/clusters/banc/brokers')).json();
  expect((banc.brokers as Broker[]).filter((b) => b.stale_since)).toEqual([]);
});

test('the map hatches the tile of the broker that says nothing, and says since when, the others bearing no mark', async ({ page }) => {
  const at = await silent(page);
  await page.goto('/c/mute');
  const tile = page.getByTestId('map-broker-7');
  await expect(tile).toHaveAttribute('data-stale', 'true');
  await expect(tile).toContainText(`périmé depuis ${hm(at.stale_since)}`);
  // Its figures stay, the last ones.
  await expect(tile).toContainText('leaders');
  // Hatched and dashed: not on the colour alone.
  await expect(tile).toHaveCSS('border-top-style', 'dashed');
  expect(await tile.evaluate((el) => getComputedStyle(el).backgroundImage)).toContain('repeating-linear-gradient');

  await tile.locator('a.body').hover();
  await expect(page.locator('#tip-bubble')).toContainText(
    `Périmé depuis ${hm(at.stale_since)} : muet au cycle de ${hms(at.stale_since)}, réinterrogé au prochain cycle ; valeurs de ${hms(at.values_at)}`,
  );
  await shot(page, 'carte-claire'); // with its tooltip
  await page.mouse.move(0, 0);

  for (const id of [1, 2, 3, 4, 5, 6, 8, 9, 10, 11, 12]) {
    const other = page.getByTestId(`map-broker-${id}`);
    await expect(other).toHaveAttribute('data-stale', 'false');
    await expect(other).not.toContainText('périmé');
  }
  // The line under the map counts them.
  await expect(page.getByTestId('map-mute')).toHaveText('1 broker muet écarté de la collecte jusqu’au prochain cycle.');
});

test('the problem of the silent broker is in the panel, and a cluster that answers has no line under its map', async ({ page }) => {
  await silent(page);
  await page.goto('/c/mute');
  await expect(page.getByTestId('issue-broker_mute')).toHaveCount(1);
  await page.goto('/c/banc');
  await expect(page.getByTestId('cluster-map')).toBeVisible();
  await expect(page.getByTestId('map-mute')).toHaveCount(0);
  await expect(page.locator('[data-stale="true"]')).toHaveCount(0);
});

test('the problem of the silent broker says since when, and the age of its figures, in the words of the mock-up', async ({ page }) => {
  const at = await silent(page);
  await page.goto('/c/mute');
  const issue = page.getByTestId('issue-broker_mute');
  await expect(issue).toContainText('Broker 7 muet');
  await expect(issue.locator('.facts')).toHaveText(
    `il ne répond plus depuis ${hms(at.stale_since)}, ses valeurs datent de ${hms(at.values_at)} ; il reste dans les métadonnées`,
  );
  await shot(page, 'probleme-muet');
});

test('the banner of the page tells how long the silence has lasted once it is long, and not before', async ({ page }) => {
  const at = await silent(page);
  // A short silence has no length, only its date.
  await page.goto('/c/mute/b/7');
  await expect(page.getByTestId('broker-mute-banner')).toContainText(`depuis ${hms(at.stale_since)}, valeurs du`);
  await expect(page.getByTestId('broker-mute-banner')).not.toContainText('(depuis');

  // The same broker, silent for 3 h 12: the live answer is moved back in time.
  const since = Date.now() - ((3 * 60 + 12) * 60 + 10) * 1000;
  await page.route('**/api/v1/clusters/mute/brokers/7', async (route) => {
    const r = await route.fetch();
    const body = await r.json();
    await route.fulfill({ response: r, json: { ...body, stale_since: since, values_at: since - 30_000 } });
  });
  await page.goto('/c/mute/b/7');
  const banner = page.getByTestId('broker-mute-banner');
  // (the date comes before the time when it is not today's)
  await expect(banner).toContainText(
    new RegExp(`écarté de la collecte depuis (\\d\\d/\\d\\d )?${hms(since)} \\(depuis 3 h 12\\), valeurs du (\\d\\d/\\d\\d )?${hms(since - 30_000)}`),
  );
  await shot(page, 'broker-7-longtemps');
});

test('the page of the broker has its badge and its banner, and the figures hatched', async ({ page }) => {
  const at = await silent(page);
  await page.goto('/c/mute/b/7');
  await expect(page.getByRole('heading', { name: 'Broker 7' })).toBeVisible();
  await expect(page.getByTestId('broker-stale')).toHaveText(`périmé depuis ${hm(at.stale_since)}`);
  const banner = page.getByTestId('broker-mute-banner');
  await expect(banner).toContainText('Ce broker ne répond plus');
  await expect(banner).toContainText(`écarté de la collecte depuis ${hms(at.stale_since)}, valeurs du ${hms(at.values_at)}`);
  await expect(banner).toContainText('Il sera réinterrogé au prochain cycle');
  await shot(page, 'broker-7');

  // A broker that answers has neither.
  await page.goto('/c/mute/b/6');
  await expect(page.getByRole('heading', { name: 'Broker 6' })).toBeVisible();
  await expect(page.getByTestId('broker-stale')).toHaveCount(0);
  await expect(page.getByTestId('broker-mute-banner')).toHaveCount(0);
});

test('the preview of an action that touches it says that it is silent, and the others are not named', async ({ page }) => {
  await silent(page);
  await page.goto('/c/mute/b/7');
  await brokerAct(page, 'broker-drain-action');
  const preview = page.getByTestId('action-preview');
  if (!(await preview.isVisible())) await page.getByTestId('action-preview-button').click();
  await expect(preview).toBeVisible();
  const line = page.getByTestId('plan-mute-7');
  await expect(line).toContainText('Broker 7 muet : l’écriture garde ses délais habituels');
  await expect(line.getByTestId('plan-mute-badge')).toHaveText('muet');
  await expect(page.locator('[data-testid^="plan-mute-"]:not([data-testid="plan-mute-badge"])')).toHaveCount(1);
  // Nothing is written: the button of the run stays to be clicked, and the preview is the same as before.
  await expect(page.getByTestId('action-confirm')).toBeVisible();
  await shot(page, 'apercu-action');

  // The drain of a broker that answers has no such line.
  await page.goto('/c/mute/b/6');
  await brokerAct(page, 'broker-drain-action');
  const other = page.getByTestId('action-preview');
  if (!(await other.isVisible())) await page.getByTestId('action-preview-button').click();
  await expect(other).toBeVisible();
  await expect(page.getByTestId('plan-mute-6')).toHaveCount(0);
});

test('the dark theme keeps the hatching readable', async ({ page }) => {
  await silent(page);
  await page.emulateMedia({ colorScheme: 'dark' });
  await page.goto('/c/mute');
  await expect(page.getByTestId('map-broker-7')).toHaveAttribute('data-stale', 'true');
  await shot(page, 'carte-sombre');
});
