import { expect, test, type Page } from '@playwright/test';
import { login } from './helpers';
import { batchingCase, type BatchCase } from './batching-cases';

// The axis Lots of Topics (by=batches): the topics to regroup, two conveyor belts, the gain and the wait, and the table. The route `batching` is
// replaced by the answers of `batching-cases.ts`. Then the axis Découpage, on the real server, at the same widths. `split31` has topics of every verdict.
const C = '/c/split31';
const SIZES = [{ width: 1280, height: 800 }, { width: 1440, height: 900 }];

/** The right column reads the topic chosen (Around): the topics of the cases do not exist on split31. */
async function serveTopics(page: Page, kind: BatchCase) {
  const names = (batchingCase(kind).topics ?? []).map((t) => encodeURIComponent(t.topic));
  await page.route(new RegExp(`/api/v1/clusters/split31/topics/(${names.map((n) => n.replace(/\./g, '\\.')).join('|')})(/.*)?(\\?.*)?$`), (route) =>
    route.fulfill({ json: route.request().url().includes('/groups') ? [] : { summary: { state: 'ok' } } }),
  );
}

async function open(page: Page, kind: BatchCase, query = 'by=batches') {
  await page.route('**/api/v1/clusters/split31/batching*', (route) => route.fulfill({ json: batchingCase(kind) }));
  await serveTopics(page, kind);
  await page.goto(`${C}/org?tab=topics&${query}`);
}

/** The list of the topics of split31 is replaced by `names`, narrowed by the text searched as the server does. */
async function listAs(page: Page, names: string[]) {
  await page.route(/\/api\/v1\/clusters\/split31\/topics(\?.*)?$/, async (route) => {
    const res = await route.fetch();
    const json = await res.json();
    const q = (new URL(route.request().url()).searchParams.get('q') ?? '').toLowerCase();
    const items = names.filter((n) => n.toLowerCase().includes(q)).map((name) => ({ ...json.items[0], name, family: undefined }));
    await route.fulfill({ response: res, json: { ...json, items, total: items.length } });
  });
}

/** No text of the drawing leaves it, and no two overlap. */
async function expectClean(page: Page, root: string) {
  const bad = await page.evaluate((sel) => {
    const out: string[] = [];
    const svg = document.querySelector(sel)!.closest('svg')!.getBoundingClientRect();
    const texts = [...document.querySelectorAll(`${sel} text`)].filter((t) => t.textContent?.trim() && t.getBoundingClientRect().width > 0);
    for (const t of texts) {
      const r = t.getBoundingClientRect();
      if (r.right > svg.right + 1 || r.left < svg.left - 1) out.push(`out: ${t.textContent}`);
    }
    for (let i = 0; i < texts.length; i++) for (let j = i + 1; j < texts.length; j++) {
      const a = texts[i].getBoundingClientRect(), c = texts[j].getBoundingClientRect();
      if (a.left < c.right - 1 && c.left < a.right - 1 && a.top < c.bottom - 1 && c.top < a.bottom - 1) out.push(`overlap: ${texts[i].textContent} / ${texts[j].textContent}`);
    }
    return out;
  }, root);
  expect(bad).toEqual([]);
}

for (const size of SIZES) {
  test.describe(`${size.width} px`, () => {
    test.use({ viewport: size });
    const errors: string[] = [];
    test.beforeEach(async ({ page }) => {
      errors.length = 0;
      page.on('console', (m) => m.type() === 'error' && errors.push(m.text()));
      page.on('pageerror', (e) => errors.push(String(e)));
      await login(page);
    });
    test.afterEach(() => expect(errors).toEqual([]));

    test('small lots: the list, the first topic chosen, two belts with the same messages, the gain and the wait', async ({ page }) => {
      await open(page, 'small');
      await expect(page.getByTestId('org-by-batches')).toContainText('2 sur 13');
      await expect(page.getByTestId('batches-line-web.clickstream.raw.v1')).toBeVisible();
      await expect(page.getByTestId('batches-detail')).toHaveAttribute('data-topic', 'web.clickstream.raw.v1');
      await expect(page.getByTestId('batches-belt-today')).toHaveAttribute('data-crates', '10');
      await expect(page.getByTestId('batches-belt-full')).toHaveAttribute('data-crates', '2');
      await expect(page.getByTestId('batches-gain')).toContainText('5 fois moins');
      await expect(page.getByTestId('batches-wait')).toContainText('s d’attente');
      await expect(page.getByTestId('batches-caption')).toContainText('16');
      await expect(page.getByTestId('batches-little')).toContainText('moins de 5 %');
      await page.getByTestId('batches-line-audit.user-actions.v1').click();
      await expect(page.getByTestId('batches-detail')).toHaveAttribute('data-topic', 'audit.user-actions.v1');
      await expectClean(page, '[data-testid="org-batches"]');
    });

    test('big messages: the crate is of the size aimed at, and says so', async ({ page }) => {
      await open(page, 'big');
      await expect(page.getByTestId('batches-line-logs.application.v1')).toBeVisible();
      await expect(page.getByTestId('batches-caption')).toContainText('la taille visée');
      await expect(page.getByTestId('batches-caption')).toContainText('128');
      await expectClean(page, '[data-testid="org-batches"]');
    });

    test('nothing to regroup, one topic, a short measure, a long name', async ({ page }) => {
      await open(page, 'none');
      await expect(page.getByTestId('batches-none')).toHaveText('Les lots sont bien remplis');
      await expectClean(page, '[data-testid="org-batches"]');
      await open(page, 'one');
      await expect(page.getByTestId('batches-line-web.clickstream.raw.v1')).toBeVisible();
      await open(page, 'young');
      await expect(page.getByTestId('batches-window')).toHaveText('mesuré sur 7 minutes');
      await open(page, 'long');
      await expect(page.getByTestId('batches-detail')).toBeVisible();
      await expectClean(page, '[data-testid="org-batches"]');
    });

    test('not measured: the axis is grey and says so', async ({ page }) => {
      await open(page, 'unmeasured');
      await expect(page.getByTestId('org-by-batches')).toBeDisabled();
      await expect(page.getByTestId('org-batches')).toHaveCount(0);
    });

    test('many topics: those that fit, then the others lead to the table, which lists them all and sorts', async ({ page }) => {
      await open(page, 'twenty');
      await expect(page.getByTestId('batches-more')).toBeVisible();
      const lines = await page.locator('[data-testid^="batches-line-"]').count();
      expect(lines).toBeGreaterThanOrEqual(size.height >= 900 ? 5 : 2);
      expect(lines).toBeLessThanOrEqual(8);
      await expect(page.getByTestId('batches-more')).toContainText(`${22 - lines} autres`);
      await expectClean(page, '[data-testid="org-batches"]');
      await page.getByTestId('batches-more').click();
      await expect(page).toHaveURL(/as=table/);
      await expect(page.getByTestId('topics-batches')).toContainText('team22.events.v1');
    });

    for (const kind of ['small', 'twenty'] as const) {
      test(`${kind}: the foot is seen and the card does not scroll`, async ({ page }) => {
        await open(page, kind);
        await expect(page.getByTestId('batches-little')).toBeVisible();
        await expect(page.getByTestId('batches-detail')).toBeVisible();
        const found = await page.evaluate(() => {
          const foot = document.querySelector('[data-testid="batches-little"]')!.getBoundingClientRect();
          const bad: string[] = [];
          for (let e: Element | null = document.querySelector('[data-testid="org-batches"]'); e; e = e.parentElement) {
            const o = getComputedStyle(e).overflowY;
            if ((o === 'auto' || o === 'scroll') && e.scrollHeight > e.clientHeight + 1) bad.push(`${e.tagName}.${e.className} scrolls`);
          }
          return { bottom: foot.bottom, height: window.innerHeight, bad };
        });
        expect(found.bad).toEqual([]);
        expect(found.bottom).toBeLessThanOrEqual(found.height);
        const detail = await page.getByTestId('batches-detail').boundingBox();
        expect(detail!.height).toBeGreaterThan(200);
      });
    }

    test('the column: small messages, the pipeline first and the compression, the figures of the topic, the foot in sight', async ({ page }) => {
      await open(page, 'small');
      await expect(page.getByTestId('topics-advice-lots-logstash')).toContainText('Regrouper les messages de web.clickstream.raw.v1 avant l’envoi');
      const box = await page.getByTestId('write-command').innerText();
      expect(box).toContain('pipeline.batch.size: 1100');
      expect(box).toContain('# logstash.yml\n# messages × partitions :');
      expect(box).toContain('# sortie kafka\nlinger_ms => 20');
      expect(box).toContain('compression_type => "lz4"');
      expect(box).not.toContain('batch_size =>');
      expect(box.indexOf('pipeline.batch.size')).toBeLessThan(box.indexOf('compression_type'));
      await expect(page.getByTestId('batches-linger')).toContainText('linger_ms ne va pas sans pipeline.batch.size');
      await expect(page.getByTestId('batches-fill')).toContainText('jusqu’à 0,3 s avec un worker, 1 s avec quatre');
      await expect(page.getByTestId('batches-row-lot')).toContainText('4,6 messages');
      await expect(page.getByTestId('batches-row-wait')).toContainText('≈ 0,25 s');
      await expect(page.getByTestId('batches-row-rate')).toContainText('955/s');
      await page.getByTestId('write-copy').click();
      await expect(page.getByTestId('write-copy')).toHaveText('Copié');
      await expect(page.getByTestId('topic-detail-messages')).toBeVisible();
      const foot = await page.getByTestId('topic-detail-messages').boundingBox();
      expect(foot!.y + foot!.height).toBeLessThanOrEqual(size.height);
    });

    test('the column: big messages say batch_size and buffer_memory', async ({ page }) => {
      await open(page, 'big');
      const box = await page.getByTestId('write-command').innerText();
      expect(box).toContain('batch_size => 131072');
      expect(box).toContain('buffer_memory =>');
      await page.getByTestId('batches-line-media.thumbnails.v1').click();
      await expect(page.getByTestId('topics-advice-lots-logstash')).toContainText('media.thumbnails.v1');
      await expect(page.getByTestId('batches-other')).toContainText('batch.size');
    });

    test('the column: nothing to regroup, a topic not measured', async ({ page }) => {
      await open(page, 'none');
      await expect(page.getByTestId('topics-advice-lots-fine')).toHaveText('Rien à changer : les lots sont bien remplis.');
      await expect(page.getByTestId('write-command')).toHaveCount(0);
      await open(page, 'small', 'by=batches&as=table&lu=topic:orders.v1');
      await expect(page.getByTestId('topics-advice-lots-fine')).toBeVisible();
      await open(page, 'little', 'by=batches&as=table&lu=topic:orders.v1');
      await expect(page.getByTestId('topics-advice-lots-little')).toContainText('moins de 5 %');
      await open(page, 'none', 'by=batches&lu=topic:ghost.v1');
      await expect(page.getByTestId('topics-advice-lots-unmeasured')).toContainText('ghost.v1 ne sont pas mesurés');
      await expect(page.getByTestId('batches-doc')).toHaveAttribute('href', /broker-host-metrics\.md$/);
    });

    test('a reading that fails after one that came keeps the axis and what it drew', async ({ page }) => {
      await page.clock.install();
      await serveTopics(page, 'small');
      let calls = 0;
      await page.route('**/api/v1/clusters/split31/batching*', (route) => (++calls === 1 ? route.fulfill({ json: batchingCase('small') }) : route.fulfill({ status: 500, json: { error: 'down' } })));
      await page.goto(`${C}/org?tab=topics&by=batches`);
      await expect(page.getByTestId('batches-detail')).toBeVisible();
      await page.clock.fastForward(11_000);
      await expect.poll(() => calls).toBeGreaterThanOrEqual(2);
      await page.clock.fastForward(1_000);
      await expect(page.getByTestId('org-by-batches')).toBeEnabled();
      await expect(page.getByTestId('batches-detail')).toHaveAttribute('data-topic', 'web.clickstream.raw.v1');
      await expect(page.getByTestId('org-by-batches')).toContainText('2 sur 13');
      // The failure is said with the hour of the reading drawn, in the place of the measured window, until an answer comes.
      await expect(page.getByTestId('batches-stale')).toContainText('plus de réponse depuis');
      await expect(page.getByTestId('batches-stale')).toContainText(/\d{2}:\d{2}/);
      await page.unroute('**/api/v1/clusters/split31/batching*');
      await page.route('**/api/v1/clusters/split31/batching*', (route) => route.fulfill({ json: batchingCase('small') }));
      await page.clock.fastForward(11_000);
      await expect(page.getByTestId('batches-stale')).toHaveCount(0);
      // The 500 is ours: the browser logs it, and only it.
      expect(errors.every((e) => e.includes('500'))).toBe(true);
      errors.length = 0;
    });

    test('the lines are chosen with the keyboard, and « n others » too', async ({ page }) => {
      await open(page, 'small');
      const line = page.getByTestId('batches-line-audit.user-actions.v1');
      await expect(line).toHaveAttribute('role', 'button');
      await line.focus();
      await page.keyboard.press('Enter');
      await expect(page.getByTestId('batches-detail')).toHaveAttribute('data-topic', 'audit.user-actions.v1');
      await expect(line).toHaveAttribute('aria-pressed', 'true');
      await open(page, 'twenty');
      await page.getByTestId('batches-more').focus();
      await page.keyboard.press('Space');
      await expect(page).toHaveURL(/as=table/);
    });

    test('a filter keeps the topics it names, and none: the phrase of a filter without result, the axis stays', async ({ page }) => {
      await listAs(page, ['web.clickstream.raw.v1', 'audit.user-actions.v1', 'orders.v1']);
      await open(page, 'small', 'by=batches&q=audit');
      await expect(page.getByTestId('batches-line-audit.user-actions.v1')).toBeVisible();
      await expect(page.getByTestId('batches-line-web.clickstream.raw.v1')).toHaveCount(0);
      await expect(page.getByTestId('org-by-batches')).toContainText('2 sur 13');
      await open(page, 'one', 'by=batches&q=orders');
      await expect(page.getByTestId('org-no-match')).toBeVisible();
      await expect(page.getByTestId('org-by-batches')).toBeEnabled();
      await expect(page.getByTestId('batches-line-web.clickstream.raw.v1')).toHaveCount(0);
    });

    test('the topic chosen out of the filter is the same in the drawing and in the right column', async ({ page }) => {
      await listAs(page, ['web.clickstream.raw.v1', 'audit.user-actions.v1', 'orders.v1']);
      await open(page, 'small', 'by=batches&q=audit&lu=topic:orders.v1');
      await expect(page.getByTestId('batches-detail')).toHaveAttribute('data-topic', 'audit.user-actions.v1');
      await expect(page.getByTestId('topic-detail-sheet')).toHaveAttribute('href', /\/t\/audit\.user-actions\.v1$/);
    });

    test('a filter on a topic that gains too little: nothing to change, not « well filled »', async ({ page }) => {
      await listAs(page, ['web.clickstream.raw.v1', 'orders.v1']);
      await open(page, 'little', 'by=batches&q=orders');
      await expect(page.getByTestId('batches-none')).toContainText('moins de 5 %');
      await expect(page.getByTestId('topics-advice-lots-little')).toContainText('moins de 5 %');
      await expect(page.getByTestId('batches-none')).not.toContainText('bien remplis');
    });

    test('a lot limited to one second says what a partition receives, not the size aimed at', async ({ page }) => {
      await open(page, 'second');
      await expect(page.getByTestId('batches-caption')).toContainText('7 messages');
      await expect(page.getByTestId('batches-caption')).toContainText('en une seconde');
      await expect(page.getByTestId('batches-caption')).not.toContainText('128');
      await expect(page.getByTestId('batches-row-full')).toContainText('70');
    });

    test('25 topics alike: judged together, the head says the share spared, the pipeline is for the 25, the block has no product line', async ({ page }) => {
      await open(page, 'alike');
      await expect(page.getByTestId('org-by-batches')).toContainText('25 sur 35');
      await expect(page.getByTestId('org-batches')).toContainText('25 topics à regrouper : des lots pleins épargneraient 90 % des lots du cluster');
      await expect(page.getByTestId('batches-little')).toHaveText('10 autres topics n’y gagneraient rien, ou trop peu : moins de 5 % des lots du cluster à eux tous');
      await expect(page.getByTestId('batches-wait')).toContainText('≈ 1 s d’attente');
      await expect(page.getByTestId('org-batches')).toContainText('sans clé');
      const box = await page.getByTestId('write-command').innerText();
      expect(box).toContain('# si ces 25 topics passent\n# par un même Logstash :\n# logstash.yml\npipeline.batch.size: 500\n# sortie kafka\nlinger_ms => 20');
      expect(box).not.toContain('×');
      expect(box).not.toContain('partitions');
      await expect(page.getByTestId('batches-key')).toHaveText('Avec une clé (message_key), les lots restent petits : le paquet d’un worker se partage entre toutes les partitions.');
      await expect(page.getByTestId('batches-fill')).toHaveText('À ce débit, un message peut attendre jusqu’à 2 s avec un worker, 8 s avec quatre, le temps que le paquet (pipeline.batch.size) se remplisse.');
      await expect(page.getByTestId('batches-row-wait')).toContainText('≈ 1 s, sans clé');
      await expectClean(page, '[data-testid="org-batches"]');
      await open(page, 'alike', 'by=batches&as=table');
      await expect(page.getByTestId('topics-batches')).toContainText('≈ 1 s, sans clé');
    });

    test('the most written topics read only: the head says the share of their lots, in one line inside the drawing', async ({ page }) => {
      await open(page, 'partial');
      await expect(page.getByTestId('org-by-batches')).toContainText('12 sur 50');
      await expect(page.getByTestId('org-batches')).toContainText('12 topics à regrouper : des lots pleins épargneraient 90 % des lots des 50 plus écrits');
      await expectClean(page, '[data-testid="org-batches"]');
    });

    test('25 topics alike behind a filter: the head is the usual one, the share is not that of the topics filtered', async ({ page }) => {
      await listAs(page, ['logs.service01.v1', 'logs.service02.v1']);
      await open(page, 'alike', 'by=batches&q=service0');
      await expect(page.getByTestId('batches-line-logs.service01.v1')).toBeVisible();
      await expect(page.getByTestId('org-batches')).toContainText('à regrouper, le plus de travail épargné d’abord');
      await expect(page.getByTestId('org-batches')).not.toContainText('épargneraient 90 %');
    });

    test('a trickle: one message a lot on 48 partitions, a lot would hold what a key allows, and the wait is said without a key', async ({ page }) => {
      await open(page, 'trickle');
      await expect(page.getByTestId('org-batches')).toContainText('1 topic à regrouper : des lots pleins épargneraient 92 % des lots du cluster');
      await expect(page.getByTestId('batches-little')).toHaveText('10 autres topics n’y gagneraient rien, ou trop peu : moins de 5 % des lots du cluster à eux tous');
      const box = await page.getByTestId('write-command').innerText();
      // The server gives no pipeline here: the block is the output of the pipeline alone.
      expect(box).not.toContain('logstash.yml');
      expect(box).not.toContain('pipeline.batch.size');
      expect(box).not.toContain('linger_ms');
      await expect(page.getByTestId('batches-linger')).toHaveCount(0);
      expect(box).toContain('batch_size => 131072');
      await expect(page.getByTestId('batches-key')).toContainText('les lots restent petits');
      await expect(page.getByTestId('batches-wait')).toContainText('0,2 s');
      await expect(page.getByTestId('org-batches')).toContainText('sans clé');
      await expect(page.getByTestId('org-batches')).not.toContainText('dans chaque partition');
      await expect(page.getByTestId('batches-row-wait')).toHaveText('≈ 0,2 s, sans clé');
      await expectClean(page, '[data-testid="org-batches"]');
    });

    test('60 messages a second in all: the wait is said for one worker, and that with four the batch leaves before it is full', async ({ page }) => {
      await open(page, 'slow');
      await expect(page.getByTestId('batches-fill')).toHaveText(
        'À ce débit, un message peut attendre jusqu’à 8,3 s avec un worker, le temps que le paquet (pipeline.batch.size) se remplisse. Avec quatre, le paquet part avant d’être plein.',
      );
      await expectClean(page, '[data-testid="org-batches"]');
    });

    test('with a key, a batch of 500 fills the lots of 48 partitions: the pipeline comes with its wait, and no note says that the lots stay small', async ({ page }) => {
      await open(page, 'keyed');
      await expect(page.getByTestId('org-batches')).toContainText('1 topic à regrouper : des lots pleins épargneraient 92 % des lots du cluster');
      const box = await page.getByTestId('write-command').innerText();
      // 500 is not 5 × 48: no line of the product.
      expect(box).toContain('# si les messages ont\n# une clé (message_key) :\n# logstash.yml\npipeline.batch.size: 500\n# sortie kafka\nlinger_ms => 20');
      expect(box).not.toContain('messages × partitions');
      await expect(page.getByTestId('batches-key')).toHaveCount(0);
      await expect(page.getByTestId('batches-fill')).toHaveText('À ce débit, un message peut attendre jusqu’à 2,1 s avec un worker, 8,3 s avec quatre, le temps que le paquet (pipeline.batch.size) se remplisse.');
      await expectClean(page, '[data-testid="org-batches"]');
    });

    test('few messages at a time: nothing to regroup at this rate, said in the drawing and in the column', async ({ page }) => {
      await open(page, 'few');
      await expect(page.getByTestId('batches-none')).toHaveText('Rien à regrouper à ce débit');
      await expect(page.getByTestId('topics-advice-lots-few')).toHaveText('Rien à regrouper à ce débit. Pour aller plus loin : des envois plus gros (avec Logstash, pipeline.batch.size, et batch_size au-delà de 1,6 Kio par message) ou plus espacés.');
      await expect(page.getByTestId('batches-little')).toHaveText('12 topics jugés');
      await expect(page.getByTestId('write-command')).toHaveCount(0);
      await expectClean(page, '[data-testid="org-batches"]');
      await open(page, 'few', 'by=batches&as=table&lu=topic:orders.v1');
      await expect(page.getByTestId('topics-advice-lots-few')).toContainText('à ce débit');
    });

    test('the page does not overflow at 390 px wide, on the three cases', async ({ page }) => {
      await page.setViewportSize({ width: 390, height: 800 });
      for (const kind of ['alike', 'trickle', 'keyed', 'few'] as const) {
        await open(page, kind);
        await expect(page.getByTestId('org-batches')).toBeVisible();
        const over = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
        expect(over, kind).toBeLessThanOrEqual(0);
      }
    });

    test('Découpage: the drawing keeps its texts inside', async ({ page }) => {
      await page.goto(`${C}/org?tab=topics&by=split`);
      await expect(page.getByTestId('org-split')).toBeVisible();
      await expectClean(page, '[data-testid="org-split"]');
    });
  });
}
