import { expect, test, type Page } from '@playwright/test';
import { login } from './helpers';
import { writesCase, type Case } from './writes-cases';

// The axis Write of the Health tab of a broker (step 13 of 0.61): the path of a write, a case at a time. The route `writes` is replaced by the
// answers of `writesCase`, on the cluster `agents` (twelve brokers with agents).
async function open(page: Page, kind: Case, broker: number, size = { width: 1440, height: 900 }) {
  await page.setViewportSize(size);
  await page.route('**/api/v1/clusters/agents/writes*', (route) => route.fulfill({ json: writesCase(kind, Date.now()) }));
  await page.goto(`/c/agents/b/${broker}?tab=health&by=write`);
  await expect(page.getByTestId('broker-write-path')).toBeVisible();
  await expect(page.getByTestId('write-ruler')).toBeVisible();
}

/** No text of the drawing is cut by its frame or laid over another. */
async function expectClean(page: Page) {
  const bad = await page.getByTestId('broker-write-path').evaluate((root) => {
    const svg = root.querySelector('svg')!.getBoundingClientRect();
    const texts = [...root.querySelectorAll('svg text')].filter((e) => e.textContent?.trim()).map((e) => ({ s: e.textContent!.trim(), r: e.getBoundingClientRect() }));
    const out: string[] = [];
    texts.forEach((a, i) => {
      if (a.r.right > svg.right + 1 || a.r.left < svg.left - 1 || a.r.bottom > svg.bottom + 2) out.push(`out: ${a.s}`);
      for (const b of texts.slice(i + 1)) {
        const w = Math.min(a.r.right, b.r.right) - Math.max(a.r.left, b.r.left);
        const h = Math.min(a.r.bottom, b.r.bottom) - Math.max(a.r.top, b.r.top);
        if (w > 1 && h > 3) out.push(`overlap: ${a.s} / ${b.s}`);
      }
    });
    return out;
  });
  expect(bad).toEqual([]);
}

const sizes = [{ width: 1280, height: 800 }, { width: 1440, height: 900 }];
const place = (page: Page, id: string) => page.getByTestId(`write-place-${id}`);

test.describe('the path of a write in the Health of a broker', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  for (const size of sizes) {
    test(`${size.width} px: a slow follower, broker 3 waits for broker 5, which makes eight brokers wait`, async ({ page }) => {
      await open(page, 'slow', 3, size);
      await expect(page.getByTestId('broker-health-top-verdict')).toContainText('Broker 3 attend broker 5');
      await expect(page.getByTestId('broker-write-waiters')).toContainText('8 brokers');
      await expect(page.getByTestId('write-seg-copies')).toHaveAttribute('data-warn', 'true');
      await expect(place(page, 'copies')).toHaveAttribute('data-warn', 'true');
      await expect(page.getByTestId('write-follower-5')).toBeVisible();
      await expect(page.getByTestId('broker-write-path')).toContainText('broker 5 en retard');
      await expect(page.getByTestId('broker-write-path')).toContainText(/25\s+ms chez lui/);
      await expect(page.getByTestId('write-limit')).toContainText('alerte à 20 ms');
      await expectClean(page);
    });
  }

  test('the slow follower itself, and another broker that waits for it', async ({ page }) => {
    await open(page, 'slow', 5);
    await expect(page.getByTestId('broker-health-top-verdict')).toContainText('Broker 5 fait attendre 8 brokers');
    await expect(page.getByTestId('write-seg-leader')).toHaveAttribute('data-warn', 'true');
    await open(page, 'slow', 6);
    await expect(page.getByTestId('broker-health-top-verdict')).toContainText('Broker 6 attend broker 5');
  });

  test('opened on its own address, the list of the clusters comes last: the writes are read as soon as it is there', async ({ page }) => {
    await page.route(/\/api\/v1\/clusters$/, async (route) => {
      await new Promise((r) => setTimeout(r, 1500));
      await route.continue();
    });
    await open(page, 'slow', 3);
    await expect(page.getByTestId('broker-health-top-verdict')).toContainText('Broker 3 attend broker 5');
  });

  test('everything is fine: nothing amber, "comme d\'habitude"', async ({ page }) => {
    await open(page, 'calm', 6);
    await expect(page.getByTestId('broker-health-top-verdict')).toContainText('Kafka ne freine pas');
    await expect(page.locator('[data-warn="true"]')).toHaveCount(0);
    await expect(page.getByTestId('write-usual')).toContainText('comme d’habitude');
    await expectClean(page);
  });

  const causes: [Case, RegExp, string | null][] = [
    ['unnamed', /Les copies sont lentes/, 'copies'],
    ['queue', /Les écritures font la queue/, 'queue'],
    ['leader', /Broker 3 écrit lentement/, 'leader'],
    ['response', /Les réponses sortent mal/, 'response'],
    ['throttled', /Un quota fait patienter/, null],
  ];
  for (const [kind, said, step] of causes) {
    test(`${kind}: the verdict and the step in amber`, async ({ page }) => {
      for (const size of sizes) {
        await open(page, kind, 3, size);
        await expect(page.getByTestId('broker-health-top-verdict')).toContainText(said);
        if (step) await expect(page.getByTestId(`write-seg-${step}`)).toHaveAttribute('data-warn', 'true');
        else await expect(page.getByTestId('write-throttle')).toBeVisible();
        await expectClean(page);
      }
    });
  }

  test('the leader that waits for nobody: the copies are not waited for', async ({ page }) => {
    await open(page, 'leader', 3);
    await expect(page.getByTestId('broker-write-path')).toContainText('pas attendues');
  });

  test('a silent agent: all hatched, the duration unknown, the sentence of the rule', async ({ page }) => {
    for (const size of sizes) {
      await open(page, 'silent', 3, size);
      await expect(page.getByTestId('broker-health-top-verdict')).toContainText('Broker 3 ne se mesure plus');
      await expect(page.getByTestId('write-total')).toHaveText('durée inconnue');
      await expect(page.getByTestId('write-silence')).toContainText('ne répond plus');
      await expect(page.getByTestId('broker-write-path')).toHaveAttribute('data-mode', 'silent');
      await expectClean(page);
    }
  });

  test('the choice Resources / Write: Resources by default, `by=write` in the address', async ({ page }) => {
    await page.route('**/api/v1/clusters/agents/writes*', (route) => route.fulfill({ json: writesCase('slow', Date.now()) }));
    await page.goto('/c/agents/b/3?tab=health');
    await expect(page.getByTestId('broker-health-by-load')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('broker-write-path')).toHaveCount(0);
    await page.getByTestId('broker-health-by-write').click();
    await expect(page).toHaveURL(/by=write/);
    await expect(page.getByTestId('broker-write-path')).toBeVisible();
    await page.getByTestId('broker-health-by-load').click();
    await expect(page).not.toHaveURL(/by=write/);
  });
  test('the bands in time, the detail of the step chosen, the advice and its command (step 14)', async ({ page }) => {
    for (const size of sizes) {
      await open(page, 'slow', 3, size);
      await expect(page.getByTestId('broker-write-bands')).toBeVisible();
      for (const id of ['write', 'threads', 'lots']) await expect(page.getByTestId(`frieze-${id}`)).toBeVisible();
      await expect(page.getByTestId('broker-write-bands')).toContainText('alerte à 20 ms');
      await expect(page.getByTestId('broker-write-bands')).toContainText('alertes à 80 et 90');
      await expect(page.getByTestId('write-bands-since')).toContainText('depuis');
      // The card holds in the window: nothing scrolls.
      expect(await page.evaluate(() => document.documentElement.scrollHeight <= window.innerHeight + 1)).toBe(true);
      await expectClean(page);
    }
    // The pointer dates what it reads.
    const box = (await page.getByTestId('frieze-write').boundingBox())!;
    await page.mouse.move(box.x + box.width * 0.4, box.y + box.height / 2);
    await expect(page.locator('[data-testid="broker-write-bands"] svg text', { hasText: /\d{2}:\d{2}/ }).first()).toBeVisible();
    // The step in cause by default, then another one chosen by a click and from the keyboard.
    await expect(page.getByTestId('broker-write-side')).toHaveAttribute('data-place', 'copies');
    await expect(page.getByTestId('write-detail-waits')).toContainText('broker 5');
    await expect(page.getByTestId('write-detail-home')).toContainText(/25\s+ms/);
    await expect(page.getByTestId('write-advice')).toContainText('broker 5');
    await expect(page.getByTestId('write-nothing')).toContainText('Broker 3, lui, n’a rien à corriger');
    await expect(page.getByTestId('write-to-broker')).toHaveAttribute('href', /\/b\/5\?.*by=write/);
    await place(page, 'queue').click();
    await expect(page.getByTestId('broker-write-side')).toHaveAttribute('data-place', 'queue');
    await expect(place(page, 'queue')).toHaveAttribute('aria-pressed', 'true');
    await place(page, 'leader').focus();
    await page.keyboard.press('Enter');
    await expect(page.getByTestId('broker-write-side')).toHaveAttribute('data-place', 'leader');
    await expect(page.getByTestId('write-to-resources')).toBeVisible();
    await place(page, 'producers').click();
    await expect(page.getByTestId('write-detail-oneLot')).toBeVisible();
  });

  test('a long response with free network threads and a processor at 20 %: the machine first, then the pauses, no network card (step 29)', async ({ page }) => {
    for (const size of sizes) {
      await open(page, 'responseFree', 3, size);
      await expect(page.getByTestId('broker-write-side')).toHaveAttribute('data-place', 'response');
      await expect(page.getByTestId('write-advice')).toContainText(/Threads libres, processeur à 20\s%\. Regarder d’abord celui de sa machine, que Koncierge ne mesure pas, puis ses pauses \(GC\)\./);
      await expect(page.getByTestId('write-advice')).not.toContainText('carte réseau');
      await expect(page.getByTestId('write-detail-cpu')).toContainText(/20\s%/);
      await expect(page.getByTestId('write-command')).toHaveCount(0);
      await expectClean(page);
    }
  });

  test('the command to copy, and the broker that is the cause although it is fast itself', async ({ page }) => {
    await open(page, 'queue', 3);
    await expect(page.getByTestId('write-command')).toContainText('num.io.threads=16');
    await page.getByTestId('write-copy').click();
    await open(page, 'common', 3);
    await expect(page.getByTestId('broker-health-top-verdict')).toContainText('Broker 3 fait attendre 2 brokers');
    await expect(page.getByTestId('broker-health-top-verdict')).not.toContainText('ne freine pas');
    await expect(page.getByTestId('write-advice')).toContainText('broker 3');
    await expect(page.getByTestId('write-nothing')).toHaveCount(0);
    await expect(page.getByTestId('broker-write-waiters')).toHaveCount(0);
  });

  test('a broker under the limit that waits for another: a note, its copies are late, not « comme d’habitude » (step 21c)', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.route('**/api/v1/clusters/agents/writes*', (route) => {
      const w = writesCase('slow', Date.now());
      route.fulfill({ json: { ...w, brokers: w.brokers!.map((b) => (b.id === 2 ? { ...b, state: 'ok', mean_ms: 15, usual_ms: 2 } : b)) } });
    });
    await page.goto('/c/agents/b/2?tab=health&by=write');
    await expect(page.getByTestId('broker-write-path')).toBeVisible();
    await expect(page.getByTestId('broker-health-top-verdict')).toContainText('Broker 2 attend broker 5');
    await expect(page.getByTestId('broker-health-top-verdict')).toContainText('sous le seuil de 20');
    await expect(page.getByTestId('broker-health-top')).not.toContainText('comme d’habitude');
    await expect(page.getByTestId('broker-write-path')).not.toContainText('toutes à jour');
    await expect(page.getByTestId('broker-write-path')).toContainText('broker 5 en retard');
  });

  test('Resources is shown without waiting for the route `writes`, held back for 5 s (step 21c)', async ({ page }) => {
    await page.route('**/api/v1/clusters/agents/writes*', async (route) => {
      await new Promise((r) => setTimeout(r, 5000));
      await route.fulfill({ json: writesCase('slow', Date.now()) }).catch(() => undefined);
    });
    await page.goto('/c/agents/b/3?tab=health');
    await expect(page.getByTestId('broker-health')).toBeVisible({ timeout: 4000 });
    await expect(page.getByTestId('broker-health-top')).toBeVisible({ timeout: 4000 });
    await page.getByTestId('broker-health-by-write').click();
    await expect(page.getByTestId('broker-write-loading')).toBeVisible();
    await expect(page.getByTestId('broker-write-path')).toBeVisible({ timeout: 10_000 });
  });
});
