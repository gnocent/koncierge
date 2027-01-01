import { test, expect, type Page } from '@playwright/test';
import { login } from './helpers';

// The charts of the answers of the assistant (v24): the curve and the bars that the tools of the server read from the
// simulated cluster `demo`, placed where the model wrote their marker (fake-llm.mjs). The values are the server's.
test.describe('assistant charts', () => {
  let problems: string[] = [];
  // Set once a link of a card has taken the page to a screen of a topic: it asks for things a reader may not read, its 403 are not the chart's.
  let left = false;

  test.beforeEach(async ({ page }) => {
    problems = [];
    left = false;
    page.on('console', (m) => m.type() === 'error' && problems.push(m.text()));
    page.on('pageerror', (e) => problems.push(String(e)));
    // A marker shown as written, even for a moment of the stream, is a failure: the text of the panel is watched as it changes.
    await page.addInitScript(() => {
      new MutationObserver(() => {
        const text = document.querySelector('[data-testid=assistant-panel]')?.textContent ?? '';
        if (/\[\[|graphique:|chart:/i.test(text)) (window as unknown as { rawMarker: string }).rawMarker = text.slice(0, 200);
      }).observe(document, { subtree: true, childList: true, characterData: true });
    });
    await page.setViewportSize({ width: 1500, height: 950 });
    await login(page, 'lecteur');
    // The demo cluster has a past of its own after a few seconds of its replay: two readings of a series at least.
    await expect
      .poll(async () => {
        const now = Date.now();
        const r = await page.request.get(`/api/v1/clusters/demo/series?kind=group_total&key=analytics&step=300&from=${now - 3_600_000}&to=${now}`);
        return r.ok() ? ((await r.json()).points?.length ?? 0) : 0;
      }, { timeout: 60_000, intervals: [1000] })
      .toBeGreaterThan(1);
    await page.getByTestId('assistant-toggle').click();
  });

  test.afterEach(async ({ page }) => {
    expect(await page.evaluate(() => (window as unknown as { rawMarker?: string }).rawMarker)).toBeUndefined();
    if (!left) expect(problems).toEqual([]);
  });

  async function ask(page: Page, question: string) {
    await page.getByTestId('assistant-input').fill(question);
    await page.getByTestId('assistant-input').press('Enter');
  }

  test('a curve is drawn where the marker was, then read by pointer and keys, and its link opens the screen', async ({ page }) => {
    // While the answer is written: the skeleton, never the marker. It stands for a moment only: every change of the page is looked at.
    await page.evaluate(() => {
      const seen = { skeleton: false, marker: false };
      Object.assign(window, { seen });
      new MutationObserver(() => {
        seen.skeleton ||= !!document.querySelector('[data-testid="chart-skeleton"]');
        seen.marker ||= [...document.querySelectorAll('[data-testid="assistant-assistant"]')].some((e) => e.textContent!.includes('[['));
      }).observe(document.body, { childList: true, subtree: true, characterData: true });
    });
    await ask(page, 'Montre la courbe du retard');
    const answer = page.getByTestId('assistant-assistant').last();
    const card = answer.getByTestId('answer-chart');
    // The first answer of a server that has just started: what it reads for it may take its time.
    await expect(card).toBeVisible({ timeout: 30_000 });
    await expect(page.getByTestId('chart-skeleton')).toHaveCount(0);
    expect(await page.evaluate(() => (window as unknown as { seen: object }).seen)).toEqual({ skeleton: true, marker: false });

    // The card first, then the text without the line that announced it.
    const order = await answer.locator('.md, [data-testid=answer-chart]').evaluateAll((els) => els.map((e) => (e.matches('.md') ? e.textContent?.trim().slice(0, 12) : 'chart')));
    expect(order).toEqual(['chart', 'Le dernier r']);
    await expect(answer).not.toContainText('[[');

    await expect(card).toHaveAttribute('data-kind', 'line');
    await expect(card.locator('h4')).toContainText('analytics');
    await expect(card.getByTestId('chart-icon')).toHaveAttribute('data-icon', 'chart-line');
    await expect(card.locator('.stamp')).toContainText('Relevé du');
    // Described for a reader who does not see it: a title, a description, the plot as an image whose label gives the figures.
    const labelled = await card.getAttribute('aria-labelledby');
    await expect(page.locator(`[id="${labelled}"]`)).toContainText('analytics');
    const described = await card.getAttribute('aria-describedby');
    await expect(page.locator(`[id="${described}"]`)).toContainText('dernière valeur');
    const reads = card.getByTestId('chart-reads');
    await expect(reads).toContainText('Dernière valeur');
    await expect(reads).toContainText('min');
    const first = await reads.textContent();

    const plot = card.getByTestId('chart-plot');
    await plot.focus();
    await plot.press('Home');
    await expect(reads).not.toContainText('Dernière valeur');
    expect(await reads.textContent()).not.toBe(first);
    await plot.press('Escape');
    await expect(reads).toContainText('Dernière valeur');

    // A reload gives the page a new window: what the observer saw before it is read here, not by the check at the end.
    expect(await page.evaluate(() => (window as unknown as { rawMarker?: string }).rawMarker)).toBeUndefined();
    // The conversation is kept with its charts.
    await page.reload();
    await expect(page.getByTestId('assistant-assistant').last().getByTestId('answer-chart')).toBeVisible();

    const link = page.getByTestId('assistant-assistant').last().getByTestId('chart-link');
    await expect(link).toHaveAttribute('href', /^\/c\/demo\/g\/analytics/);
    expect(problems).toEqual([]);
    await link.click();
    left = true;
    await expect(page).toHaveURL(/\/c\/demo\/g\/analytics/);
    await expect(page.getByTestId('assistant-panel')).toBeVisible();
  });

  test('bars are a ranking from 0, each with the link of its screen', async ({ page }) => {
    await ask(page, 'Montre les barres des topics');
    const card = page.getByTestId('assistant-assistant').last().getByTestId('answer-chart');
    await expect(card).toBeVisible();
    await expect(card).toHaveAttribute('data-kind', 'bars');
    await expect(card.getByTestId('chart-icon')).toHaveAttribute('data-icon', 'chart-bars');
    const rows = card.getByTestId('chart-bar');
    expect(await rows.count()).toBeGreaterThan(1);
    // Sorted, the biggest on the full width of the scale, the name whole in its tip.
    const widths = await card.locator('.fill').evaluateAll((els) => els.map((e) => parseFloat((e as HTMLElement).style.width)));
    expect(widths[0]).toBe(100);
    expect([...widths].sort((a, b) => b - a)).toEqual(widths);
    const label = rows.first().locator('.bl');
    await expect(label).toHaveAttribute('title', /\S/);
    const name = (await label.getAttribute('title')) ?? '';
    expect(await label.textContent()).toBe(name);
    // A name too long for the card is cut, never overflowing.
    expect(await label.evaluate((e) => getComputedStyle(e).textOverflow)).toBe('ellipsis');
    // The list that was cut says how many it keeps.
    await expect(card.locator('.sub')).toContainText(/\d+ sur \d+/);

    const href = await label.getAttribute('href');
    expect(href).toMatch(/^\/c\/demo\/t\/[\w.-]+$/);
    expect(problems).toEqual([]);
    await label.click();
    left = true;
    await expect(page).toHaveURL(new RegExp(`${href}$`));
  });

  // The regrouping by rack (v26): list_brokers with group_by rack reads the simulated cluster, whose brokers have no agent: the rates are estimated.
  test('the rate by rack is a ranking of bars: brokers counted, values estimated and said so, a link per rack', async ({ page }) => {
    await ask(page, 'Montre le graphique du débit par rack');
    const answer = page.getByTestId('assistant-assistant').last();
    const card = answer.getByTestId('answer-chart');
    await expect(card).toBeVisible();
    await expect(card).toHaveAttribute('data-kind', 'bars');
    await expect(answer.locator('.step')).toHaveText(['list_brokers']);
    await expect(card.locator('h4')).toContainText('Débit par rack');
    await expect(card.locator('.sub')).toContainText('messages produits par seconde');
    const rows = card.getByTestId('chart-bar');
    expect(await rows.count()).toBeGreaterThan(1);
    // The name says how many brokers the rack holds, the tip which ones; every value is an estimate, written ≈, and the card says why.
    for (const row of await rows.all()) {
      await expect(row.locator('.bl')).toContainText(/ · \d+ brokers$/);
      await expect(row.locator('.bl')).toHaveAttribute('title', /\(brokers \d+(, \d+)*\)$/);
      await expect(row.locator('.bv')).toContainText('≈');
      await expect(row.locator('.bl')).toHaveAttribute('href', /^\/c\/demo\/rack\/[\w.-]+$/);
    }
    await expect(card.getByTestId('chart-estimated')).toContainText('estimée');
    const widths = await card.locator('.fill').evaluateAll((els) => els.map((e) => parseFloat((e as HTMLElement).style.width)));
    expect(widths[0]).toBe(100);
    expect([...widths].sort((a, b) => b - a)).toEqual(widths);
    // Described for a reader who does not see it, estimate included.
    const described = await card.getAttribute('aria-describedby');
    await expect(page.locator(`[id="${described}"]`)).toContainText('≈');
  });

  test('three charts at most: the fourth is left out and said so', async ({ page }) => {
    await ask(page, 'Montre quatre graphiques');
    const answer = page.getByTestId('assistant-assistant').last();
    await expect(answer.getByTestId('chart-omitted')).toContainText('1 graphique non affiché');
    await expect(answer.getByTestId('answer-chart')).toHaveCount(3);
    await expect(answer.locator('.step')).toHaveText(['history', 'history', 'activity', 'activity']);
    await expect(answer).not.toContainText('[[');
  });

  test('a marker that no tool gave leaves the answer readable, and shows nothing', async ({ page }) => {
    await ask(page, 'Un graphique inconnu ?');
    const answer = page.getByTestId('assistant-assistant').last();
    await expect(answer).toContainText('Rien d’autre à signaler.');
    await expect(answer.getByTestId('answer-chart')).toHaveCount(0);
    await expect(answer.getByTestId('chart-omitted')).toHaveCount(0);
  });

  test('the markers near the right one, whatever their id, are taken out of the text, written or not', async ({ page }) => {
    await ask(page, 'Des marqueurs voisins ?');
    const answer = page.getByTestId('assistant-assistant').last();
    await expect(answer).toContainText('Rien d’autre à signaler.');
    await expect(answer).toContainText('Ici et là puis fin de ligne.');
    await expect(answer).not.toContainText(/\[\[|chart:|graphique:/);
    await expect(answer.getByTestId('answer-chart')).toHaveCount(0);
    await expect(page.getByTestId('chart-skeleton')).toHaveCount(0);
  });

  test('an answer with a chart opens with it, its first sentence in bold, the rest folded behind a button', async ({ page }) => {
    const at = Date.now();
    const chart = {
      id: 'k7f2', type: 'line', measure: 'topic_rate', object: 'clickstream', cluster: 'demo', unit: 'messages/s', from: at - 3_600_000, to: at, at,
      series: [{ cluster: 'demo', object: 'clickstream', measure: 'topic_rate', link: '/c/demo/t/clickstream', points: Array.from({ length: 13 }, (_, i) => ({ t: at - 3_600_000 + i * 300_000, v: 100 + i * 10 })) }],
    };
    await page.route('**/api/v1/assistant/chat', (route) =>
      route.fulfill({
        contentType: 'application/x-ndjson',
        body: JSON.stringify({ type: 'done', answer: { reply: 'Voici la courbe :\n\n[[graphique:k7f2]]\n\nLe débit monte. Il double en une heure.\n\nSecond paragraphe du détail.', charts: [chart], steps: [], model: 'm', label: 'L' } }) + '\n',
      }),
    );
    await ask(page, 'Une courbe détaillée ?');
    const answer = page.getByTestId('assistant-assistant').last();
    await expect(answer.getByTestId('answer-chart')).toBeVisible();
    const order = await answer.locator('.md, [data-testid=answer-chart]').evaluateAll((els) => els.map((e) => (e.matches('.md') ? e.textContent?.trim().slice(0, 12) : 'chart')));
    expect(order).toEqual(['chart', 'Le débit mon', 'Second parag']);
    await expect(answer.locator('.md strong').first()).toHaveText('Le débit monte.');
    const more = answer.getByTestId('answer-more');
    await expect(more).toHaveText('Lire le détail');
    await expect(more).toHaveAttribute('aria-expanded', 'false');
    await expect(answer.locator('.md').last()).toBeHidden();
    await more.click();
    await expect(more).toHaveText('Replier le détail');
    await expect(more).toHaveAttribute('aria-expanded', 'true');
    await expect(answer.locator('.md').last()).toBeVisible();
    await expect(answer.locator('.md').last()).toHaveText('Second paragraphe du détail.');
  });

  test('at 360 px nothing overflows, in light and in dark', async ({ page }) => {
    test.setTimeout(90_000);
    await page.setViewportSize({ width: 360, height: 740 });
    // The page itself may already be wider than 360 px, which is not the charts' doing: they must not widen it.
    const wide = () => page.evaluate(() => document.documentElement.scrollWidth);
    const before = await wide();
    for (const scheme of ['light', 'dark'] as const) {
      await page.emulateMedia({ colorScheme: scheme });
      if (await page.getByTestId('assistant-new').count()) await page.getByTestId('assistant-new').click();
      await ask(page, 'Montre la courbe du retard');
      await expect(page.getByTestId('answer-chart')).toHaveCount(1);
      await ask(page, 'Montre les barres des topics');
      await expect(page.getByTestId('answer-chart')).toHaveCount(2);
      const measure = () =>
        page.evaluate(() => {
          const list = document.querySelector('[data-testid=assistant-messages]') as HTMLElement;
          const box = list.getBoundingClientRect();
          const all = [...document.querySelectorAll('[data-testid=answer-chart]')] as HTMLElement[];
          const shown = all.filter((c) => c.getClientRects().length > 0);
          return {
            total: all.length,
            shown: shown.length,
            list: list.scrollWidth <= list.clientWidth,
            cards: shown.every((c) => {
              const r = c.getBoundingClientRect();
              return r.left >= box.left - 1 && r.right <= box.right + 1;
            }),
            ground: getComputedStyle(all[0]).backgroundColor,
          };
        });
      // First the charts of the open exchange (the older one is folded, its body hidden), then all of them once it is unfolded.
      const flatOpen = await measure();
      expect(flatOpen).toMatchObject({ list: true, cards: true });
      expect(flatOpen.shown).toBeGreaterThanOrEqual(1);
      await page.getByTestId('assistant-exchange-title').first().click();
      const flat = await measure();
      expect(flat).toMatchObject({ list: true, cards: true, shown: 2, total: 2 });
      expect(await wide()).toBeLessThanOrEqual(before);
      // The card is on the ground of the theme, not a fixed white.
      expect(flat.ground).toBe(scheme === 'dark' ? 'rgb(18, 24, 35)' : 'rgb(255, 255, 255)');
    }
  });

  // The flow toward a broker (v37): broker_detail reads the simulated cluster and deposits it; the figures are those of the
  // descriptor the server sent with the answer, read from the stream, never written here. No group of the cluster demo reads two
  // topics or more (the sim preset), so its flow toward a group is not deposited and is not proved here.
  async function askFlow(page: Page, question = 'Montre le flux du broker 1') {
    const sent = page.waitForResponse((r) => r.url().includes('/api/v1/assistant/chat'));
    await ask(page, question);
    const lines = (await (await sent).text()).split('\n').filter(Boolean).map((l) => JSON.parse(l));
    const chart = lines.find((l) => l.type === 'done')?.answer?.charts?.[0] as { type: string; items: { label: string; link?: string }[]; others?: number; total: number; object: string };
    expect(chart?.type).toBe('flow');
    const card = page.getByTestId('assistant-assistant').last().getByTestId('answer-chart');
    await expect(card).toBeVisible();
    return { chart, card };
  }
  const digits = (s: string | null) => (s ?? '').replace(/\D/g, '');

  test('the flow toward a broker is a card of bands, one per topic it leads, with the total the server read', async ({ page }) => {
    await page.emulateMedia({ colorScheme: 'light' });
    const { chart, card } = await askFlow(page);
    await expect(card).toHaveAttribute('data-kind', 'flow');
    await expect(card.getByTestId('chart-icon')).toHaveAttribute('data-icon', 'flow');
    await expect(card.locator('h4')).toContainText(`broker ${chart.object}`);
    const flow = card.getByTestId('answer-flow');
    await expect(flow).toBeVisible();
    // The bands: the topics kept, and one more for the others when some are left out; between 2 and 6.
    const expected = chart.items.length + ((chart.others ?? 0) > 0 ? 1 : 0);
    expect(expected).toBeGreaterThanOrEqual(2);
    expect(expected).toBeLessThanOrEqual(6);
    await expect(flow.getByTestId('flow-band')).toHaveCount(expected);
    // The total drawn is the one of the tool, in the block and in the description of the drawing.
    expect(chart.total).toBeGreaterThan(0);
    expect(digits(await flow.getAttribute('aria-label'))).toMatch(new RegExp(`^${chart.total}`));
    await expect(flow.locator('text.big')).toHaveText(String(chart.total));
    if (process.env.KONCIERGE_CAPTURE_DIR) await card.screenshot({ path: `${process.env.KONCIERGE_CAPTURE_DIR}/flux-broker.png` });
  });

  test('the flow toward a consumer group is a card of bands, one per topic it is late on, with the total the server read', async ({ page }) => {
    await page.emulateMedia({ colorScheme: 'light' });
    // The group is late on its topics once the cluster streams has replayed a few seconds.
    await expect
      .poll(async () => {
        const r = await page.request.get('/api/v1/clusters/streams/groups/orders-enricher');
        return r.ok() ? ((await r.json()).readings?.filter((x: { lag: number }) => x.lag > 0).length ?? 0) : 0;
      }, { timeout: 60_000, intervals: [1000] })
      .toBeGreaterThan(1);
    const { chart, card } = await askFlow(page, 'Montre le flux du groupe orders-enricher');
    await expect(card).toHaveAttribute('data-kind', 'flow');
    await expect(card.locator('h4')).toContainText('orders-enricher');
    const flow = card.getByTestId('answer-flow');
    await expect(flow).toBeVisible();
    const expected = chart.items.length + ((chart.others ?? 0) > 0 ? 1 : 0);
    expect(expected).toBeGreaterThanOrEqual(2);
    expect(expected).toBeLessThanOrEqual(6);
    await expect(flow.getByTestId('flow-band')).toHaveCount(expected);
    expect(chart.total).toBeGreaterThan(0);
    expect(digits(await flow.getAttribute('aria-label'))).toMatch(new RegExp(`^${chart.total}`));
    if (process.env.KONCIERGE_CAPTURE_DIR) await card.screenshot({ path: `${process.env.KONCIERGE_CAPTURE_DIR}/flux-groupe.png` });
  });

  test('a band that has a link opens the screen of its topic from the keyboard, the assistant staying open', async ({ page }) => {
    const { card } = await askFlow(page);
    const bands = card.locator('a[data-testid=flow-band]');
    expect(await bands.count()).toBeGreaterThan(0);
    const first = bands.first();
    const href = (await first.getAttribute('href')) ?? '';
    expect(href).toMatch(/^\/c\/demo\/t\/[\w.-]+$/);
    await first.focus();
    await expect(first).toBeFocused();
    expect(problems).toEqual([]);
    await page.keyboard.press('Enter');
    left = true;
    await expect(page).toHaveURL(new RegExp(`${href}$`));
    await expect(page.getByTestId('assistant-panel')).toBeVisible();
    await expect(page.getByTestId('assistant-assistant').last().getByTestId('answer-flow')).toBeVisible();
  });

  test('the flow at 360 px stays inside its card and widens nothing, in light and in dark', async ({ page }) => {
    test.setTimeout(90_000);
    await page.setViewportSize({ width: 360, height: 740 });
    const wide = () => page.evaluate(() => document.documentElement.scrollWidth);
    const before = await wide();
    for (const scheme of ['light', 'dark'] as const) {
      await page.emulateMedia({ colorScheme: scheme });
      if (await page.getByTestId('assistant-new').count()) await page.getByTestId('assistant-new').click();
      await askFlow(page);
      await expect(page.getByTestId('answer-flow')).toHaveCount(1);
      const m = await page.evaluate(() => {
        const list = document.querySelector('[data-testid=assistant-messages]') as HTMLElement;
        const box = list.getBoundingClientRect();
        const card = document.querySelector('[data-testid=answer-chart]') as HTMLElement;
        const c = card.getBoundingClientRect();
        const f = (document.querySelector('[data-testid=answer-flow]') as Element).getBoundingClientRect();
        return {
          list: list.scrollWidth <= list.clientWidth,
          card: c.left >= box.left - 1 && c.right <= box.right + 1,
          flow: f.left >= c.left - 1 && f.right <= c.right + 1,
        };
      });
      expect(m).toEqual({ list: true, card: true, flow: true });
      expect(await wide()).toBeLessThanOrEqual(before);
    }
  });

  // The compared curves (v26): the series come from the tool `compare`, which reads the simulated cluster as the person.
  const seriesOf = (card: ReturnType<Page['locator']>) => card.getByTestId('chart-series');
  /** What tells the series apart besides their colour: the dash of the stroke and the shape of the marker, in the legend. */
  async function strokes(card: ReturnType<Page['locator']>) {
    return card.getByTestId('chart-series').evaluateAll((lis) =>
      lis.map((li) => ({
        dash: getComputedStyle(li.querySelector('line.ser') as Element).strokeDasharray,
        color: getComputedStyle(li.querySelector('line.ser') as Element).stroke,
        shape: li.querySelector('[data-testid=chart-marker]')?.getAttribute('data-shape'),
      })),
    );
  }

  test('a compared curve draws a stroke and a marker per series, read at one instant by pointer and keys', async ({ page }) => {
    await ask(page, 'Compare deux débits sur une courbe');
    const answer = page.getByTestId('assistant-assistant').last();
    const card = answer.getByTestId('answer-chart');
    await expect(card).toBeVisible();
    await expect(card).toHaveAttribute('data-kind', 'line');
    await expect(answer.locator('.step')).toHaveText(['compare']);
    await expect(card.locator('h4')).toContainText('Débit');
    await expect(card.locator('h4')).toContainText('clickstream');
    await expect(card.locator('h4')).toContainText('orders');
    // One legend line per series, with its stroke and its marker: never the colour alone.
    await expect(seriesOf(card)).toHaveCount(2);
    const ways = await strokes(card);
    expect(new Set(ways.map((w) => w.dash)).size).toBe(2);
    expect(new Set(ways.map((w) => w.shape)).size).toBe(2);
    expect(new Set(ways.map((w) => w.color)).size).toBe(2);
    await expect(card.getByTestId('chart-line')).toHaveCount(2);
    await expect(card.getByTestId('chart-plot').getByTestId('chart-marker')).toHaveCount(2);
    // Described for a reader who does not see it: a sentence per series.
    const described = await card.getAttribute('aria-describedby');
    const sentence = page.locator(`[id="${described}"]`);
    await expect(sentence).toContainText('clickstream : de');
    await expect(sentence).toContainText('orders : de');
    await expect(card.getByTestId('chart-plot')).toHaveAttribute('aria-label', /clickstream\s: de .*orders\s: de/);

    // The reading: the last instant, then one chosen by the keys, the legend giving every series at it.
    const reads = card.getByTestId('chart-reads');
    await expect(reads).toContainText('Dernière valeur');
    const first = await reads.textContent();
    const plot = card.getByTestId('chart-plot');
    await plot.focus();
    await plot.press('Home');
    await expect(reads).not.toContainText('Dernière valeur');
    expect(await reads.textContent()).not.toBe(first);
    await expect(plot.locator('line.rule')).toHaveCount(1);
    await expect(card.getByTestId('chart-legend').locator('.vv')).toHaveText([/\d/, /\d/]);
    await plot.press('ArrowRight');
    await expect(plot.getByTestId('chart-marker')).toHaveCount(2);
    await plot.press('Escape');
    await expect(reads).toContainText('Dernière valeur');
    await expect(plot.locator('line.rule')).toHaveCount(0);

    // One link per screen of the series.
    const links = card.getByTestId('chart-link');
    await expect(links).toHaveCount(2);
    await expect(links.first()).toHaveAttribute('href', /^\/c\/demo\/t\/clickstream/);
    await expect(links.last()).toHaveAttribute('href', /^\/c\/demo\/t\/orders/);
    // Kept with the conversation.
    await page.reload();
    await expect(page.getByTestId('assistant-assistant').last().getByTestId('chart-series')).toHaveCount(2);
  });

  test('a series with nothing stored is said in words, and the others are drawn', async ({ page }) => {
    await ask(page, 'Compare les périodes sur une courbe');
    const card = page.getByTestId('assistant-assistant').last().getByTestId('answer-chart');
    await expect(card).toBeVisible();
    await expect(seriesOf(card)).toHaveCount(3);
    const gone = seriesOf(card).nth(2);
    await expect(gone).toHaveAttribute('data-state', 'missing');
    await expect(gone).toContainText('la semaine d’avant');
    await expect(gone).toContainText('pas de données sur cette fenêtre');
    await expect(gone).toContainText('l’historique gardé');
    // Its stroke is muted and its marker hollow; the two others are drawn, with their markers on the plot.
    await expect(gone.locator('line.ser.empty')).toHaveCount(1);
    await expect(gone.locator('.mk.empty')).toHaveCount(1);
    await expect(card.getByTestId('chart-line')).toHaveCount(2);
    await expect(card.getByTestId('chart-plot').getByTestId('chart-marker')).toHaveCount(2);
    const described = await card.getAttribute('aria-describedby');
    await expect(page.locator(`[id="${described}"]`)).toContainText('la semaine d’avant : pas de données sur cette fenêtre');
  });

  test('a cluster the person cannot see refuses the whole comparison, with no chart', async ({ page }) => {
    await ask(page, 'Compare un cluster inconnu sur une courbe');
    const answer = page.getByTestId('assistant-assistant').last();
    await expect(answer).toContainText('series 2');
    await expect(answer).toContainText('unknown cluster');
    await expect(answer.getByTestId('answer-chart')).toHaveCount(0);
    await expect(answer.getByTestId('chart-skeleton')).toHaveCount(0);
  });

  test('four series, the ceiling: four strokes and four markers, one legend line each, at 360 px in both themes', async ({ page }) => {
    test.setTimeout(90_000);
    await page.setViewportSize({ width: 360, height: 740 });
    const wide = () => page.evaluate(() => document.documentElement.scrollWidth);
    const before = await wide();
    for (const scheme of ['light', 'dark'] as const) {
      await page.emulateMedia({ colorScheme: scheme });
      if (await page.getByTestId('assistant-new').count()) await page.getByTestId('assistant-new').click();
      await ask(page, 'Compare quatre séries sur une courbe');
      const card = page.getByTestId('answer-chart');
      await expect(card).toHaveCount(1);
      await expect(seriesOf(card)).toHaveCount(4);
      const ways = await strokes(card);
      expect(new Set(ways.map((w) => w.dash)).size).toBe(4);
      expect(new Set(ways.map((w) => w.shape)).size).toBe(4);
      expect(new Set(ways.map((w) => w.color)).size).toBe(4);
      const flat = await page.evaluate(() => {
        const list = document.querySelector('[data-testid=assistant-messages]') as HTMLElement;
        const box = list.getBoundingClientRect();
        const c = document.querySelector('[data-testid=answer-chart]') as HTMLElement;
        const rows = [...c.querySelectorAll('[data-testid=chart-series]')].map((r) => r.getBoundingClientRect());
        return {
          list: list.scrollWidth <= list.clientWidth,
          card: c.getBoundingClientRect().left >= box.left - 1 && c.getBoundingClientRect().right <= box.right + 1,
          inside: rows.every((r) => r.right <= c.getBoundingClientRect().right + 1),
          stacked: rows.every((r, i) => i === 0 || r.top >= rows[i - 1].bottom - 1),
          ground: getComputedStyle(c).backgroundColor,
        };
      });
      expect(flat).toMatchObject({ list: true, card: true, inside: true, stacked: true });
      expect(await wide()).toBeLessThanOrEqual(before);
      expect(flat.ground).toBe(scheme === 'dark' ? 'rgb(18, 24, 35)' : 'rgb(255, 255, 255)');
    }
  });

  // What the demo cannot make (it has fifteen minutes of past: no period of an hour back, no gap): the panel draws the
  // descriptor as the server gives it. The values here are written for this test, not read from a cluster; the server's own
  // work (the gap, the labels, the missing series) is proved by its Go tests and by the scenarios above.
  test('the gap of a period, a long name and a series of one reading are said in the legend', async ({ page }) => {
    const at = Date.now();
    const wave = (base: number, shift: number) =>
      Array.from({ length: 13 }, (_, i) => ({ t: at - 3_600_000 + i * 300_000, v: base + 40 * Math.sin((i + shift) / 2) + i * 10 }));
    const long = 'orders-enrichment-eu-west-reprocess-v2-with-a-very-long-name';
    const chart = {
      id: 'k7f2', type: 'line', measure: 'topic_rate', object: 'clickstream', cluster: 'demo', unit: 'messages/s', from: at - 3_600_000, to: at, at,
      series: [
        { cluster: 'demo', object: 'clickstream', measure: 'topic_rate', link: '/c/demo/t/clickstream', points: wave(1000, 0) },
        { cluster: 'demo', object: 'clickstream', measure: 'topic_rate', shift_ms: 86_400_000, link: '/c/demo/t/clickstream', gap_pct: 40, points: wave(700, 3) },
        { cluster: 'demo', object: 'clickstream', measure: 'topic_rate', shift_ms: 604_800_000, link: '/c/demo/t/clickstream', gap_pct: -12, points: wave(1100, 5) },
        { label: long, cluster: 'demo', object: long, measure: 'topic_rate', state: 'single', link: '/c/demo/t/orders', points: [{ t: at, v: 900 }] },
      ],
    };
    await page.route('**/api/v1/assistant/chat', (route) =>
      route.fulfill({
        contentType: 'application/x-ndjson',
        body: JSON.stringify({ type: 'done', answer: { reply: 'Voici.\n\n[[graphique:k7f2]]\n\nFin.', charts: [chart], steps: [], model: 'm', label: 'L' } }) + '\n',
      }),
    );
    await page.setViewportSize({ width: 360, height: 740 });
    await ask(page, 'Une courbe comparée ?');
    const card = page.getByTestId('assistant-assistant').last().getByTestId('answer-chart');
    await expect(card).toBeVisible();
    await expect(card.locator('h4')).toContainText('Débit de clickstream');
    await expect(seriesOf(card).nth(0)).toContainText('aujourd’hui');
    await expect(seriesOf(card).nth(1)).toContainText('hier à la même heure');
    await expect(seriesOf(card).nth(1)).toContainText('aujourd’hui ▲ +40 %');
    await expect(seriesOf(card).nth(2)).toContainText('la semaine d’avant');
    await expect(seriesOf(card).nth(2)).toContainText('aujourd’hui ▼ −12 %');
    // The sign is in the text: the arrow is only an addition.
    await expect(seriesOf(card).nth(1).locator('.gap')).toHaveText(/\+40 %/);
    // A long name is cut with an ellipsis, whole in its tip; a series of one reading has a marker and its reason, no stroke.
    const name = seriesOf(card).nth(3).locator('.nm');
    await expect(name).toHaveAttribute('title', long);
    expect(await name.evaluate((e) => getComputedStyle(e).textOverflow)).toBe('ellipsis');
    await expect(seriesOf(card).nth(3)).toContainText('un seul relevé');
    await expect(card.getByTestId('chart-line')).toHaveCount(3);
    await expect(card.getByTestId('chart-plot').getByTestId('chart-marker')).toHaveCount(4);
    // The read at one instant gives the gap's series their values, and the series of one reading none.
    const plot = card.getByTestId('chart-plot');
    await plot.focus();
    await plot.press('Home');
    await expect(seriesOf(card).nth(3).locator('.vv')).toHaveText('—');
    // Two links of three screens: the one the first three share, and the long one.
    await expect(card.getByTestId('chart-link')).toHaveCount(2);
    await expect(card.getByTestId('chart-link').last()).toHaveAttribute('href', '/c/demo/t/orders');
    left = true; // the screens are not opened: nothing to wait for
    expect(problems.filter((p) => !/403|404/.test(p))).toEqual([]);
  });
});
