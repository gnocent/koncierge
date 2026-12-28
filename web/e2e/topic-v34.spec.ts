import { test, expect, type Page } from '@playwright/test';
import { after, login, scenario } from './helpers';
import { msgMode } from './donnees-helpers';
import { redirected } from '../src/lib/redirects';
import { paneQuery } from '../src/lib/topicPanes';
import { match } from '../src/lib/routes';
import { ecrans, screenOf } from '../src/lib/tree';
import { readFileSync } from 'node:fs';

// The page of a topic in v34 (lot D2): the seven panes and the addresses of v33, proved outside the browser (decision 1 of the plan of lot D).
const PANES = ['summary', 'description', 'messages', 'partitions', 'consumers', 'config', 'activity'];
const target = (search: string, at = '/c/demo/t/orders') => redirected(at, search);

test.describe('the table of the topic', () => {
  test('the line of the topic names the seven panes in the order of the mock-up', () => {
    expect(ecrans.find((e) => e.id === 'topic')?.volets).toEqual(PANES);
  });

  test('an address of the topic is the line of the topic, whatever its query', () => {
    for (const q of ['', 'tab=summary', 'tab=placement', 'tab=activity&view=curves']) {
      const r = match('/c/demo/t/orders');
      expect(screenOf(r.name, new URLSearchParams(q), r.params)?.id, q).toBe('topic');
    }
  });
});

test.describe('the addresses of v33 arrive on their pane', () => {
  test('no `tab` and the panes that stay are not redirected', () => {
    for (const q of ['', 'tab=summary', 'tab=partitions', 'tab=partitions&view=table', 'tab=consumers&view=table', 'tab=config&view=retention', 'tab=activity', 'tab=messages&view=raw']) {
      expect(target(q), q).toBeNull();
    }
  });

  test('the placement is the grid of the partitions', () => {
    expect(target('tab=placement')).toBe('/c/demo/t/orders?tab=partitions');
  });

  test('the evolution of the placement and the history are views of Activity, and their parameters stay', () => {
    expect(target('tab=history')).toBe('/c/demo/t/orders?tab=activity&view=history');
    expect(target('tab=history&partition=3&at=2026-12-01')).toBe('/c/demo/t/orders?partition=3&at=2026-12-01&tab=activity&view=history');
    // `view=changes` of v33 was the table of the changes of the partition: it arrives on the Changes view of Activity (a rule of its own before the general one).
    expect(target('tab=history&view=changes')).toBe('/c/demo/t/orders?tab=activity&view=changes');
    expect(target('tab=curves')).toBe('/c/demo/t/orders?tab=activity&view=curves');
    expect(target('tab=curves&partition=2&marks=all&win=24h')).toBe('/c/demo/t/orders?partition=2&marks=all&win=24h&tab=activity&view=curves');
  });

  test('the schemas, the access and the masking are blocks of the settings', () => {
    for (const v of ['schemas', 'access', 'masking']) expect(target(`tab=${v}`), v).toBe(`/c/demo/t/orders?tab=config&view=${v}`);
  });

  test('a name with a slash or a space keeps its path', () => {
    expect(target('tab=placement', '/c/prod%201/t/a%2Fb')).toBe('/c/prod%201/t/a%2Fb?tab=partitions');
  });

  test('one step only: an address that arrives is not redirected again', () => {
    for (const q of ['tab=placement', 'tab=history', 'tab=curves', 'tab=schemas', 'tab=access', 'tab=masking']) {
      const to = new URL(target(q) as string, 'http://x');
      expect(redirected(to.pathname, to.search), q).toBeNull();
    }
  });
});

test.describe('the panes follow the address', () => {
  // The link of a pane is `keep` (the date and the window, always) plus `paneQuery`; the date is in the address, so nothing here depends on the hour.
  const q = new URLSearchParams('at=2026-12-01T10:00&win=24h&partition=3&marks=all&before=500&broker=2');
  const kept = (pane: string) => Object.entries(paneQuery(pane, q)).filter(([, v]) => v !== undefined).map(([k]) => k).sort();

  test('each pane keeps what it shows', () => {
    // The thread of the Résumé draws the marks of the events: their scope stays in its address (0.38).
    expect(kept('summary')).toEqual(['before', 'broker', 'marks']);
    expect(kept('messages')).toEqual(['before', 'broker', 'partition', 'tab']);
    expect(kept('partitions')).toEqual(['before', 'broker', 'tab']);
    expect(kept('consumers')).toEqual(['before', 'broker', 'tab']);
    expect(kept('config')).toEqual(['before', 'broker', 'tab']);
    // « Just before » is said in the column of Activity: the pane opens on its drawing, not on the curves.
    expect(kept('activity')).toEqual(['before', 'broker', 'marks', 'partition', 'tab']);
    expect(paneQuery('activity', q).view).toBeUndefined();
  });

  test('« Just before » is let go from the feed of Activité', () => {
    const feed = new URLSearchParams('tab=activity&before=500');
    for (const p of PANES) expect(paneQuery(p, feed).before, p).toBeUndefined();
    expect(paneQuery('activity', feed).view).toBeUndefined();
  });

  test('Messages and Activity take the chosen partition', () => {
    const chosen = new URLSearchParams('tab=partitions&lu=partition:3');
    for (const p of PANES) expect(paneQuery(p, chosen).partition, p).toBe(p === 'messages' || p === 'activity' ? '3' : undefined);
  });

  test('an address without those parameters adds none', () => {
    for (const p of PANES) expect(Object.entries(paneQuery(p, new URLSearchParams())).filter(([, v]) => v !== undefined).map(([k]) => k), p).toEqual(p === 'summary' ? [] : ['tab']);
  });
});

// The awkward states of the page of a topic (b18). The sources are read as text: no browser, no clock.
test.describe('the awkward states of the page of a topic', () => {
  const page = readFileSync(new URL('../src/pages/Topic.svelte', import.meta.url), 'utf8');
  const words = readFileSync(new URL('../src/lib/i18n/topics.ts', import.meta.url), 'utf8');

  test('an unknown topic says its name and leads to the list', () => {
    expect(words).toMatch(/'topic\.unknown': '[^']*\{name\}/);
    expect(words).toContain("'topic.unknownList':");
    // `Absent` names the link to the list after its own identifier.
    expect(page).toMatch(/<Absent testid="topic-unknown"[^>]*\slist=/);
  });

  test('a topic that lost Describe says undescribable or nonexistent, not unknown, in the page and in the browser', async ({ page }) => {
    expect(words).toMatch(/'topic\.undescribable': 'Non descriptible ou inexistant/);
    const source = readFileSync(new URL('../src/pages/Topic.svelte', import.meta.url), 'utf8');
    expect(source).toMatch(/topic\?\.undescribable[\s\S]*topic-undescribable[\s\S]*topic-undescribable-list/);
    await login(page);
    await page.goto('/c/topics32/t/compta.restreint');
    await expect(page.getByTestId('topic-undescribable')).toContainText('Non descriptible ou inexistant');
    await expect(page.getByTestId('topic-unknown')).toHaveCount(0);
    await page.goto('/c/topics32/t/archive-2023');
    await expect(page.getByTestId('topic-undescribable')).toHaveCount(0);
  });

  test('a name of 80 characters is cut on one line and said whole in a bubble', () => {
    expect(page).toMatch(/<h1 class="name"[^>]*>[\s\S]*use:tip=\{topic\?\.summary\.name \?\? name\}/);
    expect(page).toMatch(/h1\.name span \{[^}]*text-overflow: ellipsis/);
    expect(page).toMatch(/h1\.name \{[^}]*white-space: nowrap/);
  });

  test('at a past date every gesture is closed with the reason of v33', () => {
    expect(page).toMatch(/shut === 'past' \? \{ ferme: t\('action\.past'\) \}/);
  });
});

// The criteria of the page of a topic in the browser (b19, b32): the addresses of v33, the bar on one line, no menu, S-1, the first screen, the marks.
const TOPIC = '/c/demo/t/orders';
const pane = (page: Page, id: string) => page.getByTestId(`topic-tab-${id}`);
const on = (page: Page, id: string, attr: 'aria-current' | 'aria-pressed' | 'aria-expanded', value: string) => expect(page.getByTestId(id).first(), id).toHaveAttribute(attr, value);

test.describe('the page of a topic in the browser', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  test('seven panes, in the order of the mock-up', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(TOPIC);
    await expect(pane(page, 'summary')).toBeVisible();
    const ids = await page.locator('[data-testid^="topic-tab-"][aria-current], nav.tabs [data-testid^="topic-tab-"]').evaluateAll((els) => [...new Set(els.map((e) => (e.getAttribute('data-testid') ?? '').replace('topic-tab-', '')))]);
    expect(ids.filter((id) => PANES.includes(id))).toEqual(PANES);
  });

  // Each address of v33 arrives on its pane and on its view (the view is a pressed or an expanded command, or the block it draws; never read from the clock).
  const ARRIVALS: [string, string, [string, 'aria-pressed' | 'aria-expanded' | 'visible', string] | null][] = [
    ['description', 'description', null],
    ['placement', 'partitions', ['topic-parts-form-map', 'aria-pressed', 'true']],
    ['history', 'activity', ['topic-past-parts', 'aria-pressed', 'true']],
    ['curves', 'activity', ['topic-curves', 'visible', '']],
    ['schemas', 'config', ['topic-tab-schemas', 'aria-pressed', 'true']],
    ['access', 'config', ['topic-tab-access', 'aria-pressed', 'true']],
    ['masking', 'config', ['topic-tab-masking', 'aria-pressed', 'true']],
    ['messages', 'messages', null],
    ['consumers', 'consumers', null],
    ['config', 'config', ['config-form-drawing', 'aria-pressed', 'true']],
    ['activity', 'activity', ['topic-past-form-drawing', 'aria-pressed', 'true']],
    ['partitions', 'partitions', null],
  ];
  for (const [tab, to, view] of ARRIVALS) {
    test(`tab=${tab} arrives on ${to}${view ? ` and its view ${view[0]}` : ''}`, async ({ page }) => {
      // The view of the schemas exists only on a cluster with a Schema Registry: atelier has one, demo none.
      await page.goto(`${tab === 'schemas' ? '/c/atelier/t/orders' : TOPIC}?tab=${tab}`);
      await on(page, `topic-tab-${to}`, 'aria-current', 'page');
      if (!view) return;
      if (view[1] === 'visible') await expect(page.getByTestId(view[0])).toBeVisible();
      else await on(page, view[0], view[1], view[2]);
    });
  }

  for (const id of PANES) {
    test(`1280 px, ${id}: the bar of actions is on one line and there is no menu`, async ({ page }) => {
      await page.setViewportSize({ width: 1280, height: 900 });
      await page.goto(id === 'summary' ? TOPIC : `${TOPIC}?tab=${id}`);
      await on(page, `topic-tab-${id}`, 'aria-current', 'page');
      const bar = page.locator('[data-testid="screen"] .entete [role=toolbar]');
      await expect(bar).toHaveCount(1);
      const spread = await bar.evaluate((b) => {
        const c = [...b.children].filter((x) => x.getClientRects().length).map((x) => { const r = x.getBoundingClientRect(); return r.top + r.height / 2; });
        return c.length ? Math.max(...c) - Math.min(...c) : 0;
      });
      expect(spread, 'vertical spread of the children of the bar').toBeLessThanOrEqual(4);
      await expect(page.locator('[role=menu]')).toHaveCount(0);
    });
  }

  test('S-1 answers a click: a node opens its panel', async ({ page }) => {
    await page.goto(`${TOPIC}?tab=description`);
    const pick = page.getByTestId('topic-reader-billing');
    await expect(pick).toBeVisible();
    await pick.click();
    await expect(page.getByTestId('topic-about-side').locator('a[href*="/g/billing"]').first()).toBeVisible();
  });

  test('1440 x 900: the indicators and the drawing are in the first screen', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 });
    await page.goto(TOPIC);
    const strip = page.getByTestId('topic-live-top');
    await expect(strip).toBeVisible();
    expect((await strip.boundingBox())!.y + (await strip.boundingBox())!.height, 'bottom of the indicators').toBeLessThanOrEqual(900);
    await expect(page.getByTestId('topic-live')).toBeVisible();
    await expect(page.getByTestId('topic-live')).toBeInViewport();
  });

  test('no indicator is a bare value: each says what it measures, and the profile follows the period of the address', async ({ page }) => {
    await page.goto(TOPIC);
    for (const id of ['produced', 'read', 'partitions', 'kept']) await expect(page.getByTestId(`topic-live-${id}`), id).toHaveText(/\p{L}{3,}[\s\S]*\p{L}{3,}/u);
    // The profile follows the period of the address: its request spans less than the 7 days it had before.
    const asked = page.waitForRequest((r) => /\/topics\/orders\/profile\?/.test(r.url()));
    await page.goto(`${TOPIC}?tab=activity&view=curves&win=6h`);
    const q = new URL((await asked).url()).searchParams;
    expect(Number(q.get('to')) - Number(q.get('from'))).toBeLessThan(7 * 86_400_000);
    await expect(page.getByTestId('topic-profile-block')).toBeVisible();
  });
  // Rule 16 (D3 c27): the date and the period of the address are those of every temporal view of the sheet, or the view says it does not follow.
  // A date of the collection (just after the scenario of the test cluster): a page at a date without data says so and shows no indicator.

  test('the Activity pane reads its indicators over the date and the period of the address, and links to the events', async ({ page }) => {
    const PAST = after(await scenario(page));
    const asked = page.waitForRequest((r) => /\/topics\/orders\/timeline\?/.test(r.url()));
    const flow = page.waitForRequest((r) => /\/clusters\/demo\/flow\?.*series=1/.test(r.url()));
    await page.goto(`${TOPIC}?tab=activity&parts=1&at=${PAST}&win=6h`);
    const q = new URL((await asked).url()).searchParams;
    expect(q.get('range')).toBe('6h');
    expect(q.get('at')).toBe(String(PAST));
    const f = new URL((await flow).url()).searchParams;
    expect(f.get('to')).toBe(String(PAST));
    expect(Number(f.get('to')) - Number(f.get('from'))).toBe(6 * 3_600_000);
    await expect(page.getByTestId('topic-past-top')).toBeVisible();
    await expect(page.getByTestId('activity-events-link')).toHaveAttribute('href', /\/events\?.*subject=orders/);
  });

  test('the summary says that its rates are those of the moment, and its profile follows the date and the period', async ({ page }) => {
    const PAST = after(await scenario(page));
    await page.goto(`${TOPIC}?tab=description&at=${PAST}&win=6h`);
    // With a date or a period chosen, the verdict says in its bubble that the rates are those of the moment.
    await page.getByTestId('topic-about-top-verdict').hover();
    await expect(page.locator('#tip-bubble')).toContainText('Débits de l’instant');
    const asked = page.waitForRequest((r) => /\/topics\/orders\/profile\?/.test(r.url()));
    await page.goto(`${TOPIC}?tab=activity&view=curves&at=${PAST}&win=6h`);
    const q = new URL((await asked).url()).searchParams;
    expect(q.get('to')).toBe(String(PAST));
    expect(Number(q.get('to')) - Number(q.get('from'))).toBeLessThan(7 * 86_400_000);
    await expect(page.getByTestId('topic-profile-block')).toBeVisible();
    await page.goto(`${TOPIC}?tab=description`);
    await expect(page.getByTestId('topic-about-card')).toBeVisible();
    await page.getByTestId('topic-about-top-verdict').hover();
    await expect(page.getByText('Débits de l’instant')).toHaveCount(0);
  });

  test('at a past date the settings read live only say so, the history gives the size of that date, and the profile is dimmed only when a date or a period is chosen', async ({ page }) => {
    const PAST = after(await scenario(page));
    await page.goto(`${TOPIC}?tab=config&at=${PAST}`);
    await expect(page.getByTestId('topic-settings-size')).toHaveAttribute('data-indisponible', 'true');
    await page.goto(`${TOPIC}?tab=activity&at=${PAST}`);
    await expect(page.getByTestId('topic-past-size')).toContainText(/\d\s?([KMGT]i)?o/);
    await expect(page.getByTestId('topic-past-size')).not.toHaveAttribute('data-indisponible', 'true');
    const asked = page.waitForRequest((r) => /\/topics\/orders\/profile\?/.test(r.url()));
    await page.goto(`${TOPIC}?tab=activity&view=curves&win=6h`);
    const q = new URL((await asked).url()).searchParams;
    expect(Number(q.get('to')) - Number(q.get('from'))).toBeLessThan(7 * 86_400_000);
    await expect(page.getByTestId('topic-profile-block')).toBeVisible();
  });

  // The settings of a topic (D3 c15, c16): the bars of gap are the way in, the list is the last view, and the pane does not wait for the cluster.
  const CONFIG = '**/api/v1/clusters/demo/topics/orders/config';

  test('the settings open on the drawing, and the table is the other view, with its search', async ({ page }) => {
    await page.goto(`${TOPIC}?tab=config`);
    await expect(page.getByTestId('config-box-retention.ms')).toBeVisible();
    await expect(page.getByTestId('config-list')).toHaveCount(0);
    await page.getByTestId('config-form-table').click();
    await expect(page).toHaveURL(/form=table/);
    await expect(page.getByTestId('config-list')).toBeVisible();
    await expect(page.getByTestId('config-search')).toBeVisible();
    await page.getByTestId('config-form-drawing').click();
    await expect(page.getByTestId('config-box-retention.ms')).toBeVisible();
  });

  test('while the cluster has not answered, the card says it is reading and the figures are drawn', async ({ page }) => {
    let release!: () => void;
    const gate = new Promise<void>((r) => (release = r));
    await page.route(CONFIG, async (route) => {
      await gate;
      await route.continue();
    });
    await page.goto(`${TOPIC}?tab=config`);
    await expect(page.getByTestId('topic-settings-reading')).toBeVisible();
    await expect(page.getByTestId('topic-settings-top-verdict')).toBeVisible();
    release();
    await expect(page.getByTestId('config-box-retention.ms')).toBeVisible();
    await expect(page.getByTestId('topic-settings-reading')).toHaveCount(0);
  });

  test('when the reading fails, the reason and a retry are said, and the retry reads again', async ({ page }) => {
    let fail = true;
    await page.route(CONFIG, async (route) => {
      if (fail) await route.fulfill({ status: 500, json: { error: 'le cluster de test refuse' } });
      else await route.continue();
    });
    await page.goto(`${TOPIC}?tab=config`);
    await expect(page.getByTestId('topic-settings-failed')).toContainText('le cluster de test refuse');
    fail = false;
    await page.getByTestId('topic-settings-retry').click();
    await expect(page.getByTestId('config-box-retention.ms')).toBeVisible();
    await expect(page.getByTestId('topic-settings-failed')).toHaveCount(0);
  });
  // The awkward states of the settings: each is said in its place; the screen stays drawn.
  test('a refusal of the reading with nothing collected says so in the place of the boxes, and what is kept stays', async ({ page }) => {
    await page.route(CONFIG, (route) => route.fulfill({ json: { items: [], reason: 'denied', right: 'DescribeConfigs' } }));
    await page.goto(`${TOPIC}?tab=config`);
    await expect(page.getByTestId('topic-settings')).toContainText('DescribeConfigs');
    await expect(page.locator('[data-testid^="topic-kept-"]').first()).toBeVisible();
  });

  test('a cluster that does not answer, with nothing collected, shuts « Modifier »', async ({ page }) => {
    await page.route(CONFIG, (route) => route.fulfill({ json: { items: [], reason: 'unreachable' } }));
    await page.goto(`${TOPIC}?tab=config`);
    await expect(page.getByTestId('config-edit')).toBeDisabled();
    await expect(page.locator('[data-testid^="config-pen-"]')).toHaveCount(0);
  });

  test('a cluster without a registry says so on the view of the schemas, and the pane stays', async ({ page }) => {
    await page.goto(`${TOPIC}?tab=config&view=schemas`);
    await expect(page.getByTestId('config-schemas-absent')).toBeVisible();
    await expect(page.getByTestId('topic-settings-top-verdict')).toBeVisible();
    await expect(page.getByTestId('topic-tab-schemas')).toHaveCount(0);
  });

  test('at a past date the bars give way to a sentence when the collection kept no setting', () => {
    const src = readFileSync(new URL('../src/pages/topic/settings/Settings.svelte', import.meta.url), 'utf8');
    expect(src).toMatch(/testid="topic-settings-unmeasured" phrase=\{t\(at === undefined \? 'tset\.top\.unmeasuredWhy' : 'tset\.top\.pastWhy'\)\}/);
    expect(src).toMatch(/class="unmeasured"[^>]*>\{t\(at === undefined \? 'tset\.top\.unmeasuredWhy' : 'tset\.top\.pastWhy'\)\}/);
  });
  // Activity (v0.59): the figures, then the drawing and its table of the changes; the curves and the lines by partition are reached from there.
  test('Activity opens on its figures and its drawing, the table of the changes is the other view', async ({ page }) => {
    await page.goto(`${TOPIC}?tab=activity`);
    await expect(page.getByTestId('topic-past-top')).toBeVisible();
    const views = page.locator('[data-testid="topic-past-form-drawing"], [data-testid="topic-past-form-table"]');
    await expect(views).toHaveCount(2);
    expect(await views.evaluateAll((els) => els.map((e) => e.getAttribute('data-testid')))).toEqual(['topic-past-form-drawing', 'topic-past-form-table']);
    await expect(page.getByTestId('topic-past-form-drawing')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('topic-past-parts')).toBeVisible();
    await expect(page.getByTestId('topic-tab-curves')).toBeVisible();
    await page.getByTestId('topic-past-form-table').click();
    await expect(page).toHaveURL(/tab=activity.*form=table/);
    await expect(page.getByTestId('topic-past-form-table')).toHaveAttribute('aria-pressed', 'true');
    await expect(page.getByTestId('topic-past-form-drawing')).toHaveAttribute('aria-pressed', 'false');
    await expect(page.getByTestId('topic-past-top')).toBeVisible();
  });

  test('the shared state follows the views of Activity: the partition stays on the curves, the history and the changes', async ({ page }) => {
    await page.goto(`${TOPIC}?tab=activity&view=curves&partition=0`);
    await page.getByTestId('topic-past-curves-back').click();
    await expect(page).toHaveURL(/lu=partition(%3A|:)0/);
    await expect(page.locator('[data-testid="topic-past-part"][aria-pressed="true"]')).toHaveAttribute('aria-label', 'partition 0');
    await page.getByTestId('topic-past-form-table').click();
    await expect(page).toHaveURL(/form=table/);
    await expect(page).toHaveURL(/lu=partition(%3A|:)0/);
    await expect(page.getByTestId('topic-past-one')).toHaveText('partition 0');
    await expect(page.getByTestId('topic-past-table').or(page.getByTestId('topic-past-no-change'))).toBeVisible();
    await page.getByTestId('topic-tab-curves').click();
    await expect(page).toHaveURL(/(?=.*view=curves)(?=.*partition=0)/);
  });
});

// The criteria of the sheet of a topic (D3 c31): each zone TO of the registry at its place, the large topic and the settings in a page and a half, the commands of each pane.
// One line per zone: its identifier, the address of its pane or view, the `data-testid` that proves it, the topic that has it. A zone that the product does not draw keeps its line with `fixme`.
interface Place { id: string; at: string; testid: string; cluster?: string; topic?: string; before?: 'date' | 'batches' | 'critical'; fixme?: string }
const PLACES: Place[] = [
  { id: 'TO-1', at: '', testid: 'topic-live-produced' },
  { id: 'TO-2', at: '', testid: 'topic-leaderless', cluster: 'kafka4', topic: 'prod.paiements.ordres-v2' },
  { id: 'TO-3', at: '?tab=description&lu=topic', testid: 'connector-mention' },
  { id: 'TO-4', at: '', testid: 'critical-badge', before: 'critical' },
  { id: 'TO-5', at: '?tab=description', testid: 'topic-catalog' },
  { id: 'TO-6', at: '?tab=consumers', testid: 'topic-consumers' },
  { id: 'TO-7', at: '?tab=messages', testid: 'messages-from', before: 'date' },
  { id: 'TO-8', at: '?tab=partitions&form=table', testid: 'topic-parts-table' },
  { id: 'TO-9', at: '?tab=partitions&by=size', testid: 'topic-parts-by-size' },
  { id: 'TO-10', at: '?tab=partitions', testid: 'partition-row-0' },
  { id: 'TO-11', at: '?tab=activity&lu=partition:0&form=chrono', testid: 'chrono' },
  { id: 'TO-12', at: '?tab=activity&view=curves', testid: 'topic-curves' },
  { id: 'TO-13', at: '?tab=config', testid: 'topic-settings' },
  { id: 'TO-14', at: '?tab=config&view=list', testid: 'config-list' },
  { id: 'TO-15', at: '?tab=config', testid: 'topic-batches', before: 'batches' },
  { id: 'TO-16', at: '?tab=config&view=schemas', testid: 'topic-schemas' },
  { id: 'TO-17', at: '?tab=config&view=access', testid: 'access' },
  { id: 'TO-18', at: '?tab=config&view=masking', testid: 'topic-masking' },
  { id: 'TO-19', at: '?tab=activity', testid: 'topic-past' },
  { id: 'TO-20', at: '?tab=description', testid: 'topic-readers' },
  { id: 'TO-21', at: '', testid: 'topic-align-action' },
  { id: 'TO-22', at: '?tab=description', testid: 'topic-about-card' },
];
const SHEET = '/c/atelier/t/clickstream';

test.describe('the zones of the sheet of a topic', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
  });

  for (const z of PLACES) {
    const run = z.fixme ? test.fixme : test;
    run(`${z.id} is at ${z.at || 'the summary'}, proved by ${z.testid}`, async ({ page }) => {
      if (z.before === 'critical') {
        // The mark is the operator's: the answer of the topic carries it, as after a click on the switch.
        await page.route(/\/topics\/clickstream(\?.*)?$/, async (route) => {
          const res = await route.fetch();
          const json = await res.json();
          await route.fulfill({ response: res, json: { ...json, summary: { ...json.summary, critical: true } } });
        });
      }
      await page.goto(`${z.cluster ? `/c/${z.cluster}/t/${z.topic}` : SHEET}${z.at}`);
      if (z.before === 'date') await msgMode(page, 'date');
      if (z.before === 'batches') await page.getByTestId('config-batches-link').click();
      await expect(page.getByTestId(z.testid).first(), z.id).toBeVisible();
    });
  }
});

// The sheet within a page and a half (1440 x 900 : 1350 px): the bottom of the screen, whatever scrolls (the page or the screen itself).
const bottomOf = (page: Page) =>
  page.getByTestId('screen').evaluate((s) => {
    const r = s.getBoundingClientRect();
    return Math.max(r.bottom, r.top + s.scrollHeight);
  });

test.describe('the weight of the panes of a topic', () => {
  test.beforeEach(async ({ page }) => {
    await login(page);
    await page.setViewportSize({ width: 1440, height: 900 });
  });

  // `clics.web.bruts` of the cluster `topics30` has 96 partitions, the largest of the simulated clusters of the suite that is not a fleet.
  test('Partitions of a topic of 96 partitions holds in a page and a half', async ({ page }) => {
    await page.goto('/c/topics30/t/clics.web.bruts?tab=partitions');
    await expect(page.getByTestId('topic-partitions').locator('svg.draw')).toBeVisible();
    await expect(page.getByTestId('partition-row-0')).toBeVisible();
    expect(await bottomOf(page), 'bottom of the pane').toBeLessThanOrEqual(1350);
  });

  test('Settings hold in a page and a half', async ({ page }) => {
    await page.goto(`${SHEET}?tab=config`);
    await expect(page.getByTestId('config-box-retention.ms')).toBeVisible();
    expect(await bottomOf(page), 'bottom of the pane').toBeLessThanOrEqual(1350);
  });

  // The commands of the work zone, outside the frame (line 2 and the column on the right, criterion of the frame: « 35 commandes au plus hors
  // charpente »), and not those an object repeats for each partition: the rows of the table and of the grid, the nodes of the drawing of the
  // summary, the lines of the track of the log. The first screen only.
  for (const id of PANES) {
    test(`${id}: 35 commands at most in the first screen, the rows aside`, async ({ page }) => {
      await page.goto(id === 'summary' ? SHEET : `${SHEET}?tab=${id}`);
      await on(page, `topic-tab-${id}`, 'aria-current', 'page');
      // Description and Activity carry no gesture: their bar is not shown, their drawing says that the pane is there.
      await expect(page.getByTestId(id === 'description' ? 'topic-about-card' : id === 'activity' ? 'topic-past' : 'action-bar')).toBeVisible();
      const n = await page
        .getByTestId('screen')
        .locator('button:visible, a:visible, input:visible, select:visible')
        .evaluateAll((els) => els.filter((e) => !e.closest('tbody, [data-testid^="topic-grid-row-"], [data-testid="topic-flow-node"], [data-testid="time-rows"], [data-testid="menu-band"], [data-testid="object-tabs"], [data-testid="side-panel"], [data-testid^="messages-filter-part-"], [data-testid^="messages-partition-"]') && e.getBoundingClientRect().top < 900).length);
      expect(n, 'visible commands').toBeGreaterThan(0);
      expect(n, 'visible commands').toBeLessThanOrEqual(35);
    });
  }
});
