import { test, expect } from '@playwright/test';
import { act, login } from './helpers';
import { openFold } from './donnees-helpers';
import { dateWords } from '../src/lib/dateWords';

// v33, lot C4a: « Analyser les clés ». The messages are produced here by the API, on a topic made for the spec.
const stamp = Date.now().toString(36);
const topic = `keysv33${stamp}`;

test.describe.configure({ mode: 'serial' });
test.beforeEach(async ({ page }) => {
  await login(page);
});
test.beforeAll(async ({ browser }) => {
  test.setTimeout(120_000);
  const page = await browser.newPage();
  await login(page);
  await act(page, { kind: 'topic.create', topic, partitions: 3, replication: 3 });
  for (let i = 0; i < 12; i++) await act(page, { kind: 'message.produce', topic, partition: i % 3, key: `client-${i % 2}`, value: `{"n":${i}}` });
  // The cost of a window rests on the rate of the topic, which two readings of the collection make.
  const rate = async () => (await (await page.request.get(`/api/v1/clusters/atelier/topics/${topic}`)).json()).summary?.rate;
  await expect.poll(rate, { timeout: 90_000, intervals: [1000] }).toBeDefined();
  await page.close();
});

test.describe('écran', () => {
  test('clés, geste: nothing is read when the page opens, the window changes the cost, the gesture counts and says so', async ({ page }, testInfo) => {
    const posts: string[] = [];
    page.on('request', (r) => {
      const u = new URL(r.url());
      if (r.method() === 'POST' && u.pathname.endsWith('/messages/keys')) posts.push(r.url());
    });
    await page.goto(`/c/atelier/t/${topic}?tab=messages`);
    await page.getByTestId('messages-mode-keys').click();
    await openFold(page, 'keys-ask');
    await expect(page.getByTestId('keys-ask')).toBeVisible();
    await expect(page.getByTestId('keys-window-10m')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('keys-cost')).toContainText(/\d offsets chez \d+ brokers/);
    await expect(page.getByTestId('keys-last')).toContainText('aucune depuis le démarrage');
    await page.getByTestId('keys-window-1h').click();
    await expect(page.getByTestId('keys-window-1h')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('keys-window-10m')).toHaveAttribute('aria-pressed', 'false');
    expect(posts).toEqual([]);
    await page.getByTestId('keys-window-10m').click();
    await page.getByTestId('keys-run').click();
    await expect(page.getByTestId('keys-counted')).toContainText('12 messages comptés');
    await expect(page.getByTestId('keys-last')).not.toContainText('aucune');
    expect(posts).toHaveLength(1);
    expect(posts[0]).toContain('window=10m');
    for (const w of [1280, 1500]) {
      await page.setViewportSize({ width: w, height: 900 });
      await page.getByTestId('keys-ask').screenshot({ path: testInfo.outputPath(`c4a-keys-ask-${w}.png`) });
    }
  });
});

test.describe('résultat', () => {
  test('clés, résultat: the keys and their partitions are drawn, the detail is folded, « Partitions ↗ » goes to the partitions', async ({ page }, testInfo) => {
    await page.goto(`/c/atelier/t/${topic}?tab=messages&mode=keys`);
    await openFold(page, 'keys-ask');
    await page.getByTestId('keys-run').click();
    await expect(page.getByTestId('keys-result')).toBeVisible();
    await expect(page.getByTestId('keys-headline')).toContainText('client-');
    await expect(page.getByTestId('keys-row')).toHaveCount(2);
    await expect(page.getByTestId('keys-col')).toHaveCount(3);
    await expect(page.getByTestId('keys-picto')).toHaveAttribute('data-icon', 'balance');
    await expect(page.getByTestId('keys-part').first()).toBeHidden();
    await page.getByTestId('keys-detail').locator('summary').click();
    await expect(page.getByTestId('keys-part').first()).toBeVisible();
    await expect(page.getByTestId('keys-part')).toHaveCount(3);
    for (const w of [1280, 1500]) {
      await page.setViewportSize({ width: w, height: 900 });
      await page.getByTestId('keys-result').screenshot({ path: testInfo.outputPath(`c4a-keys-result-${w}.png`) });
    }
    await page.getByTestId('keys-partitions').click();
    await expect(page).toHaveURL(/tab=partitions/);
  });
});

test.describe('coût', () => {
  test('clés, coût: what the window holds at the rate of the topic, bounded by what it holds, for the partition chosen; unknown rate said as such', async ({ page }) => {
    const asked: string[] = [];
    let rate: number | undefined = 500;
    await page.route('**/messages/estimate*', async (route) => {
      asked.push(route.request().url());
      const res = await route.fetch();
      const j = await res.json();
      j.held = 61000;
      j.messages = 100; // what the page cap of a reading says: not the cost of this analysis
      if (rate === undefined) delete j.rate;
      else j.rate = rate;
      await route.fulfill({ response: res, json: j });
    });
    await page.goto(`/c/atelier/t/${topic}?tab=messages&mode=keys&partition=0`);
    await openFold(page, 'keys-ask');
    // 10 min at 500 offsets a second is 300 000: bounded by the 61 000 held
    await expect(page.getByTestId('keys-cost')).toContainText(/Environ 61\s000 offsets/);
    await page.getByTestId('keys-window-1m').click();
    await expect(page.getByTestId('keys-cost')).toContainText(/Environ 30\s000 offsets/);
    await page.getByTestId('keys-partition-one').click();
    await expect.poll(() => asked.at(-1) ?? '').toContain('partition=0');
    rate = undefined;
    await page.getByTestId('keys-window-10m').click();
    await expect(page.getByTestId('keys-cost')).toContainText('pas connu');
    await expect(page.getByTestId('keys-cost')).not.toContainText('—');
  });
});

// The states: the real answer of the server, completed (a partition lost or cut, a rule on the key, more than 1 000 partitions) or refused.
async function answer(page: import('@playwright/test').Page, change: (j: any) => void) {
  await page.route('**/messages/keys*', async (route) => {
    const res = await route.fetch();
    const j = await res.json();
    change(j);
    await route.fulfill({ response: res, json: j });
  });
  await page.goto(`/c/atelier/t/${topic}?tab=messages&mode=keys`);
  await openFold(page, 'keys-ask');
  await page.getByTestId('keys-run').click();
}

test.describe('états', () => {
  test('clés, poids: a column is filled to the weight of its partition in the window, with its share', async ({ page }) => {
    await answer(page, (j) => {
      j.partitions.forEach((p: any, i: number) => (p.offsets = [800, 100, 100][i]));
    });
    const cols = page.getByTestId('keys-col');
    await expect(cols).toHaveCount(3);
    const heights = await cols.evaluateAll((els) => els.map((e) => [e.getAttribute('data-partition'), Number(e.querySelector('[data-testid=keys-fill]')!.getAttribute('height')), e.querySelector('[data-testid=keys-weight]')!.textContent]));
    const [heavy, ...light] = heights.sort((a, b) => (b[1] as number) - (a[1] as number));
    expect(heavy[2]).toMatch(/80\s%/);
    for (const l of light) {
      expect(l[2]).toMatch(/10\s%/);
      expect(l[1] as number).toBeCloseTo((heavy[1] as number) / 8, 0);
    }
  });

  test('clés, états: key masked (e), partition lost (g), partition cut (h), too many partitions (k)', async ({ page }) => {
    await answer(page, (j) => {
      j.key_hidden = true;
      j.keys = [];
    });
    await expect(page.getByTestId('keys-hidden')).toContainText('Ni clés, ni nombre de clés, ni aucune taille');
    await expect(page.getByTestId('keys-flow')).toHaveCount(0);
    await page.unrouteAll({ behavior: 'ignoreErrors' });
    await answer(page, (j) => {
      j.partitions[1] = { partition: j.partitions[1].partition, state: 'failed' };
    });
    await expect(page.getByTestId('keys-failed')).toContainText('Échantillon lu sur 2 partitions sur 3');
    await page.unrouteAll({ behavior: 'ignoreErrors' });
    await answer(page, (j) => {
      j.partitions[0].state = 'cut';
    });
    await expect(page.getByTestId('keys-cut')).toContainText('lecture arrêtée avant la fin de sa fenêtre');
    await page.unrouteAll({ behavior: 'ignoreErrors' });
    await answer(page, (j) => {
      for (let p = 3; p < 1003; p++) j.partitions.push({ partition: p, state: 'unread' });
    });
    await expect(page.getByTestId('keys-toomany')).toContainText('limité à 1 000 partitions');
  });

  test('clés, reste: the keys beyond the ten drawn are counted in the rest and in the folded detail', async ({ page }) => {
    await answer(page, (j) => {
      j.rest_keys = 7;
      j.rest_share = 0.25;
    });
    await expect(page.getByTestId('keys-rest')).toContainText('7 autres clés');
    await expect(page.getByTestId('keys-detail').locator('summary')).toContainText('7 autres clés');
  });

  test('clés, états: analysis already running (n), masking changed (f)', async ({ page }) => {
    for (const [code, testid, text] of [
      ['keys_running', 'keys-failure', 'déjà en cours sur ce cluster'],
      ['masking_changed', 'keys-failure', 'Les règles ont changé'],
    ] as const) {
      await page.route('**/messages/keys*', (route) => route.fulfill({ status: 409, json: { code, error: code } }));
      await page.goto(`/c/atelier/t/${topic}?tab=messages&mode=keys`);
      await openFold(page, 'keys-ask');
      await page.getByTestId('keys-run').click();
      await expect(page.getByTestId(testid)).toContainText(text);
      await expect(page.getByTestId('keys-result')).toHaveCount(0);
      await page.unrouteAll({ behavior: 'ignoreErrors' });
    }
  });
});


test.describe('partition', () => {
  test('clés, partition: the blocks offer « Toutes » or the partition of the reading, only it is counted, the window shown is the one the server read', async ({ page }) => {
    const posts: string[] = [];
    let body: any = null;
    page.on('request', (r) => {
      if (r.method() === 'POST' && new URL(r.url()).pathname.endsWith('/messages/keys')) posts.push(r.url());
    });
    page.on('response', async (r) => {
      if (r.request().method() === 'POST' && new URL(r.url()).pathname.endsWith('/messages/keys')) body = await r.json();
    });
    await page.goto(`/c/atelier/t/${topic}?tab=messages&mode=keys&partition=0`);
    await openFold(page, 'keys-ask');
    await expect(page.getByTestId('keys-partition-all')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('keys-partition-one')).toContainText('Partition 0');
    await page.getByTestId('keys-partition-one').click();
    await expect(page.getByTestId('keys-partition-one')).toHaveAttribute('aria-pressed', 'true');
    expect(posts).toEqual([]);
    await page.getByTestId('keys-run').click();
    await expect(page.getByTestId('keys-result')).toBeVisible();
    expect(posts).toHaveLength(1);
    expect(body.partition).toBe(0);
    expect(body.partitions).toHaveLength(1);
    expect(body.to_ms).toBeGreaterThan(body.from_ms);
    const shown = (await page.getByTestId('keys-read').textContent()) ?? '';
    // the whole window the server read, both ends, formatted as the application does (date and time, 2 digits), by the browser the page runs in
    const [from, to] = await page.evaluate(
      ([a, b]) => [a, b].map((ms) => new Date(ms).toLocaleString('fr-FR', { year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' })),
      [body.from_ms, body.to_ms],
    );
    expect(shown).toContain(dateWords(`· ${from} à ${to}`, { from, to }, 'fr'));
  });
});

test.describe('relecture web', () => {
  test('clés, relecture 11: one partition counted is told in the singular, more than four are cut and say so, the share is the sample\'s, the size of a key is told', async ({ page }) => {
    await answer(page, (j) => {
      j.keys[0].only_on = undefined;
      j.keys[0].size = 2048;
      j.keys[0].partitions = [3].map((p) => ({ partition: p, count: 4, share: 1 }));
    });
    await expect(page.getByTestId('keys-headline')).toContainText('de l’échantillon, vue sur la partition 3');
    await expect(page.getByTestId('keys-headline')).not.toContainText('partitions 3');
    await expect(page.getByTestId('keys-row').first()).toContainText(/2 (KiB|Kio)/);
    await page.unrouteAll({ behavior: 'ignoreErrors' });
    await answer(page, (j) => {
      j.keys[0].only_on = undefined;
      j.keys[0].partitions = [0, 1, 2, 3, 4, 5].map((p) => ({ partition: p, count: 1, share: 0.1 }));
    });
    await expect(page.getByTestId('keys-headline')).toContainText('sur les partitions 0, 1, 2, 3 et 2 autres');
    await expect(page.getByTestId('keys-headline')).toContainText('de l’échantillon');
  });

  test('clés, relecture 3: no key at all is said, not an empty title and an empty drawing', async ({ page }) => {
    await answer(page, (j) => {
      j.keys = [];
    });
    await expect(page.getByTestId('keys-headline')).toHaveText('Aucune clé dans cet échantillon.');
    await expect(page.getByTestId('keys-flow')).toHaveCount(0);
  });

  test('clés, relecture 3: the partitions that failed or were cut are one note each, five numbers and the rest, no cause told', async ({ page }) => {
    await answer(page, (j) => {
      j.partitions[0].state = 'cut';
      j.partitions[2].state = 'cut';
      j.partitions[1] = { partition: j.partitions[1].partition, state: 'failed' };
      for (let p = 3; p < 10; p++) j.partitions.push({ partition: p, state: 'failed' });
    });
    await expect(page.getByTestId('keys-failed')).toContainText('lu sur 2 partitions sur 10');
    await expect(page.getByTestId('keys-failed')).toContainText('p1, p3, p4, p5, p6 et 3 autres');
    await expect(page.getByTestId('keys-failed')).not.toContainText('p7');
    await expect(page.getByTestId('keys-cut')).toHaveCount(1);
    await expect(page.getByTestId('keys-cut')).toContainText('p0, p2');
    await expect(page.getByTestId('keys-cut')).not.toContainText('secondes');
  });

  test('clés, relecture 3: a detail cut at 20 partitions says what it leaves out', async ({ page }) => {
    await answer(page, (j) => {
      for (let p = 3; p < 30; p++) j.partitions.push({ partition: p, state: 'counted', offsets: 1, read: 1, with_key: 1, without_key: 0 });
    });
    await page.getByTestId('keys-detail').locator('summary').click();
    await expect(page.getByTestId('keys-part')).toHaveCount(20);
    await expect(page.getByTestId('keys-part-more')).toContainText('10 autres partitions');
  });

  test('clés, relecture 16: a refused right and a busy cluster are told apart, and never « par un autre compte »', async ({ page }) => {
    let status = 403;
    await page.route('**/messages/keys*', (route) => (route.request().method() === 'POST' ? route.fulfill({ status, json: { code: status === 409 ? 'keys_running' : 'forbidden', message: 'x' } }) : route.continue()));
    await page.goto(`/c/atelier/t/${topic}?tab=messages&mode=keys`);
    await openFold(page, 'keys-ask');
    await page.getByTestId('keys-run').click();
    await expect(page.getByTestId('keys-failure')).toContainText('n’a pas le droit de lire les messages');
    status = 409;
    await page.getByTestId('keys-run').click();
    await expect(page.getByTestId('keys-failure')).toContainText('déjà en cours sur ce cluster');
    await expect(page.getByTestId('keys-failure')).not.toContainText('autre compte');
  });
});
