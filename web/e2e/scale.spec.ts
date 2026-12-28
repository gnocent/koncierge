import { test, expect, type Browser, type BrowserContextOptions, type Page } from '@playwright/test';
import { login } from './helpers';
import { measure } from './measure';
import { baseURL } from './ports';

// Criterion 7: every screen of the large cluster (25,000 topics, 100,000
// partitions) opened in a browser without cache, live and at a date. A time
// is the later of the screen being visible and the last answer it asked for.
// KONCIERGE_SCALE_HOURS lists dates in hours before now, for a server opened
// on a full history: KONCIERGE_E2E_DATA gives it the directory kept by
// KONCIERGE_LOAD_DIR. By default the only date is the last reading. A real
// cluster has its own families: KONCIERGE_SCALE_FAMILY names one.
const limit = 3000;
const hours = (process.env.KONCIERGE_SCALE_HOURS ?? '').split(',').filter(Boolean).map(Number);
const family = process.env.KONCIERGE_SCALE_FAMILY ?? 'sales.orders';

// A trace copies the page at each step: 1.5 s on a table of 1,200 partitions,
// measured, which a reader never waits for. The slowest answer of a screen is
// printed instead.
test.use({ trace: 'off' });

interface Screen {
  name: string;
  path: string;
  ready: string[];
  /** Without a date of its own. */
  live?: boolean;
}

const rows = 'table.data tbody tr';

async function json(page: Page, path: string) {
  const r = await page.request.get(`/api/v1/clusters/large/${path}`);
  expect(r.ok(), path).toBe(true);
  return r.json();
}

async function screens(page: Page): Promise<Screen[]> {
  const { racks } = await json(page, 'brokers');
  const rack = racks[0];
  const [topic] = (await json(page, 'topics?sort=partitions&desc=true&limit=1')).items;
  const [group] = (await json(page, 'groups?sort=lag&desc=true&limit=1')).items;
  const base = '/c/large';
  const list = (s: string): string[] => [`[data-testid="${s}"]`];
  const compared = ['[data-testid="compare-figures"], [data-testid="compare-empty"], [data-testid="no-data"]'];
  return [
    { name: 'clusters', path: '/', ready: ['a[href="/c/large"]'], live: true },
    { name: 'accueil et carte', path: base, ready: [...list('board-plan'), '[data-testid="issues-panel"], [data-testid="board-elsewhere"]'] },
    { name: 'perte simulée', path: `${base}?sim=rack:${rack.name}`, ready: list('sim-verdict') },
    { name: 'rack', path: `${base}/rack/${rack.name}`, ready: list('board-plan') },
    { name: 'machine', path: `${base}/m/${rack.machines[0].name}`, ready: list('board-plan') },
    { name: 'broker', path: `${base}/b/${rack.machines[0].brokers[0].id}?tab=replicas`, ready: list('broker-replicas-card') },
    { name: 'courbes du broker sur 15 jours', path: `${base}/b/${rack.machines[0].brokers[0].id}?tab=health&view=curves&win=15d`, ready: list('curve-broker_disk_ratio') },
    { name: 'flux', path: `${base}/flow`, ready: ['[data-testid="flow-topic"]'] },
    { name: 'flux zoomé', path: `${base}/flow?family=${encodeURIComponent(family)}`, ready: ['[data-testid="flow-topic"]'] },
    { name: 'familles', path: `${base}/org`, ready: list('family-map') },
    { name: 'topics en blocs', path: `${base}/org?tab=topics`, ready: list('org-blocks') },
    { name: 'topics par retard', path: `${base}/org?tab=topics&by=lag`, ready: ['[data-testid="org-blocks"], [data-testid="org-nothing"]'] },
    { name: 'topics', path: `${base}/org?tab=topics&as=table`, ready: [rows] },
    { name: 'topics triés', path: `${base}/org?tab=topics&sort=partitions&dir=desc`, ready: [rows] },
    { name: 'consommateurs en dessin', path: `${base}/org?tab=groups`, ready: ['[data-testid="groups-row"], [data-testid="groups-empty"]'] },
    { name: 'consommateurs par taille', path: `${base}/org?tab=groups&by=size`, ready: ['[data-testid="groups-tile"], [data-testid="groups-family"], [data-testid="groups-empty"]'] },
    { name: 'groupes', path: `${base}/org?tab=groups&as=table`, ready: [rows] },
    { name: 'groupes triés', path: `${base}/org?tab=groups&sort=lag&dir=desc`, ready: [rows] },
    { name: `topic de ${topic.partitions} partitions`, path: `${base}/t/${encodeURIComponent(topic.name)}?tab=partitions`, ready: ['[data-testid^="partition-row-"]'] },
    { name: 'ses partitions', path: `${base}/t/${encodeURIComponent(topic.name)}?tab=partitions&form=table`, ready: list('topic-parts-table') },
    { name: 'chronologie', path: `${base}/t/${encodeURIComponent(topic.name)}?tab=activity&parts=1&lu=partition:0&form=chrono&win=15d`, ready: ['[data-testid="chrono-list"], [data-testid="chrono-empty"]'] },
    { name: 'courbes du topic sur 15 jours', path: `${base}/t/${encodeURIComponent(topic.name)}?tab=activity&view=curves&win=15d`, ready: list('curve-topic_end') },
    { name: 'groupe', path: `${base}/g/${encodeURIComponent(group.name)}?view=messages`, ready: [...list('state-pill'), ...list('group-members')] },
    { name: 'courbes du groupe sur 15 jours', path: `${base}/g/${encodeURIComponent(group.name)}?win=15d&view=activity`, ready: list('group-history') },
    { name: 'événements', path: `${base}/events?win=15d&as=list`, ready: ['[data-testid="events"], [data-testid="events-empty"]'] },
    { name: 'événements en frise', path: `${base}/events?win=15d`, ready: ['[data-testid="lanes"], [data-testid="events-empty"]'] },
    { name: 'comparaison', path: `${base}/compare?from=${Date.now() - 3_600_000}`, ready: compared, live: true },
    { name: 'comparaison sur 14 jours', path: `${base}/compare?from=${Date.now() - 14 * 86_400_000}`, ready: compared, live: true },
    { name: 'journal', path: `${base}/journal?as=table`, ready: ['[data-testid="audit-table"], [data-testid="journal-empty"]'], live: true },
  ];
}

async function timeScreen(browser: Browser, state: BrowserContextOptions['storageState'], path: string, ready: string[]): Promise<{ ms: number; slowest: string }> {
  const context = await browser.newContext({ storageState: state, baseURL, locale: 'fr-FR', viewport: { width: 1500, height: 950 } });
  const page = await context.newPage();
  const t0 = Date.now();
  await page.goto(path);
  for (const s of ready) await page.locator(s).first().waitFor({ state: 'visible', timeout: 30_000 });
  const seen = Date.now() - t0;
  // Blocking and bounded: a screen that never goes quiet is a defect, not a slow time.
  await page.waitForLoadState('networkidle', { timeout: 30_000 });
  const answers = await page.evaluate(() => performance.getEntriesByType('resource').map((e) => ({ name: e.name, ms: e.duration, end: (e as PerformanceResourceTiming).responseEnd })));
  await context.close();
  const answered = Math.max(...answers.map((a) => a.end));
  const slowest = answers.reduce((a, b) => (b.ms > a.ms ? b : a));
  return { ms: Math.round(Math.max(seen, answered)), slowest: `${Math.round(slowest.ms)} ms ${slowest.name.replace(/^.*\/clusters\/large/, '').slice(0, 60)}` };
}

test('every screen of the large cluster is drawn, its time measured @measure', async ({ page, browser }) => {
  test.setTimeout(1_200_000);
  await login(page);
  // A real cluster takes seconds to give its first reading, the server answers before.
  await expect.poll(async () => (await page.request.get('/api/v1/clusters/large/brokers')).status(), { timeout: 240_000 }).toBe(200);
  const state = await page.context().storageState();
  const list = await screens(page);
  const last = (await json(page, 'summary')).at as number;
  const dates = hours.length ? hours.map((h) => Date.now() - h * 3_600_000) : [last];

  const line = (label: string, { ms, slowest }: { ms: number; slowest: string }) => {
    console.log(`${String(ms).padStart(6)} ms  ${label}  (${slowest})`);
    measure(`scale: ${label.trim()}`, ms, limit);
  };
  for (const s of list) line(`direct  ${s.name}`, await timeScreen(browser, state, s.path, s.ready));
  for (const [i, at] of dates.entries()) {
    const label = hours.length ? `-${hours[i]} h` : 'daté';
    for (const s of list.filter((x) => !x.live)) {
      const sep = s.path.includes('?') ? '&' : '?';
      line(`${label.padEnd(7)} ${s.name}`, await timeScreen(browser, state, `${s.path}${sep}at=${Math.round(at)}`, s.ready));
    }
  }
});
